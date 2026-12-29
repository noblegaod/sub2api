package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type accountMonitorRepository struct{ db *sql.DB }

func NewAccountMonitorRepository(db *sql.DB) service.AccountMonitorRepository {
	return &accountMonitorRepository{db: db}
}

func (r *accountMonitorRepository) ReadMonitorStats(ctx context.Context, ids []int64, accounts map[int64]*service.MonitorAccount, at time.Time) ([]service.Monitor503, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SET LOCAL statement_timeout='4500ms'; SET LOCAL lock_timeout='500ms'; SET LOCAL work_mem='8MB'; SET LOCAL max_parallel_workers_per_gather=0`); err != nil {
		return nil, err
	}
	if err = monitorFirstTokens(ctx, tx, ids, accounts, at); err != nil {
		return nil, err
	}
	if err = monitorActivity(ctx, tx, ids, accounts, at); err != nil {
		return nil, err
	}
	if err = monitorHealth(ctx, tx, ids, accounts, at); err != nil {
		return nil, err
	}
	if err = monitorRounds(ctx, tx, ids, accounts, at); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT account_id,phase,coalesce(cap,0) FROM account_monitor_guard
 WHERE account_id=ANY($1) AND until_at>now() AND phase<>'normal'`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var phase string
		var cap int
		if err = rows.Scan(&id, &phase, &cap); err != nil {
			return nil, err
		}
		a := accounts[id]
		a.Guard = phase
		if cap > 0 && cap < a.Limit {
			a.Limit = cap
		}
		if phase == "cooldown" && a.Unavailable == "" {
			a.Unavailable = "paused"
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	events, err := monitor503s(ctx, tx, ids, at)
	if err != nil {
		return nil, err
	}
	return events, tx.Commit()
}

// One row per completed user turn. A 200 stream may still have failed.
// Exclude unassigned requests, client cancellations, denials and quota waits.
func monitorHealth(ctx context.Context, tx *sql.Tx, ids []int64, accounts map[int64]*service.MonitorAccount, at time.Time) error {
	rows, err := tx.QueryContext(ctx, `
 SELECT account_id, count(*), count(*) FILTER (WHERE outcome <> 'success')
 FROM user_session_turns
 WHERE account_id=ANY($1) AND started_at > $2::timestamptz - interval '10 minutes'
   AND started_at <= $2 AND ended_at <= $2
   AND outcome IN ('success','failed','incomplete')
   AND (status IS NULL OR status < 400 OR status >= 500)
 GROUP BY account_id`, pq.Array(ids), at)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var h service.MonitorHealth
		if err := rows.Scan(&id, &h.Samples, &h.Failures); err != nil {
			return err
		}
		h.Score = (100*(h.Samples-h.Failures) + h.Samples/2) / h.Samples
		accounts[id].Health = &h
	}
	return rows.Err()
}

// Keep this query separate from the capped latency sample. A busy account may
// serve more than 150 requests in five minutes. Missing identities are unknown.
func monitorActivity(ctx context.Context, tx *sql.Tx, ids []int64, accounts map[int64]*service.MonitorAccount, at time.Time) error {
	rows, err := tx.QueryContext(ctx, `
 SELECT account_id,
  CASE WHEN count(nullif(session_id,''))>0 THEN count(DISTINCT (user_id,session_id)) FILTER (WHERE nullif(session_id,'') IS NOT NULL) END,
  count(*) FILTER (WHERE created_at > $2::timestamptz - interval '60 seconds')
 FROM usage_logs
 WHERE account_id=ANY($1) AND created_at > $2::timestamptz - interval '5 minutes' AND created_at <= $2
 GROUP BY account_id`, pq.Array(ids), at)
	if err != nil {
		return err
	}
	defer rows.Close()
	for _, id := range ids {
		zero := 0
		accounts[id].Activity = &service.MonitorActivity{Sessions: &zero}
	}
	for rows.Next() {
		var id int64
		var activity service.MonitorActivity
		if err := rows.Scan(&id, &activity.Sessions, &activity.RPM); err != nil {
			return err
		}
		accounts[id].Activity = &activity
	}
	return rows.Err()
}

