//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/regional/slots"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestAccountMonitorHealthGuardExemptsCPR(t *testing.T) {
	ctx := context.Background()
	r := NewAccountMonitorRepository(integrationDB)
	old, err := r.GetMonitorPolicy(ctx)
	require.NoError(t, err)
	p := service.DefaultMonitorPolicy()
	p.Revision, p.Enabled, p.HealthGuard = old.Revision, true, true
	var ids []int64
	for i := range 3 {
		a := mustCreateAccount(t, integrationEntClient, &service.Account{
			Name: uuid.NewString(), Platform: "openai", Type: "apikey", Status: "active", Concurrency: 10, Schedulable: true,
			Extra: map[string]any{"openai_cpr_user_routing": i == 1},
		})
		ids = append(ids, a.ID)
		var plan int64
		require.NoError(t, integrationDB.QueryRow(`INSERT INTO scheduled_test_plans(account_id,model_id,pelican_config,updated_at)
 VALUES ($1,'m','{"quality":{"action":"observe_only"}}',now()-interval '1 hour') RETURNING id`, a.ID).Scan(&plan))
		p.Plans = append(p.Plans, plan)
		if i < 2 {
			_, err = integrationDB.Exec(`INSERT INTO user_session_turns
 (id,started_at,ended_at,user_id,api_key_id,account_id,model,endpoint,ip,client,transport,outcome,status,compact,dispatches,cpr)
 SELECT gen_random_uuid(),now()-interval '1 minute',now(),1,1,$1,'m','/v1/responses','','API','http','failed',500,false,'[]',$2
 FROM generate_series(1,10)`, a.ID, i == 1)
			require.NoError(t, err)
		}
	}
	require.NoError(t, r.SaveMonitorPolicy(ctx, p))
	t.Cleanup(func() {
		old.Revision++
		require.NoError(t, r.SaveMonitorPolicy(ctx, old))
	})
	require.NoError(t, r.RunMonitorGuard(ctx))
	for i, want := range []string{"cooldown", "normal", "normal"} {
		var phase string
		require.NoError(t, integrationDB.QueryRow("SELECT phase FROM account_monitor_guard WHERE account_id=$1", ids[i]).Scan(&phase))
		require.Equal(t, want, phase)
	}
	var reason string
	require.NoError(t, integrationDB.QueryRow("SELECT reason FROM account_monitor_actions WHERE account_id=$1 AND phase='cooldown'", ids[0]).Scan(&reason))
	require.Equal(t, "health", reason)
}

