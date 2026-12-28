package service

import (
	"context"
	"fmt"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"time"
)

type SessionRow struct {
	ID         string            `json:"id"`
	At         time.Time         `json:"at"`
	User       int64             `json:"user"`
	Key        int64             `json:"key"`
	Group      int64             `json:"group"`
	Ref        string            `json:"ref"`
	Account    int64             `json:"account"`
	Model      string            `json:"model"`
	Endpoint   string            `json:"endpoint"`
	IP         string            `json:"ip"`
	Client     string            `json:"client"`
	Transport  string            `json:"transport"`
	Outcome    string            `json:"outcome"`
	Status     int               `json:"status"`
	Compact    bool              `json:"compact"`
	Dispatches []SessionDispatch `json:"dispatches,omitempty"`
	CPR        bool              `json:"cpr"`
	Linked     bool              `json:"linked"`
	Route      *SessionRoute     `json:"route,omitempty"`
	Billed     bool              `json:"billed"`
	Input      int64             `json:"input"`
	Cache      int64             `json:"cache"`
	Output     int64             `json:"output"`
	Cost       float64           `json:"cost"`
	First      *int64            `json:"first"`
	Duration   *int64            `json:"duration"`
	Queue      *int64            `json:"queue"`
	Name       string            `json:"name"`
	GroupName  string            `json:"group_name"`
	Channel    string            `json:"channel"`
	Reason     string            `json:"reason,omitempty"`
}

type SessionFilter struct {
	Start, End                             time.Time
	User, Group, Account, Key              int64
	Ref, Search, Model, Result, View, Sort string
	Page, Size                             int
}
type SessionGroup struct {
	Keys     []int64  `json:"keys"`
	IPs      []string `json:"ips"`
	Billed   int      `json:"billed"`
	Timeouts int      `json:"timeouts"`

	Unmatched    int        `json:"unmatched"`
	Latest       SessionRow `json:"latest"`
	Start        time.Time  `json:"start"`
	Requests     int        `json:"requests"`
	Historical   int        `json:"historical"`
	Unidentified int        `json:"unidentified"`
	Sessions     int        `json:"sessions"`
	Errors       int        `json:"errors"`
	Switches     int        `json:"switches"`
	Compact      int        `json:"compact"`
	Retries      int        `json:"retries"`
	CPR          int        `json:"cpr"`
	Matched      int        `json:"matched"`
	Input        int64      `json:"input"`
	Peak         int64      `json:"peak"`
	Cache        int64      `json:"cache"`
	Cost         float64    `json:"cost"`
	Accounts     []string   `json:"accounts"`
	Channels     []int64    `json:"channels"`
	Models       []string   `json:"models"`
}
type SessionPage struct {
	AsOf            time.Time        `json:"as_of"`
	Partial         bool             `json:"partial"`
	RiskUnavailable bool             `json:"risk_unavailable"`
	Dropped         uint64           `json:"dropped"`
	Summary         SessionGroup     `json:"summary"`
	Users           int              `json:"users"`
	Cross           int              `json:"cross"`
	Blocked         int              `json:"blocked"`
	Total           int              `json:"total"`
	Groups          map[int64]string `json:"groups"`
	Channels        map[int64]string `json:"channels"`
	Items           []SessionGroup   `json:"items"`
	Rows            []SessionRow     `json:"rows"`
	Points          []SessionPoint   `json:"points"`
}
type SessionPoint struct {
	ID      string `json:"id"`
	Outcome string `json:"outcome"`

	At                      time.Time `json:"at"`
	Input, Cache            int64
	Billed, Compact, Switch bool
	Account                 string
}