// Take at most 150 recent text requests per account before computing all three
// windows. Invalid timings do not dilute averages; counts expose missing samples.
// 保留原始列的选择率，避免对每个账号先扫描全部历史再排序取 150 条。
func monitorFirstTokens(ctx context.Context, tx *sql.Tx, ids []int64, accounts map[int64]*service.MonitorAccount, at time.Time) error {
	rows, err := tx.QueryContext(ctx, `
 WITH recent AS (
 SELECT a.id, u.ms, row_number() OVER (PARTITION BY a.id ORDER BY u.created_at DESC,u.id DESC) AS n
 FROM unnest($1::bigint[]) a(id)
 CROSS JOIN LATERAL (
   SELECT created_at,id,CASE WHEN stream AND output_tokens>=2 AND first_token_ms BETWEEN 0 AND duration_ms THEN first_token_ms END AS ms
   FROM usage_logs WHERE account_id=a.id AND created_at<=$2
    AND (image_count=0 OR image_count IS NULL) AND image_output_tokens=0
    AND COALESCE(billing_mode,'token') NOT IN ('image','video')
   ORDER BY created_at DESC,id DESC LIMIT 150
 ) u)
 SELECT id,avg(ms) FILTER(WHERE n<=3),avg(ms) FILTER(WHERE n<=15),avg(ms),
 count(ms) FILTER(WHERE n<=3),count(ms) FILTER(WHERE n<=15),count(ms)
 FROM recent GROUP BY id`, pq.Array(ids), at)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var avg [3]*float64
		var counts [3]int
		if err := rows.Scan(&id, &avg[0], &avg[1], &avg[2], &counts[0], &counts[1], &counts[2]); err != nil {
			return err
		}
		accounts[id].FirstToken, accounts[id].Samples = avg, counts
	}
	return rows.Err()
}

func monitorRounds(ctx context.Context, tx *sql.Tx, ids []int64, accounts map[int64]*service.MonitorAccount, at time.Time) error {
	rows, err := tx.QueryContext(ctx, `
 SELECT p.account_id,p.id,p.model_id,COALESCE(p.pelican_config->>'question_kind',''),p.enabled,p.next_run_at,
  COALESCE(p.pelican_config->>'rule_name',''),COALESCE(p.pelican_config->>'test_channel',''),
  ARRAY(SELECT jsonb_array_elements_text(CASE WHEN jsonb_typeof(p.pelican_config->'model_ids')='array'
    THEN p.pelican_config->'model_ids' ELSE '[]'::jsonb END)),
  rounds.ids,rounds.started,rounds.passed,rounds.state
 FROM scheduled_test_plans p
 LEFT JOIN LATERAL (
  SELECT array_agg(id ORDER BY id DESC) ids,min(started_at) started,
   count(*) FILTER(WHERE correct) passed,
   CASE
    WHEN bool_or(quality_action='stale_run') THEN 'unknown'
    WHEN bool_or(pelican_config->>'quality_http_status'='429') THEN 'limited'
    WHEN bool_or(status='failed' AND error_message NOT IN ('answer_mismatch','state_degraded')
      OR pelican_config->>'quality_http_status' ~ '^[45][0-9]{2}$') THEN 'error'
    WHEN bool_or(status='skipped' OR quality_action IN ('','comparison_pending') OR finished_at IS NULL OR finished_at<started_at)
      OR bool_or(probes::text<>parallel_count) OR count(expected)<>count(*) OR min(expected)<>count(*) OR max(expected)<>count(*) THEN 'unknown'
    WHEN bool_or(NOT COALESCE(correct OR incorrect,false)) THEN 'unknown'
    WHEN bool_or(incorrect) THEN 'degraded'
    WHEN bool_and(COALESCE(correct,false)) THEN 'normal'
    ELSE 'unknown' END state
  FROM (
   SELECT id,quality_round_id,started_at,finished_at,quality_action,pelican_config,status,error_message,
    status='success' AND quality_judgment->>'verdict'='correct'
      AND (COALESCE(pelican_config->>'question_kind','')<>'random_reasoning'
      OR pelican_config->'quality_batch'->>'decision'='passed') correct,
    status='failed' AND quality_judgment->>'verdict'='incorrect'
      AND error_message IN ('answer_mismatch','state_degraded')
      AND (COALESCE(pelican_config->>'question_kind','')<>'random_reasoning'
      OR pelican_config->'quality_batch'->>'decision'='peer_passed') incorrect,
    count(*) OVER (PARTITION BY quality_round_id,pelican_config->>'model_id') probes,
    COALESCE(pelican_config->>'parallel_count','1') parallel_count,
    CASE WHEN COALESCE(pelican_config->>'parallel_count','1') ~ '^[1-8]$'
      AND (pelican_config->'model_ids' IS NULL OR (jsonb_typeof(pelican_config->'model_ids')='array'
       AND pelican_config->'model_ids' ? (pelican_config->>'model_id')))
      THEN COALESCE(pelican_config->>'parallel_count','1')::int * greatest(1,jsonb_array_length(pelican_config->'model_ids')) END expected
   FROM scheduled_test_results WHERE plan_id=p.id AND quality_round_id<>'' AND created_at<=$2
  ) r
  GROUP BY quality_round_id
  HAVING min(started_at)>=p.updated_at AND max(finished_at)<=$2
  ORDER BY max(id) DESC LIMIT 30
 ) rounds ON true
 WHERE p.account_id=ANY($1) AND jsonb_typeof(p.pelican_config->'quality')='object'
 AND COALESCE(p.pelican_config->'quality'->>'action','')<>'openai_two_fa_admission'
 ORDER BY p.id,rounds.ids[1] DESC`, pq.Array(ids), at)
	if err != nil {
		return err
	}
	defer rows.Close()
	var current *service.MonitorRule
	for rows.Next() {
		var account int64
		var plan service.MonitorRule
		var results pq.Int64Array
		var started sql.NullTime
		var passed sql.NullInt64
		var state sql.NullString
		if err := rows.Scan(&account, &plan.ID, &plan.Model, &plan.Kind, &plan.Enabled, &plan.Next, &plan.Name, &plan.Channel, pq.Array(&plan.Models), &results, &started, &passed, &state); err != nil {
			return err
		}
		if current == nil || current.ID != plan.ID {
			current = &plan
			current.Rounds = []service.MonitorRound{}
			accounts[account].Rules = append(accounts[account].Rules, current)
		}
		if len(results) > 0 {
			current.Rounds = append(current.Rounds, service.MonitorRound{ID: results[0], At: started.Time, Status: state.String, Passed: int(passed.Int64), Total: len(results), Results: results})
		}
	}
	return rows.Err()
}

