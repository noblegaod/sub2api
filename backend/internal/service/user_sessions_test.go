package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSessionPathsRespectActualPairsAndFilters(t *testing.T) {
	at := time.Now()
	row := func(channel int64, id string, offset int) SessionRow {
		return SessionRow{User: 1, Ref: "sample", CPR: true, Account: channel, Channel: "relay", Outcome: "success", At: at.Add(-time.Duration(offset) * time.Minute), Route: &SessionRoute{Account: id, Sent: "sent", Count: 1}}
	}
	rows := []SessionRow{row(91, "a", 0), row(96, "a", 1), row(91, "a", 2), row(96, "b", 3), row(96, "c", 4), row(91, "", 5)}
	rows[4].Route.Sent = "not_sent"
	rows[5].Route = nil
	rows[5].Linked = true
	f := SessionFilter{View: "sessions", Page: 1, Size: 20, accountLabels: map[string]string{"CPR:a": "alpha", "CPR:b": "beta", "CPR:c": "hidden"}}
	p := sessionPage(rows, f)
	require.Len(t, p.Items, 1)
	g := p.Items[0]
	require.Equal(t, []string{"CPR:a", "CPR:b"}, g.Accounts)
	require.Len(t, g.Paths, 5)
	require.Equal(t, SessionPath{Channel: 91, CPR: true, Account: "CPR:a", Requests: 2, Latest: at}, g.Paths[0])
	require.Equal(t, "CPR:a", g.Paths[1].Account)
	require.EqualValues(t, 96, g.Paths[1].Channel)
	require.Equal(t, "selected", g.Paths[3].State)
	require.Equal(t, "waiting", g.Paths[4].State)
	require.NotContains(t, p.AccountLabels, "CPR:c")
	f.Search = "alpha"
	f.View = "users"
	p = sessionPage(rows, f)
	require.Len(t, p.Items[0].Paths, 2)
	require.Equal(t, 3, p.Items[0].Requests)
	require.Equal(t, map[string]string{"CPR:a": "alpha"}, p.AccountLabels)
	f.Account = 96
	p = sessionPage(rows, f)
	require.Equal(t, 1, p.Items[0].Requests)
	require.EqualValues(t, 96, p.Items[0].Paths[0].Channel)
}

func TestSessionSwitchEvidenceAndPagination(t *testing.T) {
	at := time.Now()
	ms := int64(100)
	previous := SessionRow{ID: "prev", User: 1, Key: 3, Ref: "one", At: at, Account: 91, Outcome: "success", Duration: &ms, CPR: true, Route: &SessionRoute{Account: "a", Sent: "sent", Count: 1}}
	next := previous
	next.ID, next.At, next.Account = "next", at.Add(time.Minute), 92
	next.Dispatches = []SessionDispatch{{Account: 91, CPR: true, Status: 503}, {Account: 92, CPR: true, Status: 200}}
	next.Route = &SessionRoute{Account: "b", Sent: "sent", Count: 2, Prior: []SessionAttempt{{Index: 1, Account: "a", Status: 429}}}
	other := previous
	other.ID, other.Ref = "other", "two"
	f := SessionFilter{View: "sessions", Result: "changed", Page: 1, Size: 10}
	p := sessionPage([]SessionRow{next, other, previous}, f)
	require.Equal(t, 1, p.Total)
	require.Equal(t, 2, p.Summary.Requests)
	require.Equal(t, 1, p.Summary.Switches)
	require.Equal(t, 1, p.Summary.RetrySwitches)
	require.Equal(t, "next", p.Items[0].Change.ID)
	f.View, f.Size = "detail", 1
	p = sessionPage([]SessionRow{next, previous}, f)
	require.Equal(t, 1, p.Total)
	require.Len(t, p.Changes, 2)
	require.Equal(t, "CPR:a", p.Changes[0].From)
	require.Equal(t, "CPR:b", p.Changes[0].To)
	require.EqualValues(t, 91, p.Changes[0].FromChannel)
	require.EqualValues(t, 92, p.Changes[0].ToChannel)
	require.Equal(t, 503, p.Changes[0].Status)
	require.Equal(t, "cprRetry", p.Changes[1].Kind)
	require.Equal(t, 429, p.Changes[1].Status)
	require.Len(t, p.Rows[0].Changes, 2)
	require.True(t, p.Points[1].Switch)
	next.Dispatches[0].Account = 93
	p = sessionPage([]SessionRow{next, previous}, f)
	require.Zero(t, p.Changes[0].Status, "a failure on a different channel must not be attributed to the original one")
	next.Route.Prior[0].Account = "b"
	next.At = at.Add(time.Millisecond)
	p = sessionPage([]SessionRow{next, previous}, f)
	require.Empty(t, p.Changes, "overlapping requests and a same-account retry are not switches")
	require.Zero(t, p.Total)
	next.Route.Prior[0].Account = "a"
	next.Route.Count = 3
	p = sessionPage([]SessionRow{next, previous}, f)
	require.Empty(t, p.Changes, "a missing attempt cannot explain a transition")
	next.Route.Count = 2
	next.Route.Sent = "ambiguous"
	p = sessionPage([]SessionRow{next, previous}, f)
	require.Empty(t, p.Changes)
}

