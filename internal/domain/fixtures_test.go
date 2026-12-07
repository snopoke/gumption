package domain_test

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/snopoke/gumption/internal/domain"
)

// fixtureDir holds the protocol v1 fixtures shared with the JSON Schema
// agreement test in internal/ingest.
const fixtureDir = "../../schema/fixtures"

// loadFixtures returns the files of schema/fixtures/<kind>, by name.
func loadFixtures(t *testing.T, kind string) map[string][]byte {
	t.Helper()
	fsys := os.DirFS(fixtureDir)
	paths, err := fs.Glob(fsys, kind+"/*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatalf("no fixtures in %s/%s", fixtureDir, kind)
	}
	out := make(map[string][]byte, len(paths))
	for _, p := range paths {
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			t.Fatal(err)
		}
		out[strings.TrimSuffix(path.Base(p), ".json")] = data
	}
	return out
}

func TestParseEventAcceptsValidFixtures(t *testing.T) {
	for name, data := range loadFixtures(t, "valid") {
		t.Run(name, func(t *testing.T) {
			if _, err := domain.ParseEvent(data); err != nil {
				t.Fatalf("rejected: %v", err)
			}
		})
	}
}

// Invalid fixtures are named <field>--<reason>.json; "event" means the line
// as a whole. ParseEvent must reject each one and blame that field.
func TestParseEventRejectsInvalidFixtures(t *testing.T) {
	for name, data := range loadFixtures(t, "invalid") {
		t.Run(name, func(t *testing.T) {
			field, _, ok := strings.Cut(name, "--")
			if !ok {
				t.Fatalf("fixture name %q lacks <field>--<reason>", name)
			}
			if field == "event" {
				field = ""
			}
			_, err := domain.ParseEvent(data)
			var verr *domain.ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("got %v, want a *ValidationError", err)
			}
			if !blames(verr.Field, field) {
				t.Fatalf("error %q blames %q, want %q", verr, verr.Field, field)
			}
		})
	}
}

// blames reports whether got is want or a path below it.
func blames(got, want string) bool {
	if want == "" || got == want {
		return got == want
	}
	return strings.HasPrefix(got, want+".") || strings.HasPrefix(got, want+"[")
}

func TestParseEventDesignExample(t *testing.T) {
	data := loadFixtures(t, "valid")["design-example"]
	e, err := domain.ParseEvent(data)
	if err != nil {
		t.Fatal(err)
	}
	if e.Type != domain.EventFailed || e.Attempt != 2 || e.Queue != "chat" || e.Env != "prod" {
		t.Errorf("header fields: %+v", e)
	}
	if e.DurationMS == nil || *e.DurationMS != 8412 {
		t.Errorf("duration_ms = %v, want 8412", e.DurationMS)
	}
	if e.Tags["tenant"] != "acme" || e.Tags["team_id"] != "42" {
		t.Errorf("tags = %v", e.Tags)
	}
	if e.Error == nil || e.Error.Type != "httpx.ReadTimeout" || e.Error.Fingerprint != "" {
		t.Fatalf("error = %+v", e.Error)
	}
	want := domain.Frame{
		Filename: "apps/chat/tasks.py", Function: "send_message", Module: "apps.chat.tasks",
		Lineno: 88, ContextLine: "resp = client.post(url)", InApp: true,
	}
	if len(e.Error.Stack) != 1 || e.Error.Stack[0] != want {
		t.Errorf("stack = %+v", e.Error.Stack)
	}
	if got := e.TS.UTC().Format("2006-01-02T15:04:05.000Z"); got != "2026-11-25T18:04:11.532Z" {
		t.Errorf("ts = %s", got)
	}
}

func TestParseEventIntegralNumberForms(t *testing.T) {
	e, err := domain.ParseEvent(loadFixtures(t, "valid")["integral-number-forms"])
	if err != nil {
		t.Fatal(err)
	}
	if e.Version != 1 || e.Attempt != 2 || e.DurationMS == nil || *e.DurationMS != 1500 {
		t.Errorf("got v=%d attempt=%d duration=%v", e.Version, e.Attempt, e.DurationMS)
	}
}
