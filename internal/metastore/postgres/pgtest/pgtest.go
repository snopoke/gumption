//go:build integration

// Package pgtest starts a throwaway PostgreSQL server in Docker
// (testcontainers) for integration tests, from the image compose.yaml
// names, so tests and development run the same version. Build tag
// `integration`: `just test-integration` runs these tests; `just test`
// never needs Docker.
package pgtest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

// Server is one running PostgreSQL container.
type Server struct {
	container *tcpostgres.PostgresContainer
	dsn       string // the container's default database
	next      atomic.Int64
}

// Start runs a PostgreSQL container. Call Stop when done, typically from
// TestMain.
func Start(ctx context.Context) (*Server, error) {
	img, err := ComposeImage("postgres")
	if err != nil {
		return nil, err
	}
	c, err := tcpostgres.Run(ctx, img,
		tcpostgres.WithDatabase("gumption"),
		tcpostgres.WithUsername("gumption"),
		tcpostgres.WithPassword("gumption"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("pgtest: start %s: %w", img, err), terminate(c))
	}
	dsn, err := c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return nil, errors.Join(fmt.Errorf("pgtest: %w", err), terminate(c))
	}
	return &Server{container: c, dsn: dsn}, nil
}

// Stop removes the container.
func (s *Server) Stop() error { return terminate(s.container) }

func terminate(c *tcpostgres.PostgresContainer) error {
	if c == nil {
		return nil
	}
	return testcontainers.TerminateContainer(c)
}

// NewDatabase creates an empty database for one test and returns its DSN, so
// tests that share a Server do not see each other's tables. The database is
// dropped when the test ends.
func (s *Server) NewDatabase(t testing.TB) string {
	t.Helper()
	ctx := context.WithoutCancel(t.Context())
	name := fmt.Sprintf("test_%d", s.next.Add(1))
	exec(t, ctx, s.dsn, "CREATE DATABASE "+name)
	t.Cleanup(func() { exec(t, ctx, s.dsn, "DROP DATABASE "+name+" WITH (FORCE)") })
	cfg, err := pgx.ParseConfig(s.dsn)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=disable", cfg.User, cfg.Password, cfg.Host, cfg.Port, name)
}

func exec(t testing.TB, ctx context.Context, dsn, sql string) {
	t.Helper()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := conn.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

var imageLine = regexp.MustCompile(`(?m)^  (\w+):\n(?:    .*\n|\n)*?    image: (\S+)`)

// ComposeImage returns the image compose.yaml (at the repository root) gives
// service.
func ComposeImage(service string) (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("pgtest: cannot locate the repository")
	}
	// This file is internal/metastore/postgres/pgtest/pgtest.go.
	path := filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "compose.yaml")
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return "", fmt.Errorf("pgtest: %w", err)
	}
	for _, m := range imageLine.FindAllStringSubmatch(string(b), -1) {
		if m[1] == service {
			return m[2], nil
		}
	}
	return "", fmt.Errorf("pgtest: compose.yaml has no image for service %q", service)
}
