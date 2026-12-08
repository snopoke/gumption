package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/snopoke/gumption/internal/domain"
)

func validEvent() domain.Event {
	return domain.Event{
		Version:  domain.ProtocolVersion,
		EventID:  "0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a77",
		Type:     domain.EventSucceeded,
		TS:       time.Date(2026, 11, 25, 18, 4, 11, 0, time.UTC),
		TaskID:   "t1",
		Attempt:  1,
		TaskName: "apps.tasks.add",
	}
}

func ptr[T any](v T) *T { return &v }

// Validate holds events built in Go to the rules the wire format enforces.
func TestValidate(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*domain.Event)
		field  string // "" means valid
	}{
		{"valid", func(*domain.Event) {}, ""},
		{"version 0", func(e *domain.Event) { e.Version = 0 }, "v"},
		{"bad event id", func(e *domain.Event) { e.EventID = "x" }, "event_id"},
		{"unknown type", func(e *domain.Event) { e.Type = "done" }, "type"},
		{"zero ts", func(e *domain.Event) { e.TS = time.Time{} }, "ts"},
		{"ts year 10000", func(e *domain.Event) { e.TS = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) }, "ts"},
		{"no task id", func(e *domain.Event) { e.TaskID = "" }, "task_id"},
		{"attempt 0", func(e *domain.Event) { e.Attempt = 0 }, "attempt"},
		{"attempt max", func(e *domain.Event) { e.Attempt = domain.MaxAttempt }, ""},
		{"attempt over max", func(e *domain.Event) { e.Attempt = domain.MaxAttempt + 1 }, "attempt"},
		{"no task name", func(e *domain.Event) { e.TaskName = "" }, "task_name"},
		{"long queue", func(e *domain.Event) { e.Queue = strings.Repeat("q", 256) }, "queue"},
		{"negative duration", func(e *domain.Event) { e.DurationMS = ptr(int64(-1)) }, "duration_ms"},
		{"duration over max", func(e *domain.Event) { e.DurationMS = ptr(int64(domain.MaxDurationMS + 1)) }, "duration_ms"},
		{"started without worker", func(e *domain.Event) { e.Type = domain.EventStarted }, "worker_id"},
		{"failed without error", func(e *domain.Event) { e.Type = domain.EventFailed }, "error"},
		{"error on succeeded", func(e *domain.Event) { e.Error = &domain.ErrorInfo{Type: "E"} }, "error"},
		{"error without type", func(e *domain.Event) {
			e.Type, e.Error = domain.EventFailed, &domain.ErrorInfo{}
		}, "error.type"},
		{"frame lineno negative", func(e *domain.Event) {
			e.Type, e.Error = domain.EventRetried, &domain.ErrorInfo{Type: "E", Stack: []domain.Frame{{Lineno: -1}}}
		}, "error.stack[0].lineno"},
		{"frame module too long", func(e *domain.Event) {
			e.Type = domain.EventRejected
			e.Error = &domain.ErrorInfo{Type: "E", Stack: []domain.Frame{{}, {Module: strings.Repeat("m", 257)}}}
		}, "error.stack[1].module"},
		{"fingerprint too long", func(e *domain.Event) {
			e.Type, e.Error = domain.EventFailed, &domain.ErrorInfo{Type: "E", Fingerprint: strings.Repeat("f", 129)}
		}, "error.fingerprint"},
		{"tag value too long", func(e *domain.Event) {
			e.Tags = map[string]string{"a": "", "b": strings.Repeat("v", 201)}
		}, "tags.b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := validEvent()
			c.mutate(&e)
			err := domain.Validate(e)
			if c.field == "" {
				if err != nil {
					t.Fatalf("rejected: %v", err)
				}
				return
			}
			var verr *domain.ValidationError
			if !errors.As(err, &verr) || verr.Field != c.field {
				t.Fatalf("got %v, want an error on %q", err, c.field)
			}
		})
	}
}

