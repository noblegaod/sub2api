package admin

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestUpstreamLifecycleFilterScope(t *testing.T) {
	account := int64(91)
	for _, query := range []string{
		"lifecycle_bucket=5xx", "lifecycle_bucket=unknown&lifecycle_all=1",
		"lifecycle_bucket=other&start_date=2026-12-30", "trace_mode=events&repeat_of=-1",
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/?"+query, nil)
		require.Error(t, applyOpsUpstreamTraceFilters(c, &service.OpsErrorLogFilter{AccountID: &account}))
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/?lifecycle_bucket=5xx&start_date=2026-12-29&end_date=2026-12-30&trace_mode=grouped", nil)
	f := &service.OpsErrorLogFilter{ErrorPhasesAny: []string{"upstream", "account_auth"}, Owner: "provider", IncludeRecoveredUpstream: true}
	require.Error(t, applyOpsUpstreamTraceFilters(c, f))
	f.AccountID = &account
	require.NoError(t, applyOpsUpstreamTraceFilters(c, f))
	require.Equal(t, "2026-12-29", f.StartTime.Format("2006-01-02"))
	require.Equal(t, "2026-12-31", f.EndTime.Format("2006-01-02"))
	require.True(t, f.CollapseRepeats)
	require.False(t, f.IncludeRecoveredUpstream)
	require.Empty(t, f.ErrorPhasesAny)
}

func TestOpsErrorReportFiltersExactAndValidated(t *testing.T) {
	q := url.Values{"report_key": {strings.Repeat("a", 32)}, "reason_key": {strings.Repeat("b", 32)}, "error_code": {"insufficient_quota"}, "client_status": {"200"}, "upstream_status": {"0"}, "report_balance_mode": {"collapse"}, "start_time": {"2026-12-04T09:32:00Z"}, "end_time": {"2026-12-04T09:37:00Z"}}
	apply := func(q url.Values, insights bool) (service.OpsErrorLogFilter, error) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/api/v1/admin/ops/errors?"+q.Encode(), nil)
		f := service.OpsErrorLogFilter{UsageInsights: insights}
		err := applyOpsErrorReportFilters(c, &f)
		return f, err
	}
	f, err := apply(q, true)
	require.NoError(t, err)
	require.Equal(t, q.Get("report_key"), f.ReportKey)
	require.Equal(t, q.Get("reason_key"), f.ReasonKey)
	require.Equal(t, "insufficient_quota", f.ErrorCode)
	require.Equal(t, 200, *f.ClientStatus)
	require.Zero(t, *f.UpstreamStatus)
	require.Equal(t, "collapse", f.ReportBalanceMode)
	for key, bad := range map[string]string{"report_key": "' OR true --", "reason_key": "private text", "error_code": "sk-synthetic12345678901234567890", "client_status": "600", "upstream_status": "-1", "report_balance_mode": "arbitrary", "start_time": ""} {
		copy := url.Values{}
		for k, v := range q {
			copy[k] = append([]string{}, v...)
		}
		copy.Set(key, bad)
		_, err := apply(copy, true)
		require.Error(t, err, key)
	}
	_, err = apply(q, false)
	require.Error(t, err, "fixed report mode must remain admin insights only")
}
