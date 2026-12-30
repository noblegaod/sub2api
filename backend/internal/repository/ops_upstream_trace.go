package repository

import "github.com/Wei-Shaw/sub2api/internal/service"

// Keep exactly the daily rollup's effective status, including the zero sentinel.
// Lifecycle "Other" is not the ops dashboard's less-common status filter.
func lifecycleErrorWhere(bucket string) string {
	const status = "COALESCE(NULLIF(e.upstream_status_code, 0), e.status_code)"
	const base = "(" + lifecycleFailurePredicate + ")"
	switch bucket {
	case "all":
		return base
	case "401", "403", "429":
		return base + " AND " + status + " = " + bucket
	case "503":
		return base + " AND " + status + " IN (503,529)"
	case "5xx":
		return base + " AND " + status + " >= 500 AND " + status + " NOT IN (503,529)"
	case "other":
		return base + " AND " + status + " < 500 AND " + status + " NOT IN (401,403,429)"
	default:
		return "FALSE"
	}
}

// Historical upstream_detail is optionally logged, may be truncated and is not
// necessarily JSON. Extract a bounded machine code, never return the raw body.
const opsTraceCode = `COALESCE(
 NULLIF(e.provider_error_code,''),
 CASE WHEN e.upstream_errors-> -1->>'kind'='first_output_timeout' THEN 'first_output_timeout' END,
 substring(left(e.upstream_error_detail,1024) from '"code"[[:space:]]*:[[:space:]]*"([a-zA-Z0-9_.-]{1,64})"'),
 NULLIF(e.report_metadata->>'code',''), '')`

func opsTraceColumns(enabled bool) string {
	if !enabled {
		return ""
	}
	return `,
  LEFT(COALESCE(e.upstream_error_message,''), 320),
  LEFT(` + opsTraceCode + `,64),
  COALESCE(a.extra->>'openai_cpr_user_routing'='true',false),
  CASE WHEN jsonb_typeof(e.upstream_errors)='array' THEN jsonb_array_length(e.upstream_errors) ELSE 0 END,
  COALESCE(e.status_code,0)`
}

// Group adjacent occurrences of the same symptom, not logical requests. Different
// users, keys, accounts, groups, models, endpoints or causes must stay separate.
// Compute bursts over the filtered window *before* pagination. Expansion resolves
// the selected row in the same restricted set even if a newer row has arrived.
func opsUpstreamBursts(f *service.OpsErrorLogFilter, where string, args *[]any) (prefix, source, listWhere, countColumn string) {
	prefix = `WITH matched AS (
 SELECT e.id,e.created_at,
   DENSE_RANK() OVER (ORDER BY e.account_id,e.user_id,e.api_key_id,e.group_id,
    e.platform,e.model,e.requested_model,e.upstream_model,e.request_path,e.request_type,
    e.stream,e.status_code,e.upstream_status_code,e.error_phase,e.error_type,
    e.error_source,e.resolved,` + opsTraceCode + `,` + opsReportReasonSQL("e") + `,
    CASE WHEN e.user_id IS NULL OR e.api_key_id IS NULL OR e.account_id IS NULL THEN e.id END) AS family
 FROM ops_error_logs e ` + where + `
), ordered AS (
 SELECT id,created_at,family,
  created_at - lag(created_at) OVER (PARTITION BY family ORDER BY created_at,id) AS gap
 FROM matched
), bursts AS (
 SELECT id,created_at,
  count(*) FILTER (WHERE gap IS NULL OR gap > interval '10 seconds')
    OVER (ORDER BY family,created_at,id ROWS UNBOUNDED PRECEDING) AS burst
 FROM ordered
) `
	if f.RepeatOf > 0 {
		*args = append(*args, f.RepeatOf)
		return prefix, "ops_error_logs e JOIN bursts v ON e.id=v.id",
			"WHERE v.burst=(SELECT burst FROM bursts WHERE id=$" + itoa(len(*args)) + ")", "0"
	}
	prefix += `, visible AS (
 SELECT DISTINCT ON (burst) id,count(*) OVER (PARTITION BY burst) AS occurrences
 FROM bursts ORDER BY burst,created_at DESC,id DESC
) `
	return prefix, "ops_error_logs e JOIN visible v ON e.id=v.id", "", "v.occurrences"
}
