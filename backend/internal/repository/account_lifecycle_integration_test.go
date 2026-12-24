//go:build integration

package repository

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAccountLifecycleRollupAndArchive(t *testing.T) {
	ctx := context.Background()
	name := uuid.NewString()
	a := mustCreateAccount(t, integrationEntClient, &service.Account{Name: name})
	user := mustCreateUser(t, integrationEntClient, &service.User{Email: name + "@example.invalid"})
	key := mustCreateApiKey(t, integrationEntClient, &service.APIKey{UserID: user.ID})
	_, err := integrationDB.ExecContext(ctx, `INSERT INTO usage_logs(account_id,user_id,api_key_id,request_id,model,input_tokens) VALUES($1,$2,$3,$4,'test',20)`, a.ID, user.ID, key.ID, name)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO ops_error_logs(account_id,error_owner,error_phase,error_type,status_code,upstream_status_code)
        VALUES ($1,'provider','upstream','upstream_error',200,503),
               ($1,'provider','upstream','upstream_error',503,503),
               ($1,'provider','upstream','upstream_error',429,429)`, a.ID)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO usage_logs(account_id,user_id,api_key_id,request_id,model,input_tokens,created_at)
        VALUES($1,$2,$3,$4,'test',11,now()-interval '3 days')`, a.ID, user.ID, key.ID, uuid.NewString())
	require.NoError(t, err)
	repo := NewAccountLifecycleRepository(integrationDB)
	svc := service.NewAccountLifecycleService(repo, nil)
	defer svc.Stop()
	for step, full := range []bool{false, true, false} {
		_, err = svc.Sync(ctx, full)
		require.NoError(t, err)
		var n int
		require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM account_lifecycle_daily_stats WHERE account_id=$1", a.ID).Scan(&n))
		if step == 0 {
			require.Equal(t, 1, n)
		} else {
			require.Equal(t, 2, n)
		}
	}
	list, err := svc.ListAccounts(ctx, service.AccountLifecycleListFilter{Search: name, Range: "today"})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.EqualValues(t, 1, list.Items[0].Metrics.SuccessRequests)
	require.EqualValues(t, 2, list.Items[0].Metrics.ErrorTotal)
	require.EqualValues(t, 1, list.Items[0].Metrics.Error503)
	require.NotNil(t, list.Items[0].Profile.FirstUsedAt)
	require.NoError(t, repo.CaptureAccountSnapshot(ctx, a.ID, false, ""))
	_, err = integrationDB.ExecContext(ctx, "UPDATE accounts SET deleted_at=now() WHERE id=$1", a.ID)
	require.NoError(t, err)
	svc.OnAccountDeleted(ctx, a)
	detail, err := svc.GetDetail(ctx, a.ID, "all", nil, nil, 10)
	require.NoError(t, err)
	require.Equal(t, "archived", detail.Profile.LifecycleStage)
	require.EqualValues(t, 31, detail.Summary.InputTokens)
	require.Len(t, detail.DailyTrend, 2)
}
