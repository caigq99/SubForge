package adminauth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const PasswordSettingKey = "admin_password_hash"

const (
	defaultMemoryKiB = 64 * 1024
	defaultTime      = 3
	defaultThreads   = 2
	saltLength       = 16
	keyLength        = 32
	maxPHCLength     = 256
)

var (
	ErrInvalidCredentials = errors.New("invalid administrator credentials")
	ErrPasswordTooShort   = errors.New("administrator password must be at least 8 characters")
	ErrAlreadyConfigured  = errors.New("administrator password is already configured")
	ErrNotConfigured      = errors.New("administrator password is not configured")
)

// Parameters bounds both generated hashes and untrusted PHC strings read from storage.
type Parameters struct {
	MemoryKiB uint32
	Time      uint32
	Threads   uint8
}

func DefaultParameters() Parameters {
	return Parameters{MemoryKiB: defaultMemoryKiB, Time: defaultTime, Threads: defaultThreads}
}

type Service struct {
	db     *sql.DB
	params Parameters
	random io.Reader
}

func New(db *sql.DB) *Service {
	return NewWithParameters(db, DefaultParameters())
}

func NewWithParameters(db *sql.DB, params Parameters) *Service {
	return &Service{db: db, params: params, random: rand.Reader}
}

func (s *Service) SetInitial(ctx context.Context, password string) error {
	if err := validatePassword(password); err != nil {
		return err
	}
	hash, err := s.hash(password)
	if err != nil {
		return errors.New("set administrator password")
	}
	result, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO settings(key,value) VALUES(?,?)`, PasswordSettingKey, hash)
	if err != nil {
		return errors.New("set administrator password")
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return ErrAlreadyConfigured
	}
	return nil
}

func (s *Service) Change(ctx context.Context, oldPassword, newPassword string) error {
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	stored, err := s.storedHash(ctx)
	if err != nil || !verify(stored, oldPassword) {
		return ErrInvalidCredentials
	}
	hash, err := s.hash(newPassword)
	if err != nil {
		return errors.New("change administrator password")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE settings SET value=?,updated_at=strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE key=? AND value=?`, hash, PasswordSettingKey, stored)
	if err != nil {
		return errors.New("change administrator password")
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return ErrInvalidCredentials
	}
	return nil
}

func (s *Service) Verify(ctx context.Context, password string) error {
	stored, err := s.storedHash(ctx)
	if err != nil || !verify(stored, password) {
		return ErrInvalidCredentials
	}
	return nil
}

func (s *Service) IsSet(ctx context.Context) (bool, error) {
	if s == nil || s.db == nil {
		return false, errors.New("check administrator password configuration")
	}
	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM settings WHERE key=?)`, PasswordSettingKey).Scan(&exists); err != nil {
		return false, errors.New("check administrator password configuration")
	}
	return exists, nil
}

func (s *Service) storedHash(ctx context.Context) (string, error) {
	if s == nil || s.db == nil {
		return "", ErrInvalidCredentials
	}
	var encoded string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, PasswordSettingKey).Scan(&encoded); err != nil {
		return "", err
	}
	return encoded, nil
}

func validatePassword(password string) error {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 8 {
		return ErrPasswordTooShort
	}
	return nil
}

// deriveKey releases the large temporary Argon2 working set after each
// low-frequency password hash or verification. It does not alter the hash
// parameters or PHC encoding; it only lets the runtime return idle pages to OS.
func deriveKey(password string, salt []byte, params Parameters, length uint32) []byte {
	key := argon2.IDKey([]byte(password), salt, params.Time, params.MemoryKiB, params.Threads, length)
	debug.FreeOSMemory()
	return key
}

func (s *Service) hash(password string) (string, error) {
	if s == nil || s.db == nil || !validParameters(s.params) {
		return "", errors.New("invalid password hashing configuration")
	}
	salt := make([]byte, saltLength)
	if _, err := io.ReadFull(s.random, salt); err != nil {
		return "", errors.New("generate password salt")
	}
	key := deriveKey(password, salt, s.params, keyLength)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", s.params.MemoryKiB, s.params.Time, s.params.Threads, base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

type parsedHash struct {
	params Parameters
	salt   []byte
	key    []byte
}

func parsePHC(encoded string) (parsedHash, error) {
	if len(encoded) == 0 || len(encoded) > maxPHCLength {
		return parsedHash{}, errors.New("invalid password hash")
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != "v=19" {
		return parsedHash{}, errors.New("invalid password hash")
	}
	var params Parameters
	for _, field := range strings.Split(parts[3], ",") {
		pair := strings.SplitN(field, "=", 2)
		if len(pair) != 2 {
			return parsedHash{}, errors.New("invalid password hash")
		}
		value, err := strconv.ParseUint(pair[1], 10, 32)
		if err != nil {
			return parsedHash{}, errors.New("invalid password hash")
		}
		switch pair[0] {
		case "m":
			params.MemoryKiB = uint32(value)
		case "t":
			params.Time = uint32(value)
		case "p":
			if value > 255 {
				return parsedHash{}, errors.New("invalid password hash")
			}
			params.Threads = uint8(value)
		default:
			return parsedHash{}, errors.New("invalid password hash")
		}
	}
	if !validParameters(params) {
		return parsedHash{}, errors.New("invalid password hash")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < saltLength || len(salt) > 64 || base64.RawStdEncoding.EncodeToString(salt) != parts[4] {
		return parsedHash{}, errors.New("invalid password hash")
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > 64 || base64.RawStdEncoding.EncodeToString(key) != parts[5] {
		return parsedHash{}, errors.New("invalid password hash")
	}
	return parsedHash{params: params, salt: salt, key: key}, nil
}

func validParameters(p Parameters) bool {
	return p.MemoryKiB >= 8*1024 && p.MemoryKiB <= 64*1024 && p.Time >= 1 && p.Time <= 5 && p.Threads >= 1 && p.Threads <= 4 && p.MemoryKiB >= 8*uint32(p.Threads)
}

func verify(encoded, password string) bool {
	parsed, err := parsePHC(encoded)
	if err != nil {
		return false
	}
	actual := deriveKey(password, parsed.salt, parsed.params, uint32(len(parsed.key)))
	return subtle.ConstantTimeCompare(actual, parsed.key) == 1
}
