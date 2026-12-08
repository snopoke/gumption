package domain_test

import (
	"cmp"
	"fmt"
	"maps"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/quick"
	"time"

	"github.com/snopoke/gumption/internal/domain"
)

// Property tests for the merge rules (docs/design.md → Run lifecycle). The
// generator draws events from small pools of keys, timestamps and event IDs,
// so ties on timestamp, repeated event IDs (also with different content, and
// in another letter case) and out-of-order arrival are common.

// quickConfig fixes the seed so a failure reproduces.
func quickConfig() *quick.Config {
	//nolint:gosec // test-only generator; a fixed seed makes failures reproducible.
	return &quick.Config{MaxCount: 2000, Rand: rand.New(rand.NewSource(20261208))}
}

func quickCheck(prop any) error { return quick.Check(prop, quickConfig()) }

// eventSet is a random list of valid events for a few runs.
type eventSet []domain.Event

var (
	genBase     = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	genEventIDs = []string{
		"0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a01",
		"0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a02",
		"0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a03",
		"0193F0C2-6B1E-7A3C-9F00-5D2B8C4E1A03", // the same ID in upper case
		"0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a04",
		"0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a05",
		"0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a06",
	}
	genOffsets = []*time.Location{time.UTC, time.FixedZone("plus2", 2*3600), time.FixedZone("minus5", -5*3600)}
)

func pick[T any](r *rand.Rand, xs ...T) T { return xs[r.Intn(len(xs))] }

func optional(r *rand.Rand, xs ...string) string {
	if r.Intn(3) == 0 {
		return ""
	}
	return pick(r, xs...)
}

// Generate implements quick.Generator.
func (eventSet) Generate(r *rand.Rand, size int) reflect.Value {
	n := r.Intn(min(size, 12) + 1)
	events := make(eventSet, n)
	for i := range events {
		events[i] = genEvent(r)
	}
	return reflect.ValueOf(events)
}

func genEvent(r *rand.Rand) domain.Event {
	e := domain.Event{
		Version:  domain.ProtocolVersion,
		EventID:  pick(r, genEventIDs...),
		Type:     pick(r, domain.EventTypes()...),
		TS:       genBase.Add(time.Duration(r.Intn(4)) * time.Second).In(pick(r, genOffsets...)),
		TaskID:   pick(r, "t1", "t2"),
		Attempt:  int64(1 + r.Intn(2)),
		TaskName: pick(r, "apps.add", "apps.mul"),
		Queue:    optional(r, "default", "slow"),
		Env:      optional(r, "prod", "staging"),
		WorkerID: optional(r, "w1", "w2"),
	}
	if e.WorkerID == "" && (e.Type == domain.EventStarted || e.Type == domain.EventHeartbeat) {
		e.WorkerID = "w1"
	}
	if r.Intn(2) == 0 {
		e.Tags = map[string]string{"tenant": pick(r, "acme", "globex")}
		if r.Intn(2) == 0 {
			e.Tags["team"] = pick(r, "1", "2")
		}
	}
	if r.Intn(2) == 0 {
		d := int64(r.Intn(3))
		e.DurationMS = &d
	}
	if e.Type == domain.EventFailed || (r.Intn(2) == 0 &&
		(e.Type == domain.EventRetried || e.Type == domain.EventRejected)) {
		e.Error = &domain.ErrorInfo{Type: pick(r, "ValueError", "KeyError"), Message: optional(r, "a", "b")}
		switch r.Intn(3) {
		case 0:
			e.Error.Stack = []domain.Frame{{Filename: "f.py", Lineno: int64(r.Intn(3)), InApp: r.Intn(2) == 0}}
		case 1:
			e.Error.Stack = []domain.Frame{} // means the same as no stack
		}
	}
	return e
}

// runsOf folds an event set and splits it into one run per key.
func runsOf(events []domain.Event) map[domain.RunKey]domain.Run {
	return domain.MergeEvents(events)
}

func mustMerge(t *testing.T, a, b domain.Run) domain.Run {
	t.Helper()
	r, err := domain.Merge(a, b)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	return r
}