func TestAccountMonitorOperations(t *testing.T) {
	ctx := context.Background()
	r := NewAccountMonitorRepository(integrationDB)
	old, err := r.GetMonitorPolicy(ctx)
	require.NoError(t, err)
	p := old
	p.Enabled = true
	p.Other = 1
	p.Reduce = 50
	p.Parallel = 1
	var ids []int64
	for i := 0; i < 3; i++ {
		a := mustCreateAccount(t, integrationEntClient, &service.Account{Name: uuid.NewString(), Platform: "openai", Status: "active", Concurrency: 10, Schedulable: true})
		ids = append(ids, a.ID)
		var id int64
		require.NoError(t, integrationDB.QueryRow(`INSERT INTO scheduled_test_plans(account_id,model_id,pelican_config,updated_at) VALUES($1,'m','{"quality":{"action":"observe_only"}}',now()-interval '1 hour') RETURNING id`, a.ID).Scan(&id))
		p.Plans = append(p.Plans, id)
	}
	_, err = integrationDB.Exec(`INSERT INTO ops_error_logs(account_id,model,error_owner,error_phase,error_type,status_code,upstream_status_code,error_message,created_at,report_metadata,upstream_errors)
 VALUES ($1,'m','provider','upstream','upstream_error',200,503,'Recovered upstream error 503: currently overloaded',now(),'{}','[]'),
 ($1,'m','provider','upstream','transport_error',200,503,'reset',now(),'{"stream_error":true,"request_bytes":1024,"key_limit":3,"gateway_in_flight":17}','[{"proxy_id":9}]'),
 ($1,'m','provider','upstream','upstream_error',200,503,'unknown',now(),'{}',NULL),
 ($1,'m','platform','request','rate_limit_error',429,NULL,'api_key_queue_timeout',now(),NULL,NULL)`, ids[0])
	require.NoError(t, err)
	require.NoError(t, r.SyncMonitor(ctx))
	require.NoError(t, r.SyncMonitor(ctx))
	data, err := r.MonitorAnalysis(ctx, time.Hour, ids[0], "proxy")
	require.NoError(t, err)
	var stats struct {
		Summary struct{ Total, Recovered, Failed, Overloaded int }
		Daily   []struct{ Total int }
		Events  []struct {
			Proxy  int `json:"proxy_id"`
			Size   int `json:"body_bytes"`
			Flight int `json:"gateway_in_flight"`
		}
	}
	require.NoError(t, json.Unmarshal(data, &stats))
	require.Equal(t, 3, stats.Summary.Total)
	require.Equal(t, 1, stats.Summary.Overloaded)
	require.Equal(t, 1, stats.Summary.Failed)
	require.Equal(t, 1, stats.Summary.Recovered)
	require.Equal(t, 3, stats.Daily[0].Total)
	require.Equal(t, 9, stats.Events[1].Proxy)
	require.Equal(t, 1024, stats.Events[1].Size)
	require.Equal(t, 17, stats.Events[1].Flight)
	require.NoError(t, r.SaveMonitorPolicy(ctx, p))
	require.ErrorIs(t, r.SaveMonitorPolicy(ctx, p), service.ErrMonitorConflict)
	defer func() {
		old.Revision++
		require.NoError(t, r.SaveMonitorPolicy(ctx, old))
		runtime, err := (&accountRepository{sql: integrationDB}).AIOpsRuntime(ctx, ids)
		require.NoError(t, err)
		require.Equal(t, 10, runtime[ids[0]].Concurrency)
	}()
	n, err := r.MonitorJobs(ctx, p.Plans, false)
	require.NoError(t, err)
	require.EqualValues(t, 3, n)
	require.NoError(t, r.RunMonitorGuard(ctx))
	n, err = r.MonitorJobs(ctx, p.Plans, true)
	require.NoError(t, err)
	require.EqualValues(t, 2, n)
	runtime, err := (&accountRepository{sql: integrationDB}).AIOpsRuntime(ctx, ids)
	require.NoError(t, err)
	require.Equal(t, 5, runtime[ids[0]].Concurrency)
	require.Equal(t, 10, runtime[ids[1]].Concurrency)
	projection := map[int64]*service.MonitorAccount{ids[0]: {Limit: 10}}
	_, err = r.ReadMonitorStats(ctx, ids[:1], projection, time.Now())
	require.NoError(t, err)
	require.Equal(t, 5, projection[ids[0]].Limit)
	require.Equal(t, "limited", projection[ids[0]].Guard)
	_, err = integrationDB.Exec(`DELETE FROM account_monitor_jobs WHERE plan_id=$1`, p.Plans[0])
	require.NoError(t, err)
	_, err = integrationDB.Exec(`UPDATE account_monitor_guard SET phase='cooldown',changed_at=now()-interval '20 minutes' WHERE account_id=$1`, ids[1])
	require.NoError(t, err)
	require.NoError(t, r.RunMonitorGuard(ctx))
	var automatic bool
	require.NoError(t, integrationDB.QueryRow(`SELECT next_run_at<=now() AND pelican_config->>'_manual_quality_run' IS DISTINCT FROM 'true' FROM scheduled_test_plans WHERE id=$1`, p.Plans[1]).Scan(&automatic))
	require.True(t, automatic)
	tx, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	primary := NewRegionalSlotAuthority(integrationDB)
	for i, want := range []int{5, 0, 10} {
		got, err := primary.Limit(ctx, tx, slots.Resource{Kind: "account", ID: ids[i]})
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	require.NoError(t, tx.Rollback())
	_, err = integrationDB.Exec(`INSERT INTO scheduled_test_results(plan_id,status,quality_round_id,quality_action,quality_judgment,error_message,pelican_config)
 VALUES ($1,'success','one','observe','{"verdict":"correct"}','','{}')`, p.Plans[0])
	require.NoError(t, err)
	require.NoError(t, r.ArchiveMonitor(ctx))
	history, _, err := r.MonitorHistory(ctx, p.Plans[0])
	require.NoError(t, err)
	require.Len(t, history.Rounds, 1)
	require.Equal(t, "normal", history.Rounds[0].Status)
	settings, err := r.MonitorSettings(ctx)
	require.NoError(t, err)
	require.True(t, settings.Policy.Enabled)
	from, until := service.ProfitConsumptionDay(time.Now().Add(-24 * time.Hour))
	_, err = r.MonitorReport(ctx, from, until)
	require.NoError(t, err)
	day := from.Format(time.DateOnly)
	id, err := r.MonitorReportDue(ctx, day, 9)
	require.NoError(t, err)
	require.Empty(t, id)
	_, err = integrationDB.Exec(`UPDATE account_monitor_control SET policy=policy||'{"webhook":"test"}'::jsonb`)
	require.NoError(t, err)
	for _, expected := range []bool{true, false} {
		ok, err := r.ClaimMonitorReport(ctx, day, "test", 9)
		require.NoError(t, err)
		require.Equal(t, expected, ok)
	}
}
