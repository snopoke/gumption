package sim

import (
	"testing"
	"time"

	"github.com/snopoke/gumption/internal/domain"
)

// TestHeartbeatsAreQueuedLazily: a week-long task with a heartbeat every
// second and many retries sends millions of heartbeats, but the generator
// holds one pending heartbeat per attempt, not all of them. What stays
// pending is bounded by the attempts of the runs in flight: here about 6
// runs × 101 attempts × 4 queued events (enqueued, started, first
// heartbeat, end), instead of 6 × 101 × 604,800 heartbeats.
func TestHeartbeatsAreQueuedLazily(t *testing.T) {
	p := Profile{Workers: 1, Heartbeat: 1000, TaskTypes: []TaskType{{
		Name: "app.tasks.week", Weight: 1,
		Duration:    Distribution{MedianMS: maxMillis, P95MS: maxMillis},
		Wait:        Distribution{MedianMS: 1, P95MS: 1},
		FailureRate: 1, RetryRate: 1, MaxRetries: maxRetries,
	}}}
	g, err := New(p, Options{Start: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Duration: 3 * time.Second, Rate: 2, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	var prev time.Time
	heartbeats, maxPending := 0, 0
	for range 1_000_000 {
		ev, ok := g.Next()
		if !ok {
			t.Fatal("ran out of events within the first week")
		}
		if ev.TS.Before(prev) {
			t.Fatal("events out of order")
		}
		prev = ev.TS
		if ev.Type == domain.EventHeartbeat {
			heartbeats++
		}
		maxPending = max(maxPending, g.pending.Len())
	}
	if heartbeats < 990_000 || maxPending > 6*(maxRetries+1)*4*2 {
		t.Fatalf("%d heartbeats with up to %d pending events, want mostly heartbeats and a small queue", heartbeats, maxPending)
	}
}
