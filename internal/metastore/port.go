// Package metastore is the public interface (port) of the metastore module.
// It owns: PostgreSQL via sqlc: projects, users, rules, dashboards, error-
// group status.
//
// So far it holds the stores for projects and their ingest keys
// (ProjectStore, IngestKeyStore), and for users and their browser sessions
// (UserStore, SessionStore); rules, dashboards and error-group status come
// with their features. The sqlc-backed PostgreSQL adapter lives
// in the subpackage postgres. Implementations live in subpackages of
// internal/metastore/, which only this module and cmd/gumption may import
// (docs/adr/0002-module-ports-and-implementations.md). Read AGENTS.md in
// this directory before changing the module.
package metastore

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Errors the stores return, wrapped with detail; test with errors.Is.
var (
	// ErrNotFound: no such project or key, or an ingest key that does not
	// authenticate (unknown, revoked or expired; the caller cannot tell which).
	ErrNotFound = errors.New("metastore: not found")
	// ErrConflict: the slug or email is taken, the key cannot change state
	// (a rotation of a revoked, expired or already rotated key), or the
	// first user already exists.
	ErrConflict = errors.New("metastore: conflict")
	// ErrInvalid: an argument breaks a rule (slug format, name length,
	// overlap window).
	ErrInvalid = errors.New("metastore: invalid")
)

// Project is a unit of ownership and access (docs/design.md -> Concepts). It
// is addressed by ID or by slug.
type Project struct {
	ID        uuid.UUID
	Slug      string
	Name      string
	CreatedAt time.Time
}

// IngestKey is a project's write-only key for POST /ingest/v1/events. The
// store keeps only a hash of its secret.
type IngestKey struct {
	ID        uuid.UUID
	ProjectID uuid.UUID
	Name      string
	// Hint is the secret's first characters (IngestKeyHintLen), to tell keys
	// apart in the UI. It does not authenticate.
	Hint      string
	CreatedAt time.Time
	// ExpiresAt is set when the key was rotated: it stops authenticating at
	// this time (the end of the overlap window). Nil: no expiry.
	ExpiresAt *time.Time
	// RevokedAt is set when the key was revoked; it stopped authenticating then.
	RevokedAt *time.Time
}

// ActiveAt reports whether the key authenticates at time at.
func (k IngestKey) ActiveAt(at time.Time) bool {
	return k.RevokedAt == nil && (k.ExpiresAt == nil || at.Before(*k.ExpiresAt))
}

// NewIngestKey is a key just created, with its secret. The secret is never
// stored and cannot be read again: show it to the user once.
type NewIngestKey struct {
	IngestKey
	Secret string
}

// ProjectStore creates and finds projects.
type ProjectStore interface {
	// CreateProject creates a project. ErrInvalid if the slug or name breaks
	// ValidateSlug or ValidateProjectName; ErrConflict if the slug is taken.
	CreateProject(ctx context.Context, slug, name string) (Project, error)
	// ProjectByID returns the project, or ErrNotFound.
	ProjectByID(ctx context.Context, id uuid.UUID) (Project, error)
	// ProjectBySlug returns the project, or ErrNotFound.
	ProjectBySlug(ctx context.Context, slug string) (Project, error)
}

// IngestKeyStore manages ingest keys. Times (creation, expiry, whether a key
// is active) come from the store's clock. Rotate and revoke take the key's
// project as well as its ID: a key of another project is ErrNotFound, so a
// handler for /projects/{p}/ingest-keys/{id} cannot reach another project's
// key by its ID.
type IngestKeyStore interface {
	// CreateIngestKey creates a key for the project. ErrNotFound if there is
	// no such project; ErrInvalid if the name breaks ValidateKeyName.
	CreateIngestKey(ctx context.Context, projectID uuid.UUID, name string) (NewIngestKey, error)
	// RotateIngestKey creates a new key with the old key's project and name,
	// and makes the old key expire after overlap (now, if overlap is 0), so
	// clients can move to the new key without dropping events. A key is
	// rotated once: ErrConflict if it is revoked, expired, or already rotated
	// (it has an expiry), so a repeated request cannot leave a second live
	// successor whose secret nobody saw. ErrNotFound for an unknown key or one
	// of another project;
	// ErrInvalid if overlap is outside [0, MaxRotationOverlap].
	RotateIngestKey(ctx context.Context, projectID, keyID uuid.UUID, overlap time.Duration) (NewIngestKey, error)
	// RevokeIngestKey stops the key authenticating now. Revoking a revoked
	// key is a no-op. ErrNotFound for an unknown key or one of another project.
	RevokeIngestKey(ctx context.Context, projectID, keyID uuid.UUID) error
	// ListIngestKeys returns the project's keys, active or not, oldest first
	// (an empty list for an unknown project).
	ListIngestKeys(ctx context.Context, projectID uuid.UUID) ([]IngestKey, error)
	// AuthenticateIngestKey returns the key whose secret this is, if it is
	// active now; otherwise ErrNotFound.
	AuthenticateIngestKey(ctx context.Context, secret string) (IngestKey, error)
}

