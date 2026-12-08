package domain_test

import (
	"errors"
	"maps"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/snopoke/gumption/internal/domain"
)

func at(sec int) time.Time { return time.Date(2026, 12, 8, 10, 0, sec, 0, time.UTC) }

func ev(id string, typ domain.EventType, sec int) domain.Event {
	e := domain.Event{
		Version:  domain.ProtocolVersion,
		EventID:  "0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a" + id,
		Type:     typ,
		TS:       at(sec),
		TaskID:   "t1",
		Attempt:  1,
		TaskName: "apps.add",
	}
	switch typ {
	case domain.EventStarted, domain.EventHeartbeat:
		e.WorkerID = "w-" + id
	case domain.EventFailed:
		e.Error = &domain.ErrorInfo{Type: "ValueError"}
	case domain.EventEnqueued, domain.EventSucceeded, domain.EventRetried,
		domain.EventRevoked, domain.EventRejected:
	}
	return e
}

func mergeOne(t *testing.T, events ...domain.Event) domain.Run {
	t.Helper()
	for _, e := range events {
		if err := domain.Validate(e); err != nil {
			t.Fatalf("test event %s invalid: %v", e.EventID, err)
		}
	}
	runs := domain.MergeEvents(events)
	if len(runs) != 1 {
		t.Fatalf("got %d runs, want 1", len(runs))
	}
	return runs[domain.RunKey{TaskID: "t1", Attempt: 1}]
}

