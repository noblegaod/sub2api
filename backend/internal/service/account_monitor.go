package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

type MonitorRound struct {
	ID      int64     `json:"id"`
	At      time.Time `json:"at"`
	Status  string    `json:"status"`
	Passed  int       `json:"passed"`
	Total   int       `json:"total"`
	Results []int64   `json:"results"`
}

type MonitorRule struct {
	Name     string            `json:"name"`
	Models   []string          `json:"models"`
	Channel  string            `json:"channel"`
	ID       int64             `json:"id"`
	Model    string            `json:"model"`
	Kind     string            `json:"kind"`
	Enabled  bool              `json:"enabled"`
	Next     *time.Time        `json:"next"`
	Rounds   []MonitorRound    `json:"rounds"`
	Segments []TimelineSegment `json:"segments"`
	Pending  *TimelinePending  `json:"pending,omitempty"`
}

type Monitor503 struct {
	AccountID  int64  `json:"account_id"`
	UserID     int64  `json:"user_id"`
	Model      string `json:"model"`
	Overloaded int    `json:"overloaded"`
	Other      int    `json:"other"`
	Recovered  int    `json:"recovered"`
}

func (m *Monitor503) Observe(code, message string, recovered bool) {
	if classify503(code, message) == "overloaded" {
		m.Overloaded++
	} else {
		m.Other++
	}
	if recovered {
		m.Recovered++
	}
}

type MonitorAccount struct {
	Guard       string                          `json:"guard,omitempty"`
	ID          int64                           `json:"id"`
	Name        string                          `json:"name"`
	Plan        string                          `json:"plan"`
	Type        string                          `json:"type"`
	Groups      []AccountLifecycleGroupSnapshot `json:"groups"`
	Limit       int                             `json:"limit"`
	Unavailable string                          `json:"unavailable"`
	LastUsed    *time.Time                      `json:"last_used"`
	Expires     *time.Time                      `json:"expires"`
	Used5h      *float64                        `json:"used_5h"`
	Used7d      *float64                        `json:"used_7d"`
	Limit5h     float64                         `json:"limit_5h"`
	Limit7d     float64                         `json:"limit_7d"`
	FirstToken  [3]*float64                     `json:"first_token"`
	Samples     [3]int                          `json:"samples"`
	Rules       []*MonitorRule                  `json:"rules"`
}

type MonitorSnapshot struct {
	AsOf     time.Time          `json:"as_of"`
	Accounts []*MonitorAccount  `json:"accounts"`
	Budgets  map[string]float64 `json:"budgets"`
	Expiry   int                `json:"expiry"`
	Errors   []Monitor503       `json:"errors"`
}

type AccountMonitorRepository interface {
	MonitorOpsRepository
	ReadMonitorStats(context.Context, []int64, map[int64]*MonitorAccount, time.Time) ([]Monitor503, error)
}

type AccountMonitorService struct {
	accounts    AccountRepository
	repo        AccountMonitorRepository
	ops         *AccountOpsService
	settings    *SettingService
	concurrency *ConcurrencyService
	mu          sync.Mutex
	snapshot    *MonitorSnapshot
}

func NewAccountMonitorService(accounts AccountRepository, repo AccountMonitorRepository, settings *SettingService, concurrency *ConcurrencyService, ops *AccountOpsService) *AccountMonitorService {
	return &AccountMonitorService{accounts: accounts, repo: repo, settings: settings, concurrency: concurrency, ops: ops}
}

// Transient failures never become evidence of a wrong answer. Only current,
// complete rounds participate in the display timeline (two down, one up).
func (rule *MonitorRule) BuildTimeline() { rule.timeline(2, 1) }
func (rule *MonitorRule) timeline(fail, pass int) {
	var runs []timelineRun
	for i := len(rule.Rounds) - 1; i >= 0; i-- {
		r := rule.Rounds[i]
		if r.Status != "normal" && r.Status != "degraded" {
			continue
		}
		if len(runs) == 0 || runs[len(runs)-1].State != r.Status {
			runs = append(runs, timelineRun{State: r.Status, Start: r.At})
		}
		last := &runs[len(runs)-1]
		last.Last = r.At
		last.Rounds++
	}
	rule.Segments, rule.Pending = buildTimeline(runs, fail, pass)
}

