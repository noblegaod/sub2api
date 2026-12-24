package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

func (r *accountMonitorRepository) monitorTx(ctx context.Context, readOnly bool) (*sql.Tx, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: readOnly})
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `SET LOCAL statement_timeout='3500ms'; SET LOCAL lock_timeout='400ms'; SET LOCAL work_mem='4MB'; SET LOCAL max_parallel_workers_per_gather=0`); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

// Only touch a bounded batch of log IDs per tick. Revisit the tail for late
// commits; only newly inserted IDs are allowed to increment the daily totals.
func (r *accountMonitorRepository) SyncMonitor(ctx context.Context) error {
	tx, err := r.monitorTx(ctx, false)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var cursor int64
	err = tx.QueryRowContext(ctx, `SELECT CASE WHEN cursor_id=0 THEN coalesce((SELECT id-1 FROM ops_error_logs WHERE created_at>=now()-interval '30 days' ORDER BY created_at,id LIMIT 1),(SELECT max(id) FROM ops_error_logs),0) ELSE cursor_id END
 FROM account_monitor_control FOR UPDATE SKIP LOCKED`).Scan(&cursor)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	var end int64
	if err = tx.QueryRowContext(ctx, `SELECT coalesce(max(id),$1) FROM (SELECT id FROM ops_error_logs WHERE id>$1 ORDER BY id LIMIT 3000) e`, cursor).Scan(&end); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `WITH added AS (
 INSERT INTO account_monitor_503(error_id,occurred_at,account_id,user_id,api_key_id,model,proxy_id,request_id,body_bytes,key_limit,gateway_in_flight,duration_ms,status,attempts,overloaded,outcome)
 SELECT e.id,e.created_at,e.account_id,e.user_id,e.api_key_id,left(e.model,200),
 CASE WHEN e.upstream_errors->-1->>'proxy_id' ~ '^[0-9]{1,18}$' THEN (e.upstream_errors->-1->>'proxy_id')::bigint END,
 left(e.request_id,128),
 CASE WHEN e.report_metadata->>'request_bytes' ~ '^[0-9]{1,18}$' THEN (e.report_metadata->>'request_bytes')::bigint END,
 CASE WHEN e.report_metadata->>'key_limit' ~ '^[0-9]{1,9}$' THEN (e.report_metadata->>'key_limit')::int END,
 CASE WHEN e.report_metadata->>'gateway_in_flight' ~ '^[0-9]{1,9}$' THEN (e.report_metadata->>'gateway_in_flight')::int END,
 e.duration_ms,e.status_code,CASE WHEN jsonb_typeof(e.upstream_errors)='array' THEN jsonb_array_length(e.upstream_errors) END,
 (`+opsReportCodeSQL("e")+`='server_is_overloaded' OR left(`+opsReportReasonSQL("e")+`,2048) ~* '(^|[^a-z])overload(ed)?($|[^a-z])|过载'),
 CASE WHEN e.status_code>=400 OR e.error_type='transport_error' OR e.report_metadata->>'stream_error'='true' THEN 'failed'
 WHEN e.status_code BETWEEN 200 AND 399 AND e.error_message LIKE 'Recovered upstream error%' THEN 'recovered' ELSE 'unknown' END
 FROM ops_error_logs e JOIN accounts a ON a.id=e.account_id AND a.platform='openai'
 WHERE e.id>$1 AND e.id<=$2 AND e.created_at>=now()-interval '30 days'
 AND (e.upstream_status_code=503 OR (coalesce(e.upstream_status_code,0)=0 AND e.status_code=503 AND e.error_owner='provider'))
 ON CONFLICT DO NOTHING RETURNING occurred_at,account_id,overloaded,outcome)
 INSERT INTO account_monitor_daily AS d
 SELECT (occurred_at AT TIME ZONE 'Asia/Shanghai')::date,account_id,count(*),count(*) FILTER(WHERE overloaded),count(*) FILTER(WHERE outcome='recovered'),count(*) FILTER(WHERE outcome='failed')
 FROM added GROUP BY 1,2
 ON CONFLICT(day,account_id) DO UPDATE SET total=d.total+excluded.total,overloaded=d.overloaded+excluded.overloaded,recovered=d.recovered+excluded.recovered,failed=d.failed+excluded.failed`, max(int64(0), cursor-128), end)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE account_monitor_control SET cursor_id=$1,synced_at=now()`, end); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM account_monitor_503 WHERE error_id IN (SELECT error_id FROM account_monitor_503 WHERE occurred_at<now()-interval '30 days' ORDER BY occurred_at LIMIT 2000);
 DELETE FROM account_monitor_daily WHERE day<(now() AT TIME ZONE 'Asia/Shanghai')::date-364`); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *accountMonitorRepository) MonitorAnalysis(ctx context.Context, days time.Duration, account int64, dimension string) (json.RawMessage, error) {
	tx, err := r.monitorTx(ctx, true)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var data json.RawMessage
	bucket := 60
	if days > time.Hour {
		bucket = 3600
	}
	if days > 24*time.Hour {
		bucket = 86400
	}
	err = tx.QueryRowContext(ctx, `WITH events AS MATERIALIZED (
 SELECT *,CASE $3::text
 WHEN 'model' THEN model WHEN 'proxy' THEN proxy_id::text WHEN 'user' THEN user_id::text WHEN 'key' THEN api_key_id::text
 WHEN 'size' THEN CASE WHEN body_bytes IS NULL THEN NULL WHEN body_bytes<16384 THEN '<16KiB' WHEN body_bytes<262144 THEN '16–256KiB' ELSE '≥256KiB' END
 WHEN 'concurrency' THEN key_limit::text WHEN 'inFlight' THEN gateway_in_flight::text ELSE account_id::text END as label
 FROM account_monitor_503 WHERE occurred_at>=now()-make_interval(secs=>$1) AND ($2::bigint=0 OR account_id=$2)
 ), summary AS (
 SELECT label,grouping(label) AS combined,count(*) total,count(*) FILTER(WHERE overloaded) overloaded,
 count(*) FILTER(WHERE outcome='recovered') recovered,count(*) FILTER(WHERE outcome='failed') failed,round(avg(duration_ms)) duration
 FROM events GROUP BY GROUPING SETS ((label),())
 ), trend AS (
 SELECT date_bin(make_interval(secs=>$4),occurred_at,'2000-01-01 00:00:00+08'::timestamptz) AS at,
 count(*) total,count(*) FILTER(WHERE outcome='recovered') recovered,count(*) FILTER(WHERE outcome='failed') failed FROM events GROUP BY 1 ORDER BY 1
 ), history AS (
 SELECT day,sum(total) total,sum(recovered) recovered,sum(failed) failed,sum(overloaded) overloaded FROM account_monitor_daily
 WHERE ($2=0 OR account_id=$2) GROUP BY day ORDER BY day DESC
 )
 SELECT jsonb_build_object('synced_at',synced_at,'pending',EXISTS(SELECT 1 FROM ops_error_logs WHERE id>cursor_id),
 'summary',(SELECT to_jsonb(s) FROM summary s WHERE combined=1),
 'groups',coalesce((SELECT jsonb_agg(g) FROM (SELECT * FROM summary WHERE combined=0 ORDER BY total DESC,label LIMIT 100) g),'[]'),
 'trend',coalesce((SELECT jsonb_agg(t) FROM trend t),'[]'),
 'daily',coalesce((SELECT jsonb_agg(h) FROM history h),'[]'),
 'events',coalesce((SELECT jsonb_agg(e) FROM (SELECT * FROM events ORDER BY occurred_at DESC,error_id DESC LIMIT 100) e),'[]'))
 FROM account_monitor_control`, days.Seconds(), account, dimension, bucket).Scan(&data)
	if err != nil {
		return nil, err
	}
	return data, tx.Commit()
}
