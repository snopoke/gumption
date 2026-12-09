package sim

import (
	"testing"
	"time"

	"github.com/snopoke/gumption/internal/domain"
)

// TestHeartbeatsAreQueuedLazily: a week-long task with a heartbeat every
// second and many retries sends millions of heartbeats, but the generator
// holds one pending heartbeat per attempt, not all of them, and one
// attempt per run: about 6 runs × 3 queued events, instead of
// 6 × 101 × 604,800 heartbeats.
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
	if heartbeats < 990_000 || maxPending > 50 {
		t.Fatalf("%d heartbeats with up to %d pending events, want mostly heartbeats and a small queue", heartbeats, maxPending)
	}
}

// TestRetriesAreQueuedLazily: a run that fails and retries 100 times holds
// one attempt's events at a time, so pending events stay at a few per run
// in flight, however many attempts the runs make.
func TestRetriesAreQueuedLazily(t *testing.T) {
	p := Profile{Workers: 4, TaskTypes: []TaskType{{
		Name: "app.tasks.flaky", Weight: 1,
		Duration:    Distribution{MedianMS: 10, P95MS: 20},
		Wait:        Distribution{MedianMS: 1, P95MS: 2},
		FailureRate: 1, RetryRate: 1, MaxRetries: maxRetries,
	}}}
	const rate, window = 100, 10
	g, err := New(p, Options{Start: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Duration: window * time.Second, Rate: rate, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	events, maxPending := 0, 0
	for _, ok := g.Next(); ok; _, ok = g.Next() {
		events++
		maxPending = max(maxPending, g.pending.Len())
	}
	// Every run makes 101 attempts of 3 events; runs stay in flight for
	// hours of backoff, so all ~1,000 runs overlap. Eagerly, ~300,000
	// events would be pending at once.
	if events < 250_000 || maxPending > 3*2*rate*window {
		t.Fatalf("%d events with up to %d pending, want about 300,000 with at most %d pending", events, maxPending, 3*2*rate*window)
	}
}
