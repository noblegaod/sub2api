package service

import (
	"context"
	"errors"
	"strings"
	"time"
)

type MonitorPolicy struct {
	HealthGuard bool `json:"health_guard"`

	Revision int64              `json:"revision"`
	Enabled  bool               `json:"enabled"`
	Plans    []int64            `json:"plans"`
	Window   int                `json:"window"`
	Plus     int                `json:"plus"`
	Pro      int                `json:"pro"`
	Other    int                `json:"other"`
	Reduce   int                `json:"reduce"`
	Breaker  int                `json:"breaker"`
	Reserve  int                `json:"reserve"`
	Cooldown int                `json:"cooldown"`
	Retest   int                `json:"retest"`
	Fail     int                `json:"fail"`
	Pass     int                `json:"pass"`
	Upgrade  int                `json:"upgrade"`
	Expiry   int                `json:"expiry"`
	Parallel int                `json:"parallel"`
	Budgets  map[string]float64 `json:"budgets"`
	Webhook  string             `json:"webhook"`
	Hour     int                `json:"hour"`
}

func DefaultMonitorPolicy() MonitorPolicy {
	return MonitorPolicy{Plans: []int64{}, Window: 10, Plus: 5, Pro: 10, Other: 8, Reduce: 50, Breaker: 60, Reserve: 1, Cooldown: 15, Retest: 10, Fail: 2, Pass: 1, Upgrade: 7, Expiry: 7, Parallel: 2, Budgets: map[string]float64{}, Hour: 9}
}

var ErrMonitorPolicy = errors.New("invalid account monitor policy")
var ErrMonitorConflict = errors.New("monitor policy changed or plan is ineligible")

func (p MonitorPolicy) Validate() error {
	if p.Revision < 0 || len(p.Plans) > 200 || (p.Enabled && len(p.Plans) <= p.Reserve) || p.Plans == nil ||
		p.Window < 1 || p.Window > 60 || p.Reduce < 10 || p.Reduce > 90 || p.Breaker < 10 || p.Breaker > 100 || p.Reserve < 1 || p.Reserve > 100 ||
		p.Cooldown < 2 || p.Cooldown > 1440 || p.Retest < 5 || p.Retest > 1440 || p.Fail < 1 || p.Fail > 10 || p.Pass < 1 || p.Pass > 10 ||
		p.Upgrade < 1 || p.Upgrade > 90 || p.Expiry < 1 || p.Expiry > 90 || p.Parallel < 1 || p.Parallel > 5 || p.Hour < 0 || p.Hour > 23 || len(p.Webhook) > 128 || len(p.Budgets) > 64 || p.Budgets == nil {
		return ErrMonitorPolicy
	}
	for _, n := range []int{p.Plus, p.Pro, p.Other} {
		if n < 1 || n > 10000 {
			return ErrMonitorPolicy
		}
	}
	for k, v := range p.Budgets {
		if len(k) > 100 || v <= 0 || v > 1e9 {
			return ErrMonitorPolicy
		}
	}
	seen := map[int64]bool{}
	for _, id := range p.Plans {
		if id <= 0 || seen[id] {
			return ErrMonitorPolicy
		}
		seen[id] = true
	}
	return nil
}
func (s *AccountMonitorService) SavePolicy(ctx context.Context, p MonitorPolicy) error {
	if err := monitorScope(ctx); err != nil {
		return err
	}
	if err := p.Validate(); err != nil {
		return err
	}
	if p.Webhook != "" {
		if _, err := s.monitorRobot(ctx, p.Webhook); err != nil {
			return err
		}
	}
	if err := s.repo.SaveMonitorPolicy(ctx, p); err != nil {
		return err
	}
	s.mu.Lock()
	s.snapshot = nil
	s.mu.Unlock()
	return nil
}

type MonitorGuard struct {
	AccountID int64      `json:"account_id"`
	PlanID    int64      `json:"plan_id"`
	Phase     string     `json:"phase"`
	Cap       int        `json:"cap"`
	Changed   time.Time  `json:"changed_at"`
	LastTest  *time.Time `json:"last_test"`
	LastRound int64      `json:"last_round"`
}
type MonitorSignal struct {
	Health          *MonitorHealth
	CPR             bool
	Guard           MonitorGuard
	Groups          []int64
	Tier            string
	Limit, Failures int
	Rounds          []MonitorRound
}
type MonitorDecision struct {
	MonitorGuard
	Reason string
	Retest bool
}

