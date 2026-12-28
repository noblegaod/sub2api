package service

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

type cprSessionOwnerReader interface {
	CPRSessionOwner(context.Context, int64, int64, string) (int64, error)
}

// WithCPRSessionRoute narrows the scheduler's existing account scope during
// rollout. Response pointers keep their stronger, independently verified owner.
func (s *OpenAIGatewayService) WithCPRSessionRoute(ctx context.Context, c *gin.Context, key *APIKey, body []byte, previous string) (context.Context, error) {
	if s.cfg == nil || key == nil || key.GroupID == nil || previous != "" {
		return ctx, nil
	}
	for _, pair := range s.cfg.Gateway.CPRSessionRollouts {
		if *key.GroupID != pair.GroupID {
			continue
		}
		owner := int64(0)
		sid := ExtractOpenAIClientSessionID(c, body)
		if sid != "" {
			repo, ok := s.usageLogRepo.(cprSessionOwnerReader)
			if !ok {
				return ctx, ErrNoAvailableAccounts
			}
			var err error
			owner, err = repo.CPRSessionOwner(ctx, key.UserID, pair.GroupID, sessionTurnRef(key.UserID, sid))
			if err != nil {
				return ctx, err
			}
		}
		if owner == 0 {
			owner = pair.LegacyAccountID
			if freshCPRDialogue(c, body, sid, time.Now(), time.Duration(pair.CreationMinutes)*time.Minute) {
				owner = pair.SmartAccountID
			}
		}
		if (owner != pair.LegacyAccountID && owner != pair.SmartAccountID) ||
			(len(key.AllowedAccountIDs) > 0 && !slices.Contains(key.AllowedAccountIDs, owner)) || !apiKeyAllowsAccountID(ctx, owner) {
			return ctx, ErrNoAvailableAccounts
		}
		return context.WithValue(ctx, apiKeyAccountConstraintKey{}, []int64{owner}), nil
	}
	return ctx, nil
}

// CPR only creates an explicit binding for fresh UUIDv7 roots. A newer
// timestamp alone cannot turn history, compaction or a child into a first turn.
func freshCPRDialogue(c *gin.Context, body []byte, sid string, now time.Time, window time.Duration) bool {
	id, err := uuid.Parse(sid)
	if err != nil || id.Version() != 7 || id.Variant() != uuid.RFC4122 || len(sid) != 36 {
		return false
	}
	sec, nsec := id.Time().UnixTime()
	age := now.Sub(time.Unix(sec, nsec))
	if age < 0 || age > window || c.GetHeader("x-codex-parent-thread-id") != "" || c.GetHeader("x-codex-turn-state") != "" {
		return false
	}
	for _, header := range []string{"session-id", "session_id", "thread-id", "thread_id"} {
		if v := strings.TrimSpace(c.GetHeader(header)); v != "" && v != sid {
			return false
		}
	}
	if gjson.Get(c.GetHeader("x-codex-turn-metadata"), "request_kind").String() == "compaction" {
		return false
	}
	root := gjson.ParseBytes(body)
	if root.Get("conversation").Type != gjson.Null || root.Get("previous_response_id").Type != gjson.Null {
		return false
	}
	input := root.Get("input")
	if input.Type == gjson.String {
		return strings.TrimSpace(input.Str) != ""
	}
	if !input.IsArray() {
		return false
	}
	ok, userMessage, desktopContext := false, false, false
	input.ForEach(func(_, item gjson.Result) bool {
		kind := item.Get("type")
		// CPR accepts Desktop startup context only alongside a user message.
		// A tool receipt with a call ID is continuation history, never a root.
		if kind.Str == "additional_tools" || kind.Str == "configuration_update" || isStandaloneResponseInput(item) {
			desktopContext = true
			return true
		}
		switch item.Get("role").String() {
		case "user":
			userMessage = true
		case "developer", "system":
		default:
			ok = false
			return false
		}
		ok = !kind.Exists() || kind.Str == "message"
		return ok
	})
	return ok && (!desktopContext || userMessage)
}
