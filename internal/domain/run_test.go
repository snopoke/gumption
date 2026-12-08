package domain_test

import (
	"errors"
	"reflect"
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
