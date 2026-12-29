package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAccountMonitorCPRQuota(t *testing.T) {
	var q monitorSubscription
	require.NoError(t, json.Unmarshal([]byte(`{"status":"single","observedAt":"2026-12-25T00:00:00Z","windows":[{"seconds":604800,"usedPercent":0,"resetAt":"2026-12-26T00:00:00Z"},{"seconds":18000,"usedPercent":80,"resetAt":"2026-12-25T00:15:00Z"}]}`), &q))
	now := q.ObservedAt.Add(30 * time.Minute)
	row := MonitorAccount{}
	row.applySubscription(q, now)
	require.Equal(t, "ok", row.CPRQuota)
	require.NotNil(t, row.Used7d)
	require.Zero(t, *row.Used7d)
	require.Nil(t, row.Used5h)
	row = MonitorAccount{}
	row.applySubscription(q, *q.ObservedAt)
	require.Equal(t, 0.8, *row.Used5h)
	row = MonitorAccount{}
	row.applySubscription(q, now.Add(3*time.Hour))
	require.Equal(t, "stale", row.CPRQuota)
	require.Nil(t, row.Used7d)
	q.Status = "pool"
	row.applySubscription(q, now)
	require.Equal(t, "pool", row.CPRQuota)
	require.Nil(t, row.Used7d)
}

func TestAccountMonitorTimeline(t *testing.T) {
	at := time.Now()
	r := MonitorRule{}
	add := func(status string) {
		at = at.Add(time.Minute)
		r.Rounds = append([]MonitorRound{{At: at, Status: status}}, r.Rounds...)
		r.BuildTimeline()
	}
	add("normal")
	add("limited")
	add("error")
	require.Len(t, r.Segments, 1)
	require.Nil(t, r.Pending)
	add("degraded")
	require.Equal(t, 1, r.Pending.Rounds)
	add("degraded")
	require.Len(t, r.Segments, 2)
	require.Equal(t, "degraded", r.Segments[1].State)
	add("normal")
	require.Len(t, r.Segments, 3)
	require.Equal(t, "normal", r.Segments[2].State)
	require.Nil(t, r.Pending)
}

func TestAccountMonitorProjectionAndScope(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	a := &Account{ID: 1, Status: StatusActive, Schedulable: true, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Extra: map[string]any{"auto_pause_5h_threshold": 0.8, "codex_5h_used_percent": 90.0, "codex_7d_used_percent": 50.0,
			"codex_7d_reset_at": now.Add(-time.Hour).Format(time.RFC3339)}}
	row := monitorAccount(ctx, a, now)
	require.Equal(t, "quota", row.Unavailable)
	require.Equal(t, 0.9, *row.Used5h)
	require.Nil(t, row.Used7d)
	svc := &AccountMonitorService{snapshot: &MonitorSnapshot{AsOf: now, Accounts: []*MonitorAccount{row}}}
	_, err := svc.Snapshot(WithObserverScope(ctx, []int64{1}))
	require.ErrorIs(t, err, ErrObserverScope)
	_, err = svc.Live(WithObserverScope(ctx, nil))
	require.ErrorIs(t, err, ErrObserverScope)
}

func TestAccountMonitorHealthGuard(t *testing.T) {
	now := time.Now()
	p := DefaultMonitorPolicy()
	p.Enabled = true
	signals := []MonitorSignal{{Limit: 10, Health: &MonitorHealth{Samples: 10, Failures: 5}}, {Limit: 10}, {Limit: 10}}
	require.Equal(t, "normal", p.Decide(signals, now)[0].Phase, "existing policies must opt in")
	p.HealthGuard = true
	first := p.Decide(signals, now)[0]
	require.Equal(t, "cooldown", first.Phase)
	require.Equal(t, "health", first.Reason)
	require.Equal(t, "breaker", p.Decide(signals[:1], now)[0].Reason)
	signals[0].Guard = first.MonitorGuard
	later := now.Add(20 * time.Minute)
	signals[0].Rounds = []MonitorRound{{ID: 2, At: later, Status: "normal"}}
	require.Equal(t, "cooldown", p.Decide(signals, later)[0].Phase, "a fresh pass cannot override ongoing failures")
	signals[0].Health = nil
	require.Equal(t, "recovering", p.Decide(signals, later)[0].Phase)
	signals[0].Guard = MonitorGuard{}
	signals[0].Rounds = nil
	signals[0].Health = &MonitorHealth{Samples: 9, Failures: 9}
	require.Equal(t, "normal", p.Decide(signals, now)[0].Phase)
	signals[0].Health = &MonitorHealth{Samples: 10, Failures: 5}
	signals[0].CPR = true
	require.Equal(t, "normal", p.Decide(signals, now)[0].Phase, "CPR owns its own health")
}

func TestAccountMonitorGuard(t *testing.T) {
	now := time.Now()
	p := DefaultMonitorPolicy()
	require.NoError(t, p.Validate())
	p.Enabled = true
	require.ErrorIs(t, p.Validate(), ErrMonitorPolicy)
	p.Plans = []int64{1, 2, 3}
	require.NoError(t, p.Validate())
	signals := []MonitorSignal{{Limit: 10, Tier: "plus", Failures: 5}, {Limit: 10, Tier: "pro", Failures: 5}, {Limit: 10}}
	d := p.Decide(signals, now)
	require.Equal(t, "limited", d[0].Phase)
	require.Equal(t, 5, d[0].Cap)
	require.Equal(t, "watch", d[1].Phase)
	signals[1].Failures = 10
	d = p.Decide(signals, now)
	require.Equal(t, "breaker", d[0].Reason)
	require.Equal(t, "watch", d[1].Phase)
	signals[1].Failures = 0
	signals[0].Groups = []int64{42}
	require.Equal(t, "breaker", p.Decide(signals, now)[0].Reason)
	signals[0].Groups = nil
	signals[0].Failures = 0
	signals[0].Rounds = []MonitorRound{{ID: 2, Status: "degraded", At: now}, {ID: 1, Status: "error", At: now.Add(-time.Minute)}}
	require.Equal(t, "watch", p.Decide(signals, now)[0].Phase)
	signals[0].Rounds[1].Status = "degraded"
	first := p.Decide(signals, now)[0]
	require.Equal(t, "cooldown", first.Phase)
	signals[0].Guard = first.MonitorGuard
	require.Equal(t, "watch", p.Decide(signals[:1], now)[0].Phase)
	later := now.Add(20 * time.Minute)
	require.True(t, p.Decide(signals, later)[0].Retest)
	signals[0].Rounds = []MonitorRound{{ID: 4, Status: "normal", At: later}, {ID: 3, Status: "normal", At: later.Add(-time.Minute)}}
	next := p.Decide(signals, later)[0]
	require.Equal(t, "recovering", next.Phase)
	require.Equal(t, 7, next.Cap)
	signals[0].Guard = next.MonitorGuard
	require.Equal(t, "recovering", p.Decide(signals, later.Add(20*time.Minute))[0].Phase)
	signals[0].Rounds = []MonitorRound{{ID: 6, Status: "normal", At: later.Add(20 * time.Minute)}, {ID: 5, Status: "normal", At: later.Add(time.Minute)}}
	require.Equal(t, "normal", p.Decide(signals, later.Add(20*time.Minute))[0].Phase)
}