func TestSessionTurnIsolationAndRetry(t *testing.T) {
	start := time.Now()
	a := NewSessionTurn(&APIKey{ID: 1, UserID: 2}, "thread", "demo", "/v1/responses", "", "codex", "ws", start)
	b := NewSessionTurn(&APIKey{ID: 2, UserID: 2}, "thread", "demo", "/v1/responses", "", "codex", "ws", start)
	other := NewSessionTurn(&APIKey{ID: 1, UserID: 3}, "thread", "demo", "/v1/responses", "", "codex", "ws", start)
	require.Equal(t, a.Ref, b.Ref)
	require.NotEqual(t, a.Ref, other.Ref)
	ch := &Account{ID: 88, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": internalCPRBaseURL}, Extra: map[string]any{OpenAICPRUserRoutingKey: true, OpenAICPRSessionHeadersKey: true}}
	a.Observe(context.Background(), ch, &OpenAIForwardResult{OpenAIWSMode: true, RequestID: "ws1", ResponseHeaders: http.Header{"X-Gateway-Request-Id": {"req_1"}}}, nil)
	require.Equal(t, "req_1", a.GatewayID)
	require.Equal(t, "ws1", a.UsageRef)
	c := &gin.Context{}
	rememberSessionReceipt(c, ch, 3, &http.Response{Header: http.Header{"X-Gateway-Request-Id": {"req_failure"}}, StatusCode: 503})
	b.Observe(context.Background(), ch, nil, context.DeadlineExceeded)
	b.TakeReceipt(c, 2)
	require.Empty(t, b.GatewayID)
	b.TakeReceipt(c, 3)
	require.Equal(t, "req_failure", b.GatewayID)
	require.Equal(t, 503, b.Status)
	b.GatewayID = ""
	b.TakeReceipt(c, 3)
	require.Empty(t, b.GatewayID)
	items := []PendingSessionRoute{{Turn: a.ID, GatewayID: a.GatewayID, User: 2, Key: 1}}
	route := SessionRoute{ID: a.GatewayID, Actor: "U2 / K2", Account: "b", Sent: "sent", Outcome: "succeeded", Count: 2}
	require.Empty(t, matchSessionRoutes(items, []SessionRoute{route})[a.ID].Account)
	route.Actor = "U2 / K1"
	verified := matchSessionRoutes(items, []SessionRoute{route})[a.ID]
	require.Equal(t, "b", verified.Account)
	ms := int64(50)
	page := sessionPage([]SessionRow{
		{At: start.Add(time.Minute), User: 2, Key: 1, Ref: a.Ref, CPR: true, Route: &verified, Outcome: "success", Billed: true, Input: 80, Cache: 40},
		{At: start, User: 2, Key: 2, Ref: b.Ref, CPR: true, Route: &SessionRoute{Account: "a", Sent: "sent", Count: 1}, Outcome: "success", Duration: &ms, Billed: true, Input: 20, Cache: 10},
		{At: start, User: 2, Key: 1, Outcome: "limited"},
		{At: start, User: 3, Ref: other.Ref, Outcome: "usage"},
		{At: start, Outcome: "blocked"},
	}, SessionFilter{View: "users", Page: 1, Size: 20, Sort: "requests"})
	require.Equal(t, 2, page.Users)
	require.Equal(t, 2, page.Summary.Sessions)
	require.Equal(t, 4, page.Summary.Requests)
	require.Equal(t, 1, page.Summary.Unidentified)
	require.Equal(t, 1, page.Cross)
	require.Equal(t, 1, page.Summary.Switches)
	require.Equal(t, 1, page.Summary.Retries)
	require.Equal(t, 1, page.Summary.Errors)
	require.Equal(t, int64(100), page.Summary.Input)
	require.Equal(t, 3, page.Items[0].Requests)
}

func TestSessionMonitorDeniesScopedRequests(t *testing.T) {
	s := &AccountMonitorService{}
	_, err := s.UserSessions(WithObserverScope(context.Background(), []int64{1}), SessionFilter{})
	require.ErrorIs(t, err, ErrObserverScope)
}

func TestSessionMonitorNoInferredSwitchAcrossMissingEvidence(t *testing.T) {
	at := time.Now()
	ms := int64(100)
	first := SessionRow{User: 1, Ref: "one", At: at, Account: 8, Outcome: "success", Duration: &ms, CPR: true, Route: &SessionRoute{Account: "a", Sent: "sent"}}
	next := first
	next.At = at.Add(time.Minute)
	next.Route = &SessionRoute{Account: "b", Sent: "sent"}
	gap := first
	gap.At = at.Add(time.Second)
	gap.Account = 9
	gap.Route = nil
	gap.Outcome = "usage"
	p := sessionPage([]SessionRow{next, gap, first}, SessionFilter{View: "sessions", Page: 1, Size: 20})
	require.Equal(t, 2, p.Summary.CPR)
	require.Equal(t, 2, p.Summary.Matched)
	require.Equal(t, 1, p.Summary.Unmatched)
	require.Zero(t, p.Summary.Switches)
	filtered := sessionPage([]SessionRow{next, gap, first}, SessionFilter{View: "sessions", Account: 8, Page: 1, Size: 20})
	require.Zero(t, filtered.Summary.Switches)
	require.Equal(t, 2, filtered.Summary.Requests)
}

func TestSessionDrilldownKeepsExactScopeAndContext(t *testing.T) {
	a := SessionRow{ID: "r1", User: 42, Key: 9, IP: "10.0.0.1", Outcome: "success", Ref: "ab12", Account: 10, Billed: true}
	b := a
	b.ID = "r2"
	b.User = 420
	b.Key = 90
	b.IP = "10.0.0.10"
	b.Ref = "ab13"
	for _, q := range []string{"#42", "key:9", "10.0.0.1", "S-ab12", "r1"} {
		p := sessionPage([]SessionRow{a, b}, SessionFilter{Search: q, View: "access", Page: 1, Size: 20})
		require.Equal(t, 1, p.Total, q)
		require.Equal(t, "r1", p.Rows[0].ID)
	}
	retry := a
	retry.ID = "r3"
	retry.Outcome = "queue_timeout"
	retry.Billed = false
	p := sessionPage([]SessionRow{retry, a}, SessionFilter{View: "detail", Result: "queue_timeout", Page: 1, Size: 20})
	require.Equal(t, 2, p.Summary.Requests)
	require.Equal(t, 1, p.Summary.Timeouts)
	require.Len(t, p.Points, 2)
	require.Equal(t, "r3", p.Points[1].ID)
	require.Equal(t, 1, p.Total)
	c := a
	c.ID = "r4"
	c.Account = 11
	multi := sessionPage([]SessionRow{c, a, b}, SessionFilter{View: "sessions", Result: "cross", Page: 1, Size: 20})
	require.Equal(t, 1, multi.Users)
	require.Equal(t, 2, multi.Summary.Requests)
	require.Equal(t, 1, multi.Total)
}
