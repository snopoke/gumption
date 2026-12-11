package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestMigrateFlags(t *testing.T) {
	clearConfigEnv(t)
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantErr  string
	}{
		{"help", []string{"migrate", "-h"}, 0, "-postgres DSN"},
		{"unknown flag", []string{"migrate", "--nope"}, 2, "flag provided but not defined"},
		{"extra argument", []string{"migrate", "up"}, 2, `unexpected argument "up"`},
		{"invalid postgres DSN", []string{"migrate", "--postgres", "::"}, 1, "--postgres: postgres.dsn: is neither a postgres:// URL nor key=value pairs"},
		{"unusable postgres DSN", []string{"migrate", "--postgres", "host=db port=notaport"}, 1, "gumption migrate: postgres:"},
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
	clearConfigEnv(t)
	// Without the flag, the DSN comes from the environment.
	var stdout, stderr bytes.Buffer
	t.Setenv("GUMPTION_POSTGRES_DSN", "host=db port=notaport")
	if code := run([]string{"migrate"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "postgres:") {
		t.Errorf("exit %d, stderr %q; want the bad DSN from GUMPTION_POSTGRES_DSN to fail", code, stderr.String())
	}
}

func TestMigrateRejectsInvalidConfiguration(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("GUMPTION_CLICKHOUSE_DSN", "mysql://u:s3cret@ch/x")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"migrate"}, &stdout, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	want := `$GUMPTION_CLICKHOUSE_DSN: clickhouse.dsn: has the scheme "mysql"`
	if !strings.Contains(stderr.String(), want) || strings.Contains(stderr.String(), "s3cret") {
		t.Errorf("stderr = %q, want it to contain %q and no secret", stderr.String(), want)
	}
}

func TestMigrateHelpHidesEnvironmentDSN(t *testing.T) {
	t.Setenv("GUMPTION_POSTGRES_DSN", "postgres://u:s3cret@db/x")
	t.Setenv("GUMPTION_CLICKHOUSE_DSN", "clickhouse://u:s3cret@ch/x")
	var stdout, stderr bytes.Buffer
	run([]string{"migrate", "-h"}, &stdout, &stderr)
	if strings.Contains(stderr.String(), "s3cret") || strings.Contains(stderr.String(), "gumption:gumption") {
		t.Errorf("help prints a DSN: %q", stderr.String())
	}
}

func TestUsageListsMigrate(t *testing.T) {
	if !strings.Contains(usage, "migrate") {
		t.Error("usage does not list migrate")
	}
}
