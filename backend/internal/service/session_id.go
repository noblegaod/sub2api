package service

import (
	"bytes"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

const OpenAICPRSessionHeadersKey = "openai_cpr_session_headers"
const OpenAICPRUserRoutingKey = "openai_cpr_user_routing"
const CPRHistoryUnavailable = "无法确认原会话归属，请切回原会话；如已失效，请新建空白对话。"

func (a *Account) isCPRChannel() bool {
	return a != nil && a.Platform == PlatformOpenAI && a.Type == AccountTypeAPIKey &&
		a.Extra[OpenAICPRSessionHeadersKey] == true && isCustomOpenAITierEndpoint(a.GetOpenAIBaseURL())
}

func (a *Account) UsesCPRUserRouting() bool {
	return a.isCPRChannel() && a.Extra[OpenAICPRUserRoutingKey] == true
}

// 只识别 CPR 定义的状态和错误码组合，避免普通上游错误进入会话提示。
func cprSessionLimit(account *Account, status int, body []byte) bool {
	if !account.UsesCPRUserRouting() {
		return false
	}
	switch gjson.GetBytes(body, "error.code").String() {
	case "session_busy", "session_lookup_unavailable":
		return status == http.StatusServiceUnavailable
	case "session_quota_exhausted":
		return status == http.StatusTooManyRequests
	default:
		return false
	}
}

func writeCPRSessionLimit(c *gin.Context, status int, body []byte) error {
	message := sanitizeUpstreamErrorMessage(extractUpstreamErrorMessage(body))
	setOpsUpstreamError(c, status, message, "")
	MarkResponseCommitted(c)
	writeOpenAIUpstreamClientError(c, status, body, message)
	return fmt.Errorf("CPR session: %s", extractUpstreamErrorCode(body))
}

// CPR 以连字符形式识别会话和线程。只转发明确的逻辑标识，不能把
// conversation_id、缓存键或安装标识当作会话，也不改变直连账号的白名单。
func applyOpenAICPRSessionHeaders(c *gin.Context, account *Account, dst http.Header) error {
	// 身份只来自网关认证结果，不信任客户端输入，也不转发到普通上游。
	dst.Del("X-Sub2api-User-Id")
	dst.Del("X-Sub2api-Key-Id")
	dst.Del("X-Sub2api-Dispatch-Id")
	if c == nil || c.Request == nil || !account.isCPRChannel() {
		return nil
	}

	if account.Extra[OpenAICPRUserRoutingKey] == true {
		value, _ := c.Get("api_key")
		key, _ := value.(*APIKey)
		if key == nil || key.UserID <= 0 || key.ID <= 0 {
			return fmt.Errorf("CPR user routing requires an authenticated API key")
		}
		dst.Set("X-Sub2api-User-Id", strconv.FormatInt(key.UserID, 10))
		dst.Set("X-Sub2api-Key-Id", strconv.FormatInt(key.ID, 10))
		// 只在受信任的内网中继使用；外部关联号可由客户端指定，不能作执行凭证。
		if isInternalCPRBaseURL(account.GetOpenAIBaseURL()) {
			const dispatchKey = "sub2api.cpr.dispatch"
			id := c.GetString(dispatchKey)
			if id == "" {
				id = uuid.NewString()
				c.Set(dispatchKey, id)
			}
			dst.Set("X-Sub2api-Dispatch-Id", id)
		}
	}
	src := c.Request.Header
	for _, field := range []struct {
		name  string
		alias string
	}{
		{"session-id", "session_id"},
		{"thread-id", "thread_id"},
		{"x-codex-parent-thread-id", ""},
	} {
		var id string
		for _, name := range []string{field.name, field.alias} {
			if name == "" {
				continue
			}
			for _, raw := range src.Values(name) {
				value := sanitizeSessionID(raw)
				if value == "" || strings.Contains(value, ",") {
					return fmt.Errorf("invalid %s header", field.name)
				}
				if id != "" && value != id {
					return fmt.Errorf("conflicting %s headers", field.name)
				}
				id = value
			}
		}
		if id == "" {
			continue
		}
		if field.alias != "" {
			// CPR 优先读 turn metadata，冲突时不能让两端采用不同的会话。
			for _, metadata := range dst.Values(openAIWSTurnMetadataHeader) {
				if value := strings.TrimSpace(gjson.Get(metadata, field.alias).String()); value != "" && value != id {
					return fmt.Errorf("conflicting %s in turn metadata", field.name)
				}
			}
			dst.Del(field.alias)
		}
		dst.Set(field.name, id)
	}
	return nil
}

// maxPersistedSessionIDLength bounds the persisted client session identifier to the
// usage_logs.session_id column width (VARCHAR(255)). Longer values are rejected so
// distinct identifiers can never alias through truncation.
const maxPersistedSessionIDLength = 255

// clientSessionIDHeaders extends the OpenAI-compatible sticky-session signals with
// native protocol identifiers that are safe to persist but must not alter OpenAI
// scheduling behavior.
var clientSessionIDHeaders = append(
	append([]string(nil), explicitOpenAIHeaderSessionNames...),
	claudeCodeSessionHeader,
)

const (
	openAIClientSessionKindThread  = "thread"
	openAIClientSessionKindSession = "session"
)

var openAIThreadIdentityHeaders = []string{
	"conversation_id",
	"thread_id",
	"thread-id",
	codeBuddyConversationHeader,
}

var openAISessionIdentityHeaders = []string{
	"session_id",
	"session-id",
	openCodeSessionIDHeader,
	openCodeNativeSessionHeader,
}

type openAIClientSessionIdentity struct {
	kind  string
	value string
}

type OpenAIClientSessionIdentityStatus string

const (
	OpenAIClientSessionIdentityResolved OpenAIClientSessionIdentityStatus = "resolved"
	OpenAIClientSessionIdentityMissing  OpenAIClientSessionIdentityStatus = "missing"
	OpenAIClientSessionIdentityConflict OpenAIClientSessionIdentityStatus = "conflict"
	OpenAIClientSessionIdentityInvalid  OpenAIClientSessionIdentityStatus = "invalid"
)

const (
	OpenAIClientSessionIdentitySourceNone       = "none"
	OpenAIClientSessionIdentitySourceHeader     = "header"
	OpenAIClientSessionIdentitySourceBody       = "body"
	OpenAIClientSessionIdentitySourceHeaderBody = "header_body"
	OpenAIClientSessionIdentitySourceConnection = "connection"
)

// OpenAIClientSessionIdentityMetadata contains only non-sensitive resolution
// metadata. It is safe to use in structured logs and counters because it never
// exposes the client-provided identity value.
type OpenAIClientSessionIdentityMetadata struct {
	Status OpenAIClientSessionIdentityStatus
	Kind   string
	Source string
}

type openAIClientSessionIdentityResolution struct {
	metadata OpenAIClientSessionIdentityMetadata
	identity openAIClientSessionIdentity
}

type openAIIdentityValue struct {
	value  string
	status OpenAIClientSessionIdentityStatus
}

// ClaudeCodeSessionIDFromHeader returns the stable Claude Code conversation
// identifier carried by X-Claude-Code-Session-Id. It is intentionally exposed
// separately from ExtractClientSessionID: callers that use it for routing must
// make that scope explicit rather than accidentally changing every protocol's
// session semantics.
func ClaudeCodeSessionIDFromHeader(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	return sanitizeSessionID(c.GetHeader(claudeCodeSessionHeader))
}

// ExtractClientSessionID resolves the explicit client-provided session identifier from
// request headers for usage-log correlation and returns it sanitized. It is
// protocol-agnostic and shared by every gateway handler so all supported protocols
// record session_id through one seam. Returns "" when no valid identifier is present.
//
// This value feeds only usage_logs.session_id persistence. It does NOT affect sticky
// routing, account selection, request_id semantics, or upstream prompt caching, which
// keep their own (intentionally broader) session-signal resolution.
func ExtractClientSessionID(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	for _, header := range clientSessionIDHeaders {
		if sessionID := sanitizeSessionID(c.GetHeader(header)); sessionID != "" {
			return sessionID
		}
	}
	if isGrokRequestContext(c) {
		if sessionID := sanitizeSessionID(c.GetHeader(grokConversationIDHeader)); sessionID != "" {
			return sessionID
		}
	}
	return ""
}

// ExtractOpenAIClientSessionID resolves the explicit OpenAI conversation
// identity from request headers and client_metadata. Thread identities take
// precedence over session identities. A conflicting header/body value of the
// same kind is rejected instead of silently choosing one, so usage correlation
// and Cyber blocking cannot disagree about which conversation was identified.
// When no OpenAI identity is present, the legacy Claude Code session header is
// retained for usage correlation. It is not used by Cyber block-key derivation.
//
// prompt_cache_key and X-Session-Affinity are intentionally excluded: they are
// scheduling/cache hints, not reliable conversation identities.
func ExtractOpenAIClientSessionID(c *gin.Context, body []byte) string {
	resolution := resolveOpenAIClientSessionIdentity(c, body)
	if resolution.metadata.Status != OpenAIClientSessionIdentityResolved {
		if resolution.metadata.Status == OpenAIClientSessionIdentityMissing {
			return ClaudeCodeSessionIDFromHeader(c)
		}
		return ""
	}
	return resolution.identity.value
}

// InspectOpenAIClientSessionIdentity resolves the request identity and returns
// only its non-sensitive status, kind and source. Raw identity values are never
// exposed through this API.
func InspectOpenAIClientSessionIdentity(c *gin.Context, body []byte) OpenAIClientSessionIdentityMetadata {
	return resolveOpenAIClientSessionIdentity(c, body).metadata
}

func resolveOpenAIClientSessionIdentity(c *gin.Context, body []byte) openAIClientSessionIdentityResolution {
	if c == nil || c.Request == nil {
		return missingOpenAIClientSessionIdentity()
	}

	bodyThreadIdentity := openAIIdentityValue{status: OpenAIClientSessionIdentityMissing}
	bodySessionIdentity := openAIIdentityValue{status: OpenAIClientSessionIdentityMissing}
	// Escaped keys must use the original parser to preserve identity conflicts.
	if bytes.Contains(body, []byte("client_metadata")) || bytes.Contains(body, []byte(`\u`)) {
		root := parseRawJSONView(body)
		bodyThreadIdentity = openAIClientMetadataIdentityAcrossEnvelope(root, "thread_id")
		bodySessionIdentity = openAIClientMetadataIdentityAcrossEnvelope(root, "session_id")
	}
	bodyThread, invalidBodyThread := bodyThreadIdentity.value, bodyThreadIdentity.status == OpenAIClientSessionIdentityInvalid
	bodySession, invalidBodySession := bodySessionIdentity.value, bodySessionIdentity.status == OpenAIClientSessionIdentityInvalid

	headerThread := openAIIdentityHeader(c, openAIThreadIdentityHeaders)
	if headerThread.status == OpenAIClientSessionIdentityInvalid || invalidBodyThread {
		return rejectedOpenAIClientSessionIdentity(OpenAIClientSessionIdentityInvalid, openAIClientSessionKindThread, identityFailureSource(headerThread, invalidBodyThread))
	}
	if bodyThreadIdentity.status == OpenAIClientSessionIdentityConflict {
		return rejectedOpenAIClientSessionIdentity(OpenAIClientSessionIdentityConflict, openAIClientSessionKindThread, OpenAIClientSessionIdentitySourceBody)
	}
	if headerThread.status == OpenAIClientSessionIdentityConflict || openAIIdentityValuesConflict(headerThread.value, bodyThread) {
		return rejectedOpenAIClientSessionIdentity(OpenAIClientSessionIdentityConflict, openAIClientSessionKindThread, identityConflictSource(headerThread, bodyThread))
	}
	if headerThread.value != "" {
		source := OpenAIClientSessionIdentitySourceHeader
		if bodyThread != "" {
			source = OpenAIClientSessionIdentitySourceHeaderBody
		}
		return resolvedOpenAIClientSessionIdentity(openAIClientSessionKindThread, headerThread.value, source)
	}
	if bodyThread != "" {
		return resolvedOpenAIClientSessionIdentity(openAIClientSessionKindThread, bodyThread, OpenAIClientSessionIdentitySourceBody)
	}

	headerSession := openAIIdentityHeader(c, openAISessionIdentityHeaders)
	if headerSession.status == OpenAIClientSessionIdentityInvalid || invalidBodySession {
		return rejectedOpenAIClientSessionIdentity(OpenAIClientSessionIdentityInvalid, openAIClientSessionKindSession, identityFailureSource(headerSession, invalidBodySession))
	}
	if bodySessionIdentity.status == OpenAIClientSessionIdentityConflict {
		return rejectedOpenAIClientSessionIdentity(OpenAIClientSessionIdentityConflict, openAIClientSessionKindSession, OpenAIClientSessionIdentitySourceBody)
	}
	if headerSession.status == OpenAIClientSessionIdentityConflict || openAIIdentityValuesConflict(headerSession.value, bodySession) {
		return rejectedOpenAIClientSessionIdentity(OpenAIClientSessionIdentityConflict, openAIClientSessionKindSession, identityConflictSource(headerSession, bodySession))
	}
	if headerSession.value != "" {
		source := OpenAIClientSessionIdentitySourceHeader
		if bodySession != "" {
			source = OpenAIClientSessionIdentitySourceHeaderBody
		}
		return resolvedOpenAIClientSessionIdentity(openAIClientSessionKindSession, headerSession.value, source)
	}
	if bodySession != "" {
		return resolvedOpenAIClientSessionIdentity(openAIClientSessionKindSession, bodySession, OpenAIClientSessionIdentitySourceBody)
	}
	return missingOpenAIClientSessionIdentity()
}

func missingOpenAIClientSessionIdentity() openAIClientSessionIdentityResolution {
	return openAIClientSessionIdentityResolution{metadata: OpenAIClientSessionIdentityMetadata{
		Status: OpenAIClientSessionIdentityMissing,
		Source: OpenAIClientSessionIdentitySourceNone,
	}}
}

func rejectedOpenAIClientSessionIdentity(status OpenAIClientSessionIdentityStatus, kind, source string) openAIClientSessionIdentityResolution {
	return openAIClientSessionIdentityResolution{metadata: OpenAIClientSessionIdentityMetadata{
		Status: status,
		Kind:   kind,
		Source: source,
	}}
}

func resolvedOpenAIClientSessionIdentity(kind, value, source string) openAIClientSessionIdentityResolution {
	return openAIClientSessionIdentityResolution{
		metadata: OpenAIClientSessionIdentityMetadata{
			Status: OpenAIClientSessionIdentityResolved,
			Kind:   kind,
			Source: source,
		},
		identity: openAIClientSessionIdentity{kind: kind, value: value},
	}
}

func identityFailureSource(header openAIIdentityValue, invalidBody bool) string {
	if header.status == OpenAIClientSessionIdentityInvalid && invalidBody {
		return OpenAIClientSessionIdentitySourceHeaderBody
	}
	if header.status == OpenAIClientSessionIdentityInvalid {
		return OpenAIClientSessionIdentitySourceHeader
	}
	return OpenAIClientSessionIdentitySourceBody
}

func identityConflictSource(header openAIIdentityValue, body string) string {
	if header.status == OpenAIClientSessionIdentityConflict {
		return OpenAIClientSessionIdentitySourceHeader
	}
	if header.value != "" && body != "" {
		return OpenAIClientSessionIdentitySourceHeaderBody
	}
	return OpenAIClientSessionIdentitySourceNone
}

func openAIIdentityHeader(c *gin.Context, headers []string) openAIIdentityValue {
	var resolved string
	for _, header := range headers {
		raw := c.GetHeader(header)
		if strings.TrimSpace(raw) == "" {
			continue
		}
		value := sanitizeSessionID(raw)
		if value == "" {
			return openAIIdentityValue{status: OpenAIClientSessionIdentityInvalid}
		}
		if resolved != "" && resolved != value {
			return openAIIdentityValue{status: OpenAIClientSessionIdentityConflict}
		}
		resolved = value
	}
	if resolved == "" {
		return openAIIdentityValue{status: OpenAIClientSessionIdentityMissing}
	}
	return openAIIdentityValue{value: resolved, status: OpenAIClientSessionIdentityResolved}
}

// Identity validation must inspect both accepted locations. The generic payload
// view intentionally prefers an envelope for routing, but that precedence must
// not hide a conflicting or invalid identity in the other location. Merge each
// kind separately so the existing thread-before-session policy stays intact.
func openAIClientMetadataIdentityAcrossEnvelope(root gjson.Result, field string) openAIIdentityValue {
	views := []gjson.Result{root}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(root.Get("type").String())), "response.") {
		if response := root.Get("response"); response.IsObject() {
			views = append(views, response)
		}
	}
	resolved := openAIIdentityValue{status: OpenAIClientSessionIdentityMissing}
	for _, view := range views {
		if metadata := view.Get("client_metadata"); metadata.Exists() && !metadata.IsObject() {
			return openAIIdentityValue{status: OpenAIClientSessionIdentityInvalid}
		}
		value, invalid := openAIClientMetadataIdentity(view, "client_metadata."+field)
		if invalid {
			return openAIIdentityValue{status: OpenAIClientSessionIdentityInvalid}
		}
		if value == "" {
			continue
		}
		if resolved.value != "" && resolved.value != value {
			resolved.status = OpenAIClientSessionIdentityConflict
		} else {
			resolved.value = value
			resolved.status = OpenAIClientSessionIdentityResolved
		}
	}
	return resolved
}

func openAIClientMetadataIdentity(view gjson.Result, path string) (string, bool) {
	result := view.Get(path)
	if !result.Exists() {
		return "", false
	}
	if result.Type != gjson.String {
		return "", true
	}
	if strings.TrimSpace(result.String()) == "" {
		return "", false
	}
	value := sanitizeSessionID(result.String())
	return value, value == ""
}

func openAIIdentityValuesConflict(headerValue, bodyValue string) bool {
	return headerValue != "" && bodyValue != "" && headerValue != bodyValue
}

// sanitizeSessionID normalizes a raw client-supplied session identifier for safe
// persistence: it trims surrounding whitespace, rejects the value outright if it
// contains any control character (CR/LF/tab/NUL/…) so a log- or header-injection style
// payload cannot slip into stored correlation data, and rejects values longer than
// the DB column bound. Absent or invalid input yields "".
func sanitizeSessionID(raw string) string {
	if !utf8.ValidString(raw) {
		return ""
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	count := 0
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			// An explicit correlation id never legitimately contains control
			// characters; drop the whole value rather than persist a mangled or
			// partially-injected identifier.
			return ""
		}
		count++
		if count > maxPersistedSessionIDLength {
			return ""
		}
	}
	return trimmed
}
