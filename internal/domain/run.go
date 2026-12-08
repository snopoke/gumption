package domain

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// RunState is the lifecycle state of a run (docs/design.md → Run lifecycle).
// Events set the first seven; stale and lost are derived from time and worker
// heartbeats and no event can set them.
type RunState string

// The run states. RunStale and RunLost are derived, never merged from events.
const (
	RunEnqueued  RunState = "enqueued"
	RunStarted   RunState = "started"
	RunSucceeded RunState = "succeeded"
	RunFailed    RunState = "failed"
	RunRetried   RunState = "retried"
	RunRevoked   RunState = "revoked"
	RunRejected  RunState = "rejected"
	RunStale     RunState = "stale"
	RunLost      RunState = "lost"
)

// Terminal reports whether s ends its attempt: succeeded, failed, retried,
// revoked or rejected.
func (s RunState) Terminal() bool {
	return s.rank() == rankTerminal
}

// Derived reports whether s is computed rather than sent: stale or lost.
func (s RunState) Derived() bool {
	return s == RunStale || s == RunLost
}

// Lifecycle ranks. A higher rank wins a merge; equal ranks go to the later
// event.
const (
	rankNone = iota
	rankEnqueued
	rankStarted
	rankTerminal
)

func (s RunState) rank() int {
	switch s {
	case RunEnqueued:
		return rankEnqueued
	case RunStarted:
		return rankStarted
	case RunSucceeded, RunFailed, RunRetried, RunRevoked, RunRejected:
		return rankTerminal
	case RunStale, RunLost:
		return rankNone
	}
	return rankNone
}

// RunStateOf is the state an event of type t moves its run to. A heartbeat
// means the run is executing, so it maps to RunStarted. It never returns a
// derived state; for an unknown type it returns "".
func RunStateOf(t EventType) RunState {
	switch t {
	case EventEnqueued:
		return RunEnqueued
	case EventStarted, EventHeartbeat:
		return RunStarted
	case EventSucceeded:
		return RunSucceeded
	case EventFailed:
		return RunFailed
	case EventRetried:
		return RunRetried
	case EventRevoked:
		return RunRevoked
	case EventRejected:
		return RunRejected
	}
	return ""
}

// RunKey identifies a run within a project: one attempt of one task.
type RunKey struct {
	TaskID  string
	Attempt int64
}

// Run is the state of one run attempt, merged from its events. Its zero
// value is the empty run: merging it with any run r gives r. A zero time
// field means no event has set it. Runs share Tags maps and Error values with
// the runs and events they were merged from; treat them as immutable.
type Run struct {
	Key      RunKey
	TaskName string            // from the earliest event
	Queue    string            // from the earliest event that names one
	Env      string            // from the earliest event that names one
	Tags     map[string]string // from the earliest event with tags; nil if none
	WorkerID string            // from the latest event that names one

	State      RunState   // the state of the event with the highest lifecycle rank, ties to the later event
	DurationMS *int64     // from the event that set State
	Error      *ErrorInfo // from the event that set State

	EnqueuedAt      time.Time // earliest enqueued event
	StartedAt       time.Time // earliest started event
	FinishedAt      time.Time // latest terminal event
	LastHeartbeatAt time.Time // latest heartbeat event

	// Which event each picked field came from, for merging further.
	taskNameFrom, queueFrom, envFrom, tagsFrom, workerFrom, stateFrom origin
}

// origin orders the events a field may come from: by timestamp, then by
// event ID. Values that tie on both (the same event ID sent with different
// content, which is a sender bug) are ordered by the values themselves, so
// the merge stays deterministic.
type origin struct {
	ts      time.Time
	eventID string
}

func (o origin) compare(p origin) int {
	if c := o.ts.Compare(p.ts); c != 0 {
		return c
	}
	return strings.Compare(o.eventID, p.eventID)
}

// ErrRunMismatch is returned by Merge for runs with different keys.
var ErrRunMismatch = errors.New("domain: runs have different keys")

// RunFromEvent is the run that event e alone describes. e must be valid
// (Validate). Times are converted to UTC and event IDs compared in lower
// case, so the same instant or ID in another spelling merges as one.
func RunFromEvent(e Event) Run {
	ts := e.TS.UTC()
	from := origin{ts: ts, eventID: strings.ToLower(e.EventID)}
	r := Run{
		Key:      RunKey{TaskID: e.TaskID, Attempt: e.Attempt},
		TaskName: e.TaskName, taskNameFrom: from,
		State: RunStateOf(e.Type), stateFrom: from,
	}
	if e.Queue != "" {
		r.Queue, r.queueFrom = e.Queue, from
	}
	if e.Env != "" {
		r.Env, r.envFrom = e.Env, from
	}
	if len(e.Tags) > 0 {
		r.Tags, r.tagsFrom = maps.Clone(e.Tags), from
	}
	if e.WorkerID != "" {
		r.WorkerID, r.workerFrom = e.WorkerID, from
	}
	if e.DurationMS != nil {
		d := *e.DurationMS
		r.DurationMS = &d
	}
	if e.Error != nil {
		info := *e.Error
		info.Stack = nil // an empty stack and no stack are the same
		if len(e.Error.Stack) > 0 {
			info.Stack = slices.Clone(e.Error.Stack)
		}
		r.Error = &info
	}
	switch {
	case e.Type == EventEnqueued:
		r.EnqueuedAt = ts
	case e.Type == EventStarted:
		r.StartedAt = ts
	case e.Type == EventHeartbeat:
		r.LastHeartbeatAt = ts
	case r.State.Terminal():
		r.FinishedAt = ts
	}
	return r
}