func monitorAccount(ctx context.Context, a *Account, now time.Time) *MonitorAccount {
	row := &MonitorAccount{ID: a.ID, Name: a.Name, Plan: ExtractAccountLifecyclePlan(a), Type: a.Type, Limit: a.Concurrency, LastUsed: a.LastUsedAt, Expires: a.ExpiresAt, Limit5h: 1, Limit7d: 1, Rules: []*MonitorRule{}, Groups: []AccountLifecycleGroupSnapshot{}}
	for _, group := range a.Groups {
		if group != nil {
			row.Groups = append(row.Groups, AccountLifecycleGroupSnapshot{ID: group.ID, Name: group.Name})
		}
	}
	if row.Plan == "" {
		row.Plan = a.GetCredential("plan_type")
	}
	for window, field := range map[string]**float64{"5h": &row.Used5h, "7d": &row.Used7d} {
		if u, ok := resolveOpenAIQuotaUtilization(a.Extra, window, now); ok {
			*field = &u
		} else if raw, ok := resolveAccountExtraNumber(a.Extra, "codex_"+window+"_used_percent"); ok && raw == 0 && !openAIQuotaWindowReset(a.Extra, window, now) && !openAICodexSnapshotStaleForPause(a.Extra, now) {
			*field = &raw
		}
	}
	limit5, limit7 := resolveOpenAIQuotaAutoPauseThresholds(ctx, a)
	if limit5 > 0 && !resolveAccountExtraBool(a.Extra, "auto_pause_5h_disabled") {
		row.Limit5h = limit5
	}
	if limit7 > 0 && !resolveAccountExtraBool(a.Extra, "auto_pause_7d_disabled") {
		row.Limit7d = limit7
	}
	paused, _ := evaluateOpenAIQuotaPause(ctx, a, func(int64) {})
	switch {
	case !a.IsActive():
		row.Unavailable = "inactive"
	case !a.Schedulable || a.PerformancePaused:
		row.Unavailable = "paused"
	case a.AutoPauseOnExpired && a.ExpiresAt != nil && !now.Before(*a.ExpiresAt):
		row.Unavailable = "expired"
	case a.IsRateLimited():
		row.Unavailable = "limited"
	case a.IsOverloaded():
		row.Unavailable = "overload"
	case paused:
		row.Unavailable = "quota"
	case !a.IsSchedulable():
		row.Unavailable = "blocked"
	}
	return row
}

// Only projected fields are cached. Never cache credentials, prompts or responses.
func (s *AccountMonitorService) Snapshot(ctx context.Context) (*MonitorSnapshot, error) {
	if _, scoped := ObserverGroupIDs(ctx); scoped {
		return nil, ErrObserverScope
	}
	if _, subsite := SubsiteTenantFromContext(ctx); subsite {
		return nil, ErrObserverScope
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.snapshot != nil && time.Since(s.snapshot.AsOf) < time.Minute {
		return s.snapshot, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ctx = withOpenAIQuotaAutoPauseSettings(ctx, s.settings.GetOpenAIQuotaAutoPauseSettings(ctx))
	snap := &MonitorSnapshot{AsOf: time.Now(), Accounts: []*MonitorAccount{}, Errors: []Monitor503{}}
	rows := map[int64]*MonitorAccount{}
	var ids []int64
	for page := 1; ; page++ {
		list, info, err := s.accounts.ListWithFilters(ctx, pagination.PaginationParams{Page: page, PageSize: opsAccountsPageSize, SortBy: "id", SortOrder: "asc"}, PlatformOpenAI, "", "", "", 0, "")
		if err != nil {
			return nil, err
		}
		for i := range list {
			a := &list[i]
			if a.IsCredentialShadow() || rows[a.ID] != nil {
				continue
			}
			row := monitorAccount(ctx, a, snap.AsOf)
			rows[row.ID] = row
			ids = append(ids, row.ID)
			snap.Accounts = append(snap.Accounts, row)
		}
		if len(list) < opsAccountsPageSize || info == nil || page >= info.Pages {
			break
		}
	}
	if len(ids) > 0 {
		policy, err := s.repo.GetMonitorPolicy(ctx)
		if err != nil {
			return nil, err
		}
		snap.Budgets = policy.Budgets
		snap.Expiry = policy.Expiry
		events, err := s.repo.ReadMonitorStats(ctx, ids, rows, snap.AsOf)
		if err != nil {
			return nil, fmt.Errorf("account monitor stats: %w", err)
		}
		snap.Errors = events
		for _, a := range snap.Accounts {
			for _, rule := range a.Rules {
				rule.timeline(policy.Fail, policy.Pass)
			}
		}
	}
	s.snapshot = snap
	return snap, nil
}

type MonitorLoad struct {
	Active  int `json:"active"`
	Waiting int `json:"waiting"`
}

func (s *AccountMonitorService) Live(ctx context.Context) (map[int64]MonitorLoad, error) {
	snap, err := s.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	result := make(map[int64]MonitorLoad, len(snap.Accounts))
	for i := 0; i < len(snap.Accounts); i += opsConcurrencyBatchChunkSize {
		var batch []AccountWithConcurrency
		for _, a := range snap.Accounts[i:min(i+opsConcurrencyBatchChunkSize, len(snap.Accounts))] {
			batch = append(batch, AccountWithConcurrency{ID: a.ID, MaxConcurrency: a.Limit})
		}
		loads, err := s.concurrency.GetAccountsLoadBatch(ctx, batch)
		if err != nil {
			return nil, err
		}
		for id, l := range loads {
			if l != nil {
				result[id] = MonitorLoad{Active: l.CurrentConcurrency, Waiting: l.WaitingCount}
			}
		}
	}
	return result, nil
}
