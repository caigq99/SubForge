package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type SnapshotProducer string
type SnapshotStatus string

const (
	SnapshotProducerClash  SnapshotProducer = "clash"
	SnapshotProducerV2RayN SnapshotProducer = "v2rayn"

	SnapshotStatusBuilding SnapshotStatus = "building"
	SnapshotStatusReady    SnapshotStatus = "ready"
	SnapshotStatusFailed   SnapshotStatus = "failed"
)

var (
	ErrSnapshotNotFound           = errors.New("snapshot not found")
	ErrSnapshotCollectionNotFound = errors.New("snapshot collection not found")
)

type Snapshot struct {
	ID           int64            `json:"id"`
	CollectionID int64            `json:"collectionId"`
	Producer     SnapshotProducer `json:"producer"`
	Version      int              `json:"version"`
	Status       SnapshotStatus   `json:"status"`
	IsCurrent    bool             `json:"isCurrent"`
	Content      string           `json:"content"`
	Metadata     json.RawMessage  `json:"metadata"`
	Error        string           `json:"error,omitempty"`
	CreatedAt    string           `json:"createdAt"`
	UpdatedAt    string           `json:"updatedAt"`
}

// PublishSnapshot atomically inserts a ready snapshot and makes it current.
func PublishSnapshot(ctx context.Context, db *sql.DB, collectionID int64, producer SnapshotProducer, content string, metadata json.RawMessage) (Snapshot, error) {
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}
	if err := validateSnapshotInput(producer, content, metadata); err != nil {
		return Snapshot{}, err
	}
	if db == nil {
		return Snapshot{}, errors.New("publish snapshot: database is nil")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Snapshot{}, errors.New("publish snapshot: begin transaction")
	}
	defer func() { _ = tx.Rollback() }()
	version, err := lockAndNextSnapshotVersion(ctx, tx, collectionID, producer)
	if err != nil {
		if errors.Is(err, ErrSnapshotCollectionNotFound) {
			return Snapshot{}, fmt.Errorf("publish snapshot: %w", err)
		}
		return Snapshot{}, errors.New("publish snapshot: reserve version")
	}
	now := nextUpdatedAt("")
	if _, err := tx.ExecContext(ctx, `UPDATE snapshots SET is_current=0,updated_at=? WHERE collection_id=? AND producer=? AND is_current=1`, now, collectionID, producer); err != nil {
		return Snapshot{}, errors.New("publish snapshot: replace current snapshot")
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO snapshots(collection_id,producer,version,status,is_current,content,metadata_json,error,created_at,updated_at) VALUES(?,?,?,'ready',1,?,?,NULL,?,?)`, collectionID, producer, version, content, string(metadata), now, now)
	if err != nil {
		return Snapshot{}, fmt.Errorf("publish snapshot: insert snapshot: %w", snapshotDBError(err))
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Snapshot{}, errors.New("publish snapshot: read inserted id")
	}
	if err := tx.Commit(); err != nil {
		return Snapshot{}, errors.New("publish snapshot: commit transaction")
	}
	return GetSnapshot(ctx, db, id)
}

// RecordSnapshotFailure records a failed build and reserves its version without changing current.
func RecordSnapshotFailure(ctx context.Context, db *sql.DB, collectionID int64, producer SnapshotProducer, buildError string, metadata json.RawMessage) (Snapshot, error) {
	if err := validateSnapshotProducer(producer); err != nil {
		return Snapshot{}, err
	}
	if strings.TrimSpace(buildError) == "" {
		return Snapshot{}, &ValidationError{"error", "must not be empty"}
	}
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}
	if err := validateSnapshotMetadata(metadata); err != nil {
		return Snapshot{}, err
	}
	if db == nil {
		return Snapshot{}, errors.New("record snapshot failure: database is nil")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Snapshot{}, errors.New("record snapshot failure: begin transaction")
	}
	defer func() { _ = tx.Rollback() }()
	version, err := lockAndNextSnapshotVersion(ctx, tx, collectionID, producer)
	if err != nil {
		if errors.Is(err, ErrSnapshotCollectionNotFound) {
			return Snapshot{}, fmt.Errorf("record snapshot failure: %w", err)
		}
		return Snapshot{}, errors.New("record snapshot failure: reserve version")
	}
	now := nextUpdatedAt("")
	result, err := tx.ExecContext(ctx, `INSERT INTO snapshots(collection_id,producer,version,status,is_current,content,metadata_json,error,created_at,updated_at) VALUES(?,?,?,'failed',0,'',?,?,?,?)`, collectionID, producer, version, string(metadata), buildError, now, now)
	if err != nil {
		return Snapshot{}, fmt.Errorf("record snapshot failure: insert snapshot: %w", snapshotDBError(err))
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Snapshot{}, errors.New("record snapshot failure: read inserted id")
	}
	if err := tx.Commit(); err != nil {
		return Snapshot{}, errors.New("record snapshot failure: commit transaction")
	}
	return GetSnapshot(ctx, db, id)
}

func lockAndNextSnapshotVersion(ctx context.Context, tx *sql.Tx, collectionID int64, producer SnapshotProducer) (int, error) {
	// The collection write serializes publishers even before the first snapshot exists.
	result, err := tx.ExecContext(ctx, `UPDATE collections SET updated_at=updated_at WHERE id=?`, collectionID)
	if err != nil {
		return 0, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if rows == 0 {
		return 0, ErrSnapshotCollectionNotFound
	}
	var version int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0)+1 FROM snapshots WHERE collection_id=? AND producer=?`, collectionID, producer).Scan(&version); err != nil {
		return 0, err
	}
	return version, nil
}

