package metastore_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/snopoke/gumption/internal/metastore"
)

func TestValidateSlug(t *testing.T) {
	valid := []string{"a", "0", "ocs-prod", "a-b-c", "x1", strings.Repeat("a", 63),
		"0123456789abcdef0123456789abcde",          // 31 hex digits: not a UUID
		"0123456789-abcdef-0123-4567-89abcdef0123", // hyphens in the wrong places
	}
	for _, s := range valid {
		if err := metastore.ValidateSlug(s); err != nil {
			t.Errorf("ValidateSlug(%q) = %v, want nil", s, err)
		}
	}
	invalid := []string{"", "-a", "a-", "A", "ocs_prod", "ocs prod", "é", strings.Repeat("a", 64),
		"0190a6d2-7b3c-7def-8123-456789abcdef", // a UUID, which API paths would read as an ID
		"0190a6d27b3c7def8123456789abcdef",     // 32 hex digits: uuid.Parse accepts it too
	}
	for _, s := range invalid {
		if err := metastore.ValidateSlug(s); !errors.Is(err, metastore.ErrInvalid) {
			t.Errorf("ValidateSlug(%q) = %v, want ErrInvalid", s, err)
		}
	}
}

func TestValidateNames(t *testing.T) {
	if err := metastore.ValidateProjectName(strings.Repeat("é", metastore.MaxProjectNameLen)); err != nil {
		t.Errorf("200 characters: %v", err)
	}
	for _, n := range []string{"", strings.Repeat("a", metastore.MaxProjectNameLen+1), "\xff", "a\x00b"} {
		if err := metastore.ValidateProjectName(n); !errors.Is(err, metastore.ErrInvalid) {
			t.Errorf("ValidateProjectName(%q) = %v, want ErrInvalid", n, err)
		}
	}
	for _, n := range []string{"", "ci", strings.Repeat("é", metastore.MaxKeyNameLen)} {
		if err := metastore.ValidateKeyName(n); err != nil {
			t.Errorf("ValidateKeyName(%q) = %v", n, err)
		}
	}
	for _, n := range []string{strings.Repeat("a", metastore.MaxKeyNameLen+1), "\xff", "\x00"} {
		if err := metastore.ValidateKeyName(n); !errors.Is(err, metastore.ErrInvalid) {
			t.Errorf("ValidateKeyName(%q) = %v, want ErrInvalid", n, err)
		}
	}
}

func TestIngestKeyActiveAt(t *testing.T) {
	t0 := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	later := t0.Add(time.Hour)
	cases := []struct {
		name string
		key  metastore.IngestKey
		at   time.Time
		want bool
	}{
		{"no expiry", metastore.IngestKey{}, later, true},
		{"before expiry", metastore.IngestKey{ExpiresAt: &later}, t0, true},
		{"at expiry", metastore.IngestKey{ExpiresAt: &later}, later, false},
		{"revoked", metastore.IngestKey{RevokedAt: &t0}, t0, false},
	}
	for _, c := range cases {
		if got := c.key.ActiveAt(c.at); got != c.want {
			t.Errorf("%s: ActiveAt = %v, want %v", c.name, got, c.want)
		}
	}
}