// sameKeyRuns merges each set to one run per key and returns, in key order,
// the runs of every key that all sets share: runs[i][j] is set j's run.
func sameKeyRuns(sets ...eventSet) (runs [][]domain.Run) {
	merged := make([]map[domain.RunKey]domain.Run, len(sets))
	for i, s := range sets {
		merged[i] = runsOf(s)
	}
	keys := slices.SortedFunc(maps.Keys(merged[0]), func(a, b domain.RunKey) int {
		return cmp.Or(strings.Compare(a.TaskID, b.TaskID), cmp.Compare(a.Attempt, b.Attempt))
	})
	for _, key := range keys {
		var shared []domain.Run
		for _, m := range merged {
			if r, found := m[key]; found {
				shared = append(shared, r)
			}
		}
		if len(shared) == len(sets) {
			runs = append(runs, shared)
		}
	}
	return runs
}

func TestMergeIsCommutative(t *testing.T) {
	prop := func(x, y eventSet) bool {
		for _, runs := range sameKeyRuns(x, y) {
			if !reflect.DeepEqual(mustMerge(t, runs[0], runs[1]), mustMerge(t, runs[1], runs[0])) {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, quickConfig()); err != nil {
		t.Error(err)
	}
}

func TestMergeIsAssociative(t *testing.T) {
	prop := func(x, y, z eventSet) bool {
		for _, runs := range sameKeyRuns(x, y, z) {
			a, b, c := runs[0], runs[1], runs[2]
			left := mustMerge(t, mustMerge(t, a, b), c)
			right := mustMerge(t, a, mustMerge(t, b, c))
			if !reflect.DeepEqual(left, right) {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, quickConfig()); err != nil {
		t.Error(err)
	}
}

func TestMergeIsIdempotent(t *testing.T) {
	prop := func(x eventSet) bool {
		for _, r := range runsOf(x) {
			if !reflect.DeepEqual(mustMerge(t, r, r), r) {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, quickConfig()); err != nil {
		t.Error(err)
	}
}

// The zero Run is the identity of Merge.
func TestMergeZeroRunIsIdentity(t *testing.T) {
	prop := func(x eventSet) bool {
		for _, r := range runsOf(x) {
			if !reflect.DeepEqual(mustMerge(t, domain.Run{}, r), r) ||
				!reflect.DeepEqual(mustMerge(t, r, domain.Run{}), r) {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, quickConfig()); err != nil {
		t.Error(err)
	}
}

// Shuffling the events and sending some of them again, in any grouping,
// gives the same runs: duplicates collapse.
func TestMergeEventsIgnoresOrderAndDuplicates(t *testing.T) {
	cfg := quickConfig()
	prop := func(x eventSet, seed int64) bool {
		//nolint:gosec // test-only shuffle with a seed drawn from the fixed-seed generator.
		r := rand.New(rand.NewSource(seed))
		y := slices.Clone(x)
		for _, e := range x {
			if r.Intn(2) == 0 {
				y = append(y, e)
			}
		}
		r.Shuffle(len(y), func(i, j int) { y[i], y[j] = y[j], y[i] })
		return reflect.DeepEqual(runsOf(x), runsOf(y))
	}
	if err := quick.Check(prop, cfg); err != nil {
		t.Error(err)
	}
}

// Merging the runs of two halves equals merging all events at once, so
// partial runs merged in any grouping (as the store does) agree.
func TestMergeOfPartsEqualsMergeOfWhole(t *testing.T) {
	prop := func(x, y eventSet) bool {
		whole := runsOf(append(slices.Clone(x), y...))
		parts := runsOf(x)
		for key, r := range runsOf(y) {
			parts[key] = mustMerge(t, parts[key], r)
		}
		return reflect.DeepEqual(whole, parts)
	}
	if err := quick.Check(prop, quickConfig()); err != nil {
		t.Error(err)
	}
}

// The merged run matches the rules stated in docs/design.md, computed
// directly from the events.
func TestMergeEventsFollowsTheRules(t *testing.T) {
	prop := func(x eventSet) bool {
		for key, run := range runsOf(x) {
			if msg := checkRules(run, eventsFor(x, key)); msg != "" {
				t.Logf("run %+v: %s", key, msg)
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, quickConfig()); err != nil {
		t.Error(err)
	}
}

func eventsFor(events []domain.Event, key domain.RunKey) []domain.Event {
	var out []domain.Event
	for _, e := range events {
		if e.TaskID == key.TaskID && e.Attempt == key.Attempt {
			out = append(out, e)
		}
	}
	return out
}

func lifecycleRank(t domain.EventType) int {
	switch t {
	case domain.EventEnqueued:
		return 1
	case domain.EventStarted, domain.EventHeartbeat:
		return 2
	case domain.EventSucceeded, domain.EventFailed, domain.EventRetried,
		domain.EventRevoked, domain.EventRejected:
		return 3
	}
	return 0
}

// checkRules returns what run gets wrong about events, or "".
func checkRules(run domain.Run, events []domain.Event) string {
	var enq, start, fin, beat time.Time
	var winners []domain.Event // events tied for the state
	for _, e := range events {
		ts := e.TS.UTC()
		switch e.Type {
		case domain.EventEnqueued:
			enq = earliestOf(enq, ts)
		case domain.EventStarted:
			start = earliestOf(start, ts)
		case domain.EventHeartbeat:
			beat = latestOf(beat, ts)
		case domain.EventSucceeded, domain.EventFailed, domain.EventRetried,
			domain.EventRevoked, domain.EventRejected:
			fin = latestOf(fin, ts)
		}
		switch c := compareForState(e, winners); {
		case c > 0:
			winners = []domain.Event{e}
		case c == 0:
			winners = append(winners, e)
		}
	}
	got := []time.Time{run.EnqueuedAt, run.StartedAt, run.FinishedAt, run.LastHeartbeatAt}
	want := []time.Time{enq, start, fin, beat}
	if !slices.Equal(got, want) {
		return fmt.Sprintf("times %v, want %v", got, want)
	}
	if !slices.ContainsFunc(winners, func(e domain.Event) bool {
		return domain.RunStateOf(e.Type) == run.State &&
			reflect.DeepEqual(e.DurationMS, run.DurationMS) && errorEqual(e.Error, run.Error)
	}) {
		return fmt.Sprintf("state %s from none of the winning events %v", run.State, winners)
	}
	if run.State.Terminal() != !fin.IsZero() {
		return "a terminal state needs a finished_at and the other way round"
	}
	return checkDescriptors(run, events)
}

// checkDescriptors checks that task name, queue, env and tags come from the
// earliest event that carries them and the worker from the latest one.
func checkDescriptors(run domain.Run, events []domain.Event) string {
	fields := []struct {
		name   string
		got    any
		of     func(domain.Event) any
		latest bool
	}{
		{"task_name", run.TaskName, func(e domain.Event) any { return e.TaskName }, false},
		{"queue", run.Queue, func(e domain.Event) any { return e.Queue }, false},
		{"env", run.Env, func(e domain.Event) any { return e.Env }, false},
		{"tags", run.Tags, func(e domain.Event) any { return e.Tags }, false},
		{"worker_id", run.WorkerID, func(e domain.Event) any { return e.WorkerID }, true},
	}
	for _, f := range fields {
		var best []domain.Event
		for _, e := range events {
			if reflect.ValueOf(f.of(e)).Len() == 0 {
				continue
			}
			c := 1
			if len(best) > 0 {
				c = cmpOrigin(e, best[0])
				if !f.latest {
					c = -c
				}
			}
			switch {
			case c > 0:
				best = []domain.Event{e}
			case c == 0:
				best = append(best, e)
			}
		}
		if len(best) == 0 {
			if reflect.ValueOf(f.got).Len() != 0 {
				return fmt.Sprintf("%s %v, but no event carries one", f.name, f.got)
			}
			continue
		}
		if !slices.ContainsFunc(best, func(e domain.Event) bool { return reflect.DeepEqual(f.of(e), f.got) }) {
			return fmt.Sprintf("%s %v from none of %v", f.name, f.got, best)
		}
	}
	return ""
}

func cmpOrigin(a, b domain.Event) int {
	if c := a.TS.Compare(b.TS); c != 0 {
		return c
	}
	return strings.Compare(strings.ToLower(a.EventID), strings.ToLower(b.EventID))
}

func errorEqual(a, b *domain.ErrorInfo) bool {
	if a != nil && b != nil && len(a.Stack) == 0 && len(b.Stack) == 0 {
		return a.Type == b.Type && a.Message == b.Message && a.Fingerprint == b.Fingerprint
	}
	return reflect.DeepEqual(a, b)
}

// compareForState compares e with the current winners by lifecycle rank,
// then timestamp, then event ID.
func compareForState(e domain.Event, winners []domain.Event) int {
	if len(winners) == 0 {
		return 1
	}
	w := winners[0]
	if c := lifecycleRank(e.Type) - lifecycleRank(w.Type); c != 0 {
		return c
	}
	return cmpOrigin(e, w)
}

func earliestOf(a, b time.Time) time.Time {
	if a.IsZero() || b.Before(a) {
		return b
	}
	return a
}

func latestOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
