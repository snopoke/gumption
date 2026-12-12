package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/snopoke/gumption/internal/metastore"
	"github.com/snopoke/gumption/internal/metastore/postgres/sqlcgen"
)

var (
	_ metastore.UserStore    = (*Store)(nil)
	_ metastore.SessionStore = (*Store)(nil)
)

// AnyUser implements metastore.UserStore.
func (s *Store) AnyUser(ctx context.Context) (bool, error) {
	anyUser, err := s.q.AnyUser(ctx)
	if err != nil {
		return false, mapError(err, "count users")
	}
	return anyUser, nil
}

// CreateFirstUser implements metastore.UserStore. The users table is locked
// for the transaction, so of two concurrent calls one waits, sees the other's
// user, and gets ErrConflict.
func (s *Store) CreateFirstUser(ctx context.Context, email, name, passwordHash string) (metastore.User, error) {
	var created metastore.User
	err := s.inTx(ctx, func(q *sqlcgen.Queries) error {
		if err := q.LockUsers(ctx); err != nil {
			return mapError(err, "lock users")
		}
		anyUser, err := q.AnyUser(ctx)
		if err != nil {
			return mapError(err, "count users")
		}
		if anyUser {
			return fmt.Errorf("%w: the first user already exists", metastore.ErrConflict)
		}
		row, err := q.CreateUser(ctx, sqlcgen.CreateUserParams{
			Email:         email,
			Name:          name,
			PasswordHash:  passwordHash,
			InstanceAdmin: true,
			CreatedAt:     s.clock(),
		})
		if err != nil {
			return mapError(err, "create user")
		}
		created = user(row)
		return nil
	})
	if err != nil {
		return metastore.User{}, err
	}
	return created, nil
}

// UserByEmail implements metastore.UserStore.
func (s *Store) UserByEmail(ctx context.Context, email string) (metastore.User, error) {
	row, err := s.q.UserByEmail(ctx, email)
	if err != nil {
		return metastore.User{}, mapError(err, "user")
	}
	return user(row), nil
}

// CreateSession implements metastore.SessionStore.
func (s *Store) CreateSession(ctx context.Context, userID uuid.UUID, tokenHash []byte, ttl time.Duration) (metastore.Session, error) {
	if len(tokenHash) != metastore.TokenHashLen {
		return metastore.Session{}, fmt.Errorf("%w: session token hash is %d bytes, want %d",
			metastore.ErrInvalid, len(tokenHash), metastore.TokenHashLen)
	}
	if ttl <= 0 {
		return metastore.Session{}, fmt.Errorf("%w: session lifetime %s is not positive", metastore.ErrInvalid, ttl)
	}
	now := s.clock()
	var created metastore.Session
	err := s.inTx(ctx, func(q *sqlcgen.Queries) error {
		if _, err := q.DeleteExpiredSessions(ctx, sqlcgen.DeleteExpiredSessionsParams{UserID: userID, At: now}); err != nil {
			return mapError(err, "delete expired sessions")
		}
		row, err := q.CreateSession(ctx, sqlcgen.CreateSessionParams{
			UserID:    userID,
			TokenHash: tokenHash,
			CreatedAt: now,
			ExpiresAt: now.Add(ttl).Truncate(time.Microsecond),
		})
		if err != nil {
			return mapError(err, "create session for user "+userID.String())
		}
		created = session(row)
		return nil
	})
	if err != nil {
		return metastore.Session{}, err
	}
	return created, nil
}

// ActiveSession implements metastore.SessionStore.
func (s *Store) ActiveSession(ctx context.Context, tokenHash []byte) (metastore.Session, metastore.User, error) {
	row, err := s.q.ActiveSessionByHash(ctx, sqlcgen.ActiveSessionByHashParams{TokenHash: tokenHash, At: s.clock()})
	if err != nil {
		return metastore.Session{}, metastore.User{}, mapError(err, "session")
	}
	return session(row.Session), user(row.User), nil
}

// DeleteSession implements metastore.SessionStore.
func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	if _, err := s.q.DeleteSessionByHash(ctx, tokenHash); err != nil {
		return mapError(err, "delete session")
	}
	return nil
}

func user(r sqlcgen.User) metastore.User {
	return metastore.User{
		ID:            r.ID,
		Email:         r.Email,
		Name:          r.Name,
		PasswordHash:  r.PasswordHash,
		InstanceAdmin: r.InstanceAdmin,
		CreatedAt:     r.CreatedAt.UTC(),
	}
}

func session(r sqlcgen.Session) metastore.Session {
	return metastore.Session{ID: r.ID, UserID: r.UserID, CreatedAt: r.CreatedAt.UTC(), ExpiresAt: r.ExpiresAt.UTC()}
}
