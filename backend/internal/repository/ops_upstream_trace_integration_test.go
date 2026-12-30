//go:build integration

package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestLifecycleErrorTraceAndUpstreamBursts(t *testing.T) {
	ctx := context.Background()
	repo := NewOpsRepository(integrationDB)
	client := testEntClient(t)
	a := mustCreateAccount(t, client, &service.Account{Name: "Relay", Platform: "openai"})
	b := mustCreateAccount(t, client, &service.Account{Name: "Other account", Platform: "openai"})
	user := mustCreateUser(t, client, &service.User{})
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID})
	other := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID})
	start := time.Date(2005, 2, 4, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)
	t.Cleanup(func() {
		_, _ = integrationDB.Exec("DELETE FROM ops_error_logs WHERE account_id IN ($1,$2)", a.ID, b.ID)
		_, _ = integrationDB.Exec("DELETE FROM api_keys WHERE user_id=$1", user.ID)
		_, _ = integrationDB.Exec("DELETE FROM users WHERE id=$1", user.ID)
		_, _ = integrationDB.Exec("DELETE FROM accounts WHERE id IN ($1,$2)", a.ID, b.ID)
	})
	n := 0
	add := func(at time.Time, account, apiKey int64, status, upstream int, reason string) {
		n++
		_, err := repo.InsertErrorLog(ctx, &service.OpsInsertErrorLogInput{
			CreatedAt: at, RequestID: fmt.Sprintf("trace-%d-%d", a.ID, n), UserID: &user.ID, APIKeyID: &apiKey, AccountID: &account,
			Platform: "openai", Model: "sample", ErrorPhase: "upstream", ErrorType: "upstream_error", ErrorOwner: "provider",
			ErrorSource: "upstream_http", ErrorMessage: "Upstream request failed", Severity: "P2",
			StatusCode: status, UpstreamStatusCode: &upstream, UpstreamErrorMessage: &reason,
		})
		require.NoError(t, err)
	}
	for i := 0; i < 13; i++ {
		add(start.Add(time.Duration(i)*time.Second), a.ID, key.ID, 502, 502, "disconnected")
	}
	add(start.Add(6*time.Second), a.ID, other.ID, 502, 502, "disconnected")
	add(start.Add(7*time.Second), a.ID, key.ID, 502, 502, "different cause")
	add(start.Add(time.Minute), a.ID, key.ID, 502, 502, "disconnected")
	add(end, b.ID, key.ID, 502, 502, "disconnected")
	add(start, b.ID, key.ID, 502, 502, "disconnected")
	add(end, a.ID, key.ID, 502, 502, "disconnected")
	add(start, a.ID, key.ID, 200, 502, "recovered")
	add(start, a.ID, key.ID, 502, 503, "no route")
	add(start, a.ID, key.ID, 502, 529, "overloaded")
	add(start, a.ID, key.ID, 400, 400, "other")
	f := &service.OpsErrorLogFilter{AccountID: &a.ID, StartTime: &start, EndTime: &end, View: "all", PageSize: 10, UpstreamTrace: true}
	list := func() *service.OpsErrorLogList {
		result, err := repo.ListErrorLogs(ctx, f)
		require.NoError(t, err)
		return result
	}
	for bucket, want := range map[string]int{"all": 19, "5xx": 16, "503": 2, "other": 1, "401": 0, "403": 0, "429": 0} {
		f.LifecycleBucket = bucket
		require.Equal(t, want, list().Total, bucket)
	}
	f.LifecycleBucket = "5xx"
	f.CollapseRepeats = true
	r := list()
	require.Equal(t, 4, r.Total)
	var sample int64
	for _, row := range r.Errors {
		if row.Trace.RepeatCount > 1 {
			require.EqualValues(t, 13, row.Trace.RepeatCount)
			require.Equal(t, "disconnected", row.Trace.Reason)
			require.Equal(t, start.Add(12*time.Second).Unix(), row.CreatedAt.Unix())
			sample = row.ID
		}
	}
	require.Positive(t, sample)
	f.CollapseRepeats = false
	f.RepeatOf = sample
	f.Page = 2
	r = list()
	require.Equal(t, 13, r.Total)
	require.Len(t, r.Errors, 3)
	f.AccountID = &b.ID
	require.Zero(t, list().Total, "expansion must respect the same scope")

	_, err := integrationDB.ExecContext(ctx, `UPDATE accounts SET extra='{"openai_cpr_user_routing":true}'::jsonb WHERE id=$1`, a.ID)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `UPDATE ops_error_logs SET upstream_error_detail='{"error":{"code":"no_available_provider"}}',upstream_error_message='The gateway cannot select a provider for this model and the requested capabilities.', upstream_errors='[{"upstream_request_id":"req_example"}]' WHERE account_id=$1 AND upstream_status_code=503`, a.ID)
	require.NoError(t, err)
	f.AccountID, f.RepeatOf, f.Page, f.LifecycleBucket = &a.ID, 0, 1, "503"
	for _, q := range []string{"no_available_provider", "req_example", "requested capabilities"} {
		f.Query = q
		found := list()
		require.Equal(t, 1, found.Total)
		detail, err := repo.GetErrorLogByID(ctx, found.Errors[0].ID)
		require.NoError(t, err)
		require.NotNil(t, detail.Trace)
		require.Equal(t, "capability", detail.Trace.Diagnosis)
		require.Equal(t, 502, detail.Trace.RecordedStatus)
		require.Equal(t, 503, *detail.UpstreamStatusCode)
		require.Equal(t, 1, detail.Trace.Attempts)
	}
}
