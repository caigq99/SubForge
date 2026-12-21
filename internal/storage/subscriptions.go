package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
)

const (
	MaxSubscriptionNameRunes         = 128
	MaxSubscriptionURLBytes          = 8192
	MaxSubscriptionContentBytes      = 10 << 20
	MaxSubscriptionParseOptionsBytes = 64 << 10
)

var (
	ErrNotFound = errors.New("resource not found")
	ErrConflict = errors.New("resource name conflict")
)

type ValidationError struct{ Field, Message string }

func (e *ValidationError) Error() string { return e.Field + ": " + e.Message }

type Subscription struct {
	ID           int64           `json:"id"`
	Name         string          `json:"name"`
	SourceType   string          `json:"sourceType"`
	URL          *string         `json:"url"`
	Content      *string         `json:"content"`
	ParseOptions json.RawMessage `json:"parseOptions"`
	Enabled      bool            `json:"enabled"`
	CreatedAt    string          `json:"createdAt"`
	UpdatedAt    string          `json:"updatedAt"`
}

func ValidateSubscription(s *Subscription) error {
	var err error
	if s.Name, err = validateName(s.Name); err != nil {
		return err
	}
	if s.SourceType != "remote" && s.SourceType != "text" {
		return &ValidationError{"sourceType", "must be remote or text"}
	}
	if len(s.ParseOptions) == 0 {
		s.ParseOptions = json.RawMessage(`{}`)
	}
	if len(s.ParseOptions) > MaxSubscriptionParseOptionsBytes {
		return &ValidationError{"parseOptions", "exceeds 65536 bytes"}
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(s.ParseOptions, &object); err != nil || object == nil {
		return &ValidationError{"parseOptions", "must be a JSON object"}
	}
	if s.SourceType == "remote" {
		if s.URL == nil || strings.TrimSpace(*s.URL) == "" {
			return &ValidationError{"url", "is required"}
		}
		if len(*s.URL) > MaxSubscriptionURLBytes {
			return &ValidationError{"url", "exceeds 8192 bytes"}
		}
		u, err := url.Parse(*s.URL)
		if err != nil || !u.IsAbs() || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return &ValidationError{"url", "must be an absolute HTTP or HTTPS URL with a host"}
		}
		if s.Content != nil && *s.Content != "" {
			return &ValidationError{"content", "must be empty for remote subscriptions"}
		}
		s.Content = nil
	} else {
		if s.Content == nil || strings.TrimSpace(*s.Content) == "" {
			return &ValidationError{"content", "is required and must not be blank"}
		}
		if len(*s.Content) > MaxSubscriptionContentBytes {
			return &ValidationError{"content", "exceeds 10485760 bytes"}
		}
		if s.URL != nil && *s.URL != "" {
			return &ValidationError{"url", "must be empty for text subscriptions"}
		}
		s.URL = nil
	}
	return nil
}

func CreateSubscription(ctx context.Context, db *sql.DB, s Subscription) (Subscription, error) {
	if err := ValidateSubscription(&s); err != nil {
		return Subscription{}, err
	}
	if len(s.ParseOptions) == 0 {
		s.ParseOptions = json.RawMessage(`{}`)
	}
	now := nextUpdatedAt("")
	s.CreatedAt, s.UpdatedAt = now, now
	result, err := db.ExecContext(ctx, `INSERT INTO subscriptions(name,source_type,url,content,parse_options_json,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, s.Name, s.SourceType, s.URL, s.Content, string(s.ParseOptions), boolInt(s.Enabled), now, now)
	if isUniqueError(err) {
		return Subscription{}, ErrConflict
	}
	if err != nil {
		return Subscription{}, errors.New("create subscription")
	}
	s.ID, err = result.LastInsertId()
	if err != nil {
		return Subscription{}, errors.New("create subscription")
	}
	return s, nil
}

func GetSubscription(ctx context.Context, db *sql.DB, id int64) (Subscription, error) {
	return scanSubscription(db.QueryRowContext(ctx, `SELECT id,name,source_type,url,content,parse_options_json,enabled,created_at,updated_at FROM subscriptions WHERE id=?`, id))
}
func ListSubscriptions(ctx context.Context, db *sql.DB) ([]Subscription, error) {
	rows, err := db.QueryContext(ctx, `SELECT id,name,source_type,url,content,parse_options_json,enabled,created_at,updated_at FROM subscriptions ORDER BY id`)
	if err != nil {
		return nil, errors.New("list subscriptions")
	}
	defer rows.Close()
	items := []Subscription{}
	for rows.Next() {
		s, err := scanSubscription(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.New("list subscriptions")
	}
	return items, nil
}

type rowScanner interface{ Scan(...any) error }

func scanSubscription(row rowScanner) (Subscription, error) {
	var s Subscription
	var rawURL, content sql.NullString
	var options string
	var enabled int
	err := row.Scan(&s.ID, &s.Name, &s.SourceType, &rawURL, &content, &options, &enabled, &s.CreatedAt, &s.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Subscription{}, ErrNotFound
	}
	if err != nil {
		return Subscription{}, errors.New("read subscription")
	}
	if rawURL.Valid {
		s.URL = &rawURL.String
	}
	if content.Valid {
		s.Content = &content.String
	}
	s.ParseOptions = json.RawMessage(options)
	s.Enabled = enabled == 1
	return s, nil
}
func UpdateSubscription(ctx context.Context, db *sql.DB, id int64, s Subscription) (Subscription, error) {
	if err := ValidateSubscription(&s); err != nil {
		return Subscription{}, err
	}
	old, err := GetSubscription(ctx, db, id)
	if err != nil {
		return Subscription{}, err
	}
	s.UpdatedAt = nextUpdatedAt(old.UpdatedAt)
	_, err = db.ExecContext(ctx, `UPDATE subscriptions SET name=?,source_type=?,url=?,content=?,parse_options_json=?,enabled=?,updated_at=? WHERE id=?`, s.Name, s.SourceType, s.URL, s.Content, string(s.ParseOptions), boolInt(s.Enabled), s.UpdatedAt, id)
	if isUniqueError(err) {
		return Subscription{}, ErrConflict
	}
	if err != nil {
		return Subscription{}, errors.New("update subscription")
	}
	return GetSubscription(ctx, db, id)
}
func DeleteSubscription(ctx context.Context, db *sql.DB, id int64) error {
	result, err := db.ExecContext(ctx, `DELETE FROM subscriptions WHERE id=?`, id)
	if err != nil {
		return errors.New("delete subscription")
	}
	n, err := result.RowsAffected()
	if err != nil {
		return errors.New("delete subscription")
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
func isUniqueError(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(fmt.Sprint(err)), "unique constraint")
}

func validateName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", &ValidationError{"name", "must not be empty"}
	}
	if len([]rune(name)) > MaxSubscriptionNameRunes {
		return "", &ValidationError{"name", "exceeds 128 characters"}
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", &ValidationError{"name", "contains a control character"}
		}
	}
	return name, nil
}

func nextUpdatedAt(previous string) string {
	now := time.Now().UTC().Truncate(time.Millisecond)
	if parsed, err := time.Parse("2006-01-02T15:04:05.000Z", previous); err == nil && !now.After(parsed) {
		now = parsed.Add(time.Millisecond)
	}
	return now.Format("2006-01-02T15:04:05.000Z")
}
