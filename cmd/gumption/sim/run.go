package sim

import (
	"strings"
	"time"

	"github.com/snopoke/gumption/internal/domain"
)

// Retry backoff: the first retry is enqueued about a second after the
// failure, doubling per attempt up to ten minutes, as Celery's
// retry_backoff does.
const (
	firstBackoff = time.Second
	maxBackoff   = 10 * time.Minute
	rejectDelay  = 5 * time.Millisecond // a worker rejects a message almost at once
)

// runSpec is what every attempt of one simulated run shares.
type runSpec struct {
	tt   TaskType
	base domain.Event // task_id, task_name, queue, env and tags
}

// nextAttempt is the attempt a retried event opens; Next simulates it when
// it pops that event, so a run holds the events of one attempt at a time.
type nextAttempt struct {
	spec    runSpec
	attempt int64
	at      time.Time // when it is enqueued
}

// simulateRun queues the first attempt of a new run.
func (g *Generator) simulateRun(at time.Time) {
	tt := g.p.TaskTypes[g.pick(g.types)]
	spec := runSpec{tt: tt, base: domain.Event{
		TaskID: g.uuidV4(), TaskName: tt.Name, Queue: tt.Queue, Env: g.p.Env, Tags: g.runTags(tt),
	}}
	g.simulateAttempt(spec, 1, at)
}

// simulateAttempt queues the events of one attempt enqueued at `at`, up to
// its terminal event. A retried event carries the next attempt.
func (g *Generator) simulateAttempt(spec runSpec, attempt int64, at time.Time) {
	tt := spec.tt
	ev := func(t domain.EventType, ts time.Time) domain.Event {
		e := spec.base
		e.Type, e.TS, e.Attempt = t, ts, attempt
		return e
	}
	g.emit(ev(domain.EventEnqueued, at))
	wait := g.sample(tt.Wait)
	if g.chance(tt.RevokeRate) {
		// Revoked while still queued: no worker ever picks it up.
		g.emit(ev(domain.EventRevoked, at.Add(time.Duration(g.rng.Float64()*float64(wait)))))
		return
	}
	start := at.Add(wait)
	worker := g.workers[g.rng.IntN(len(g.workers))]
	started := ev(domain.EventStarted, start)
	started.WorkerID = worker
	g.emit(started)
	if g.chance(tt.RejectRate) {
		rejected := ev(domain.EventRejected, start.Add(rejectDelay))
		rejected.WorkerID = worker
		g.emit(rejected)
		return
	}
	dur := g.sample(tt.Duration)
	if g.chance(tt.SlowRate) {
		dur = min(time.Duration(float64(dur)*tt.SlowFactor), millis(maxMillis))
	}
	g.heartbeats(ev, worker, start, dur)
	end := ev(domain.EventSucceeded, start.Add(dur))
	end.WorkerID = worker
	ms := dur.Milliseconds()
	end.DurationMS = &ms
	if !g.chance(tt.FailureRate) {
		g.emit(end)
		return
	}
	end.Error = g.errorInfo(tt)
	end.Type = domain.EventFailed
	if attempt <= int64(tt.MaxRetries) && g.chance(tt.RetryRate) {
		end.Type = domain.EventRetried
		g.push(queued{ev: end, retry: &nextAttempt{spec: spec, attempt: attempt + 1, at: end.TS.Add(g.backoff(attempt))}})
		return
	}
	g.emit(end)
}

// heartbeats queues the first heartbeat of a run that works for dur; Next
// queues each following one when it pops the previous, so a long run holds
// one pending heartbeat, not all of them.
func (g *Generator) heartbeats(ev func(domain.EventType, time.Time) domain.Event, worker string, start time.Time, dur time.Duration) {
	every := millis(float64(g.p.Heartbeat))
	if every <= 0 || every >= dur {
		return
	}
	hb := ev(domain.EventHeartbeat, start.Add(every))
	hb.WorkerID = worker
	g.emitHeartbeat(hb, every, start.Add(dur))
}

// backoff is the delay before attempt+1 is enqueued, with up to 25% jitter.
func (g *Generator) backoff(attempt int64) time.Duration {
	d := maxBackoff
	if attempt < 20 {
		d = min(firstBackoff<<(attempt-1), maxBackoff)
	}
	return d + time.Duration(g.rng.Float64()*0.25*float64(d))
}

// runTags picks the tenant and the other tags of a run.
func (g *Generator) runTags(tt TaskType) map[string]string {
	tags := make(map[string]string)
	if len(g.p.Tenants) > 0 {
		tags[tenantTagKey] = g.p.Tenants[g.pick(g.tenants)]
	}
	for _, k := range g.tagKeys {
		tags[k] = g.choose(g.p.Tags[k])
	}
	for _, k := range tt.Tags.sortedKeys() {
		tags[k] = g.choose(tt.Tags[k])
	}
	if len(tags) == 0 {
		return nil
	}
	return tags
}

// errorInfo picks the exception of a failing attempt, with a short stack:
// Celery's tracer, then the task function itself (in-app, innermost last).
// No fingerprint, so the server computes one as it would for a real SDK.
func (g *Generator) errorInfo(tt TaskType) *domain.ErrorInfo {
	kind := ErrorKind{Type: "RuntimeError", Message: "simulated failure"}
	idx := 0
	if len(tt.Errors) > 0 {
		idx = g.rng.IntN(len(tt.Errors))
		kind = tt.Errors[idx]
	}
	module, function := splitTaskName(tt.Name)
	return &domain.ErrorInfo{
		Type:    kind.Type,
		Message: kind.Message,
		Stack: []domain.Frame{
			{
				Filename: "celery/app/trace.py", Function: "trace_task", Module: "celery.app.trace",
				Lineno: 453, ContextLine: "R = retval = fun(*args, **kwargs)",
			},
			{
				Filename: strings.ReplaceAll(module, ".", "/") + ".py", Function: function, Module: module,
				Lineno: int64(20 + 17*idx), InApp: true,
			},
		},
	}
}

// splitTaskName splits "apps.chat.tasks.send_message" into its module and
// function, the way Celery names tasks by default.
func splitTaskName(name string) (module, function string) {
	i := strings.LastIndexByte(name, '.')
	if i <= 0 || i == len(name)-1 {
		return "tasks", name
	}
	return truncate(name[:i], domain.MaxModuleLength), truncate(name[i+1:], domain.MaxFunctionLength)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
