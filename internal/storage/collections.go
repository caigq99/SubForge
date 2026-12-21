package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

const (
	// Collection config is shape/size-checked here. API writes additionally
	// validate operator pipeline semantics before calling storage; direct storage
	// callers must do the same. Storage intentionally does not import operator.
	MaxCollectionConfigBytes  = 256 << 10
	MaxCollectionSources      = 256
	MaxCollectionOptionsBytes = 64 << 10
)

type Collection struct {
	ID        int64              `json:"id"`
	Name      string             `json:"name"`
	Config    json.RawMessage    `json:"config"`
	Sources   []CollectionSource `json:"sources"`
	CreatedAt string             `json:"createdAt"`
	UpdatedAt string             `json:"updatedAt"`
}

type CollectionSource struct {
	Type           string          `json:"type"`
	SubscriptionID *int64          `json:"subscriptionId"`
	FileID         *int64          `json:"fileId"`
	Position       int             `json:"position"`
	Options        json.RawMessage `json:"options"`
}

func ValidateCollection(c *Collection) error {
	name, err := validateName(c.Name)
	if err != nil {
		return err
	}
	c.Name = name
	if len(c.Config) == 0 {
		c.Config = json.RawMessage(`{}`)
	}
	if err := validateJSONObject(c.Config, MaxCollectionConfigBytes, "config"); err != nil {
		return err
	}
	if len(c.Sources) > MaxCollectionSources {
		return &ValidationError{"sources", "exceeds 256 sources"}
	}
	if c.Sources == nil {
		c.Sources = []CollectionSource{}
	}
	seen := make(map[string]struct{}, len(c.Sources))
	for i := range c.Sources {
		source := &c.Sources[i]
		source.Position = i
		if err := validateCollectionSource(source, i, seen); err != nil {
			return err
		}
	}
	return nil
}

func validateCollectionSource(source *CollectionSource, index int, seen map[string]struct{}) error {
	field := fmt.Sprintf("sources[%d]", index)
	switch source.Type {
	case "subscription":
		if source.SubscriptionID == nil || *source.SubscriptionID <= 0 {
			return &ValidationError{field + ".subscriptionId", "must be a positive integer"}
		}
		if source.FileID != nil {
			return &ValidationError{field + ".fileId", "must be null for subscription sources"}
		}
	case "file":
		if source.FileID == nil || *source.FileID <= 0 {
			return &ValidationError{field + ".fileId", "must be a positive integer"}
		}
		if source.SubscriptionID != nil {
			return &ValidationError{field + ".subscriptionId", "must be null for file sources"}
		}
	default:
		return &ValidationError{field + ".type", "must be subscription or file"}
	}
	if len(source.Options) == 0 {
		source.Options = json.RawMessage(`{}`)
	}
	if err := validateJSONObject(source.Options, MaxCollectionOptionsBytes, field+".options"); err != nil {
		return err
	}
	key := fmt.Sprintf("%s:%d", source.Type, sourceID(source))
	if _, exists := seen[key]; exists {
		return &ValidationError{"sources", "contains a duplicate source"}
	}
	seen[key] = struct{}{}
	return nil
}

func sourceID(source *CollectionSource) int64 {
	if source.SubscriptionID != nil {
		return *source.SubscriptionID
	}
	return *source.FileID
}

func validateJSONObject(raw json.RawMessage, maxBytes int, field string) error {
	if len(raw) > maxBytes {
		return &ValidationError{field, fmt.Sprintf("exceeds %d bytes", maxBytes)}
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return &ValidationError{field, "must be a JSON object"}
	}
	return nil
}

func CreateCollection(ctx context.Context, db *sql.DB, c Collection) (Collection, error) {
	if err := ValidateCollection(&c); err != nil {
		return Collection{}, err
	}
	if db == nil {
		return Collection{}, errors.New("create collection: database is nil")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Collection{}, errors.New("create collection")
	}
	defer func() { _ = tx.Rollback() }()
	now := nextUpdatedAt("")
	result, err := tx.ExecContext(ctx, `INSERT INTO collections(name,config_json,created_at,updated_at) VALUES(?,?,?,?)`, c.Name, string(c.Config), now, now)
	if isUniqueError(err) {
		return Collection{}, ErrConflict
	}
	if err != nil {
		return Collection{}, errors.New("create collection")
	}
	c.ID, err = result.LastInsertId()
	if err != nil {
		return Collection{}, errors.New("create collection")
	}
	if err := insertCollectionSources(ctx, tx, c.ID, c.Sources); err != nil {
		return Collection{}, err
	}
	if err := tx.Commit(); err != nil {
		return Collection{}, errors.New("create collection")
	}
	return GetCollection(ctx, db, c.ID)
}

func GetCollection(ctx context.Context, db *sql.DB, id int64) (Collection, error) {
	if db == nil {
		return Collection{}, errors.New("get collection: database is nil")
	}
	var c Collection
	if err := scanCollection(db.QueryRowContext(ctx, `SELECT id,name,config_json,created_at,updated_at FROM collections WHERE id=?`, id), &c); err != nil {
		return Collection{}, err
	}
	if err := loadCollectionSources(ctx, db, &c); err != nil {
		return Collection{}, err
	}
	return c, nil
}

