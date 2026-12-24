package repository

import (
	"context"
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"time"
)

func (r *accountMonitorRepository) MonitorReport(ctx context.Context, from, until time.Time) (*service.MonitorReport, error) {
	tx, err := r.monitorTx(ctx, true)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	f := service.UpstreamOperationsFilter{From: from, Until: until, AccountUsage: true, Dimension: "upstream", ModelScope: "public", Sort: "requests", Direction: "desc", Page: 1, PageSize: 100}
	if err = service.NormalizeProfitOperationsFilter(&f); err != nil {
		return nil, err
	}
	snap, err := readAccountUsageProfit(ctx, tx, f)
	if err != nil {
		return nil, err
	}
	// Only project numerical coverage and public channel labels. Never forward
	// the underlying account catalog, provider endpoints or wallet credentials.
	report := &service.MonitorReport{Day: from.Format(time.DateOnly), Channels: []service.MonitorChannel{}}
	if err = json.Unmarshal(snap.Usage, report); err != nil {
		return nil, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT coalesce(sum(total),0),coalesce(sum(recovered),0),coalesce(sum(failed),0) FROM account_monitor_daily WHERE day=$1`, report.Day).Scan(&report.Errors, &report.Recovered, &report.Failed); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `WITH latency AS (
 SELECT account_id,sum(duration_sum) AS ms,sum(duration_count) AS n FROM account_usage_financial_rollups
 WHERE bucket>=$1 AND bucket<$2 GROUP BY account_id)
 SELECT c.id,c.name,m.name,m.metrics->>'balance',m.metrics->>'currency',m.observed_at,m.status,
 count(a.id),count(a.id) FILTER(WHERE a.status='active' AND a.schedulable),sum(l.ms)/nullif(sum(l.n),0),
 coalesce(sum(d.total),0),coalesce(sum(d.recovered),0),coalesce(sum(d.failed),0)
 FROM upstream_channels c LEFT JOIN provider_profit_links pl ON pl.channel_id=c.id
 LEFT JOIN mature_providers m ON m.id=pl.provider_id
 LEFT JOIN upstream_channel_bindings b ON b.channel_id=c.id
 LEFT JOIN accounts a ON a.id=b.account_id AND a.deleted_at IS NULL
 LEFT JOIN latency l ON l.account_id=b.account_id
 LEFT JOIN account_monitor_daily d ON d.day=$3 AND d.account_id=b.account_id
 GROUP BY c.id,m.id ORDER BY coalesce(sum(d.failed),0) DESC,c.id LIMIT 200`, from, until, report.Day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c service.MonitorChannel
		if err = rows.Scan(&c.ID, &c.Name, &c.Provider, &c.Balance, &c.Currency, &c.Observed, &c.Status, &c.Accounts, &c.Active, &c.Latency, &c.Errors, &c.Recovered, &c.Failed); err != nil {
			return nil, err
		}
		report.Channels = append(report.Channels, c)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return report, tx.Commit()
}

const monitorReportReady = `policy->>'webhook'<>'' AND policy->>'hour'=$2::int::text AND synced_at>=now()-interval '5 minutes'
 AND NOT EXISTS(SELECT 1 FROM ops_error_logs WHERE id>cursor_id AND created_at<($1::date+1)::timestamp AT TIME ZONE 'Asia/Shanghai')`

func (r *accountMonitorRepository) MonitorReportDue(ctx context.Context, day string, hour int) (string, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT coalesce((SELECT policy->>'webhook' FROM account_monitor_control WHERE `+monitorReportReady+`
 AND NOT EXISTS(SELECT 1 FROM account_monitor_reports WHERE day=$1)),'')`, day, hour).Scan(&id)
	return id, err
}
func (r *accountMonitorRepository) ClaimMonitorReport(ctx context.Context, day, id string, hour int) (bool, error) {
	result, err := r.db.ExecContext(ctx, `INSERT INTO account_monitor_reports(day,status) SELECT $1,'sending' FROM account_monitor_control
 WHERE `+monitorReportReady+` AND policy->>'webhook'=$3 ON CONFLICT DO NOTHING`, day, hour, id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
func (r *accountMonitorRepository) FinishMonitorReport(ctx context.Context, day, status string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE account_monitor_reports SET status=$2 WHERE day=$1`, day, status)
	return err
}