// Merge combines two partial states of the same run. It is commutative,
// associative and idempotent, so events may arrive in any order, grouping or
// number of copies. The zero Run is its identity. Runs with different keys
// return ErrRunMismatch.
func Merge(a, b Run) (Run, error) {
	if a.Key == (RunKey{}) {
		return b, nil
	}
	if b.Key == (RunKey{}) {
		return a, nil
	}
	if a.Key != b.Key {
		return Run{}, fmt.Errorf("%w: %+v and %+v", ErrRunMismatch, a.Key, b.Key)
	}
	r := Run{Key: a.Key}
	r.TaskName, r.taskNameFrom = pickString(a.TaskName, a.taskNameFrom, b.TaskName, b.taskNameFrom, -1)
	r.Queue, r.queueFrom = pickString(a.Queue, a.queueFrom, b.Queue, b.queueFrom, -1)
	r.Env, r.envFrom = pickString(a.Env, a.envFrom, b.Env, b.envFrom, -1)
	r.WorkerID, r.workerFrom = pickString(a.WorkerID, a.workerFrom, b.WorkerID, b.workerFrom, +1)
	r.Tags, r.tagsFrom = a.Tags, a.tagsFrom
	if pickB(a.Tags == nil, b.Tags == nil, a.tagsFrom, b.tagsFrom, -1, compareTags(a.Tags, b.Tags)) {
		r.Tags, r.tagsFrom = b.Tags, b.tagsFrom
	}
	r.State, r.DurationMS, r.Error, r.stateFrom = a.State, a.DurationMS, a.Error, a.stateFrom
	if compareStates(a, b) < 0 {
		r.State, r.DurationMS, r.Error, r.stateFrom = b.State, b.DurationMS, b.Error, b.stateFrom
	}
	r.EnqueuedAt = earliest(a.EnqueuedAt, b.EnqueuedAt)
	r.StartedAt = earliest(a.StartedAt, b.StartedAt)
	r.FinishedAt = latest(a.FinishedAt, b.FinishedAt)
	r.LastHeartbeatAt = latest(a.LastHeartbeatAt, b.LastHeartbeatAt)
	return r, nil
}

// MergeEvents folds events into one Run per RunKey. The events must be valid
// (Validate). The result does not depend on the order of events, and an event
// listed more than once counts once.
func MergeEvents(events []Event) map[RunKey]Run {
	runs := make(map[RunKey]Run)
	for _, e := range events {
		r := RunFromEvent(e)
		// The keys match by construction, so Merge cannot fail here.
		merged, err := Merge(runs[r.Key], r)
		if err != nil {
			panic(err)
		}
		runs[r.Key] = merged
	}
	return runs
}

// pickString picks between two optional values ("" is absent): the one whose
// origin comes first (dir -1) or last (dir +1), ties broken by the value.
func pickString(a string, ao origin, b string, bo origin, dir int) (string, origin) {
	if pickB(a == "", b == "", ao, bo, dir, strings.Compare(a, b)) {
		return b, bo
	}
	return a, ao
}

// pickB reports whether a merge should take b's value over a's. An absent
// value always loses. Otherwise dir -1 prefers the earlier origin and +1 the
// later one; on equal origins the greater value wins (valueCmp compares a
// with b), so the choice does not depend on argument order.
func pickB(aAbsent, bAbsent bool, ao, bo origin, dir, valueCmp int) bool {
	switch {
	case bAbsent:
		return false
	case aAbsent:
		return true
	}
	if c := ao.compare(bo); c != 0 {
		return c == -dir
	}
	return valueCmp < 0
}

// compareStates orders the state-carrying parts of two runs: lifecycle rank,
// then origin (the later event wins), then the values themselves.
func compareStates(a, b Run) int {
	if c := a.State.rank() - b.State.rank(); c != 0 {
		return c
	}
	if c := a.stateFrom.compare(b.stateFrom); c != 0 {
		return c
	}
	if c := strings.Compare(string(a.State), string(b.State)); c != 0 {
		return c
	}
	if c := compareDuration(a.DurationMS, b.DurationMS); c != 0 {
		return c
	}
	return compareErrors(a.Error, b.Error)
}

func earliest(a, b time.Time) time.Time {
	if a.IsZero() || (!b.IsZero() && b.Before(a)) {
		return b
	}
	return a
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