func ListCollections(ctx context.Context, db *sql.DB) ([]Collection, error) {
	if db == nil {
		return nil, errors.New("list collections: database is nil")
	}
	rows, err := db.QueryContext(ctx, `SELECT id,name,config_json,created_at,updated_at FROM collections ORDER BY id`)
	if err != nil {
		return nil, errors.New("list collections")
	}
	items := []Collection{}
	for rows.Next() {
		var c Collection
		if err := scanCollection(rows, &c); err != nil {
			_ = rows.Close()
			return nil, err
		}
		items = append(items, c)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, errors.New("list collections")
	}
	if err := rows.Close(); err != nil {
		return nil, errors.New("list collections")
	}
	for i := range items {
		if err := loadCollectionSources(ctx, db, &items[i]); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func UpdateCollection(ctx context.Context, db *sql.DB, id int64, c Collection) (Collection, error) {
	if err := ValidateCollection(&c); err != nil {
		return Collection{}, err
	}
	if db == nil {
		return Collection{}, errors.New("update collection: database is nil")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Collection{}, errors.New("update collection")
	}
	defer func() { _ = tx.Rollback() }()
	var updatedAt string
	err = tx.QueryRowContext(ctx, `SELECT updated_at FROM collections WHERE id=?`, id).Scan(&updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Collection{}, ErrNotFound
	}
	if err != nil {
		return Collection{}, errors.New("read collection")
	}
	newUpdatedAt := nextUpdatedAt(updatedAt)
	if _, err := tx.ExecContext(ctx, `UPDATE collections SET name=?,config_json=?,updated_at=? WHERE id=?`, c.Name, string(c.Config), newUpdatedAt, id); isUniqueError(err) {
		return Collection{}, ErrConflict
	} else if err != nil {
		return Collection{}, errors.New("update collection")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM collection_sources WHERE collection_id=?`, id); err != nil {
		return Collection{}, errors.New("update collection sources")
	}
	if err := insertCollectionSources(ctx, tx, id, c.Sources); err != nil {
		return Collection{}, err
	}
	if err := tx.Commit(); err != nil {
		return Collection{}, errors.New("update collection")
	}
	return GetCollection(ctx, db, id)
}

func DeleteCollection(ctx context.Context, db *sql.DB, id int64) error {
	if db == nil {
		return errors.New("delete collection: database is nil")
	}
	result, err := db.ExecContext(ctx, `DELETE FROM collections WHERE id=?`, id)
	if err != nil {
		return errors.New("delete collection")
	}
	n, err := result.RowsAffected()
	if err != nil {
		return errors.New("delete collection")
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func scanCollection(row rowScanner, c *Collection) error {
	var config string
	if err := row.Scan(&c.ID, &c.Name, &config, &c.CreatedAt, &c.UpdatedAt); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return errors.New("read collection")
	}
	c.Config = json.RawMessage(config)
	c.Sources = []CollectionSource{}
	return nil
}

func loadCollectionSources(ctx context.Context, db *sql.DB, c *Collection) error {
	rows, err := db.QueryContext(ctx, `SELECT source_type,subscription_id,file_id,position,options_json FROM collection_sources WHERE collection_id=? ORDER BY position`, c.ID)
	if err != nil {
		return errors.New("read collection sources")
	}
	defer rows.Close()
	c.Sources = []CollectionSource{}
	for rows.Next() {
		var source CollectionSource
		var subscriptionID, fileID sql.NullInt64
		var options string
		if err := rows.Scan(&source.Type, &subscriptionID, &fileID, &source.Position, &options); err != nil {
			return errors.New("read collection sources")
		}
		if subscriptionID.Valid {
			value := subscriptionID.Int64
			source.SubscriptionID = &value
		}
		if fileID.Valid {
			value := fileID.Int64
			source.FileID = &value
		}
		source.Options = json.RawMessage(options)
		c.Sources = append(c.Sources, source)
	}
	if err := rows.Err(); err != nil {
		return errors.New("read collection sources")
	}
	return nil
}

func validateSourceReference(ctx context.Context, tx *sql.Tx, source CollectionSource, index int) error {
	table := "subscriptions"
	target := source.SubscriptionID
	if source.Type == "file" {
		table = "files"
		target = source.FileID
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+table+` WHERE id=?)`, *target).Scan(&exists); err != nil {
		return errors.New("validate collection source")
	}
	if exists == 0 {
		return &ValidationError{fmt.Sprintf("sources[%d]", index), "references a missing source"}
	}
	return nil
}

func insertCollectionSources(ctx context.Context, tx *sql.Tx, collectionID int64, sources []CollectionSource) error {
	for i, source := range sources {
		if err := validateSourceReference(ctx, tx, source, i); err != nil {
			return err
		}
		var subscriptionID, fileID any
		if source.SubscriptionID != nil {
			subscriptionID = *source.SubscriptionID
		}
		if source.FileID != nil {
			fileID = *source.FileID
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO collection_sources(collection_id,source_type,subscription_id,file_id,position,options_json) VALUES(?,?,?,?,?,?)`, collectionID, source.Type, subscriptionID, fileID, source.Position, string(source.Options)); err != nil {
			return errors.New("write collection sources")
		}
	}
	return nil
}