func (r SessionRow) actual() string {
	if r.CPR {
		if r.Route == nil || r.Route.Account == "" || r.Route.Sent != "sent" {
			return ""
		}
		return "CPR:" + r.Route.Account
	}
	if r.Account <= 0 || (r.Outcome != "usage" && r.Outcome != "success" && !r.Billed) {
		return ""
	}
	return fmt.Sprintf("#%d", r.Account)
}
func (r SessionRow) retries() int {
	n := max(0, len(r.Dispatches)-1)
	if r.Route != nil {
		n += max(0, r.Route.Count-1)
	}
	return n
}
func (r SessionRow) abnormal() bool { return r.Outcome != "success" && r.Outcome != "usage" }
func (r SessionRow) matches(f SessionFilter) bool {
	if f.Group > 0 && r.Group != f.Group || f.Account > 0 && r.Account != f.Account || f.Key > 0 && r.Key != f.Key || f.Model != "" && !strings.Contains(strings.ToLower(r.Model), strings.ToLower(f.Model)) {
		return false
	}
	if f.Search != "" {
		q := strings.ToLower(f.Search)
		switch {
		case strings.HasPrefix(q, "#"):
			if r.User == 0 || q != "#"+strconv.FormatInt(r.User, 10) {
				return false
			}
		case strings.HasPrefix(q, "s-"):
			if r.Ref == "" || !strings.HasPrefix(r.Ref, q[2:]) {
				return false
			}
		case strings.HasPrefix(q, "key:"):
			if r.Key == 0 || q != "key:"+strconv.FormatInt(r.Key, 10) {
				return false
			}
		case strings.HasPrefix(q, "ip:"):
			if r.IP == "" || !strings.EqualFold(r.IP, q[3:]) {
				return false
			}
		default:
			if addr, err := netip.ParseAddr(q); err == nil {
				v, err := netip.ParseAddr(r.IP)
				if err != nil || v.Unmap() != addr.Unmap() {
					return false
				}
			} else if !strings.Contains(strings.ToLower(r.Name+" "+r.IP+" "+r.Ref+" "+r.Model+" "+r.ID), q) {
				return false
			}
		}
	}
	switch f.Result {
	case "bad":
		return r.abnormal()
	case "retry":
		return r.retries() > 0
	case "unmatched":
		return r.CPR && r.Route == nil
	case "unknown":
		return r.Ref == ""
	case "compact":
		return r.Compact
	case "queue_timeout":
		return r.Outcome == "queue_timeout"
	case "blocked":
		return r.Outcome == "blocked"
	}
	return true
}
func addUnique[T comparable](values []T, value T) []T {
	for _, v := range values {
		if v == value {
			return values
		}
	}
	return append(values, value)
}
func (g *SessionGroup) add(r SessionRow) {
	if g.Requests == 0 {
		g.Latest = r
	}
	g.Start = r.At
	g.Requests++
	if r.Billed {
		g.Billed++
	}
	if r.Outcome == "queue_timeout" {
		g.Timeouts++
	}
	if r.Key > 0 {
		g.Keys = addUnique(g.Keys, r.Key)
	}
	if r.IP != "" && len(g.IPs) < 20 {
		g.IPs = addUnique(g.IPs, r.IP)
	}
	if r.Outcome == "usage" {
		g.Historical++
	}
	if r.Ref == "" {
		g.Unidentified++
	}
	if r.abnormal() {
		g.Errors++
	}
	if r.Compact {
		g.Compact++
	}
	if r.CPR && r.Outcome != "usage" {
		g.CPR++
	}
	if r.Route != nil {
		g.Matched++
	}
	if r.CPR && r.Route == nil {
		g.Unmatched++
	}
	g.Retries += r.retries()
	g.Input += r.Input
	g.Cache += r.Cache
	g.Cost += r.Cost
	if r.Input > g.Peak {
		g.Peak = r.Input
	}
	if a := r.actual(); a != "" {
		g.Accounts = addUnique(g.Accounts, a)
	}
	if r.Account > 0 {
		g.Channels = addUnique(g.Channels, r.Account)
	}
	if r.Model != "" && len(g.Models) < 32 {
		g.Models = addUnique(g.Models, r.Model)
	}
}
func (s *AccountMonitorService) UserSessions(ctx context.Context, f SessionFilter) (*SessionPage, error) {
	if err := monitorScope(ctx); err != nil {
		return nil, err
	}
	rows, err := s.repo.ReadSessionRows(ctx, f.Start, f.End, f.User, f.Ref)
	if err != nil {
		return nil, err
	}
	partial := len(rows) > 20000
	if partial {
		rows = rows[:20000]
	}
	riskUnavailable := false
	// Anonymous blocks are a separate source, never attribute an IP to an authenticated user.
	if f.View == "access" && f.User == 0 && f.Ref == "" {
		if s.settings == nil || s.settings.IPRisk == nil {
			riskUnavailable = true
		} else {
			events, err := s.settings.IPRisk.EventsPage(ctx, "", "", "", 1, 1000)
			if err != nil {
				riskUnavailable = true
			} else {
				partial = partial || events.Total > len(events.Items)
				for _, e := range events.Items {
					at := time.Unix(e.At, 0)
					if at.Before(f.Start) || !at.Before(f.End) || e.Decision != "blocked" && e.Decision != "auto_banned" {
						continue
					}
					rows = append(rows, SessionRow{ID: "risk:" + e.ID, At: at, IP: e.IP, Endpoint: e.Path, Client: "—", Status: e.Status, Outcome: "blocked", Reason: e.Reason})
				}
				sort.SliceStable(rows, func(i, j int) bool { return rows[i].At.After(rows[j].At) })
			}
		}
	}
	p := sessionPage(rows, f)
	p.Partial = partial
	p.RiskUnavailable = riskUnavailable
	return p, nil
}

