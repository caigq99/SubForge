package storage

import (
	"context"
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

const shareTokenBytes = 32

var ErrShareTokenInvalid = errors.New("share token is invalid")
var ErrShareTokenCollectionNotFound = errors.New("share token collection not found")

type ShareToken struct {
	ID           int64   `json:"id"`
	CollectionID int64   `json:"collectionId"`
	CreatedAt    string  `json:"createdAt"`
	ExpiresAt    *string `json:"expiresAt"`
	RevokedAt    *string `json:"revokedAt"`
}

type CreatedShareToken struct {
	ShareToken
	Token string `json:"token"`
}

func CreateShareToken(ctx context.Context, db *sql.DB, collectionID int64, expiresAt *time.Time) (CreatedShareToken, error) {
	return createShareToken(ctx, db, collectionID, expiresAt, time.Now, rand.Reader)
}

func createShareToken(ctx context.Context, db *sql.DB, collectionID int64, expiresAt *time.Time, now func() time.Time, random io.Reader) (CreatedShareToken, error) {
	if collectionID <= 0 {
		return CreatedShareToken{}, &ValidationError{"collectionId", "must be a positive integer"}
	}
	current := now().UTC()
	if expiresAt != nil && !expiresAt.After(current) {
		return CreatedShareToken{}, &ValidationError{"expiresAt", "must be in the future"}
	}
	if db == nil {
		return CreatedShareToken{}, errors.New("create share token: database is nil")
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM collections WHERE id=?`, collectionID).Scan(&count); err != nil {
		return CreatedShareToken{}, errors.New("create share token: check collection")
	}
	if count == 0 {
		return CreatedShareToken{}, ErrShareTokenCollectionNotFound
	}
	secret := make([]byte, shareTokenBytes)
	if _, err := io.ReadFull(random, secret); err != nil {
		return CreatedShareToken{}, errors.New("create share token: generate token")
	}
	token := base64.RawURLEncoding.EncodeToString(secret)
	digest := sha256.Sum256([]byte(token))
	created := current.Format(time.RFC3339Nano)
	var expires *string
	if expiresAt != nil {
		value := expiresAt.UTC().Format(time.RFC3339Nano)
		expires = &value
	}
	result, err := db.ExecContext(ctx, `INSERT INTO share_tokens(collection_id,token_hash,expires_at,created_at) VALUES(?,?,?,?)`, collectionID, hex.EncodeToString(digest[:]), expires, created)
	if err != nil {
		return CreatedShareToken{}, errors.New("create share token")
	}
	id, err := result.LastInsertId()
	if err != nil {
		return CreatedShareToken{}, errors.New("create share token: read inserted id")
	}
	return CreatedShareToken{ShareToken: ShareToken{ID: id, CollectionID: collectionID, CreatedAt: created, ExpiresAt: expires}, Token: token}, nil
}

// ListShareTokens exposes metadata only; token hashes never leave the storage layer.
func ListShareTokens(ctx context.Context, db *sql.DB, collectionID int64) ([]ShareToken, error) {
	if db == nil {
		return nil, errors.New("list share tokens: database is nil")
	}
	rows, err := db.QueryContext(ctx, `SELECT id,collection_id,created_at,expires_at,revoked_at FROM share_tokens WHERE collection_id=? ORDER BY id`, collectionID)
	if err != nil {
		return nil, errors.New("list share tokens")
	}
	defer rows.Close()
	items := []ShareToken{}
	for rows.Next() {
		var item ShareToken
		if err := rows.Scan(&item.ID, &item.CollectionID, &item.CreatedAt, &item.ExpiresAt, &item.RevokedAt); err != nil {
			return nil, errors.New("list share tokens")
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.New("list share tokens")
	}
	return items, nil
}

func RevokeShareToken(ctx context.Context, db *sql.DB, id int64) error {
	return revokeShareToken(ctx, db, 0, id)
}

func RevokeCollectionShareToken(ctx context.Context, db *sql.DB, collectionID, id int64) error {
	return revokeShareToken(ctx, db, collectionID, id)
}

func revokeShareToken(ctx context.Context, db *sql.DB, collectionID, id int64) error {
	if db == nil {
		return errors.New("revoke share token: database is nil")
	}
	query := `UPDATE share_tokens SET revoked_at=COALESCE(revoked_at,?) WHERE id=?`
	args := []any{time.Now().UTC().Format(time.RFC3339Nano), id}
	if collectionID > 0 {
		query += ` AND collection_id=?`
		args = append(args, collectionID)
	}
	result, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return errors.New("revoke share token")
	}
	n, err := result.RowsAffected()
	if err != nil {
		return errors.New("revoke share token")
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ValidateShareToken deliberately returns the same error for malformed, unknown,
// revoked and expired credentials. SHA-256 is sufficient for the 256-bit random token.
func ValidateShareToken(ctx context.Context, db *sql.DB, token string) (ShareToken, error) {
	return validateShareToken(ctx, db, token, time.Now)
}

func validateShareToken(ctx context.Context, db *sql.DB, token string, now func() time.Time) (ShareToken, error) {
	if db == nil || len(token) != base64.RawURLEncoding.EncodedLen(shareTokenBytes) {
		return ShareToken{}, ErrShareTokenInvalid
	}
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(decoded) != shareTokenBytes || base64.RawURLEncoding.EncodeToString(decoded) != token {
		return ShareToken{}, ErrShareTokenInvalid
	}
	digest := sha256.Sum256([]byte(token))
	var item ShareToken
	var stored string
	if err := db.QueryRowContext(ctx, `SELECT id,collection_id,created_at,expires_at,revoked_at,token_hash FROM share_tokens WHERE token_hash=?`, hex.EncodeToString(digest[:])).Scan(&item.ID, &item.CollectionID, &item.CreatedAt, &item.ExpiresAt, &item.RevokedAt, &stored); err != nil {
		return ShareToken{}, ErrShareTokenInvalid
	}
	storedBytes, err := hex.DecodeString(stored)
	if err != nil || subtle.ConstantTimeCompare(digest[:], storedBytes) != 1 || item.RevokedAt != nil {
		return ShareToken{}, ErrShareTokenInvalid
	}
	if item.ExpiresAt != nil {
		expiresAt, err := time.Parse(time.RFC3339Nano, *item.ExpiresAt)
		if err != nil || !expiresAt.After(now().UTC()) {
			return ShareToken{}, ErrShareTokenInvalid
		}
	}
	return item, nil
}
