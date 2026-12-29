package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// The monitor never competes with a native rule that can change the account.
const monitorEligible = `a.platform='openai' AND a.parent_account_id IS NULL AND a.deleted_at IS NULL AND p.enabled AND
 p.pelican_config->'quality'->>'action'='observe_only' AND NOT p.auto_recover
 AND NOT EXISTS (SELECT 1 FROM scheduled_test_plans x WHERE x.account_id=p.account_id AND x.enabled AND
 (x.auto_recover OR (x.pelican_config->'quality' IS NOT NULL AND
 (x.pelican_config->'quality'->>'action' IS DISTINCT FROM 'observe_only' OR x.pelican_config->'quality'->>'trigger_on_upstream_5xx'='true'))))`

func monitorPolicy(ctx context.Context, tx *sql.Tx, lock bool) (service.MonitorPolicy, error) {
	p := service.DefaultMonitorPolicy()
	var b []byte
	var revision int64
	q := "SELECT policy,revision FROM account_monitor_control"
	if lock {
		q += " FOR UPDATE"
	}
	if err := tx.QueryRowContext(ctx, q).Scan(&b, &revision); err != nil {
		return p, err
	}
	err := json.Unmarshal(b, &p)
	p.Revision = revision
	return p, err
}
func (r *accountMonitorRepository) SaveMonitorPolicy(ctx context.Context, p service.MonitorPolicy) error {
	tx, err := r.monitorTx(ctx, false)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	old, err := monitorPolicy(ctx, tx, true)
	if err != nil {
		return err
	}
	if old.Revision != p.Revision {
		return service.ErrMonitorConflict
	}
	if p.Enabled {
		var n int
		if err = tx.QueryRowContext(ctx, `SELECT count(DISTINCT p.account_id) FROM scheduled_test_plans p JOIN accounts a ON a.id=p.account_id WHERE p.id=ANY($1) AND `+monitorEligible, pq.Array(p.Plans)).Scan(&n); err != nil {
			return err
		}
		if n != len(p.Plans) {
			return service.ErrMonitorConflict
		}
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE account_monitor_control SET revision=revision+1,policy=$1`, string(data)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM account_monitor_guard WHERE NOT $1 OR NOT (plan_id=ANY($2))`, p.Enabled, pq.Array(p.Plans)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO account_monitor_actions(phase,reason) VALUES('policy',$1)`, map[bool]string{true: "enabled", false: "disabled"}[p.Enabled]); err != nil {
		return err
	}
	return tx.Commit()
}

func monitorSignals(ctx context.Context, tx *sql.Tx, p service.MonitorPolicy, now time.Time) ([]service.MonitorSignal, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.id,p.id,a.concurrency,COALESCE(a.extra->>'chatgpt_plan_type',a.extra->>'plan_type',a.extra->>'subscription_tier',a.extra->>'subscription_plan',a.extra->>'tier',a.credentials->>'plan_type',''),
 coalesce(a.extra->>'openai_cpr_user_routing'='true',false) OR coalesce(a.extra->>'openai_cpr_session_headers'='true',false),
 ARRAY(SELECT group_id FROM account_groups WHERE account_id=a.id),
 (SELECT count(*) FROM account_monitor_503 WHERE account_id=a.id AND occurred_at>=$2 AND outcome='failed'),
 coalesce(g.phase,'normal'),coalesce(g.changed_at,now()),g.last_test,coalesce(g.last_round,0)
 FROM scheduled_test_plans p JOIN accounts a ON a.id=p.account_id
 LEFT JOIN account_monitor_guard g ON g.account_id=a.id AND g.plan_id=p.id AND g.until_at>now()
 WHERE p.id=ANY($1) AND `+monitorEligible+` AND a.status='active' AND a.schedulable AND a.concurrency>0
 AND (a.expires_at IS NULL OR a.expires_at>now()) AND (a.rate_limit_reset_at IS NULL OR a.rate_limit_reset_at<=now())
 AND (a.temp_unschedulable_until IS NULL OR a.temp_unschedulable_until<=now())
 AND (a.overload_until IS NULL OR a.overload_until<=now())
 AND NOT EXISTS(SELECT 1 FROM ai_ops_controls ai WHERE ai.account_id=a.id AND ai.ai_paused)
 AND NOT EXISTS(SELECT 1 FROM account_performance_monitors m WHERE m.account_id=a.id AND m.paused)
 ORDER BY a.id`, pq.Array(p.Plans), now.Add(-time.Duration(p.Window)*time.Minute))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []service.MonitorSignal
	for rows.Next() {
		var x service.MonitorSignal
		g := &x.Guard
		if err = rows.Scan(&g.AccountID, &g.PlanID, &x.Limit, &x.Tier, &x.CPR, pq.Array(&x.Groups), &x.Failures, &g.Phase, &g.Changed, &g.LastTest, &g.LastRound); err != nil {
			return nil, err
		}
		list = append(list, x)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return list, nil
}

func (r *accountMonitorRepository) RunMonitorGuard(ctx context.Context) error {
	tx, err := r.monitorTx(ctx, false)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := monitorPolicy(ctx, tx, true)
	if err != nil {
		return err
	}
	now := time.Now()
	if p.Enabled {
		signals, err := monitorSignals(ctx, tx, p, now)
		if err != nil {
			return err
		}
		ids := []int64{}
		accounts := map[int64]*service.MonitorAccount{}
		for _, x := range signals {
			ids = append(ids, x.Guard.AccountID)
			accounts[x.Guard.AccountID] = &service.MonitorAccount{}
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM account_monitor_guard WHERE NOT(account_id=ANY($1))`, pq.Array(ids)); err != nil {
			return err
		}
		if len(ids) > 0 {
			if p.HealthGuard {
				if err = monitorHealth(ctx, tx, ids, accounts, now); err != nil {
					return err
				}
			}
			if err = monitorRounds(ctx, tx, ids, accounts, now); err != nil {
				return err
			}
			for i, x := range signals {
				signals[i].Health = accounts[x.Guard.AccountID].Health
				for _, rule := range accounts[x.Guard.AccountID].Rules {
					if rule.ID == x.Guard.PlanID {
						signals[i].Rounds = rule.Rounds
					}
				}
			}
			for i, d := range p.Decide(signals, now) {
				if d.Retest {
					if _, err = tx.ExecContext(ctx, `INSERT INTO account_monitor_jobs(plan_id,source) VALUES($1,'retest') ON CONFLICT DO NOTHING`, d.PlanID); err != nil {
						return err
					}
					d.LastTest = &now
				}
				if d.Phase != signals[i].Guard.Phase {
					if _, err = tx.ExecContext(ctx, `INSERT INTO account_monitor_actions(account_id,plan_id,phase,reason) VALUES($1,$2,$3,$4)`, d.AccountID, d.PlanID, d.Phase, d.Reason); err != nil {
						return err
					}
				}
				_, err = tx.ExecContext(ctx, `INSERT INTO account_monitor_guard(account_id,plan_id,phase,cap,until_at,changed_at,last_test,last_round)
 VALUES($1,$2,$3,NULLIF($4,0),now()+interval '3 minutes',$5,$6,$7)
 ON CONFLICT(account_id) DO UPDATE SET plan_id=excluded.plan_id,phase=excluded.phase,cap=excluded.cap,
 until_at=excluded.until_at,changed_at=excluded.changed_at,last_test=excluded.last_test,last_round=excluded.last_round`, d.AccountID, d.PlanID, d.Phase, d.Cap, d.Changed, d.LastTest, d.LastRound)
				if err != nil {
					return err
				}
			}
		}
	}
	if err = dispatchMonitorJobs(ctx, tx, p.Parallel); err != nil {
		return err
	}
	return tx.Commit()
}
func (r *accountMonitorRepository) GetMonitorPolicy(ctx context.Context) (service.MonitorPolicy, error) {
	tx, err := r.monitorTx(ctx, true)
	if err != nil {
		return service.MonitorPolicy{}, err
	}
	defer tx.Rollback()
	p, err := monitorPolicy(ctx, tx, false)
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}
