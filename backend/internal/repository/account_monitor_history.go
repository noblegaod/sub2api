package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

func (r *accountMonitorRepository) MonitorJobs(ctx context.Context, ids []int64, cancel bool) (int64, error) {
	tx, err := r.monitorTx(ctx, false)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err = monitorPolicy(ctx, tx, true); err != nil {
		return 0, err
	}
	var result sql.Result
	if cancel {
		result, err = tx.ExecContext(ctx, `DELETE FROM account_monitor_jobs WHERE plan_id=ANY($1) AND dispatched_at IS NULL`, pq.Array(ids))
	} else {
		result, err = tx.ExecContext(ctx, `INSERT INTO account_monitor_jobs(plan_id,source)
 SELECT p.id,'manual' FROM scheduled_test_plans p JOIN accounts a ON a.id=p.account_id
 WHERE p.id=ANY($1) AND `+monitorEligible+` AND a.status='active'
 AND coalesce(p.pelican_config->>'_manual_quality_run','false')<>'true'
 AND (p.running_until IS NULL OR p.running_until<now()) ON CONFLICT DO NOTHING`, pq.Array(ids))
	}
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// A dispatched job belongs to the native runner. Do not cancel it or change
// updated_at: that timestamp is the version of the rule, not of its last run.
func dispatchMonitorJobs(ctx context.Context, tx *sql.Tx, parallel int) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM account_monitor_jobs j USING scheduled_test_plans p,accounts a
 WHERE p.id=j.plan_id AND a.id=p.account_id AND (
 (j.dispatched_at IS NULL AND (j.queued_at<now()-interval '1 day' OR a.status<>'active' OR (`+monitorEligible+`) IS NOT TRUE
 OR (j.source='retest' AND NOT EXISTS (SELECT 1 FROM account_monitor_guard g WHERE g.plan_id=j.plan_id AND g.until_at>now() AND g.phase IN ('cooldown','recovering')))))
 OR (j.dispatched_at IS NOT NULL AND (NOT p.enabled OR
 (p.pelican_config->>'_manual_quality_run' IS DISTINCT FROM 'true' AND (p.running_until IS NULL OR p.running_until<now())
 AND (j.source='manual' OR p.next_run_at IS DISTINCT FROM j.dispatched_at)))))`)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `WITH candidates AS (
 SELECT p.id,j.source FROM account_monitor_jobs j JOIN scheduled_test_plans p ON p.id=j.plan_id JOIN accounts a ON a.id=p.account_id
 WHERE j.dispatched_at IS NULL AND `+monitorEligible+`
 AND (p.running_until IS NULL OR p.running_until<now()) AND p.pelican_config->>'_manual_quality_run' IS DISTINCT FROM 'true'
 AND NOT EXISTS (SELECT 1 FROM account_quality_states rest WHERE rest.plan_id=p.id
 AND COALESCE((p.pelican_config->'quality'->>'retest_rest_minutes')::int,0)>0 AND (rest.state->>'retest_after')::timestamptz>NOW())
 ORDER BY j.queued_at,p.id LIMIT greatest(0,$1::int-(SELECT count(*) FROM account_monitor_jobs WHERE dispatched_at IS NOT NULL)) FOR UPDATE OF p SKIP LOCKED
 ), submitted AS (
 UPDATE scheduled_test_plans p SET next_run_at=now(),
 pelican_config=CASE WHEN c.source='manual' THEN p.pelican_config||jsonb_build_object('_manual_quality_run',true,'_manual_quality_run_id',gen_random_uuid()::text)
 ELSE p.pelican_config END
 FROM candidates c WHERE p.id=c.id RETURNING p.id
 )
 UPDATE account_monitor_jobs j SET dispatched_at=now() FROM submitted s WHERE j.plan_id=s.id`, parallel)
	return err
}

type archivedRound struct {
	service.MonitorRound
	AccountID int64 `json:"account_id"`
	PlanID    int64 `json:"plan_id"`
}

func (r *accountMonitorRepository) ArchiveMonitor(ctx context.Context) error {
	tx, err := r.monitorTx(ctx, false)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now()
	var ids pq.Int64Array
	err = tx.QueryRowContext(ctx, `SELECT ARRAY(SELECT DISTINCT p.account_id FROM scheduled_test_plans p JOIN accounts a ON a.id=p.account_id
 WHERE a.platform='openai' AND a.deleted_at IS NULL AND p.pelican_config->'quality' IS NOT NULL AND
 (c.history_at IS NULL OR p.last_run_at>=c.history_at-interval '3 minutes')) FROM account_monitor_control c`).Scan(&ids)
	if err != nil {
		return err
	}
	if len(ids) > 0 {
		accounts := map[int64]*service.MonitorAccount{}
		for _, id := range ids {
			accounts[id] = &service.MonitorAccount{}
		}
		if err = monitorRounds(ctx, tx, ids, accounts, now); err != nil {
			return err
		}
		batch := []archivedRound{}
		for id, a := range accounts {
			for _, p := range a.Rules {
				for _, v := range p.Rounds {
					v.Results = nil
					batch = append(batch, archivedRound{v, id, p.ID})
				}
			}
		}
		raw, err := json.Marshal(batch)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO account_monitor_history
 SELECT id,plan_id,account_id,at,status,passed,total FROM jsonb_to_recordset($1::jsonb)
 AS x(id bigint,plan_id bigint,account_id bigint,at timestamptz,status text,passed int,total int)
 ON CONFLICT(result_id) DO UPDATE SET state=excluded.state,passed=excluded.passed,total=excluded.total
 WHERE account_monitor_history.state<>excluded.state OR account_monitor_history.passed<>excluded.passed`, string(raw)); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE account_monitor_control SET history_at=$1`, now); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM account_monitor_history WHERE result_id IN (SELECT result_id FROM account_monitor_history WHERE observed_at<now()-interval '90 days' ORDER BY observed_at LIMIT 2000);
 DELETE FROM account_monitor_actions WHERE id IN (SELECT id FROM account_monitor_actions WHERE created_at<now()-interval '90 days' ORDER BY created_at LIMIT 1000)`); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *accountMonitorRepository) MonitorSettings(ctx context.Context) (service.MonitorSettings, error) {
	var result service.MonitorSettings
	tx, err := r.monitorTx(ctx, true)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	result.Policy, err = monitorPolicy(ctx, tx, false)
	if err != nil {
		return result, err
	}
	err = tx.QueryRowContext(ctx, `SELECT jsonb_build_object(
 'eligible',coalesce((SELECT jsonb_agg(p.id ORDER BY p.id) FROM scheduled_test_plans p JOIN accounts a ON a.id=p.account_id WHERE `+monitorEligible+`),'[]'),
 'guards',coalesce((SELECT jsonb_agg(g ORDER BY account_id) FROM account_monitor_guard g WHERE until_at>now()),'[]'),
 'jobs',coalesce((SELECT jsonb_agg(j ORDER BY queued_at) FROM account_monitor_jobs j),'[]'),
 'actions',coalesce((SELECT jsonb_agg(a) FROM (SELECT * FROM account_monitor_actions ORDER BY id DESC LIMIT 100) a),'[]'),
 'reports',coalesce((SELECT jsonb_agg(d) FROM (SELECT * FROM account_monitor_reports ORDER BY day DESC LIMIT 14) d),'[]'),
 'history_at',history_at) FROM account_monitor_control`).Scan(&result.Activity)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func (r *accountMonitorRepository) MonitorHistory(ctx context.Context, id int64) (*service.MonitorRule, service.MonitorPolicy, error) {
	tx, err := r.monitorTx(ctx, true)
	if err != nil {
		return nil, service.MonitorPolicy{}, err
	}
	defer tx.Rollback()
	p, err := monitorPolicy(ctx, tx, false)
	if err != nil {
		return nil, p, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT h.result_id,h.observed_at,h.state,h.passed,h.total
 FROM account_monitor_history h JOIN scheduled_test_plans p ON p.id=h.plan_id AND p.account_id=h.account_id
 WHERE h.plan_id=$1 AND h.observed_at>=greatest(p.updated_at,now()-interval '90 days') ORDER BY h.observed_at DESC,h.result_id DESC LIMIT 30000`, id)
	if err != nil {
		return nil, p, err
	}
	defer rows.Close()
	rule := &service.MonitorRule{ID: id, Rounds: []service.MonitorRound{}}
	for rows.Next() {
		var v service.MonitorRound
		if err = rows.Scan(&v.ID, &v.At, &v.Status, &v.Passed, &v.Total); err != nil {
			return nil, p, err
		}
		rule.Rounds = append(rule.Rounds, v)
	}
	if err = rows.Err(); err != nil {
		return nil, p, err
	}
	return rule, p, tx.Commit()
}
