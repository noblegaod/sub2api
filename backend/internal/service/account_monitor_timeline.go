// Adapted from ZluxYao/sub2api-z, main-z b49cec5e, builtinmonitor/timeline.go
// and classification503.go. Display only: transport failures do not grade answers.
package service

import (
	"regexp"
	"time"
)

var overloadPhrase = regexp.MustCompile(`(?i)(?:^|[^a-z])overload(?:ed)?(?:$|[^a-z])|过载`)

func classify503(code, message string) string {
	if code == "server_is_overloaded" || overloadPhrase.MatchString(message) {
		return "overloaded"
	}
	return "other"
}

// timelineRun is a stretch of consecutive rounds with the same state.
type timelineRun struct {
	State  string    `json:"state"` // normal or degraded
	Start  time.Time `json:"start"`
	Last   time.Time `json:"last"`
	Rounds int       `json:"rounds"`
}

type TimelineSegment struct {
	State string     `json:"state"`
	Start time.Time  `json:"start"`
	End   *time.Time `json:"end,omitempty"` // nil for the current segment
	Last  time.Time  `json:"last"`          // last round counted in this segment
	// Rounds of this state; Blips are opposite rounds below the threshold.
	Rounds int `json:"rounds"`
	Blips  int `json:"blips,omitempty"`
}

type TimelinePending struct {
	State  string    `json:"state"`
	Rounds int       `json:"rounds"`
	Need   int       `json:"need"`
	Since  time.Time `json:"since"`
}

// buildTimeline turns runs into segments (oldest first). A run switches the
// segment only when it reaches the threshold for its state; shorter runs stay
// inside the current segment as blips, except a trailing one, which is pending.
func buildTimeline(runs []timelineRun, degrade, recover int) ([]TimelineSegment, *TimelinePending) {
	need := func(state string) int {
		if state == "degraded" {
			return degrade
		}
		return recover
	}
	first := -1
	for i, r := range runs {
		if r.Rounds >= need(r.State) {
			first = i
			break
		}
	}
	if first < 0 {
		if len(runs) == 0 {
			return nil, nil
		}
		r := runs[len(runs)-1]
		return nil, &TimelinePending{State: r.State, Rounds: r.Rounds, Need: need(r.State), Since: r.Start}
	}
	// Rounds before the first confirmed run belong to it; the record starts at the first round.
	cur := TimelineSegment{State: runs[first].State, Start: runs[0].Start}
	for _, r := range runs[:first+1] {
		if r.State == cur.State {
			cur.Rounds += r.Rounds
		} else {
			cur.Blips += r.Rounds
		}
		cur.Last = r.Last
	}
	segments := []TimelineSegment{}
	var pending *TimelinePending
	for i := first + 1; i < len(runs); i++ {
		r := runs[i]
		switch {
		case r.State == cur.State:
			cur.Rounds += r.Rounds
			cur.Last = r.Last
		case r.Rounds >= need(r.State):
			end := r.Start
			cur.End = &end
			segments = append(segments, cur)
			cur = TimelineSegment{State: r.State, Start: r.Start, Last: r.Last, Rounds: r.Rounds}
		case i == len(runs)-1:
			pending = &TimelinePending{State: r.State, Rounds: r.Rounds, Need: need(r.State), Since: r.Start}
			cur.Last = r.Last
		default:
			cur.Blips += r.Rounds
			cur.Last = r.Last
		}
	}
	return append(segments, cur), pending
}
