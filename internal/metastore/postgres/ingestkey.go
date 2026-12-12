package postgres

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"strings"

	"github.com/snopoke/gumption/internal/metastore"
)

// An ingest key's secret is IngestKeyPrefix followed by 32 random bytes in
// unpadded base64url (43 characters). The prefix lets secret scanners and
// people recognise a leaked key.
const (
	IngestKeyPrefix = "gik_"
	secretBytes     = 32
	secretLen       = len(IngestKeyPrefix) + 43
)

// newSecret returns a fresh ingest key secret read from r.
func newSecret(r io.Reader) (string, error) {
	b := make([]byte, secretBytes)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", fmt.Errorf("postgres: ingest key secret: %w", err)
	}
	return IngestKeyPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// wellFormedSecret reports whether s has the shape newSecret gives, so a
// malformed bearer token is turned away without a query.
func wellFormedSecret(s string) bool {
	if len(s) != secretLen || !strings.HasPrefix(s, IngestKeyPrefix) {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(s[len(IngestKeyPrefix):])
	return err == nil && len(b) == secretBytes
}

// hashSecret is what the store keeps instead of the secret. The secret is 256
// random bits, so an unsalted SHA-256 cannot be reversed by guessing, and it
// lets AuthenticateIngestKey find the key with one indexed lookup.
func hashSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// hint is the part of the secret shown in key lists.
func hint(secret string) string { return secret[:metastore.IngestKeyHintLen] }
