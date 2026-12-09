package sim_test

import (
	"bytes"
	"context"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/snopoke/gumption/cmd/gumption/sim"
	"github.com/snopoke/gumption/internal/domain"
)

var testStart = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// generate returns every event of a simulation, in output order.
func generate(t *testing.T, p sim.Profile, o sim.Options) []domain.Event {
	t.Helper()
	g, err := sim.New(p, o)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var events []domain.Event
	for ev, ok := g.Next(); ok; ev, ok = g.Next() {
		events = append(events, ev)
	}
	return events
}

// ndjson returns the NDJSON a simulation writes.
func ndjson(t *testing.T, p sim.Profile, o sim.Options) []byte {
	t.Helper()
	g, err := sim.New(p, o)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var buf bytes.Buffer
	if _, err := sim.Stream(context.Background(), g, sim.NewWriterSink(&buf), nil); err != nil {
		t.Fatalf("Stream: %v", err)
	}
	return buf.Bytes()
}

func TestSameSeedSameOutput(t *testing.T) {
	o := sim.Options{Start: testStart, Duration: 10 * time.Second, Rate: 50, Seed: 99}
	a := ndjson(t, sim.DefaultProfile(), o)
	b := ndjson(t, sim.DefaultProfile(), o)
	if !bytes.Equal(a, b) {
		t.Fatal("two runs with the same seed wrote different output")
	}
	o.Seed = 100
	if c := ndjson(t, sim.DefaultProfile(), o); bytes.Equal(a, c) {
		t.Fatal("a different seed wrote the same output")
	}
}

// TestDefaultWorkloadIsRealistic checks every clause of the feature: several
// task types, queues and tenants, failures, retries, revocations,
// rejections, heartbeats and slow outliers, all in timestamp order, every
// event valid and every run finished.
func TestDefaultWorkloadIsRealistic(t *testing.T) {
	events := generate(t, sim.DefaultProfile(), sim.Options{Start: testStart, Duration: 2 * time.Minute, Rate: 100, Seed: 7})
	seen := map[string]map[string]bool{"type": {}, "task": {}, "queue": {}, "tenant": {}, "id": {}}
	for i, ev := range events {
		if err := domain.Validate(ev); err != nil {
			t.Fatalf("event %d is invalid: %v", i, err)
		}
		if i > 0 && ev.TS.Before(events[i-1].TS) {
			t.Fatalf("event %d is earlier than event %d", i, i-1)
		}
		if ev.TS.Before(testStart) {
			t.Fatalf("event %d is before the start", i)
		}
		if seen["id"][ev.EventID] {
			t.Fatalf("event ID %s repeats", ev.EventID)
		}
		seen["id"][ev.EventID] = true
		seen["type"][string(ev.Type)] = true
		seen["task"][ev.TaskName] = true
		seen["queue"][ev.Queue] = true
		seen["tenant"][ev.Tags["tenant"]] = true
	}
	for _, typ := range domain.EventTypes() {
		if !seen["type"][string(typ)] {
			t.Errorf("no %s event", typ)
		}
	}
	for key, atLeast := range map[string]int{"task": 6, "queue": 3, "tenant": 5} {
		if len(seen[key]) < atLeast {
			t.Errorf("%d distinct %s values, want at least %d", len(seen[key]), key, atLeast)
		}
	}
	runs := domain.MergeEvents(events)
	for key, run := range runs {
		if !run.State.Terminal() && run.State != domain.RunRetried {
			t.Fatalf("run %v ends in state %s", key, run.State)
		}
	}
	if !hasSlowOutlier(events) {
		t.Error("no run took more than 5 times its task type's p95")
	}
}

func hasSlowOutlier(events []domain.Event) bool {
	p95 := make(map[string]float64)
	for _, tt := range sim.DefaultProfile().TaskTypes {
		p95[tt.Name] = float64(tt.Duration.P95MS)
	}
	for _, ev := range events {
		if ev.DurationMS != nil && float64(*ev.DurationMS) > 5*p95[ev.TaskName] {
			return true
		}
	}
	return false
}

func TestRetriesKeepTheTaskIDAndCountAttempts(t *testing.T) {
	p := oneTaskProfile()
	p.TaskTypes[0].FailureRate, p.TaskTypes[0].RetryRate, p.TaskTypes[0].MaxRetries = 1, 1, 2
	events := generate(t, p, sim.Options{Start: testStart, Duration: 5 * time.Second, Rate: 10, Seed: 3})
	byTask := make(map[string][]domain.EventType)
	for _, ev := range events {
		byTask[ev.TaskID] = append(byTask[ev.TaskID], ev.Type)
		if ev.Type == domain.EventFailed && ev.Attempt != 3 {
			t.Errorf("failed on attempt %d, want 3 (two retries)", ev.Attempt)
		}
	}
	want := []domain.EventType{
		domain.EventEnqueued, domain.EventStarted, domain.EventRetried,
		domain.EventEnqueued, domain.EventStarted, domain.EventRetried,
		domain.EventEnqueued, domain.EventStarted, domain.EventFailed,
	}
	if len(byTask) == 0 {
		t.Fatal("no runs")
	}
	for id, got := range byTask {
		if !slices.Equal(got, want) {
			t.Fatalf("task %s: events %v, want %v", id, got, want)
		}
	}
}

