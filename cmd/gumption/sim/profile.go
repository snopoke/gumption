// Package sim generates realistic synthetic task events (protocol v1) for
// `gumption sim`: several task types on several queues, tenants, failures,
// retries, revocations, rejections and slow outliers. The output is a pure
// function of the Profile, the Options and the seed, so a run can be
// reproduced exactly. See docs/sim.md.
package sim

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/snopoke/gumption/internal/domain"
)

// Profile describes the simulated workload. Every rate is a probability in
// [0, 1]; every duration is in milliseconds.
type Profile struct {
	Env       string     `json:"env,omitempty"`     // "env" of every event; empty leaves it out
	Workers   int        `json:"workers"`           // worker processes the runs spread over
	Tenants   []string   `json:"tenants,omitempty"` // values of the "tenant" tag; the first ones are busiest
	Tags      TagChoices `json:"tags,omitempty"`    // extra tags on every run
	TaskTypes []TaskType `json:"task_types"`        // at least one
	Heartbeat Millis     `json:"heartbeat_ms"`      // heartbeat interval of running tasks; 0 sends none
}

// TaskType is one simulated task name and how its runs behave.
type TaskType struct {
	Name        string       `json:"name"`
	Queue       string       `json:"queue,omitempty"`
	Weight      float64      `json:"weight"`       // share of runs, relative to the other task types
	Duration    Distribution `json:"duration"`     // run time
	Wait        Distribution `json:"wait"`         // time between enqueued and started
	FailureRate float64      `json:"failure_rate"` // attempts that raise an error
	RetryRate   float64      `json:"retry_rate"`   // of the failing attempts, those retried (up to MaxRetries)
	MaxRetries  int          `json:"max_retries"`
	RevokeRate  float64      `json:"revoke_rate"` // runs revoked while queued
	RejectRate  float64      `json:"reject_rate"` // attempts rejected by the worker
	SlowRate    float64      `json:"slow_rate"`   // attempts that take SlowFactor times longer
	SlowFactor  float64      `json:"slow_factor"`
	Errors      []ErrorKind  `json:"errors,omitempty"` // what failures raise; a generic error when empty
	Tags        TagChoices   `json:"tags,omitempty"`   // extra tags on this task type's runs
}

// Distribution is a log-normal distribution given by its median and 95th
// percentile, the two numbers people know about their tasks.
type Distribution struct {
	MedianMS Millis `json:"median_ms"`
	P95MS    Millis `json:"p95_ms"`
}

// ErrorKind is an exception a failing task raises.
type ErrorKind struct {
	Type    string `json:"type"`
	Message string `json:"message,omitempty"`
}

// TagChoices maps a tag key to the values it takes, picked uniformly.
type TagChoices map[string][]string

// Millis is a duration in milliseconds.
type Millis float64

// Limits on a profile, so that a typo cannot ask for an absurd workload.
const (
	maxWorkers   = 10_000
	maxRetries   = 100
	maxMillis    = 7 * 24 * 3600 * 1000 // a week
	minHeartbeat = 1000                 // heartbeats are queued one at a time per run (Generator.Next)
	tenantTagKey = "tenant"
)

// LoadProfile decodes a profile from JSON. Unknown fields are an error, so
// a misspelt setting is not silently ignored.
func LoadProfile(data []byte) (Profile, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var p Profile
	if err := dec.Decode(&p); err != nil {
		return Profile{}, fmt.Errorf("profile: %w", err)
	}
	if dec.More() {
		return Profile{}, errors.New("profile: trailing data after the JSON object")
	}
	if err := p.Validate(); err != nil {
		return Profile{}, err
	}
	return p, nil
}

// Validate checks that the profile can generate valid events.
func (p Profile) Validate() error {
	if p.Env != "" {
		if err := checkName("env", p.Env); err != nil {
			return err
		}
	}
	if p.Workers < 1 || p.Workers > maxWorkers {
		return fmt.Errorf("profile: workers must be 1 to %d, got %d", maxWorkers, p.Workers)
	}
	if p.Heartbeat != 0 && (p.Heartbeat < minHeartbeat || p.Heartbeat > maxMillis) {
		return fmt.Errorf("profile: heartbeat_ms must be 0 (none) or %d to %d, got %v", minHeartbeat, maxMillis, float64(p.Heartbeat))
	}
	for _, t := range p.Tenants {
		if err := checkTagValue(tenantTagKey, t); err != nil {
			return err
		}
	}
	if err := p.Tags.validate("tags"); err != nil {
		return err
	}
	if len(p.TaskTypes) == 0 {
		return errors.New("profile: task_types must name at least one task type")
	}
	var total float64
	for i, t := range p.TaskTypes {
		if err := t.validate(fmt.Sprintf("task_types[%d]", i)); err != nil {
			return err
		}
		total += t.Weight
	}
	if total <= 0 {
		return errors.New("profile: the task type weights must not all be 0")
	}
	return p.checkTagCount()
}