func validateSnapshotInput(producer SnapshotProducer, content string, metadata json.RawMessage) error {
	if err := validateSnapshotProducer(producer); err != nil {
		return err
	}
	if strings.TrimSpace(content) == "" {
		return &ValidationError{"content", "must not be empty"}
	}
	return validateSnapshotMetadata(metadata)
}

func validateSnapshotProducer(producer SnapshotProducer) error {
	if producer != SnapshotProducerClash && producer != SnapshotProducerV2RayN {
		return &ValidationError{"producer", "must be clash or v2rayn"}
	}
	return nil
}

func validateSnapshotMetadata(metadata json.RawMessage) error {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(metadata, &object); err != nil || object == nil {
		return &ValidationError{"metadata", "must be a JSON object"}
	}
	return nil
}

func snapshotDBError(err error) error {
	if strings.Contains(strings.ToLower(err.Error()), "foreign key constraint") {
		return ErrSnapshotCollectionNotFound
	}
	return errors.New("database operation failed")
}

func GetCurrentSnapshot(ctx context.Context, db *sql.DB, collectionID int64, producer SnapshotProducer) (Snapshot, error) {
	if db == nil {
		return Snapshot{}, errors.New("get current snapshot: database is nil")
	}
	if err := validateSnapshotProducer(producer); err != nil {
		return Snapshot{}, err
	}
	s, err := scanSnapshot(db.QueryRowContext(ctx, `SELECT id,collection_id,producer,version,status,is_current,content,metadata_json,error,created_at,updated_at FROM snapshots WHERE collection_id=? AND producer=? AND is_current=1`, collectionID, producer))
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, ErrSnapshotNotFound
	}
	return s, err
}

func GetSnapshot(ctx context.Context, db *sql.DB, id int64) (Snapshot, error) {
	if db == nil {
		return Snapshot{}, errors.New("get snapshot: database is nil")
	}
	s, err := scanSnapshot(db.QueryRowContext(ctx, `SELECT id,collection_id,producer,version,status,is_current,content,metadata_json,error,created_at,updated_at FROM snapshots WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, ErrSnapshotNotFound
	}
	return s, err
}

// ListSnapshots returns metadata only, ordered from newest version to oldest.
func ListSnapshots(ctx context.Context, db *sql.DB, collectionID int64, producer SnapshotProducer) ([]Snapshot, error) {
	if db == nil {
		return nil, errors.New("list snapshots: database is nil")
	}
	if err := validateSnapshotProducer(producer); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT id,collection_id,producer,version,status,is_current,'',metadata_json,error,created_at,updated_at FROM snapshots WHERE collection_id=? AND producer=? ORDER BY version DESC`, collectionID, producer)
	if err != nil {
		return nil, errors.New("list snapshots")
	}
	defer rows.Close()
	items := []Snapshot{}
	for rows.Next() {
		s, err := scanSnapshot(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.New("list snapshots")
	}
	return items, nil
}

func scanSnapshot(row rowScanner) (Snapshot, error) {
	var s Snapshot
	var producer, status string
	var current int
	var content, metadata string
	var buildError sql.NullString
	if err := row.Scan(&s.ID, &s.CollectionID, &producer, &s.Version, &status, &current, &content, &metadata, &buildError, &s.CreatedAt, &s.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Snapshot{}, sql.ErrNoRows
		}
		return Snapshot{}, errors.New("read snapshot")
	}
	s.Producer, s.Status = SnapshotProducer(producer), SnapshotStatus(status)
	s.IsCurrent = current == 1
	s.Content = content
	s.Metadata = json.RawMessage(metadata)
	if buildError.Valid {
		s.Error = buildError.String
	}
	return s, nil
}
