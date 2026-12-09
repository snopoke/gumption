package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestMigrateFlags(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantErr  string
	}{
		{"help", []string{"migrate", "-h"}, 0, "-postgres DSN"},
		{"unknown flag", []string{"migrate", "--nope"}, 2, "flag provided but not defined"},
		{"extra argument", []string{"migrate", "up"}, 2, `unexpected argument "up"`},
		{"bad postgres DSN", []string{"migrate", "--postgres", "::"}, 1, "gumption migrate: postgres:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != tt.wantCode {
				t.Errorf("exit code = %d, want %d (stderr %q)", code, tt.wantCode, stderr.String())
			}
			if !strings.Contains(stderr.String(), tt.wantErr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantErr)
			}
		})
	}
}

func TestMigrateDSNFromEnvironment(t *testing.T) {
	if got := firstSet("", "", "default"); got != "default" {
		t.Errorf("nothing set: got %q, want the default", got)
	}
	if got := firstSet("", "env", "default"); got != "env" {
		t.Errorf("environment set: got %q, want it", got)
	}
	if got := firstSet("flag", "env", "default"); got != "flag" {
		t.Errorf("flag set: got %q, want it", got)
	}
	// Without the flag, the DSN comes from the environment.
	var stdout, stderr bytes.Buffer
	t.Setenv(envPostgresDSN, "::")
	if code := run([]string{"migrate"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "postgres:") {
		t.Errorf("exit %d, stderr %q; want the bad DSN from %s to fail", code, stderr.String(), envPostgresDSN)
	}
}

func TestMigrateHelpHidesEnvironmentDSN(t *testing.T) {
	t.Setenv(envPostgresDSN, "postgres://u:s3cret@db/x")
	t.Setenv(envClickHouseDSN, "clickhouse://u:s3cret@ch/x")
	var stdout, stderr bytes.Buffer
	run([]string{"migrate", "-h"}, &stdout, &stderr)
	if strings.Contains(stderr.String(), "s3cret") {
		t.Errorf("help prints a DSN from the environment: %q", stderr.String())
	}
}

func TestUsageListsMigrate(t *testing.T) {
	if !strings.Contains(usage, "migrate") {
		t.Error("usage does not list migrate")
	}
}