// Count log entries once, never each failover attempt. Only the explicit
// recovery marker indicates a successful retry: a stream can fail after HTTP 200.
func monitor503s(ctx context.Context, tx *sql.Tx, ids []int64, at time.Time) ([]service.Monitor503, error) {
	rows, err := tx.QueryContext(ctx, `
 SELECT e.account_id,COALESCE(e.user_id,0),COALESCE(e.model,''),`+opsReportCodeSQL("e")+`,
  left(`+opsReportReasonSQL("e")+`,2048),
  COALESCE(e.status_code BETWEEN 200 AND 399 AND e.error_type<>'transport_error'
   AND e.report_metadata->>'stream_error' IS DISTINCT FROM 'true'
   AND e.error_message LIKE 'Recovered upstream error%',false)
 FROM ops_error_logs e WHERE e.account_id=ANY($1) AND e.created_at>=$2 AND e.created_at<=$3
  AND (e.upstream_status_code=503 OR (COALESCE(e.upstream_status_code,0)=0 AND e.status_code=503 AND e.error_owner='provider'))`, pq.Array(ids), at.Add(-24*time.Hour), at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []service.Monitor503{}
	// Aggregate in one pass instead of sorting long upstream messages in PostgreSQL.
	type group struct {
		account, user int64
		model         string
	}
	indexes := make(map[group]int)
	for rows.Next() {
		var e service.Monitor503
		var code, message string
		var recovered bool
		if err := rows.Scan(&e.AccountID, &e.UserID, &e.Model, &code, &message, &recovered); err != nil {
			return nil, err
		}
		key := group{e.AccountID, e.UserID, e.Model}
		index, ok := indexes[key]
		if !ok {
			index = len(events)
			indexes[key] = index
			events = append(events, e)
		}
		events[index].Observe(code, message, recovered)
	}
	return events, rows.Err()
}
