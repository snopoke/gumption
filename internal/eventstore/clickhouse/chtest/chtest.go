//go:build integration

// Package chtest starts a throwaway ClickHouse server in Docker
// (testcontainers) for integration tests, from the image compose.yaml names
// and with the same low-memory configuration (deploy/clickhouse), so tests
// and development run the same server. Build tag `integration`:
// `just test-integration` runs these tests; `just test` never needs Docker.
package chtest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"

	"github.com/testcontainers/testcontainers-go"
	tcclickhouse "github.com/testcontainers/testcontainers-go/modules/clickhouse"
)

// Server is one running ClickHouse container.
type Server struct {
	container *tcclickhouse.ClickHouseContainer
	// DSN reaches the server's database over the native protocol.
	DSN string
}

// Start runs a ClickHouse container. Call Stop when done, typically from
// TestMain.
func Start(ctx context.Context) (*Server, error) {
	root, err := repoRoot()
	if err != nil {
		return nil, err
	}
	img, err := composeImage(root, "clickhouse")
	if err != nil {
		return nil, err
	}
	conf := filepath.Join(root, "deploy", "clickhouse")
	c, err := tcclickhouse.Run(ctx, img,
		tcclickhouse.WithDatabase("gumption"),
		tcclickhouse.WithUsername("gumption"),
		tcclickhouse.WithPassword("gumption"),
		// The same paths compose.yaml mounts them at.
		testcontainers.WithFiles(
			testcontainers.ContainerFile{
				HostFilePath:      filepath.Join(conf, "low-memory.xml"),
				ContainerFilePath: "/etc/clickhouse-server/config.d/low-memory.xml",
				FileMode:          0o644,
			},
			testcontainers.ContainerFile{
				HostFilePath:      filepath.Join(conf, "low-memory-users.xml"),
				ContainerFilePath: "/etc/clickhouse-server/users.d/low-memory-users.xml",
				FileMode:          0o644,
			},
		),
	)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("chtest: start %s: %w", img, err), terminate(c))
	}
	dsn, err := c.ConnectionString(ctx)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("chtest: %w", err), terminate(c))
	}
	return &Server{container: c, DSN: dsn}, nil
}

// Stop removes the container.
func (s *Server) Stop() error { return terminate(s.container) }

func terminate(c *tcclickhouse.ClickHouseContainer) error {
	if c == nil {
		return nil
	}
	return testcontainers.TerminateContainer(c)
}

func repoRoot() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("chtest: cannot locate the repository")
	}
	// This file is internal/eventstore/clickhouse/chtest/chtest.go.
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", "..")), nil
}

var imageLine = regexp.MustCompile(`(?m)^  (\w+):\n(?:    .*\n|\n)*?    image: (\S+)`)

// composeImage returns the image compose.yaml gives service.
func composeImage(root, service string) (string, error) {
	b, err := os.ReadFile(filepath.Clean(filepath.Join(root, "compose.yaml")))
	if err != nil {
		return "", fmt.Errorf("chtest: %w", err)
	}
	for _, m := range imageLine.FindAllStringSubmatch(string(b), -1) {
		if m[1] == service {
			return m[2], nil
		}
	}
	return "", fmt.Errorf("chtest: compose.yaml has no image for service %q", service)
}
