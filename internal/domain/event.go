package domain

import "time"

// ProtocolVersion is the wire protocol version of Event (field "v"), and the
// version of schema/event.v1.json.
const ProtocolVersion = 1

// Limits of protocol v1. schema/event.v1.json states the same numbers; the
// fixtures in schema/fixtures/ and the agreement test in internal/ingest keep
// them in step. Lengths count Unicode code points, as JSON Schema does.
const (
	MaxNameLength        = 255 // task_id, task_name, queue, env, worker_id, error.type
	MaxTags              = 32  // tag keys per event
	MaxTagKeyLength      = 64  // characters in a tag key (at least 1)
	MaxTagValueLength    = 200 // characters in a tag value
	MaxAttempt           = 1<<31 - 1
	MaxDurationMS        = 1<<53 - 1 // largest integer a JSON number holds exactly
	MaxMessageLength     = 8192
	MaxStackFrames       = 50
	MaxFingerprintLength = 128
	MaxFilenameLength    = 512
	MaxFunctionLength    = 256
	MaxModuleLength      = 256
	MaxContextLineLength = 256
	MaxLineno            = 1<<31 - 1
	MinYear              = 1970 // earliest year of Event.TS
	MaxYear              = 9999 // latest year of Event.TS (four-digit RFC 3339 years)
)

// EventType is the lifecycle fact an Event records (docs/design.md → Run
// lifecycle).
type EventType string

// The eight event types of protocol v1.
const (
	EventEnqueued  EventType = "enqueued"
	EventStarted   EventType = "started"
	EventHeartbeat EventType = "heartbeat"
	EventSucceeded EventType = "succeeded"
	EventFailed    EventType = "failed"
	EventRetried   EventType = "retried"
	EventRevoked   EventType = "revoked"
	EventRejected  EventType = "rejected"
)

// EventTypes lists every EventType of protocol v1 in lifecycle order.
func EventTypes() []EventType {
	return []EventType{
		EventEnqueued, EventStarted, EventHeartbeat, EventSucceeded,
		EventFailed, EventRetried, EventRevoked, EventRejected,
	}
}

// Valid reports whether t is one of the eight event types.
func (t EventType) Valid() bool {
	switch t {
	case EventEnqueued, EventStarted, EventHeartbeat, EventSucceeded,
		EventFailed, EventRetried, EventRevoked, EventRejected:
		return true
	}
	return false
}

// allowsError reports whether an event of type t may carry an ErrorInfo.
func (t EventType) allowsError() bool {
	return t == EventFailed || t == EventRetried || t == EventRejected
}

// requiresWorker reports whether an event of type t must name its worker.
func (t EventType) requiresWorker() bool {
	return t == EventStarted || t == EventHeartbeat
}

// Event is one task event of protocol v1: an immutable fact about one attempt
// of one task run. The zero value of an optional string field means the field
// was absent on the wire.
type Event struct {
	Version    int       // "v": always ProtocolVersion
	EventID    string    // "event_id": client-generated UUIDv7
	Type       EventType // "type"
	TS         time.Time // "ts": when the fact happened, sender's clock
	TaskID     string    // "task_id"
	Attempt    int64     // "attempt": 1 for the first attempt
	TaskName   string    // "task_name"
	Queue      string    // "queue", optional
	Env        string    // "env", optional
	WorkerID   string    // "worker_id", required on started and heartbeat
	DurationMS *int64    // "duration_ms", optional; nil when absent
	Tags       map[string]string
	Error      *ErrorInfo // "error": required on failed, allowed on retried and rejected
}

// ErrorInfo is the exception carried by failed, retried and rejected events.
type ErrorInfo struct {
	Type        string  // exception type, required
	Message     string  // optional
	Stack       []Frame // innermost frame last
	Fingerprint string  // optional; empty when absent or null (the server computes one)
}

// Frame is one stack frame of ErrorInfo.Stack. Every field is optional.
type Frame struct {
	Filename    string
	Function    string
	Module      string
	Lineno      int64
	ContextLine string
	InApp       bool
}

// ValidationError says which field of an event broke which rule. Field is a
// path such as "attempt", "tags.tenant" or "error.stack[3].filename"; it is
// empty when the event as a whole is malformed.
type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string {
	if e.Field == "" {
		return "event: " + e.Reason
	}
	return e.Field + ": " + e.Reason
}

func invalid(field, reason string) *ValidationError {
	return &ValidationError{Field: field, Reason: reason}
}
