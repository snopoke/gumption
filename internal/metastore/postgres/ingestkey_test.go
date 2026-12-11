package postgres

import (
	"bytes"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/snopoke/gumption/internal/metastore"
)

func TestNewSecretShape(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		s, err := newSecret(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(s, IngestKeyPrefix) || len(s) != secretLen || !wellFormedSecret(s) {
			t.Fatalf("secret %q: want %s + 43 base64url characters", s, IngestKeyPrefix)
		}
		if seen[s] {
			t.Fatalf("secret %q generated twice", s)
		}
		seen[s] = true
	}
}

func TestNewSecretReadError(t *testing.T) {
	if _, err := newSecret(iotest.ErrReader(errors.New("boom"))); err == nil {
		t.Fatal("want an error when the random source fails")
	}
	if _, err := newSecret(bytes.NewReader(make([]byte, secretBytes-1))); err == nil {
		t.Fatal("want an error on a short read")
	}
}

func TestWellFormedSecret(t *testing.T) {
	good, err := newSecret(bytes.NewReader(bytes.Repeat([]byte{0xfb}, secretBytes)))
	if err != nil {
		t.Fatal(err)
	}
	if !wellFormedSecret(good) {
		t.Fatalf("%q should be well formed", good)
	}
	bad := []string{
		"",
		good[:len(good)-1],
		good + "A",
		"xik_" + good[len(IngestKeyPrefix):],
		good[:len(good)-1] + "=", // padding
		good[:len(good)-1] + "+", // standard base64, not base64url
		good[:len(good)-1] + "B", // non-zero trailing bits (not canonical)
		"Bearer " + good,
	}
	for _, s := range bad {
		if wellFormedSecret(s) {
			t.Errorf("wellFormedSecret(%q) = true, want false", s)
		}
	}
}

func TestHashAndHint(t *testing.T) {
	s, err := newSecret(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	h := hashSecret(s)
	if len(h) != 32 || bytes.Contains(h, []byte(s)) || !bytes.Equal(h, hashSecret(s)) {
		t.Fatalf("hashSecret: want a stable 32-byte digest, got %x", h)
	}
	if got := hint(s); len(got) != metastore.IngestKeyHintLen || !strings.HasPrefix(s, got) {
		t.Fatalf("hint(%q) = %q", s, got)
	}
}
