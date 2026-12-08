package domain

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"unicode/utf8"
)

// eventIDPattern is the "event_id" pattern of schema/event.v1.json: a UUIDv7
// (version nibble 7, RFC 9562 variant) in either case.
var eventIDPattern = regexp.MustCompile(
	`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-7[0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)

// Validate applies the value rules of protocol v1 to e: lengths, ranges, the
// event ID format, and which fields each event type requires or forbids. It
// returns a *ValidationError for the first broken rule, or nil. Rules are
// checked in this order: header (v, event_id, type, ts), task_id, attempt,
// task_name, queue, env, worker_id, duration_ms, tags, the per-type rules
// (worker_id, error), then the fields of error. ParseEvent calls it after
// decoding, so an event decoded from the wire and one built in Go are held
// to the same rules.
func Validate(e Event) error {
	checks := []func(Event) *ValidationError{
		validateHeader, validateIdentity, validateOptional, validateTags, validateTypeRules,
	}
	for _, check := range checks {
		if err := check(e); err != nil {
			return err
		}
	}
	if e.Error != nil {
		if err := validateErrorInfo(*e.Error); err != nil {
			return err
		}
	}
	return nil
}

func validateHeader(e Event) *ValidationError {
	if e.Version != ProtocolVersion {
		return errVersion()
	}
	if !eventIDPattern.MatchString(e.EventID) {
		return invalid("event_id", "must be a UUIDv7 in 8-4-4-4-12 hex form")
	}
	if !e.Type.Valid() {
		return invalid("type", "must be one of the eight event types")
	}
	if y := e.TS.Year(); y < MinYear || y > MaxYear {
		return invalid("ts", fmt.Sprintf("year must be between %d and %d", MinYear, MaxYear))
	}
	return nil
}

func errVersion() *ValidationError {
	return invalid("v", fmt.Sprintf("must be %d", ProtocolVersion))
}

func validateIdentity(e Event) *ValidationError {
	if err := checkName("task_id", e.TaskID, true); err != nil {
		return err
	}
	if e.Attempt < 1 || e.Attempt > MaxAttempt {
		return invalid("attempt", fmt.Sprintf("must be between 1 and %d", MaxAttempt))
	}
	return checkName("task_name", e.TaskName, true)
}

func validateOptional(e Event) *ValidationError {
	for _, f := range []struct{ name, value string }{
		{"queue", e.Queue}, {"env", e.Env}, {"worker_id", e.WorkerID},
	} {
		if err := checkName(f.name, f.value, false); err != nil {
			return err
		}
	}
	if d := e.DurationMS; d != nil && (*d < 0 || *d > MaxDurationMS) {
		return invalid("duration_ms", fmt.Sprintf("must be between 0 and %d", int64(MaxDurationMS)))
	}
	return nil
}

func validateTags(e Event) *ValidationError {
	if len(e.Tags) > MaxTags {
		return errTooManyTags()
	}
	for _, k := range slices.Sorted(maps.Keys(e.Tags)) {
		if err := checkTagKey(k); err != nil {
			return err
		}
		if utf8.RuneCountInString(e.Tags[k]) > MaxTagValueLength {
			return invalid("tags."+k, fmt.Sprintf("at most %d characters", MaxTagValueLength))
		}
	}
	return nil
}

func errTooManyTags() *ValidationError {
	return invalid("tags", fmt.Sprintf("at most %d keys", MaxTags))
}

// checkTagKey applies the tag key length rule. The error quotes at most
// MaxTagKeyLength characters of the key, so a huge key cannot make a huge
// error reason.
func checkTagKey(k string) *ValidationError {
	n := utf8.RuneCountInString(k)
	if n >= 1 && n <= MaxTagKeyLength {
		return nil
	}
	if n > MaxTagKeyLength {
		k = string([]rune(k)[:MaxTagKeyLength]) + "..."
	}
	return invalid("tags", fmt.Sprintf("key %q must be 1 to %d characters", k, MaxTagKeyLength))
}

func errTooManyFrames() *ValidationError {
	return invalid("error.stack", fmt.Sprintf("at most %d frames", MaxStackFrames))
}

func validateTypeRules(e Event) *ValidationError {
	if e.Type.requiresWorker() && e.WorkerID == "" {
		return invalid("worker_id", "required on "+string(e.Type)+" events")
	}
	if e.Type == EventFailed && e.Error == nil {
		return invalid("error", "required on failed events")
	}
	if e.Error != nil && !e.Type.allowsError() {
		return invalid("error", "allowed on failed, retried and rejected events only")
	}
	return nil
}

func validateErrorInfo(info ErrorInfo) *ValidationError {
	if err := checkName("error.type", info.Type, true); err != nil {
		return err
	}
	if err := checkMax("error.message", info.Message, MaxMessageLength); err != nil {
		return err
	}
	if len(info.Stack) > MaxStackFrames {
		return errTooManyFrames()
	}
	for i, f := range info.Stack {
		if err := validateFrame("error.stack["+strconv.Itoa(i)+"]", f); err != nil {
			return err
		}
	}
	if n := utf8.RuneCountInString(info.Fingerprint); n > MaxFingerprintLength {
		return invalid("error.fingerprint", fmt.Sprintf("at most %d characters", MaxFingerprintLength))
	}
	return nil
}

func validateFrame(path string, f Frame) *ValidationError {
	for _, s := range []struct {
		name, value string
		limit       int
	}{
		{"filename", f.Filename, MaxFilenameLength},
		{"function", f.Function, MaxFunctionLength},
		{"module", f.Module, MaxModuleLength},
		{"context_line", f.ContextLine, MaxContextLineLength},
	} {
		if err := checkMax(path+"."+s.name, s.value, s.limit); err != nil {
			return err
		}
	}
	if f.Lineno < 0 || f.Lineno > MaxLineno {
		return invalid(path+".lineno", fmt.Sprintf("must be between 0 and %d", MaxLineno))
	}
	return nil
}

// checkName applies the rule for identifier fields: 1 to MaxNameLength
// characters. An optional field may be empty, which means absent.
func checkName(field, value string, required bool) *ValidationError {
	if value == "" {
		if required {
			return invalid(field, "required, at least 1 character")
		}
		return nil
	}
	return checkMax(field, value, MaxNameLength)
}

func checkMax(field, value string, limit int) *ValidationError {
	if utf8.RuneCountInString(value) > limit {
		return invalid(field, fmt.Sprintf("at most %d characters", limit))
	}
	return nil
}
