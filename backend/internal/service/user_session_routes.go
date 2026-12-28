package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

type PendingSessionRoute struct {
	Turn, GatewayID    string
	Account, User, Key int64
}
type SessionAttempt struct {
	Index   int    `json:"index"`
	Account string `json:"account"`
	Status  int    `json:"status"`
}
type SessionRoute struct {
	ID      string           `json:"id,omitempty"`
	Actor   string           `json:"actor,omitempty"`
	Account string           `json:"account"`
	Sent    string           `json:"sent"`
	Count   int              `json:"count"`
	Status  int              `json:"status"`
	Outcome string           `json:"outcome"`
	Prior   []SessionAttempt `json:"prior"`
}
type SessionMonitorRepository interface {
	PendingSessionRoutes(context.Context) ([]PendingSessionRoute, error)
	SaveSessionRoutes(context.Context, map[string]SessionRoute) error
	ReadSessionRows(context.Context, time.Time, time.Time, int64, string) ([]SessionRow, error)
}

// Run under the existing monitor leader. A failed lookup only delays diagnostics.
func (s *AccountMonitorService) syncSessionRoutes(ctx context.Context) error {
	pending, err := s.repo.PendingSessionRoutes(ctx)
	if err != nil {
		return err
	}
	groups := map[int64][]PendingSessionRoute{}
	for _, v := range pending {
		groups[v.Account] = append(groups[v.Account], v)
	}
	for account, batch := range groups {
		for len(batch) > 0 {
			n := min(64, len(batch))
			part := batch[:n]
			batch = batch[n:]
			rows, err := s.fetchSessionRoutes(ctx, account, part)
			if err != nil {
				logger.LegacyPrintf("service.user_sessions", "channel %d route query: %v", account, err)
			}
			matched := matchSessionRoutes(part, rows)
			if err := s.repo.SaveSessionRoutes(ctx, matched); err != nil {
				return err
			}
		}
	}
	return nil
}

func matchSessionRoutes(pending []PendingSessionRoute, rows []SessionRoute) map[string]SessionRoute {
	byID := map[string]SessionRoute{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	result := make(map[string]SessionRoute, len(pending))
	for _, p := range pending {
		row, ok := byID[p.GatewayID]
		if !ok || row.Actor != fmt.Sprintf("U%d / K%d", p.User, p.Key) || row.Outcome == "running" {
			result[p.Turn] = SessionRoute{}
			continue
		}
		row.Actor = ""
		row.ID = ""
		result[p.Turn] = row
	}
	return result
}
func (s *AccountMonitorService) fetchSessionRoutes(parent context.Context, id int64, batch []PendingSessionRoute) ([]SessionRoute, error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	account, err := s.accounts.GetByID(ctx, id)
	if err != nil || account == nil || !isInternalCPRBaseURL(account.GetOpenAIBaseURL()) || account.validateInternalCPR(s.settings.cfg) != nil || account.GetOpenAIApiKey() == "" {
		return nil, fmt.Errorf("private CPR channel unavailable")
	}
	selectors := make([]string, 0, len(batch))
	for _, v := range batch {
		selectors = append(selectors, fmt.Sprintf("%s:%d:%d", v.GatewayID, v.User, v.Key))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, internalCPRBaseURL+"/usage", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+account.GetOpenAIApiKey())
	req.Header.Set("X-Sub2api-Route-Ids", strings.Join(selectors, ","))
	resp, err := monitorCPRClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var body struct {
		Routes []SessionRoute `json:"routes"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&body); err != nil {
		return nil, err
	}
	return body.Routes, nil
}