func TestMergeScenarios(t *testing.T) {
	cases := []struct {
		name   string
		events []domain.Event
		state  domain.RunState
		check  func(*testing.T, domain.Run)
	}{
		{"enqueued only", []domain.Event{ev("01", domain.EventEnqueued, 0)}, domain.RunEnqueued, nil},
		{"started before its enqueue arrives", []domain.Event{
			ev("02", domain.EventStarted, 5), ev("01", domain.EventEnqueued, 1),
		}, domain.RunStarted, func(t *testing.T, r domain.Run) {
			if !r.EnqueuedAt.Equal(at(1)) || !r.StartedAt.Equal(at(5)) || !r.FinishedAt.IsZero() {
				t.Errorf("times %v %v %v", r.EnqueuedAt, r.StartedAt, r.FinishedAt)
			}
		}},
		{"terminal outranks a later heartbeat", []domain.Event{
			ev("03", domain.EventSucceeded, 5), ev("04", domain.EventHeartbeat, 9),
		}, domain.RunSucceeded, func(t *testing.T, r domain.Run) {
			if !r.FinishedAt.Equal(at(5)) || !r.LastHeartbeatAt.Equal(at(9)) || r.WorkerID != "w-04" {
				t.Errorf("finished %v, heartbeat %v, worker %q", r.FinishedAt, r.LastHeartbeatAt, r.WorkerID)
			}
		}},
		{"a heartbeat alone means started", []domain.Event{ev("04", domain.EventHeartbeat, 3)}, domain.RunStarted,
			func(t *testing.T, r domain.Run) {
				if !r.StartedAt.IsZero() {
					t.Errorf("started_at %v set by a heartbeat", r.StartedAt)
				}
			}},
		{"equal ranks go to the later event", []domain.Event{
			ev("06", domain.EventFailed, 7), ev("05", domain.EventRevoked, 4),
		}, domain.RunFailed, func(t *testing.T, r domain.Run) {
			if r.Error == nil || r.Error.Type != "ValueError" || !r.FinishedAt.Equal(at(7)) {
				t.Errorf("error %+v, finished %v", r.Error, r.FinishedAt)
			}
		}},
		{"equal timestamps go to the greater event ID", []domain.Event{
			ev("08", domain.EventRevoked, 4), ev("07", domain.EventFailed, 4),
		}, domain.RunRevoked, func(t *testing.T, r domain.Run) {
			if r.Error != nil {
				t.Errorf("error %+v carried over from the losing event", r.Error)
			}
		}},
		{"earliest enqueue and start win", []domain.Event{
			ev("09", domain.EventEnqueued, 3), ev("10", domain.EventEnqueued, 1),
			ev("11", domain.EventStarted, 6), ev("12", domain.EventStarted, 5),
		}, domain.RunStarted, func(t *testing.T, r domain.Run) {
			if !r.EnqueuedAt.Equal(at(1)) || !r.StartedAt.Equal(at(5)) || r.WorkerID != "w-11" {
				t.Errorf("enqueued %v, started %v, worker %q", r.EnqueuedAt, r.StartedAt, r.WorkerID)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := mergeOne(t, c.events...)
			if r.State != c.state {
				t.Errorf("state %q, want %q", r.State, c.state)
			}
			if c.check != nil {
				c.check(t, r)
			}
		})
	}
}

// A duplicate (same event ID, here also in upper case and another offset)
// changes nothing.
func TestMergeDuplicateCollapses(t *testing.T) {
	e := ev("0a", domain.EventSucceeded, 2)
	e.DurationMS = ptr(int64(40))
	dup := e
	dup.EventID = strings.ToUpper(e.EventID)
	dup.TS = e.TS.In(time.FixedZone("plus2", 2*3600))
	one := mergeOne(t, e)
	if got := mergeOne(t, e, dup, e); !reflect.DeepEqual(got, one) {
		t.Errorf("with duplicates %+v, want %+v", got, one)
	}
}

// stale and lost are derived: no event type maps to them, the wire format
// rejects them as event types, and no merge produces them.
func TestDerivedStatesAreNotSettableByEvents(t *testing.T) {
	for _, s := range []domain.RunState{domain.RunStale, domain.RunLost} {
		if !s.Derived() || s.Terminal() {
			t.Errorf("%s: Derived %v, Terminal %v", s, s.Derived(), s.Terminal())
		}
		if domain.EventType(s).Valid() {
			t.Errorf("%q is a valid event type", s)
		}
		line := `{"v":1,"event_id":"0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a77","type":"` + string(s) +
			`","ts":"2026-12-08T10:00:00Z","task_id":"t1","attempt":1,"task_name":"a"}`
		var verr *domain.ValidationError
		if _, err := domain.ParseEvent([]byte(line)); !errors.As(err, &verr) || verr.Field != "type" {
			t.Errorf("ParseEvent with type %q: %v, want a type error", s, err)
		}
	}
	for _, typ := range domain.EventTypes() {
		if s := domain.RunStateOf(typ); s == "" || s.Derived() {
			t.Errorf("RunStateOf(%s) = %q", typ, s)
		}
	}
	if s := domain.RunStateOf("stale"); s != "" {
		t.Errorf("RunStateOf(stale) = %q, want empty", s)
	}
}

func TestDerivedStatesNeverMerged(t *testing.T) {
	prop := func(x eventSet) bool {
		for _, r := range runsOf(x) {
			if r.State.Derived() || r.State == "" {
				return false
			}
		}
		return true
	}
	if err := quickCheck(prop); err != nil {
		t.Error(err)
	}
}

func TestRunStateTerminal(t *testing.T) {
	want := map[domain.RunState]bool{
		domain.RunEnqueued: false, domain.RunStarted: false, domain.RunSucceeded: true,
		domain.RunFailed: true, domain.RunRetried: true, domain.RunRevoked: true,
		domain.RunRejected: true, domain.RunStale: false, domain.RunLost: false, "": false,
	}
	for s, terminal := range want {
		if s.Terminal() != terminal {
			t.Errorf("%q.Terminal() = %v", s, !terminal)
		}
	}
}

func TestMergeRejectsDifferentRuns(t *testing.T) {
	a := domain.RunFromEvent(ev("01", domain.EventEnqueued, 0))
	other := ev("02", domain.EventEnqueued, 0)
	other.Attempt = 2
	if _, err := domain.Merge(a, domain.RunFromEvent(other)); !errors.Is(err, domain.ErrRunMismatch) {
		t.Errorf("Merge of attempts 1 and 2: %v, want ErrRunMismatch", err)
	}
}

// RunFromEvent copies what it keeps, so changing the event later does not
// change the run.
func TestRunFromEventCopies(t *testing.T) {
	e := ev("01", domain.EventFailed, 0)
	e.Tags = map[string]string{"tenant": "acme"}
	e.DurationMS = ptr(int64(5))
	e.Error.Stack = []domain.Frame{{Filename: "a.py"}}
	r := domain.RunFromEvent(e)
	e.Tags["tenant"], *e.DurationMS, e.Error.Type, e.Error.Stack[0].Filename = "x", 6, "X", "x.py"
	if r.Tags["tenant"] != "acme" || *r.DurationMS != 5 || r.Error.Type != "ValueError" ||
		r.Error.Stack[0].Filename != "a.py" {
		t.Errorf("run changed with its event: %+v %+v", r, r.Error)
	}
}

// reusedIDPair is two failed events that share event ID and timestamp and
// differ in exactly one other field, the case where Merge must order by
// value.
type reusedIDPair [2]domain.Event

// fieldFlips each change one field of an event built by Generate.
var fieldFlips = []func(*domain.Event){
	func(e *domain.Event) { e.TaskName += "x" },
	func(e *domain.Event) { e.Queue += "x" },
	func(e *domain.Event) { e.Env += "x" },
	func(e *domain.Event) { e.WorkerID += "x" },
	func(e *domain.Event) { e.Tags["tenant"] += "x" },
	func(e *domain.Event) { e.Tags["team"] = "1" },
	func(e *domain.Event) { delete(e.Tags, "tenant"); e.Tags["zone"] = "a" },
	func(e *domain.Event) { *e.DurationMS++ },
	func(e *domain.Event) { e.DurationMS = nil },
	func(e *domain.Event) { e.Error.Type += "x" },
	func(e *domain.Event) { e.Error.Message += "x" },
	func(e *domain.Event) { e.Error.Fingerprint += "x" },
	func(e *domain.Event) { e.Error.Stack = append(e.Error.Stack, domain.Frame{}) },
	func(e *domain.Event) { e.Error.Stack[0].Filename += "x" },
	func(e *domain.Event) { e.Error.Stack[0].Function += "x" },
	func(e *domain.Event) { e.Error.Stack[0].Module += "x" },
	func(e *domain.Event) { e.Error.Stack[0].Lineno++ },
	func(e *domain.Event) { e.Error.Stack[0].ContextLine += "x" },
	func(e *domain.Event) { e.Error.Stack[0].InApp = !e.Error.Stack[0].InApp },
}

// Generate implements quick.Generator.
func (reusedIDPair) Generate(r *rand.Rand, _ int) reflect.Value {
	a := ev("01", domain.EventFailed, 0)
	a.Queue, a.Env, a.WorkerID = pick(r, "q", "r"), pick(r, "prod", "dev"), pick(r, "w1", "w2")
	a.Tags = map[string]string{"tenant": pick(r, "acme", "globex")}
	a.DurationMS = ptr(int64(r.Intn(2)))
	a.Error = &domain.ErrorInfo{
		Type: pick(r, "E", "F"), Message: pick(r, "", "a"), Fingerprint: pick(r, "", "fp"),
		Stack: []domain.Frame{{
			Filename: pick(r, "", "a.py"), Function: pick(r, "", "f"), Module: pick(r, "", "m"),
			Lineno: int64(r.Intn(2)), ContextLine: pick(r, "", "x = 1"), InApp: r.Intn(2) == 0,
		}},
	}
	b := a
	b.Tags = maps.Clone(a.Tags)
	b.DurationMS = ptr(*a.DurationMS)
	info := *a.Error
	info.Stack = slices.Clone(a.Error.Stack)
	b.Error = &info
	pick(r, fieldFlips...)(&b)
	return reflect.ValueOf(reusedIDPair{a, b})
}

// A reused event ID with different content still merges the same way in
// either order, whichever field differs.
func TestMergeOrdersReusedIDsByContent(t *testing.T) {
	prop := func(p reusedIDPair) bool {
		a, b := domain.RunFromEvent(p[0]), domain.RunFromEvent(p[1])
		return reflect.DeepEqual(mustMerge(t, a, b), mustMerge(t, b, a))
	}
	if err := quickCheck(prop); err != nil {
		t.Error(err)
	}
}

// On a reused event ID with the same timestamp, the greater value wins
// (docs/concepts/runs-and-merge-rules.md → Duplicates).
func TestMergeTieGoesToGreaterValue(t *testing.T) {
	a := ev("01", domain.EventFailed, 0)
	a.Queue, a.Tags, a.Error = "a", map[string]string{"tenant": "a"}, &domain.ErrorInfo{Type: "E", Message: "a"}
	b := a
	b.Queue, b.Tags, b.Error = "b", map[string]string{"tenant": "b"}, &domain.ErrorInfo{Type: "E", Message: "b"}
	c := ev("01", domain.EventRevoked, 0) // same rank, ID and ts: "revoked" > "failed"
	for _, events := range [][]domain.Event{{a, b, c}, {c, b, a}} {
		r := mergeOne(t, events...)
		if r.Queue != "b" || r.Tags["tenant"] != "b" || r.State != domain.RunRevoked || r.Error != nil {
			t.Errorf("queue %q, tags %v, state %q, error %+v; want the greater values", r.Queue, r.Tags, r.State, r.Error)
		}
	}
	r := mergeOne(t, b, a)
	if r.Error == nil || r.Error.Message != "b" {
		t.Errorf("error %+v, want message b", r.Error)
	}
}