func TestEventTypes(t *testing.T) {
	types := domain.EventTypes()
	if len(types) != 8 {
		t.Fatalf("%d event types, want 8", len(types))
	}
	for _, typ := range types {
		if !typ.Valid() {
			t.Errorf("%q not valid", typ)
		}
	}
	if domain.EventType("completed").Valid() {
		t.Error("unknown type is valid")
	}
}

func TestValidationErrorMessage(t *testing.T) {
	if got := (&domain.ValidationError{Field: "ts", Reason: "bad"}).Error(); got != "ts: bad" {
		t.Errorf("got %q", got)
	}
	if got := (&domain.ValidationError{Reason: "bad"}).Error(); got != "event: bad" {
		t.Errorf("got %q", got)
	}
}

// Integer fields accept every JSON spelling of an integer, as JSON Schema
// does, and reject the rest without big-number arithmetic.
func TestParseEventIntegerSpellings(t *testing.T) {
	cases := map[string]string{
		"1": "", "1.0": "", "10e-1": "", "0.1e1": "", "100E-2": "", "1e+0": "", "1.000": "",
		"0": "attempt", "-0.0": "attempt", "1.5": "attempt", "15e-1": "attempt", "-1": "attempt",
		"1e-99999999999999999999": "attempt", "1e99999999999999999999": "attempt",
		"9223372036854775808": "attempt", "92233720368547758070e-1": "attempt", "1e19": "attempt",
		"1e9223372036854775807": "attempt", "-1e9223372036854775807": "attempt",
		"12e9223372036854775806": "attempt", "10e9223372036854775807": "attempt",
		"0e99999999999999999999": "attempt", "0e9223372036854775807": "attempt",
		"10e-9223372036854775808": "attempt", "1e1099511627776": "attempt",
		"1e-1000000": "attempt", "1e-1000001": "attempt", "1e1000001": "attempt",
		"1" + strings.Repeat("0", 1000001) + "e-1000001": "attempt",
		"1." + strings.Repeat("0", 1000001):              "attempt",
		"1" + strings.Repeat("0", 1000000) + "e-1000000": "",
		"1." + strings.Repeat("0", 1000000):              "",
	}
	for num, field := range cases {
		name := num
		if len(name) > 40 {
			name = name[:20] + "..." + name[len(name)-20:]
		}
		t.Run(name, func(t *testing.T) {
			line := `{"v":1,"event_id":"0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a77","type":"enqueued",` +
				`"ts":"2026-11-25T18:04:11Z","task_id":"t","task_name":"n","attempt":` + num + `}`
			_, err := domain.ParseEvent([]byte(line))
			var verr *domain.ValidationError
			switch {
			case field == "" && err != nil:
				t.Fatalf("rejected: %v", err)
			case field != "" && (!errors.As(err, &verr) || verr.Field != field):
				t.Fatalf("got %v, want an error on %q", err, field)
			}
		})
	}
}

// A rejected tag key is quoted in the reason only up to the key length
// limit, and ParseEvent rejects an over-long key before decoding its value,
// so neither the field path nor the reason carries the whole key.
func TestTagKeyErrorIsBounded(t *testing.T) {
	key := strings.Repeat("k", 100_000)
	e := validEvent()
	e.Tags = map[string]string{key: "v"}
	err := domain.Validate(e)
	var verr *domain.ValidationError
	if !errors.As(err, &verr) || verr.Field != "tags" || len(verr.Reason) > 2*domain.MaxTagKeyLength+64 {
		t.Fatalf("Validate: got %.200v", err)
	}
	line := `{"v":1,"event_id":"0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a77","type":"enqueued",` +
		`"ts":"2026-11-25T18:04:11Z","task_id":"t","task_name":"n","attempt":1,"tags":{"` + key + `":1}}`
	_, err = domain.ParseEvent([]byte(line))
	if !errors.As(err, &verr) || verr.Field != "tags" || len(verr.Reason) > 2*domain.MaxTagKeyLength+64 {
		t.Fatalf("ParseEvent: got %.200v", err)
	}
}