func (p MonitorPolicy) threshold(tier string) int {
	switch {
	case strings.Contains(strings.ToLower(tier), "pro"):
		return p.Pro
	case strings.Contains(strings.ToLower(tier), "plus"):
		return p.Plus
	}
	return p.Other
}

// Decide once per complete round. A 503 can reduce capacity, but cannot grade
// an answer. Recovery needs fresh evidence after a hold, never a stale pass.
func (p MonitorPolicy) Decide(signals []MonitorSignal, now time.Time) []MonitorDecision {
	out := make([]MonitorDecision, len(signals))
	healthy := map[int64]int{}
	affected := 0
	for i, s := range signals {
		g := s.Guard
		old := g.Phase
		if old == "" {
			old = "normal"
			g.Phase = old
		}
		d := MonitorDecision{MonitorGuard: g}
		streak, state := 0, ""
		for _, r := range s.Rounds {
			if r.At.Before(now.Add(-24*time.Hour)) || (old == "cooldown" || old == "recovering") && !r.At.After(g.Changed) {
				break
			}
			if r.Status != "normal" && r.Status != "degraded" {
				break
			}
			if state != "" && state != r.Status {
				break
			}
			state = r.Status
			streak++
		}
		fresh := len(s.Rounds) > 0 && s.Rounds[0].ID > g.LastRound
		if fresh {
			d.LastRound = s.Rounds[0].ID
		}
		elapsed := now.Sub(g.Changed) >= time.Duration(p.Cooldown)*time.Minute
		switch {
		case state == "degraded" && streak >= p.Fail && (fresh || old == "watch"):
			d.Phase = "cooldown"
			d.Reason = "quality"
		case p.Enabled && p.HealthGuard && !s.CPR && s.Health != nil && s.Health.AtRisk():
			d.Phase = "cooldown"
			d.Reason = "health"
		case old == "cooldown":
			if elapsed && state == "normal" && streak >= p.Pass {
				d.Phase = "recovering"
				d.Reason = "retest"
			}
		case s.Failures >= p.threshold(s.Tier):
			d.Phase = "limited"
			d.Reason = "503"
		case old == "limited" || old == "recovering":
			if elapsed && (old == "limited" || state == "normal" && streak >= p.Pass) {
				d.Phase = "normal"
				if old == "limited" {
					d.Phase = "recovering"
				}
				d.Reason = "stable"
			}
		case s.Failures > 0 || state == "degraded":
			d.Phase = "watch"
			d.Reason = "observe"
		default:
			d.Phase = "normal"
			d.Reason = "clear"
		}
		if d.Phase == "cooldown" || d.Phase == "limited" {
			affected++
		}
		for _, gid := range s.Groups {
			healthy[gid]++
		}
		healthy[0]++
		out[i] = d
	}
	for i, s := range signals {
		d := &out[i]
		old := s.Guard.Phase
		if old == "" {
			old = "normal"
		}
		// Recheck the reserve on every tick: another account may have expired
		// while this one was cooling down. The breaker blocks new restrictions.
		if d.Phase == "cooldown" || d.Phase == "limited" || d.Phase == "recovering" {
			newRestriction := old == "normal" || old == "watch" || (d.Phase == "cooldown" && old != "cooldown")
			stop := (newRestriction && affected*100 >= p.Breaker*len(signals)) || healthy[0] <= p.Reserve
			for _, gid := range s.Groups {
				if healthy[gid] <= p.Reserve {
					stop = true
				}
			}
			if stop {
				d.Phase = "watch"
				d.Reason = "breaker"
			} else {
				for _, gid := range s.Groups {
					healthy[gid]--
				}
				healthy[0]--
			}
		}
		if d.Phase != old || d.Changed.IsZero() {
			d.Changed = now
		}
		d.Cap = 0
		switch d.Phase {
		case "limited":
			d.Cap = max(1, s.Limit*p.Reduce/100)
		case "recovering":
			d.Cap = max(1, s.Limit*(100+p.Reduce)/200)
		}
		if d.Phase == "cooldown" || d.Phase == "recovering" {
			since := d.Changed
			if d.LastTest != nil && d.LastTest.After(since) {
				since = *d.LastTest
			}
			if len(s.Rounds) > 0 && s.Rounds[0].At.After(since) {
				since = s.Rounds[0].At
			}
			d.Retest = now.Sub(since) >= time.Duration(p.Retest)*time.Minute
		}
	}
	return out
}
