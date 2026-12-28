package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// SessionTurn is detached before the usage task runs. Never retain headers or a request body.
type SessionTurn struct {
	ID                                              string
	Start, End                                      time.Time
	User, Key, Account                              int64
	Group                                           *int64
	Ref, Model, Endpoint, IP                        string
	Client, Transport, Outcome, UsageRef, GatewayID string
	Status                                          int
	Compact, CPR                                    bool
	Dispatches                                      []SessionDispatch
}
type SessionDispatch struct {
	Account int64  `json:"account"`
	CPR     bool   `json:"cpr"`
	Status  int    `json:"status,omitempty"`
	Outcome string `json:"outcome"`
}

func sessionTurnRef(userID int64, sid string) string {
	if sid == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(strconv.FormatInt(userID, 10) + ":" + sid))
	return hex.EncodeToString(sum[:])
}

func NewSessionTurn(key *APIKey, sid, model, endpoint, ip, agent, transport string, start time.Time) SessionTurn {
	t := SessionTurn{ID: uuid.NewString(), Start: start, User: key.UserID, Key: key.ID, Group: key.GroupID, Model: model, Endpoint: endpoint, IP: ip, Transport: transport, Outcome: "incomplete"}
	t.Ref = sessionTurnRef(key.UserID, sid)
	if len(t.Model) > 256 {
		t.Model = ""
	}
	t.Client = "API"
	lower := strings.ToLower(agent)
	for _, v := range []struct{ match, label string }{{"codex", "Codex CLI"}, {"claude", "Claude Code"}, {"curl", "curl"}, {"python", "Python"}, {"mozilla", "Web"}} {
		if strings.Contains(lower, v.match) {
			t.Client = v.label
			break
		}
	}
	return t
}

// Failed requests may not produce a ForwardResult. Keep only the direct
// response identifier and status, scoped to the bridge's current turn.
type sessionReceipt struct {
	account      int64
	turn, status int
	id           string
}

const sessionReceiptKey = "sub2api.session.receipt"

func rememberSessionReceipt(c *gin.Context, a *Account, turn int, resp *http.Response) {
	if c == nil || !a.UsesCPRUserRouting() || !isInternalCPRBaseURL(a.GetOpenAIBaseURL()) {
		return
	}
	r := sessionReceipt{account: a.ID, turn: turn}
	if resp != nil {
		r.status = resp.StatusCode
		if ids := resp.Header.Values("X-Gateway-Request-Id"); len(ids) == 1 && gatewayRouteID.MatchString(ids[0]) {
			r.id = ids[0]
		}
	}
	c.Set(sessionReceiptKey, r)
}

func (t *SessionTurn) TakeReceipt(c *gin.Context, turn int) {
	if !t.CPR {
		return
	}
	raw, ok := c.Get(sessionReceiptKey)
	r, valid := raw.(sessionReceipt)
	if !ok || !valid || r.account != t.Account || r.turn != turn {
		return
	}
	c.Set(sessionReceiptKey, nil)
	if t.GatewayID == "" {
		t.GatewayID = r.id
	}
	if t.Status == 0 {
		t.Status = r.status
	}
}

var gatewayRouteID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

func (t *SessionTurn) Observe(ctx context.Context, a *Account, result *OpenAIForwardResult, err error) {
	t.Account = a.ID
	t.CPR = a.UsesCPRUserRouting()
	t.Outcome = "failed"
	t.GatewayID, t.UsageRef, t.Status = "", "", 0
	var headers http.Header
	var fail *UpstreamFailoverError
	if errors.As(err, &fail) {
		headers = fail.ResponseHeaders
		t.Status = fail.StatusCode
	}
	if result != nil {
		if result.UpstreamHeaders != nil {
			headers = result.UpstreamHeaders
		} else if result.ResponseHeaders != nil {
			headers = result.ResponseHeaders
		}
		if !result.UsageUnavailable {
			t.UsageRef = resolveUsageBillingRequestID(ctx, result.RequestID)
			if result.OpenAIWSMode && strings.TrimSpace(result.RequestID) != "" {
				t.UsageRef = strings.TrimSpace(result.RequestID)
			}
		}
		switch {
		case result.ClientDisconnect:
			t.Outcome = "cancelled"
		case result.SLAExcluded:
			t.Outcome = "rejected"
		case result.streamReadIncomplete || result.UpstreamTerminalEvent == "response.incomplete":
			t.Outcome = "incomplete"
		case result.UpstreamTerminalEvent == "response.failed":
			t.Outcome = "failed"
		case err == nil && result.SucceededForScheduling():
			t.Outcome = "success"
			t.Status = 200
		}
	}
	if errors.Is(err, context.Canceled) {
		t.Outcome = "cancelled"
	}
	if t.CPR && isInternalCPRBaseURL(a.GetOpenAIBaseURL()) {
		if ids := headers.Values("X-Gateway-Request-Id"); len(ids) == 1 && gatewayRouteID.MatchString(ids[0]) {
			t.GatewayID = ids[0]
		}
	}
	t.Dispatches = append(t.Dispatches, SessionDispatch{Account: t.Account, CPR: t.CPR, Status: t.Status, Outcome: t.Outcome})
}

type sessionTurnWriter interface {
	SaveSessionTurn(context.Context, SessionTurn) error
}

var turnWriteSlots = make(chan struct{}, 8)
var droppedTurns atomic.Uint64

// Diagnostics cannot block a gateway slot, consume a billing worker or replay a model request.
func (s *OpenAIGatewayService) FinishSessionTurn(t SessionTurn, status int) {
	if s == nil || t.User <= 0 || t.Key <= 0 {
		return
	}
	repo, ok := s.usageLogRepo.(sessionTurnWriter)
	if !ok {
		return
	}
	t.End = time.Now()
	if status > 0 {
		t.Status = status
	}
	if t.Outcome == "queue_timeout" {
		t.Status = 429
	} else if t.Status == 499 {
		t.Outcome = "cancelled"
	} else if t.Status == 429 {
		t.Outcome = "limited"
	} else if t.Status >= 400 && t.Status < 500 {
		t.Outcome = "rejected"
	} else if t.Status >= 500 {
		t.Outcome = "failed"
	}
	select {
	case turnWriteSlots <- struct{}{}:
		go func() {
			defer func() { <-turnWriteSlots }()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := repo.SaveSessionTurn(ctx, t); err != nil {
				droppedTurns.Add(1)
				logger.LegacyPrintf("service.user_sessions", "turn write failed: %T", err)
			}
		}()
	default:
		droppedTurns.Add(1)
	}
}