func (t TaskType) validate(path string) error {
	if err := checkName(path+".name", t.Name); err != nil {
		return err
	}
	if t.Queue != "" {
		if err := checkName(path+".queue", t.Queue); err != nil {
			return err
		}
	}
	if t.Weight < 0 {
		return fmt.Errorf("profile: %s.weight must not be negative", path)
	}
	if err := t.Duration.validate(path + ".duration"); err != nil {
		return err
	}
	if err := t.Wait.validate(path + ".wait"); err != nil {
		return err
	}
	rates := []struct {
		name string
		v    float64
	}{
		{"failure_rate", t.FailureRate}, {"retry_rate", t.RetryRate},
		{"revoke_rate", t.RevokeRate}, {"reject_rate", t.RejectRate}, {"slow_rate", t.SlowRate},
	}
	for _, r := range rates {
		if r.v < 0 || r.v > 1 {
			return fmt.Errorf("profile: %s.%s must be between 0 and 1, got %v", path, r.name, r.v)
		}
	}
	if t.MaxRetries < 0 || t.MaxRetries > maxRetries {
		return fmt.Errorf("profile: %s.max_retries must be 0 to %d", path, maxRetries)
	}
	if t.SlowRate > 0 && (t.SlowFactor < 1 || t.SlowFactor > 1000) {
		return fmt.Errorf("profile: %s.slow_factor must be 1 to 1000 when slow_rate is set", path)
	}
	for j, e := range t.Errors {
		if err := checkName(fmt.Sprintf("%s.errors[%d].type", path, j), e.Type); err != nil {
			return err
		}
		if n := len([]rune(e.Message)); n > domain.MaxMessageLength {
			return fmt.Errorf("profile: %s.errors[%d].message is longer than %d characters", path, j, domain.MaxMessageLength)
		}
	}
	return t.Tags.validate(path + ".tags")
}

func (d Distribution) validate(path string) error {
	if err := checkMillis(path+".median_ms", d.MedianMS); err != nil {
		return err
	}
	if err := checkMillis(path+".p95_ms", d.P95MS); err != nil {
		return err
	}
	if d.P95MS < d.MedianMS {
		return fmt.Errorf("profile: %s.p95_ms must be at least median_ms", path)
	}
	return nil
}

func (c TagChoices) validate(path string) error {
	for k, values := range c {
		if n := len([]rune(k)); n < 1 || n > domain.MaxTagKeyLength {
			return fmt.Errorf("profile: %s: tag key %q must be 1 to %d characters", path, k, domain.MaxTagKeyLength)
		}
		if len(values) == 0 {
			return fmt.Errorf("profile: %s.%s must list at least one value", path, k)
		}
		for _, v := range values {
			if err := checkTagValue(k, v); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkTagCount makes sure no run can carry more tags than an event allows.
func (p Profile) checkTagCount() error {
	for _, t := range p.TaskTypes {
		keys := make(map[string]bool)
		if len(p.Tenants) > 0 {
			keys[tenantTagKey] = true
		}
		for k := range p.Tags {
			keys[k] = true
		}
		for k := range t.Tags {
			keys[k] = true
		}
		if len(keys) > domain.MaxTags {
			return fmt.Errorf("profile: task type %q would carry %d tags, more than %d", t.Name, len(keys), domain.MaxTags)
		}
	}
	return nil
}

func checkName(field, v string) error {
	if n := len([]rune(v)); n < 1 || n > domain.MaxNameLength {
		return fmt.Errorf("profile: %s must be 1 to %d characters", field, domain.MaxNameLength)
	}
	return nil
}

func checkTagValue(key, v string) error {
	if len([]rune(v)) > domain.MaxTagValueLength {
		return fmt.Errorf("profile: a value of tag %q is longer than %d characters", key, domain.MaxTagValueLength)
	}
	return nil
}

func checkMillis(field string, v Millis) error {
	if !(v > 0 && v <= maxMillis) { // also rejects NaN
		return fmt.Errorf("profile: %s must be more than 0 and at most %d, got %v", field, int64(maxMillis), float64(v))
	}
	return nil
}

// sortedKeys returns the keys of c in order, so that picks are deterministic.
func (c TagChoices) sortedKeys() []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
