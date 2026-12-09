package sim

import (
	"encoding/json"

	"github.com/snopoke/gumption/internal/domain"
)

// wireEvent is the JSON form of a protocol v1 event (schema/event.v1.json).
// Optional fields are left out when absent.
type wireEvent struct {
	V          int               `json:"v"`
	EventID    string            `json:"event_id"`
	Type       domain.EventType  `json:"type"`
	TS         string            `json:"ts"`
	TaskID     string            `json:"task_id"`
	Attempt    int64             `json:"attempt"`
	TaskName   string            `json:"task_name"`
	Queue      string            `json:"queue,omitempty"`
	Env        string            `json:"env,omitempty"`
	WorkerID   string            `json:"worker_id,omitempty"`
	DurationMS *int64            `json:"duration_ms,omitempty"`
	Tags       map[string]string `json:"tags,omitempty"`
	Error      *wireError        `json:"error,omitempty"`
}

type wireError struct {
	Type    string      `json:"type"`
	Message string      `json:"message,omitempty"`
	Stack   []wireFrame `json:"stack,omitempty"`
}

type wireFrame struct {
	Filename    string `json:"filename,omitempty"`
	Function    string `json:"function,omitempty"`
	Module      string `json:"module,omitempty"`
	Lineno      int64  `json:"lineno,omitempty"`
	ContextLine string `json:"context_line,omitempty"`
	InApp       bool   `json:"in_app"`
}

// tsLayout writes UTC timestamps with microseconds, upper-case T and Z.
const tsLayout = "2006-01-02T15:04:05.000000Z07:00"

// MarshalEvent returns one NDJSON line (without the newline) for e. Map keys
// are written in sorted order, so equal events give equal bytes.
func MarshalEvent(e domain.Event) ([]byte, error) {
	w := wireEvent{
		V: e.Version, EventID: e.EventID, Type: e.Type, TS: e.TS.UTC().Format(tsLayout),
		TaskID: e.TaskID, Attempt: e.Attempt, TaskName: e.TaskName, Queue: e.Queue, Env: e.Env,
		WorkerID: e.WorkerID, DurationMS: e.DurationMS, Tags: e.Tags,
	}
	if e.Error != nil {
		w.Error = &wireError{Type: e.Error.Type, Message: e.Error.Message}
		for _, f := range e.Error.Stack {
			w.Error.Stack = append(w.Error.Stack, wireFrame(f))
		}
	}
	return json.Marshal(w)
}
