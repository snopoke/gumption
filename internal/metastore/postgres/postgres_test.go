package postgres

import (
	"context"
	"strings"
	"testing"
)

func TestOpenLazyDoesNotConnect(t *testing.T) {
	// Nothing listens on port 1; a lazy pool must not notice.
	pool, err := OpenLazy(context.Background(), "postgres://u:p@127.0.0.1:1/db?sslmode=disable")
	if err != nil {
		t.Fatalf("OpenLazy: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(context.Background()); err == nil {
		t.Error("ping of a closed port succeeded")
	}
}

func TestOpenLazyRefusesBadDSNs(t *testing.T) {
	for _, dsn := range []string{"", "postgres://u:p@127.0.0.1:notaport/db"} {
		if _, err := OpenLazy(context.Background(), dsn); err == nil || !strings.HasPrefix(err.Error(), "postgres: ") {
			t.Errorf("OpenLazy(%q) error = %v, want a postgres: error", dsn, err)
		}
	}
}
