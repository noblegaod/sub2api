package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// A rejected attempt is never evidence that a CPR channel owns a conversation.
func (r *usageLogRepository) CPRSessionOwner(ctx context.Context, user, group int64, ref string) (int64, error) {
	var owner int64
	err := r.db.QueryRowContext(ctx, `SELECT account_id FROM user_session_turns
 WHERE user_id=$1 AND session_ref=$2 AND group_id=$3 AND cpr AND outcome='success' AND account_id IS NOT NULL
 ORDER BY started_at DESC, id DESC LIMIT 1`, user, ref, group).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return owner, err
}

func (r *usageLogRepository) SaveSessionTurn(ctx context.Context, t service.SessionTurn) error {
	data, err := json.Marshal(t.Dispatches)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO user_session_turns
 (id,started_at,ended_at,user_id,api_key_id,group_id,session_ref,account_id,model,endpoint,ip,client,transport,outcome,status,compact,usage_ref,dispatches,cpr,gateway_id)
 VALUES ($1,$2,$3,$4,$5,$6,nullif($7,''),nullif($8,0),$9,$10,$11,$12,$13,$14,nullif($15,0),$16,nullif($17,''),$18,$19,nullif($20,''))
 ON CONFLICT DO NOTHING`, t.ID, t.Start, t.End, t.User, t.Key, t.Group, t.Ref, t.Account, t.Model, t.Endpoint, t.IP, t.Client, t.Transport, t.Outcome, t.Status, t.Compact, t.UsageRef, data, t.CPR, t.GatewayID)
	return err
}

func (r *accountMonitorRepository) PendingSessionRoutes(ctx context.Context) ([]service.PendingSessionRoute, error) {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM user_session_turns WHERE id IN
  (SELECT id FROM user_session_turns WHERE started_at < now()-interval '31 days' ORDER BY started_at LIMIT 2000)`); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id,gateway_id,account_id,user_id,api_key_id FROM user_session_turns
 WHERE cpr AND gateway_id IS NOT NULL AND routing IS NULL AND checks<5
 AND (checked_at IS NULL OR checked_at < now()-interval '1 minute')
 ORDER BY checks,started_at LIMIT 512`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []service.PendingSessionRoute
	for rows.Next() {
		var p service.PendingSessionRoute
		if err := rows.Scan(&p.Turn, &p.GatewayID, &p.Account, &p.User, &p.Key); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
func (r *accountMonitorRepository) SaveSessionRoutes(ctx context.Context, matches map[string]service.SessionRoute) error {
	data, err := json.Marshal(matches)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `UPDATE user_session_turns t SET checks=checks+1,checked_at=now(),
 routing=CASE WHEN v.value->>'outcome'<>'' THEN v.value END
 FROM jsonb_each($1::jsonb) v WHERE t.id=v.key::uuid AND t.routing IS NULL`, data)
	return err
}

// Prefer one tracked turn over its billing row. Earlier traffic keeps its original
// usage timestamp. Never match requests by IP, approximate times, or current CPR binding.
const sessionRowsSQL = `
WITH turns AS MATERIALIZED (
 SELECT * FROM user_session_turns WHERE started_at >= $1 AND started_at < $2
 AND ($3::bigint=0 OR user_id=$3) AND ($4::text='' OR session_ref=$4)
 ORDER BY started_at DESC,id DESC LIMIT 20001
), facts AS (
 SELECT t.id::text AS id,t.started_at AS at,t.user_id,t.api_key_id,t.group_id,t.session_ref,t.account_id,
 t.model,t.endpoint,t.ip,t.client,t.transport,t.outcome,t.status,t.compact,t.dispatches,t.cpr,t.gateway_id IS NOT NULL AND t.checks<5 AS linked,t.routing,
 u.id AS bill,u.input_tokens,u.cache_read_tokens,u.cache_creation_tokens,u.output_tokens,u.actual_cost,u.first_token_ms,
 (extract(epoch from (t.ended_at-t.started_at))*1000)::bigint AS duration_ms,u.queue_wait_ms
 FROM turns t LEFT JOIN usage_logs u ON u.api_key_id=t.api_key_id AND u.request_id=t.usage_ref AND u.user_id=t.user_id AND u.account_id=t.account_id
 UNION ALL
 (SELECT 'u'||u.id,u.created_at,u.user_id,u.api_key_id,u.group_id,
 CASE WHEN nullif(u.session_id,'') IS NOT NULL THEN encode(sha256(convert_to(u.user_id::text||':'||u.session_id,'UTF8')),'hex') END,
 u.account_id,u.model,coalesce(u.inbound_endpoint,''),coalesce(u.ip_address,''),CASE WHEN u.user_agent ILIKE '%codex%' THEN 'Codex CLI' WHEN u.user_agent ILIKE '%claude%' THEN 'Claude Code' WHEN u.user_agent ILIKE '%python%' THEN 'Python' WHEN u.user_agent ILIKE '%curl%' THEN 'curl' ELSE 'API' END,
 CASE WHEN u.openai_ws_mode THEN 'ws' ELSE 'http' END,'usage',NULL::integer,u.native_compaction_v2 OR coalesce(u.inbound_endpoint LIKE '%/compact',false),
 NULL::jsonb,coalesce(a.extra->>'openai_cpr_user_routing'='true',false),false,NULL::jsonb,
 u.id,u.input_tokens,u.cache_read_tokens,u.cache_creation_tokens,u.output_tokens,u.actual_cost,u.first_token_ms,u.duration_ms,u.queue_wait_ms
 FROM usage_logs u LEFT JOIN accounts a ON a.id=u.account_id
 WHERE u.created_at>=$1 AND u.created_at<$2 AND coalesce(nullif(u.platform,''),a.platform)='openai'
 AND ($3=0 OR u.user_id=$3) AND ($4='' OR encode(sha256(convert_to(u.user_id::text||':'||nullif(u.session_id,''),'UTF8')),'hex')=$4)
 AND NOT EXISTS (SELECT 1 FROM user_session_turns d WHERE d.api_key_id=u.api_key_id AND d.usage_ref=u.request_id AND d.user_id=u.user_id AND d.account_id=u.account_id)
 ORDER BY u.created_at DESC,u.id DESC LIMIT 20001)
)
SELECT f.id,f.at,f.user_id,f.api_key_id,coalesce(f.group_id,0),coalesce(f.session_ref,''),coalesce(f.account_id,0),
 f.model,f.endpoint,f.ip,f.client,f.transport,f.outcome,coalesce(f.status,0),f.compact,coalesce(f.dispatches,'[]'),f.cpr,f.linked,f.routing,
 f.bill IS NOT NULL,coalesce(f.input_tokens,0)+coalesce(f.cache_read_tokens,0)+coalesce(f.cache_creation_tokens,0),
 coalesce(f.cache_read_tokens,0),coalesce(f.output_tokens,0),coalesce(f.actual_cost,0),f.first_token_ms,f.duration_ms,f.queue_wait_ms,
 coalesce(nullif(usr.username,''),usr.email,'#'||f.user_id),coalesce(g.name,''),coalesce(a.name,'')
 FROM facts f LEFT JOIN users usr ON usr.id=f.user_id LEFT JOIN groups g ON g.id=f.group_id LEFT JOIN accounts a ON a.id=f.account_id
 ORDER BY f.at DESC,f.id DESC LIMIT 20001`

func (r *accountMonitorRepository) ReadSessionRows(ctx context.Context, start, end time.Time, user int64, ref string) ([]service.SessionRow, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := r.db.QueryContext(ctx, sessionRowsSQL, start, end, user, ref)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]service.SessionRow, 0)
	for rows.Next() {
		var v service.SessionRow
		var dispatch, route []byte
		if err := rows.Scan(&v.ID, &v.At, &v.User, &v.Key, &v.Group, &v.Ref, &v.Account, &v.Model, &v.Endpoint, &v.IP, &v.Client, &v.Transport, &v.Outcome, &v.Status, &v.Compact, &dispatch, &v.CPR, &v.Linked, &route, &v.Billed, &v.Input, &v.Cache, &v.Output, &v.Cost, &v.First, &v.Duration, &v.Queue, &v.Name, &v.GroupName, &v.Channel); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(dispatch, &v.Dispatches); err != nil {
			return nil, err
		}
		if route != nil {
			if err := json.Unmarshal(route, &v.Route); err != nil {
				return nil, err
			}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