func TestFailureRateAndErrors(t *testing.T) {
	p := oneTaskProfile()
	p.TaskTypes[0].FailureRate = 0.25
	p.TaskTypes[0].Errors = []sim.ErrorKind{{Type: "httpx.ReadTimeout", Message: "timed out"}}
	events := generate(t, p, sim.Options{Start: testStart, Duration: time.Minute, Rate: 100, Seed: 11})
	var failed, done int
	for _, ev := range events {
		if ev.Type == domain.EventSucceeded {
			done++
		}
		if ev.Type == domain.EventFailed {
			failed++
			if ev.Error == nil || ev.Error.Type != "httpx.ReadTimeout" || len(ev.Error.Stack) == 0 {
				t.Fatalf("failed event carries error %+v", ev.Error)
			}
			if top := ev.Error.Stack[len(ev.Error.Stack)-1]; !top.InApp || top.Function != "work" {
				t.Fatalf("innermost frame %+v, want the in-app task function", top)
			}
			done++
		}
	}
	if rate := float64(failed) / float64(done); math.Abs(rate-0.25) > 0.03 {
		t.Errorf("failure rate %.3f over %d runs, want 0.25 ± 0.03", rate, done)
	}
}

func TestDurationDistribution(t *testing.T) {
	p := oneTaskProfile()
	p.TaskTypes[0].Duration = sim.Distribution{MedianMS: 200, P95MS: 1000}
	events := generate(t, p, sim.Options{Start: testStart, Duration: time.Minute, Rate: 200, Seed: 5})
	var ms []float64
	for _, ev := range events {
		if ev.DurationMS != nil {
			ms = append(ms, float64(*ev.DurationMS))
		}
	}
	slices.Sort(ms)
	median, p95 := ms[len(ms)/2], ms[len(ms)*95/100]
	if math.Abs(median-200)/200 > 0.1 || math.Abs(p95-1000)/1000 > 0.15 {
		t.Errorf("median %.0f ms and p95 %.0f ms over %d runs, want about 200 and 1000", median, p95, len(ms))
	}
}

func TestTagsAndQueuesComeFromTheProfile(t *testing.T) {
	p := oneTaskProfile()
	p.Tenants = []string{"acme", "globex"}
	p.Tags = sim.TagChoices{"region": {"eu"}}
	p.TaskTypes[0].Tags = sim.TagChoices{"plan": {"free", "pro"}}
	for _, ev := range generate(t, p, sim.Options{Start: testStart, Duration: 5 * time.Second, Rate: 20, Seed: 1}) {
		if ev.Queue != "q" || ev.Env != "test" {
			t.Fatalf("queue %q env %q, want q and test", ev.Queue, ev.Env)
		}
		tags := ev.Tags
		if len(tags) != 3 || tags["region"] != "eu" || !slices.Contains([]string{"acme", "globex"}, tags["tenant"]) || !slices.Contains([]string{"free", "pro"}, tags["plan"]) {
			t.Fatalf("tags %v do not come from the profile", tags)
		}
	}
}

func TestNewRejectsBadOptions(t *testing.T) {
	for name, o := range map[string]sim.Options{
		"zero duration": {Start: testStart, Rate: 1},
		"zero rate":     {Start: testStart, Duration: time.Second},
		"NaN rate":      {Start: testStart, Duration: time.Second, Rate: math.NaN()},
		"huge rate":     {Start: testStart, Duration: time.Second, Rate: sim.MaxRate + 1},
	} {
		if _, err := sim.New(sim.DefaultProfile(), o); err == nil {
			t.Errorf("%s: New accepted %+v", name, o)
		}
	}
}

// oneTaskProfile is a minimal profile: one task type that always succeeds.
func oneTaskProfile() sim.Profile {
	return sim.Profile{
		Env: "test", Workers: 2,
		TaskTypes: []sim.TaskType{{
			Name: "app.tasks.work", Queue: "q", Weight: 1,
			Duration: sim.Distribution{MedianMS: 50, P95MS: 200},
			Wait:     sim.Distribution{MedianMS: 10, P95MS: 50},
		}},
	}
}
