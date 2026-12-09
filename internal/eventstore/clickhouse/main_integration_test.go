//go:build integration

package clickhouse_test

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/snopoke/gumption/internal/eventstore/clickhouse/chtest"
)

// server is the ClickHouse container every test in this package shares.
var server *chtest.Server

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	var err error
	server, err = chtest.Start(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	code := m.Run()
	if err := server.Stop(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return code
}
