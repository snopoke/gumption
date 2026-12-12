package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/snopoke/gumption/internal/metastore"
	"github.com/snopoke/gumption/internal/metastore/postgres/sqlcgen"
)

// Store is the PostgreSQL implementation of the metastore ports
// (metastore.ProjectStore, metastore.IngestKeyStore, metastore.UserStore,
// metastore.SessionStore). The schema must be
// migrated (Migrate) first.
type Store struct {
	pool *pgxpool.Pool
	q    *sqlcgen.Queries
	now  func() time.Time
	rand io.Reader
}

var (
	_ metastore.ProjectStore   = (*Store)(nil)
	_ metastore.IngestKeyStore = (*Store)(nil)
)

// Option configures a Store.
type Option func(*Store)

// WithClock sets the clock the store reads for creation, expiry and
// revocation times and for whether a key is active (default time.Now).
func WithClock(now func() time.Time) Option { return func(s *Store) { s.now = now } }

// WithRandom sets the source of ingest key secrets (default crypto/rand).
// Only tests change it.
func WithRandom(r io.Reader) Option { return func(s *Store) { s.rand = r } }

// NewStore returns a Store on pool.
func NewStore(pool *pgxpool.Pool, opts ...Option) *Store {
	s := &Store{pool: pool, q: sqlcgen.New(pool), now: time.Now, rand: rand.Reader}
	for _, o := range opts {
		o(s)
	}
	return s
}

// clock returns the current time at PostgreSQL's precision (microseconds), in
// UTC, so a time the store returns equals the one it stored.
func (s *Store) clock() time.Time { return s.now().UTC().Truncate(time.Microsecond) }

// CreateProject implements metastore.ProjectStore.
func (s *Store) CreateProject(ctx context.Context, slug, name string) (metastore.Project, error) {
	if err := metastore.ValidateSlug(slug); err != nil {
		return metastore.Project{}, err
	}
	if err := metastore.ValidateProjectName(name); err != nil {
		return metastore.Project{}, err
	}
	row, err := s.q.CreateProject(ctx, sqlcgen.CreateProjectParams{Slug: slug, Name: name, CreatedAt: s.clock()})
	if err != nil {
		return metastore.Project{}, mapError(err, "create project "+slug)
	}
	return project(row), nil
}

// ProjectByID implements metastore.ProjectStore.
func (s *Store) ProjectByID(ctx context.Context, id uuid.UUID) (metastore.Project, error) {
	row, err := s.q.ProjectByID(ctx, id)
	if err != nil {
		return metastore.Project{}, mapError(err, "project "+id.String())
	}
	return project(row), nil
}

// ProjectBySlug implements metastore.ProjectStore.
func (s *Store) ProjectBySlug(ctx context.Context, slug string) (metastore.Project, error) {
	row, err := s.q.ProjectBySlug(ctx, slug)
	if err != nil {
		return metastore.Project{}, mapError(err, "project "+slug)
	}
	return project(row), nil
}

// CreateIngestKey implements metastore.IngestKeyStore.
func (s *Store) CreateIngestKey(ctx context.Context, projectID uuid.UUID, name string) (metastore.NewIngestKey, error) {
	if err := metastore.ValidateKeyName(name); err != nil {
		return metastore.NewIngestKey{}, err
	}
	return s.createKey(ctx, s.q, projectID, name, s.clock())
}

func (s *Store) createKey(ctx context.Context, q *sqlcgen.Queries, projectID uuid.UUID, name string, now time.Time) (metastore.NewIngestKey, error) {
	secret, err := newSecret(s.rand)
	if err != nil {
		return metastore.NewIngestKey{}, err
	}
	row, err := q.CreateIngestKey(ctx, sqlcgen.CreateIngestKeyParams{
		ProjectID: projectID,
		Name:      name,
		Hint:      hint(secret),
		KeyHash:   hashSecret(secret),
		CreatedAt: now,
	})
	if err != nil {
		return metastore.NewIngestKey{}, mapError(err, "create ingest key for project "+projectID.String())
	}
	return metastore.NewIngestKey{IngestKey: ingestKey(row), Secret: secret}, nil
}

