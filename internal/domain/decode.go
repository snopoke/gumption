package domain

import (
	"bytes"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// tsPattern is the "ts" pattern of schema/event.v1.json.
var tsPattern = regexp.MustCompile(`^(19[7-9][0-9]|[2-9][0-9]{3})-(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])` +
	`T([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](\.[0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

// object is a decoded JSON object whose values are still raw.
type object map[string]json.RawMessage

// ParseEvent decodes one event of protocol v1 (one NDJSON line) and checks it
// against every rule of schema/event.v1.json: JSON types and required fields
// here, then the value rules of Validate. Fields the protocol does not name
// are ignored. On failure it returns a *ValidationError naming the field.
func ParseEvent(data []byte) (Event, error) {
	obj, err := decodeObject("", data)
	if err != nil {
		return Event{}, err
	}
	var e Event
	if err := decodeRequired(obj, &e); err != nil {
		return Event{}, err
	}
	if err := decodeOptional(obj, &e); err != nil {
		return Event{}, err
	}
	if err := Validate(e); err != nil {
		return Event{}, err
	}
	return e, nil
}

func decodeRequired(obj object, e *Event) *ValidationError {
	for _, name := range []string{"v", "event_id", "type", "ts", "task_id", "attempt", "task_name"} {
		if _, ok := obj[name]; !ok {
			return invalid(name, "required")
		}
	}
	v, err := decodeInt("v", obj["v"])
	if err != nil {
		return err
	}
	if v != ProtocolVersion {
		return errVersion()
	}
	e.Version = ProtocolVersion
	if e.EventID, err = decodeString("event_id", obj["event_id"]); err != nil {
		return err
	}
	typ, err := decodeString("type", obj["type"])
	if err != nil {
		return err
	}
	e.Type = EventType(typ)
	if e.TS, err = decodeTime("ts", obj["ts"]); err != nil {
		return err
	}
	if e.TaskID, err = decodeName("task_id", obj["task_id"]); err != nil {
		return err
	}
	if e.Attempt, err = decodeInt("attempt", obj["attempt"]); err != nil {
		return err
	}
	e.TaskName, err = decodeName("task_name", obj["task_name"])
	return err
}

func decodeOptional(obj object, e *Event) *ValidationError {
	var err *ValidationError
	for _, f := range []struct {
		name string
		dst  *string
	}{{"queue", &e.Queue}, {"env", &e.Env}, {"worker_id", &e.WorkerID}} {
		if raw, ok := obj[f.name]; ok {
			if *f.dst, err = decodeName(f.name, raw); err != nil {
				return err
			}
		}
	}
	if raw, ok := obj["duration_ms"]; ok {
		var d int64
		if d, err = decodeInt("duration_ms", raw); err != nil {
			return err
		}
		e.DurationMS = &d
	}
	if raw, ok := obj["tags"]; ok {
		if e.Tags, err = decodeTags(raw); err != nil {
			return err
		}
	}
	if raw, ok := obj["error"]; ok {
		var info ErrorInfo
		if info, err = decodeErrorInfo(raw); err != nil {
			return err
		}
		e.Error = &info
	}
	return nil
}

func decodeTags(raw json.RawMessage) (map[string]string, *ValidationError) {
	obj, err := decodeObject("tags", raw)
	if err != nil {
		return nil, err
	}
	if len(obj) > MaxTags {
		return nil, errTooManyTags()
	}
	tags := make(map[string]string, len(obj))
	for _, k := range slices.Sorted(maps.Keys(obj)) { // sorted: the error names the same tag every time
		if err = checkTagKey(k); err != nil {
			return nil, err // before the value, so no error path carries an unbounded key
		}
		if tags[k], err = decodeString("tags."+k, obj[k]); err != nil {
			return nil, err
		}
	}
	return tags, nil
}

func decodeErrorInfo(raw json.RawMessage) (ErrorInfo, *ValidationError) {
	var info ErrorInfo
	obj, err := decodeObject("error", raw)
	if err != nil {
		return info, err
	}
	typ, ok := obj["type"]
	if !ok {
		return info, invalid("error.type", "required")
	}
	if info.Type, err = decodeName("error.type", typ); err != nil {
		return info, err
	}
	if raw, ok := obj["message"]; ok {
		if info.Message, err = decodeString("error.message", raw); err != nil {
			return info, err
		}
	}
	if raw, ok := obj["stack"]; ok {
		if info.Stack, err = decodeStack(raw); err != nil {
			return info, err
		}
	}
	if raw, ok := obj["fingerprint"]; ok && !isNull(raw) {
		if info.Fingerprint, err = decodeName("error.fingerprint", raw); err != nil {
			return info, err
		}
	}
	return info, nil
}

func decodeStack(raw json.RawMessage) ([]Frame, *ValidationError) {
	if firstByte(raw) != '[' {
		return nil, invalid("error.stack", "must be an array")
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, invalid("error.stack", "must be an array")
	}
	if len(items) > MaxStackFrames {
		return nil, errTooManyFrames() // before decoding any frame
	}
	frames := make([]Frame, len(items))
	for i, item := range items {
		f, err := decodeFrame("error.stack["+strconv.Itoa(i)+"]", item)
		if err != nil {
			return nil, err
		}
		frames[i] = f
	}
	return frames, nil
}

func decodeFrame(path string, raw json.RawMessage) (Frame, *ValidationError) {
	var f Frame
	obj, err := decodeObject(path, raw)
	if err != nil {
		return f, err
	}
	for _, s := range []struct {
		name string
		dst  *string
	}{{"filename", &f.Filename}, {"function", &f.Function}, {"module", &f.Module}, {"context_line", &f.ContextLine}} {
		if raw, ok := obj[s.name]; ok {
			if *s.dst, err = decodeString(path+"."+s.name, raw); err != nil {
				return f, err
			}
		}
	}
	if raw, ok := obj["lineno"]; ok {
		if f.Lineno, err = decodeInt(path+".lineno", raw); err != nil {
			return f, err
		}
	}
	if raw, ok := obj["in_app"]; ok {
		if f.InApp, err = decodeBool(path+".in_app", raw); err != nil {
			return f, err
		}
	}
	return f, nil
}

func decodeObject(field string, raw []byte) (object, *ValidationError) {
	if firstByte(raw) != '{' {
		return nil, invalid(field, "must be a JSON object")
	}
	var obj object
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, invalid(field, "must be a JSON object")
	}
	return obj, nil
}

func decodeString(field string, raw json.RawMessage) (string, *ValidationError) {
	var s string
	if firstByte(raw) != '"' || json.Unmarshal(raw, &s) != nil {
		return "", invalid(field, "must be a string")
	}
	return s, nil
}

// decodeName decodes a string that must not be empty when present.
func decodeName(field string, raw json.RawMessage) (string, *ValidationError) {
	s, err := decodeString(field, raw)
	if err == nil && s == "" {
		err = invalid(field, "must not be empty")
	}
	return s, err
}

func decodeBool(field string, raw json.RawMessage) (bool, *ValidationError) {
	var b bool
	if c := firstByte(raw); (c != 't' && c != 'f') || json.Unmarshal(raw, &b) != nil {
		return false, invalid(field, "must be a boolean")
	}
	return b, nil
}

func decodeInt(field string, raw json.RawMessage) (int64, *ValidationError) {
	var n json.Number
	if c := firstByte(raw); c != '-' && (c < '0' || c > '9') || json.Unmarshal(raw, &n) != nil {
		return 0, invalid(field, "must be an integer")
	}
	i, err := parseInteger(string(n))
	if err != nil {
		return 0, invalid(field, err.Error())
	}
	return i, nil
}

func decodeTime(field string, raw json.RawMessage) (time.Time, *ValidationError) {
	s, err := decodeString(field, raw)
	if err != nil {
		return time.Time{}, err
	}
	if !tsPattern.MatchString(s) {
		return time.Time{}, invalid(field, "must be an RFC 3339 date-time with an offset, years 1970 to 9999")
	}
	t, perr := time.Parse(time.RFC3339Nano, s)
	if perr != nil {
		return time.Time{}, invalid(field, "not a real date-time")
	}
	return t, nil
}

func isNull(raw json.RawMessage) bool {
	return firstByte(raw) == 'n'
}

// firstByte returns the first non-space byte of raw, which tells a JSON
// value's type: json.Unmarshal turns null into a zero value without error.
func firstByte(raw []byte) byte {
	raw = bytes.TrimLeft(raw, " \t\r\n")
	if len(raw) == 0 {
		return 0
	}
	return raw[0]
}
