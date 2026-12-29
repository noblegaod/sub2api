package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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

// MonitorActivity is metered traffic, not admission counters or enforced limits.
type MonitorActivity struct {
	Sessions *int `json:"sessions"`
	RPM      int  `json:"rpm"`
}

// Adapt the main-czc score to final session outcomes, not retry attempts.
type MonitorHealth struct {
	Samples  int `json:"samples"`
	Failures int `json:"failures"`
	Score    int `json:"score"`
}

func (h MonitorHealth) AtRisk() bool {
	return h.Samples >= 10 && h.Failures*2 >= h.Samples
}

type MonitorAccount struct {
	Health      *MonitorHealth                  `json:"health,omitempty"`
	Activity    *MonitorActivity                `json:"activity,omitempty"`
	CPRSource   string                          `json:"cpr_source,omitempty"`
	CPRQuota    string                          `json:"cpr_quota,omitempty"`
	QuotaAt     *time.Time                      `json:"quota_at,omitempty"`
	Reset5h     *time.Time                      `json:"reset_5h,omitempty"`
	Reset7d     *time.Time                      `json:"reset_7d,omitempty"`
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
	SessionMonitorRepository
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

// Only the fixed, explicitly enabled internal service receives the channel key.
var monitorCPRClient = &http.Client{
	Transport:     &http.Transport{IdleConnTimeout: 30 * time.Second},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type monitorSubscription struct {
	Status     string     `json:"status"`
	ObservedAt *time.Time `json:"observedAt"`
	Windows    []struct {
		Seconds     int        `json:"seconds"`
		UsedPercent *float64   `json:"usedPercent"`
		ResetAt     *time.Time `json:"resetAt"`
	} `json:"windows"`
}

func (row *MonitorAccount) applySubscription(q monitorSubscription, now time.Time) {
	switch q.Status {
	case "empty", "pool":
		row.CPRQuota = q.Status
		return
	case "single":
		row.CPRQuota, row.QuotaAt = "missing", q.ObservedAt
	default:
		return
	}
	if q.ObservedAt == nil {
		return
	}
	if now.Sub(*q.ObservedAt) >= openAICodexAutoPauseStaleAfter {
		row.CPRQuota = "stale"
		return
	}
	for _, w := range q.Windows {
		if w.UsedPercent == nil || *w.UsedPercent < 0 || *w.UsedPercent > 100 || (w.ResetAt != nil && !w.ResetAt.After(now)) {
			continue
		}
		u := *w.UsedPercent / 100
		switch w.Seconds {
		case 18000:
			row.Used5h, row.Reset5h = &u, w.ResetAt
		case 604800:
			row.Used7d, row.Reset7d = &u, w.ResetAt
		default:
			continue
		}
		row.CPRQuota = "ok"
	}
}

func (s *AccountMonitorService) readCPRQuotas(ctx context.Context, channels []*Account, rows map[int64]*MonitorAccount) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	slots := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for _, a := range channels {
		row := rows[a.ID]
		if isInternalCPRBaseURL(a.GetOpenAIBaseURL()) {
			row.CPRSource = a.GetExtraString("cpr_source_account_id")
		}
		row.Used5h, row.Used7d, row.CPRQuota = nil, nil, "unsupported"
		if !isInternalCPRBaseURL(a.GetOpenAIBaseURL()) || a.validateInternalCPR(s.settings.cfg) != nil || a.GetOpenAIApiKey() == "" {
			continue
		}
		row.CPRQuota = "unavailable"
		select {
		case <-ctx.Done():
			continue
		case slots <- struct{}{}:
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, internalCPRBaseURL+"/usage", nil)
			if err != nil {
				return
			}
			req.Header.Set("Authorization", "Bearer "+a.GetOpenAIApiKey())
			req.Header.Set("X-Sub2api-Quota", "1")
			resp, err := monitorCPRClient.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return
			}
			var body struct {
				Subscription monitorSubscription `json:"subscription"`
			}
			if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body); err != nil {
				return
			}
			row.applySubscription(body.Subscription, time.Now())
		}()
	}
	wg.Wait()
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
	var channels []*Account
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
			if a.UsesCPRUserRouting() {
				channels = append(channels, a)
			}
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
	if len(channels) > 0 {
		s.readCPRQuotas(ctx, channels, rows)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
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
