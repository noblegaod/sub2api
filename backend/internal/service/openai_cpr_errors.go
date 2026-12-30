package service

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const cprOutboundIdentityMismatch = "session_outbound_identity_mismatch"

// CPR uses the same 503 code for a failed capability check and for temporary
// pool unavailability. Only the two explicit routing rejections are final.
func cprCapabilityRejection(message string) bool {
	switch strings.TrimSpace(message) {
	case "The gateway cannot select a provider for this model and the requested capabilities.",
		"No eligible provider is available for the requested API endpoint.":
		return true
	default:
		return false
	}
}

// Keep the operator hint consistent with the actual retry decision. Do not
// infer a specific proxy fault or an unavailable account from a generic 502.
func (t *OpsUpstreamTrace) PrepareForDisplay(status int) {
	t.Code = OpsReportMachineCode(t.Code)
	t.Reason = safeOpsReportReason(t.Reason)
	if !t.CPR {
		return
	}
	switch {
	case status == http.StatusBadRequest && t.Code == cprOutboundIdentityMismatch:
		t.Diagnosis = "identity"
	case status == 503 && t.Code == "no_available_provider" && cprCapabilityRejection(t.Reason):
		t.Diagnosis = "capability"
	case status == 503 && t.Code == "no_available_provider":
		t.Diagnosis = "noProvider"
	case status == 502 && t.Code == "upstream_unavailable":
		t.Diagnosis = "connection"
	case t.Code == "first_output_timeout":
		t.Diagnosis = "firstOutput"
	case t.Code == "session_quota_exhausted":
		t.Diagnosis = "quota"
	case t.Code == "session_busy" || t.Code == "session_lookup_unavailable":
		t.Diagnosis = "session"
	}
}

// Called after recording the original status, request ID and error for Ops.
// Do not echo relay diagnostics, rotate accounts or restart a partially sent turn.
func (s *OpenAIGatewayService) writeCPRRouteError(c *gin.Context, account *Account, resp *http.Response, body []byte) bool {
	if !account.UsesCPRUserRouting() {
		return false
	}
	status := resp.StatusCode
	code := gjson.GetBytes(body, "error.code").String()
	kind := "upstream_error"
	var message string
	switch {
	case status == http.StatusServiceUnavailable && code == "no_available_provider":
		if cprCapabilityRejection(gjson.GetBytes(body, "error.message").String()) {
			status = http.StatusBadRequest
			kind = "invalid_request_error"
			message = "This model and the requested capabilities are not available on this route. Choose another model or change the requested features."
		} else {
			message = "No provider is currently available for this request."
		}
	case status == http.StatusBadGateway && code == "upstream_unavailable":
		message = "Communication with the upstream service failed. Check the request status before trying again."
	default:
		return false
	}

	if isOpenAISSEStreamCommitted(c) {
		writeOpenAICompactSSEFailureEvent(c, status, kind, code, message, "")
		return true
	}
	if status == http.StatusBadRequest {
		c.Header("X-Should-Retry", "false")
		c.Writer.Header().Del("Retry-After")
	} else {
		// A retry hint slows independent client retries. It never triggers a replay here.
		delay, ok := parseUpstreamRetryAfterDelay(resp.Header, nil)
		if !ok || delay <= 0 || delay > 5*time.Second {
			delay = 5 * time.Second
		}
		c.Header("Retry-After", strconv.Itoa(ceilRetryAfterSeconds(delay, DownstreamRetryAfterMaxSeconds(s.cfg))))
	}
	c.JSON(status, gin.H{"error": gin.H{"type": kind, "code": code, "message": message}})
	return true
}
