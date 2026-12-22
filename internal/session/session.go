package session

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"time"
)

const (
	DefaultLifetime = 7 * 24 * time.Hour
	tokenBytes      = 32
)

var ErrInvalid = errors.New("invalid session")

// Options controls session creation and validation. Now and Random are
// injectable so lifecycle tests do not need to wait for wall-clock time.
type Options struct {
	Lifetime time.Duration
	Now      func() time.Time
	Random   io.Reader
}

type Service struct {
	db       *sql.DB
	lifetime time.Duration
	now      func() time.Time
	random   io.Reader
}

type Session struct {
	ID        int64
	CreatedAt time.Time
	ExpiresAt time.Time
	RevokedAt *time.Time
}

type Created struct {
	Session
	Token string
}

func New(db *sql.DB) *Service {
	return NewWithOptions(db, Options{})
}

func NewWithOptions(db *sql.DB, options Options) *Service {
	lifetime := options.Lifetime
	if lifetime <= 0 {
		lifetime = DefaultLifetime
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	random := options.Random
	if random == nil {
		random = rand.Reader
	}
	return &Service{db: db, lifetime: lifetime, now: now, random: random}
}

func (s *Service) Create(ctx context.Context) (Created, error) {
	if s == nil || s.db == nil {
		return Created{}, errors.New("create session: database is unavailable")
	}
	raw := make([]byte, tokenBytes)
	if _, err := io.ReadFull(s.random, raw); err != nil {
		return Created{}, errors.New("create session: generate token")
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	hash := hex.EncodeToString(digest[:])

	created := s.now().UTC()
	expires := created.Add(s.lifetime)
	csrf := make([]byte, tokenBytes)
	if _, err := io.ReadFull(s.random, csrf); err != nil {
		return Created{}, errors.New("create session: generate csrf secret")
	}
	csrfDigest := sha256.Sum256(csrf)
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions(session_hash,expires_at,csrf_hash,created_at)
		VALUES(?,?,?,?)`, hash, formatTime(expires), hex.EncodeToString(csrfDigest[:]), formatTime(created))
	if err != nil {
		return Created{}, errors.New("create session")
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Created{}, errors.New("create session: read id")
	}
	return Created{Session: Session{ID: id, CreatedAt: created, ExpiresAt: expires}, Token: token}, nil
}

func (s *Service) Validate(ctx context.Context, token string) (Session, error) {
	if s == nil || s.db == nil || !validToken(token) {
		return Session{}, ErrInvalid
	}
	digest := sha256.Sum256([]byte(token))
	var stored string
	var item Session
	var expires, created, revoked sql.NullString
	if err := s.db.QueryRowContext(ctx, `
		SELECT id,session_hash,created_at,expires_at,revoked_at
		FROM sessions WHERE session_hash=?`, hex.EncodeToString(digest[:])).Scan(
		&item.ID, &stored, &created, &expires, &revoked); err != nil {
		return Session{}, ErrInvalid
	}
	storedBytes, err := hex.DecodeString(stored)
	if err != nil || subtle.ConstantTimeCompare(digest[:], storedBytes) != 1 {
		return Session{}, ErrInvalid
	}
	item.CreatedAt, err = parseTime(created.String)
	if err != nil {
		return Session{}, ErrInvalid
	}
	item.ExpiresAt, err = parseTime(expires.String)
	if err != nil {
		return Session{}, ErrInvalid
	}
	if revoked.Valid {
		revokedAt, parseErr := parseTime(revoked.String)
		if parseErr != nil {
			return Session{}, ErrInvalid
		}
		item.RevokedAt = &revokedAt
	}
	if item.RevokedAt != nil || !s.now().UTC().Before(item.ExpiresAt) {
		return Session{}, ErrInvalid
	}
	return item, nil
}

func (s *Service) CSRFToken(ctx context.Context, sessionToken string) (string, error) {
	if s == nil || s.db == nil || !validToken(sessionToken) {
		return "", ErrInvalid
	}
	if _, err := s.Validate(ctx, sessionToken); err != nil {
		return "", ErrInvalid
	}
	sessionDigest := sha256.Sum256([]byte(sessionToken))
	var storedHex string
	if err := s.db.QueryRowContext(ctx, `SELECT csrf_hash FROM sessions WHERE session_hash=?`, hex.EncodeToString(sessionDigest[:])).Scan(&storedHex); err != nil {
		return "", ErrInvalid
	}
	stored, err := hex.DecodeString(storedHex)
	if err != nil || len(stored) != sha256.Size {
		return "", ErrInvalid
	}
	return deriveCSRFToken(sessionToken, stored), nil
}

func (s *Service) ValidateCSRF(ctx context.Context, sessionToken, csrfToken string) error {
	if !validToken(csrfToken) {
		return ErrInvalid
	}
	expected, err := s.CSRFToken(ctx, sessionToken)
	if err != nil || subtle.ConstantTimeCompare([]byte(expected), []byte(csrfToken)) != 1 {
		return ErrInvalid
	}
	return nil
}

func deriveCSRFToken(sessionToken string, nonceHash []byte) string {
	mac := hmac.New(sha256.New, []byte(sessionToken))
	_, _ = mac.Write(nonceHash)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Service) Revoke(ctx context.Context, token string) error {
	if s == nil || s.db == nil || !validToken(token) {
		return ErrInvalid
	}
	digest := sha256.Sum256([]byte(token))
	result, err := s.db.ExecContext(ctx, `
		UPDATE sessions SET revoked_at=COALESCE(revoked_at,?)
		WHERE session_hash=? AND revoked_at IS NULL`, formatTime(s.now().UTC()), hex.EncodeToString(digest[:]))
	if err != nil {
		return errors.New("revoke session")
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		// Revoke is intentionally idempotent for logout, but malformed or unknown
		// tokens never expose whether a session existed.
		return nil
	}
	return nil
}

func validToken(token string) bool {
	if len(token) != base64.RawURLEncoding.EncodedLen(tokenBytes) {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil && len(decoded) == tokenBytes && base64.RawURLEncoding.EncodeToString(decoded) == token
}

func formatTime(value time.Time) string { return value.UTC().Format(time.RFC3339Nano) }

func parseTime(value string) (time.Time, error) { return time.Parse(time.RFC3339Nano, value) }