func sessionPage(rows []SessionRow, f SessionFilter) *SessionPage {
	p := &SessionPage{AsOf: f.End, Dropped: droppedTurns.Load(), Groups: map[int64]string{}, Channels: map[int64]string{}, Items: []SessionGroup{}, Rows: []SessionRow{}, Points: []SessionPoint{}}
	users := map[int64]*SessionGroup{}
	type identity struct {
		user int64
		ref  string
	}
	sessions := map[identity]*SessionGroup{}
	from := (f.Page - 1) * f.Size
	// Cross-account is a session-level condition, not a row result.
	if f.Result == "cross" {
		first := map[identity]string{}
		multi := map[identity]bool{}
		for _, r := range rows {
			if r.Ref == "" || !r.matches(f) {
				continue
			}
			id := identity{r.User, r.Ref}
			if actual := r.actual(); actual != "" {
				if old := first[id]; old != "" && old != actual {
					multi[id] = true
				}
				first[id] = actual
			}
		}
		only := make([]SessionRow, 0)
		for _, r := range rows {
			if multi[identity{r.User, r.Ref}] {
				only = append(only, r)
			}
		}
		rows = only
	}
	for _, r := range rows {
		if r.Group > 0 {
			p.Groups[r.Group] = r.GroupName
		}
		if r.Account > 0 {
			p.Channels[r.Account] = r.Channel
		}
		// In the detail dialog, outcome filters affect only the timeline.
		// Keep chart positions and session totals stable across filter changes.
		matches := r.matches(f)
		if !matches && f.View != "detail" {
			continue
		}
		if matches && (f.View == "access" || f.View == "detail") {
			if p.Total >= from && p.Total < from+f.Size {
				p.Rows = append(p.Rows, r)
			}
			p.Total++
		}
		if r.Outcome == "blocked" {
			p.Blocked++
			continue
		}
		u := users[r.User]
		if u == nil {
			u = &SessionGroup{}
			users[r.User] = u
		}
		u.add(r)
		p.Summary.add(r)
		if r.Ref == "" {
			continue
		}
		id := identity{r.User, r.Ref}
		g := sessions[id]
		if g == nil {
			g = &SessionGroup{}
			sessions[id] = g
			u.Sessions++
		}
		g.add(r)
	}
	p.Users = len(users)
	p.Summary.Sessions = len(sessions)
	// Only consecutive successful, non-overlapping requests with known final accounts prove a switch.
	prev := map[identity]SessionRow{}
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if r.Ref == "" {
			continue
		}
		id := identity{r.User, r.Ref}
		if f.View != "detail" && !r.matches(f) {
			// A hidden intervening request breaks the evidence for consecutive routing.
			delete(prev, id)
			continue
		}
		last, ok := prev[id]
		a, b := last.actual(), r.actual()
		switched := ok && a != "" && b != "" && a != b && r.Outcome == "success" && last.Outcome == "success" &&
			last.Duration != nil && !last.At.Add(time.Duration(*last.Duration)*time.Millisecond).After(r.At)
		if switched {
			sessions[id].Switches++
			users[r.User].Switches++
			p.Summary.Switches++
		}
		if f.View == "detail" {
			p.Points = append(p.Points, SessionPoint{ID: r.ID, Outcome: r.Outcome, At: r.At, Input: r.Input, Cache: r.Cache, Billed: r.Billed, Compact: r.Compact, Switch: switched, Account: b})
		}
		prev[id] = r
	}
	for _, g := range sessions {
		if len(g.Accounts) > 1 {
			p.Cross++
		}
		if f.View == "sessions" && (f.Result != "cross" || len(g.Accounts) > 1) {
			p.Items = append(p.Items, *g)
		}
	}
	if f.View == "users" {
		for _, u := range users {
			p.Items = append(p.Items, *u)
		}
	}
	if f.View == "users" || f.View == "sessions" {
		sort.Slice(p.Items, func(i, j int) bool {
			x, y := p.Items[i], p.Items[j]
			switch f.Sort {
			case "sessions":
				if x.Sessions != y.Sessions {
					return x.Sessions > y.Sessions
				}
			case "requests":
				if x.Requests != y.Requests {
					return x.Requests > y.Requests
				}
			case "errors":
				if x.Errors != y.Errors {
					return x.Errors > y.Errors
				}
			case "cost":
				if x.Cost != y.Cost {
					return x.Cost > y.Cost
				}
			case "peak":
				if x.Peak != y.Peak {
					return x.Peak > y.Peak
				}
			case "switches":
				if x.Switches != y.Switches {
					return x.Switches > y.Switches
				}
			}
			if !x.Latest.At.Equal(y.Latest.At) {
				return x.Latest.At.After(y.Latest.At)
			}
			return x.Latest.ID > y.Latest.ID
		})
		p.Total = len(p.Items)
		p.Items = p.Items[min(from, p.Total):min(from+f.Size, p.Total)]
	}
	return p
}