// User is a person who logs in (docs/design.md -> Access model). The store
// keeps the password only as a hash; checking a password, and what makes an
// email or a hash valid, belongs to the identity module.
type User struct {
	ID    uuid.UUID
	Email string
	Name  string
	// PasswordHash is an argon2id hash in PHC string form.
	PasswordHash  string
	InstanceAdmin bool
	CreatedAt     time.Time
}

// Session is a browser session. The store keeps only the SHA-256 of its
// token (TokenHashLen bytes); the identity module makes and checks tokens.
type Session struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	CreatedAt time.Time
	ExpiresAt time.Time
}

// UserStore creates and finds users. Emails are compared exactly: the
// identity module normalises them (trimmed, lowercased) before calling.
type UserStore interface {
	// AnyUser reports whether at least one user exists.
	AnyUser(ctx context.Context) (bool, error)
	// CreateFirstUser creates the first user, as instance admin, if no user
	// exists; otherwise ErrConflict. Concurrent calls create one user at most.
	// ErrInvalid if a field breaks the schema's rules.
	CreateFirstUser(ctx context.Context, email, name, passwordHash string) (User, error)
	// UserByEmail returns the user with this (normalised) email, or ErrNotFound.
	UserByEmail(ctx context.Context, email string) (User, error)
}

// SessionStore keeps browser sessions. Times come from the store's clock.
type SessionStore interface {
	// CreateSession stores a session of the user that expires after ttl
	// (positive). It also deletes the user's expired sessions. ErrNotFound
	// if there is no such user; ErrConflict if the hash is taken; ErrInvalid
	// if tokenHash is not TokenHashLen bytes or ttl is not positive.
	CreateSession(ctx context.Context, userID uuid.UUID, tokenHash []byte, ttl time.Duration) (Session, error)
	// ActiveSession returns the session whose token hashes to tokenHash and
	// its user, if it has not expired; otherwise ErrNotFound.
	ActiveSession(ctx context.Context, tokenHash []byte) (Session, User, error)
	// DeleteSession deletes the session whose token hashes to tokenHash.
	// Deleting a session that does not exist is a no-op.
	DeleteSession(ctx context.Context, tokenHash []byte) error
}

// TokenHashLen is the length of a session token hash (SHA-256).
const TokenHashLen = 32

const (
	// MaxRotationOverlap is the longest overlap window RotateIngestKey
	// accepts.
	MaxRotationOverlap = 30 * 24 * time.Hour
	// IngestKeyHintLen is the length of IngestKey.Hint.
	IngestKeyHintLen = 12
	// MaxProjectNameLen and MaxKeyNameLen are in characters.
	MaxProjectNameLen = 200
	MaxKeyNameLen     = 200
)

// Slugs are 1-63 lowercase letters, digits and hyphens, starting and ending
// with a letter or digit (a DNS label), and never shaped like a UUID, since
// API paths accept a project's ID or slug. schema/postgres enforces the same.
var slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidateSlug returns an ErrInvalid error if slug is not a valid project slug.
func ValidateSlug(slug string) error {
	if !slugPattern.MatchString(slug) {
		return fmt.Errorf("%w: slug %q: use 1-63 lowercase letters, digits and hyphens, "+
			"starting and ending with a letter or digit", ErrInvalid, slug)
	}
	if _, err := uuid.Parse(slug); err == nil {
		return fmt.Errorf("%w: slug %q has the form of a UUID", ErrInvalid, slug)
	}
	return nil
}

// ValidateProjectName returns an ErrInvalid error unless name has 1 to
// MaxProjectNameLen characters.
func ValidateProjectName(name string) error {
	if n := utf8.RuneCountInString(name); n == 0 || n > MaxProjectNameLen || !validText(name) {
		return fmt.Errorf("%w: project name must be valid UTF-8 of 1-%d characters, without NUL", ErrInvalid, MaxProjectNameLen)
	}
	return nil
}

// ValidateKeyName returns an ErrInvalid error unless name has at most
// MaxKeyNameLen characters (it may be empty).
func ValidateKeyName(name string) error {
	if utf8.RuneCountInString(name) > MaxKeyNameLen || !validText(name) {
		return fmt.Errorf("%w: ingest key name must be valid UTF-8 of at most %d characters, without NUL", ErrInvalid, MaxKeyNameLen)
	}
	return nil
}

// validText reports whether s can be stored in a PostgreSQL text column:
// valid UTF-8 without NUL (PostgreSQL rejects U+0000 in text).
func validText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}