// RotateIngestKey implements metastore.IngestKeyStore.
func (s *Store) RotateIngestKey(ctx context.Context, projectID, keyID uuid.UUID, overlap time.Duration) (metastore.NewIngestKey, error) {
	if overlap < 0 || overlap > metastore.MaxRotationOverlap {
		return metastore.NewIngestKey{}, fmt.Errorf("%w: rotation overlap %s is outside [0, %s]",
			metastore.ErrInvalid, overlap, metastore.MaxRotationOverlap)
	}
	var created metastore.NewIngestKey
	err := s.inTx(ctx, func(q *sqlcgen.Queries) error {
		row, err := q.IngestKeyForUpdate(ctx, sqlcgen.IngestKeyForUpdateParams{ID: keyID, ProjectID: projectID})
		if err != nil {
			return mapError(err, "ingest key "+keyID.String())
		}
		now := s.clock()
		old := ingestKey(row)
		if !old.ActiveAt(now) || old.ExpiresAt != nil {
			return fmt.Errorf("%w: ingest key %s is revoked, expired or already rotated; "+
				"rotate its successor or create a new key", metastore.ErrConflict, keyID)
		}
		expires := now.Add(overlap)
		if err = q.ExpireIngestKey(ctx, sqlcgen.ExpireIngestKeyParams{ID: keyID, ExpiresAt: &expires}); err != nil {
			return mapError(err, "expire ingest key "+keyID.String())
		}
		created, err = s.createKey(ctx, q, old.ProjectID, old.Name, now)
		return err
	})
	if err != nil {
		return metastore.NewIngestKey{}, err
	}
	return created, nil
}

// RevokeIngestKey implements metastore.IngestKeyStore.
func (s *Store) RevokeIngestKey(ctx context.Context, projectID, keyID uuid.UUID) error {
	now := s.clock()
	n, err := s.q.RevokeIngestKey(ctx, sqlcgen.RevokeIngestKeyParams{ID: keyID, ProjectID: projectID, RevokedAt: &now})
	if err != nil {
		return mapError(err, "revoke ingest key "+keyID.String())
	}
	if n == 0 {
		return fmt.Errorf("%w: ingest key %s", metastore.ErrNotFound, keyID)
	}
	return nil
}

// ListIngestKeys implements metastore.IngestKeyStore.
func (s *Store) ListIngestKeys(ctx context.Context, projectID uuid.UUID) ([]metastore.IngestKey, error) {
	rows, err := s.q.ListIngestKeys(ctx, projectID)
	if err != nil {
		return nil, mapError(err, "list ingest keys of project "+projectID.String())
	}
	keys := make([]metastore.IngestKey, len(rows))
	for i, r := range rows {
		keys[i] = ingestKey(r)
	}
	return keys, nil
}

// AuthenticateIngestKey implements metastore.IngestKeyStore.
func (s *Store) AuthenticateIngestKey(ctx context.Context, secret string) (metastore.IngestKey, error) {
	if !wellFormedSecret(secret) {
		return metastore.IngestKey{}, fmt.Errorf("%w: not an ingest key", metastore.ErrNotFound)
	}
	row, err := s.q.ActiveIngestKeyByHash(ctx, sqlcgen.ActiveIngestKeyByHashParams{
		KeyHash: hashSecret(secret), At: s.clock(),
	})
	if err != nil {
		return metastore.IngestKey{}, mapError(err, "ingest key")
	}
	return ingestKey(row), nil
}

// inTx runs fn in a transaction, committing if it returns nil.
func (s *Store) inTx(ctx context.Context, fn func(*sqlcgen.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin: %w", err)
	}
	if err := fn(s.q.WithTx(tx)); err != nil {
		if rbErr := tx.Rollback(ctx); rbErr != nil {
			return errors.Join(err, fmt.Errorf("postgres: rollback: %w", rbErr))
		}
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit: %w", err)
	}
	return nil
}

// PostgreSQL error codes (https://www.postgresql.org/docs/current/errcodes-appendix.html).
const (
	pgForeignKeyViolation = "23503"
	pgUniqueViolation     = "23505"
	pgCheckViolation      = "23514"
	pgCharNotInRepertoire = "22021" // e.g. NUL in text
)

// mapError turns pgx errors into the port's errors; what says what failed.
func mapError(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: %s", metastore.ErrNotFound, what)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case pgUniqueViolation:
			return fmt.Errorf("%w: %s: already exists (%s)", metastore.ErrConflict, what, pgErr.ConstraintName)
		case pgForeignKeyViolation:
			return fmt.Errorf("%w: %s: the project or user it refers to does not exist", metastore.ErrNotFound, what)
		case pgCheckViolation, pgCharNotInRepertoire:
			return fmt.Errorf("%w: %s: %s", metastore.ErrInvalid, what, pgErr.Message)
		}
	}
	return fmt.Errorf("postgres: %s: %w", what, err)
}

func project(r sqlcgen.Project) metastore.Project {
	return metastore.Project{ID: r.ID, Slug: r.Slug, Name: r.Name, CreatedAt: r.CreatedAt.UTC()}
}

func ingestKey(r sqlcgen.IngestKey) metastore.IngestKey {
	return metastore.IngestKey{
		ID:        r.ID,
		ProjectID: r.ProjectID,
		Name:      r.Name,
		Hint:      r.Hint,
		CreatedAt: r.CreatedAt.UTC(),
		ExpiresAt: utc(r.ExpiresAt),
		RevokedAt: utc(r.RevokedAt),
	}
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
