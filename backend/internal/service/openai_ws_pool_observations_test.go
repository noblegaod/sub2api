//go:build unit

// Adapted from zuchengchen/sub2api main-czc (5b976b4a2).
package service

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAIWSPoolScope(t *testing.T) {
	require.True(t, CanViewProcessPool(t.Context()))
	require.False(t, CanViewProcessPool(WithObserverScope(t.Context(), []int64{1})))
	require.False(t, CanViewProcessPool(WithSubsiteTenant(t.Context(), &Subsite{ID: 1})))
}

func TestOpenAIWSPoolLatencyBuckets(t *testing.T) {
	var m openAIWSPoolObservations
	empty := m.snapshot()
	require.Zero(t, empty.Foreground.Delivered)
	require.Zero(t, empty.Fill.Pending)
	for _, d := range []time.Duration{-1, 0, 1, time.Millisecond, time.Millisecond + 1, 60 * time.Second, 60*time.Second + 1} {
		m.dial(false, true, d)
	}
	m.dial(false, false, time.Second)
	m.dial(true, true, time.Second)
	m.dial(true, false, time.Second)
	h := m.snapshot().LatencyMS
	got := h.ForegroundDialSuccess
	require.EqualValues(t, 6, got.Count)
	require.EqualValues(t, 1, got.Buckets[0])
	require.EqualValues(t, 2, got.Buckets[1])
	require.EqualValues(t, 1, got.Buckets[2])
	require.EqualValues(t, 1, got.Buckets[len(got.BoundsMS)-1])
	require.EqualValues(t, 1, got.Buckets[len(got.BoundsMS)])
	for i, b := range got.BoundsMS[1:] {
		require.Greater(t, b, got.BoundsMS[i])
	}
	for _, other := range []OpenAIWSPoolHistogramSnapshot{h.ForegroundDialFailure, h.BackgroundDialSuccess, h.BackgroundDialFailure} {
		require.EqualValues(t, 1, other.Count)
	}
	got.Buckets[0] = 999
	require.EqualValues(t, 1, m.snapshot().LatencyMS.ForegroundDialSuccess.Buckets[0])
}

type observedWSWrite struct {
	openAIWSFakeConn
	started chan struct{}
	result  chan error
}

func (w *observedWSWrite) WriteJSON(context.Context, any) error {
	close(w.started)
	return <-w.result
}

func TestOpenAIWSPoolFillCloseWithWriteInFlight(t *testing.T) {
	for _, outcome := range []error{nil, context.Canceled, errors.New("failed")} {
		var m openAIWSPoolObservations
		w := &observedWSWrite{started: make(chan struct{}), result: make(chan error, 1)}
		conn := newOpenAIWSConn("fixture", 1, w, nil)
		conn.observeFillAdmission(&m)
		require.True(t, conn.tryAcquire())
		l := &openAIWSConnLease{conn: conn}
		done := make(chan error, 1)
		go func() { done <- l.WriteJSONWithContextTimeout(t.Context(), map[string]any{}, time.Second) }()
		<-w.started
		conn.close()
		require.EqualValues(t, 1, m.snapshot().Fill.Pending)
		w.result <- outcome
		require.ErrorIs(t, <-done, outcome)
		conn.abort()
		l.Release()
		s := m.snapshot().Fill
		require.Zero(t, s.Pending)
		require.EqualValues(t, 1, s.Used+s.UnusedClosed)
		require.Equal(t, outcome == nil, s.Used == 1)
	}
}

func TestOpenAIWSPoolObservationConcurrentSnapshots(t *testing.T) {
	var m openAIWSPoolObservations
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range 8 {
		wg.Go(func() {
			<-start
			for range 100 {
				c := newOpenAIWSConn("synthetic", 1, &openAIWSFakeConn{}, nil)
				if i == 1 {
					c.abort()
				}
				c.observeFillAdmission(&m)
				l := &openAIWSConnLease{conn: c, reused: i%2 == 0}
				if i%2 == 0 {
					if err := l.WriteJSONWithContextTimeout(t.Context(), map[string]any{}, time.Second); err != nil {
						t.Error(err)
					}
				}
				c.close()
				m.checkout(l, nil, time.Duration(i)*time.Millisecond)
			}
		})
	}
	close(start)
	for range 1000 {
		s := m.snapshot()
		require.LessOrEqual(t, s.Foreground.Reused, s.Foreground.Delivered)
		require.LessOrEqual(t, s.Fill.Pending, s.Fill.Admitted)
		require.Equal(t, s.Fill.Admitted, s.Fill.Pending+s.Fill.Used+s.Fill.UnusedClosed)
	}
	wg.Wait()
	s := m.snapshot()
	require.EqualValues(t, 400, s.Fill.Used)
	require.EqualValues(t, 400, s.Fill.UnusedClosed)
	require.Zero(t, s.Fill.Pending)
	require.EqualValues(t, 800, s.Foreground.Delivered)
	require.EqualValues(t, 400, s.Foreground.Reused)
	require.EqualValues(t, 100, s.LatencyMS.ForegroundQueue.Buckets[0])
}

func TestOpenAIWSPoolPrewarmAndAcquisitionCounts(t *testing.T) {
	var metrics openAIWSPoolObservations
	c := newOpenAIWSConn("fixture", 1, &openAIWSFakeConn{}, nil)
	c.observeFillAdmission(&metrics)
	defer c.close()
	for _, warmup := range []any{map[string]any{"generate": false}, json.RawMessage(`{"type":"response.create","generate":false,"input":[]}`)} {
		require.NoError(t, c.writeJSON(warmup, t.Context()))
	}
	require.EqualValues(t, 1, metrics.snapshot().Fill.Pending)
	for range 2 {
		require.NoError(t, c.writeJSON(json.RawMessage(`{"type":"response.create","input":"hello"}`), t.Context()))
	}
	metrics.checkout(&openAIWSConnLease{conn: c, reused: true}, nil, time.Millisecond)
	metrics.checkout(nil, context.DeadlineExceeded, time.Second)
	metrics.checkout(nil, errors.New("busy"), time.Second)
	snap := metrics.snapshot()
	require.EqualValues(t, 1, snap.Fill.Used)
	require.Zero(t, snap.Fill.Pending)
	require.EqualValues(t, 1, snap.Foreground.Reused)
	require.EqualValues(t, 1, snap.Foreground.Delivered)
	require.EqualValues(t, 1, snap.Foreground.Canceled)
	require.EqualValues(t, 1, snap.Foreground.Failed)
}
