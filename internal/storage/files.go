package storage

import (
	"context"
	"database/sql"
	"errors"
	"unicode/utf8"
)

const MaxFileContentBytes = MaxSubscriptionContentBytes

type File struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Content   string `json:"content"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

func ValidateFile(f *File) error {
	name, err := validateName(f.Name)
	if err != nil {
		return err
	}
	f.Name = name
	if len(f.Content) > MaxFileContentBytes {
		return &ValidationError{"content", "exceeds 10485760 bytes"}
	}
	if !utf8.ValidString(f.Content) {
		return &ValidationError{"content", "must be valid UTF-8 text"}
	}
	for _, r := range f.Content {
		if (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0x7f {
			return &ValidationError{"content", "contains a disallowed control character"}
		}
	}
	return nil
}

func CreateFile(ctx context.Context, db *sql.DB, f File) (File, error) {
	if err := ValidateFile(&f); err != nil {
		return File{}, err
	}
	if db == nil {
		return File{}, errors.New("create file: database is nil")
	}
	now := nextUpdatedAt("")
	f.CreatedAt, f.UpdatedAt = now, now
	result, err := db.ExecContext(ctx, `INSERT INTO files(name,content,created_at,updated_at) VALUES(?,?,?,?)`, f.Name, f.Content, now, now)
	if isUniqueError(err) {
		return File{}, ErrConflict
	}
	if err != nil {
		return File{}, errors.New("create file")
	}
	f.ID, err = result.LastInsertId()
	if err != nil {
		return File{}, errors.New("create file")
	}
	return f, nil
}

func GetFile(ctx context.Context, db *sql.DB, id int64) (File, error) {
	if db == nil {
		return File{}, errors.New("get file: database is nil")
	}
	return scanFile(db.QueryRowContext(ctx, `SELECT id,name,content,created_at,updated_at FROM files WHERE id=?`, id))
}

func ListFiles(ctx context.Context, db *sql.DB) ([]File, error) {
	if db == nil {
		return nil, errors.New("list files: database is nil")
	}
	rows, err := db.QueryContext(ctx, `SELECT id,name,content,created_at,updated_at FROM files ORDER BY id`)
	if err != nil {
		return nil, errors.New("list files")
	}
	defer rows.Close()
	items := []File{}
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, f)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.New("list files")
	}
	return items, nil
}

func UpdateFile(ctx context.Context, db *sql.DB, id int64, f File) (File, error) {
	if err := ValidateFile(&f); err != nil {
		return File{}, err
	}
	if db == nil {
		return File{}, errors.New("update file: database is nil")
	}
	current, err := GetFile(ctx, db, id)
	if err != nil {
		return File{}, err
	}
	f.UpdatedAt = nextUpdatedAt(current.UpdatedAt)
	_, err = db.ExecContext(ctx, `UPDATE files SET name=?,content=?,updated_at=? WHERE id=?`, f.Name, f.Content, f.UpdatedAt, id)
	if isUniqueError(err) {
		return File{}, ErrConflict
	}
	if err != nil {
		return File{}, errors.New("update file")
	}
	return GetFile(ctx, db, id)
}

func DeleteFile(ctx context.Context, db *sql.DB, id int64) error {
	if db == nil {
		return errors.New("delete file: database is nil")
	}
	result, err := db.ExecContext(ctx, `DELETE FROM files WHERE id=?`, id)
	if err != nil {
		return errors.New("delete file")
	}
	n, err := result.RowsAffected()
	if err != nil {
		return errors.New("delete file")
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func scanFile(row rowScanner) (File, error) {
	var f File
	if err := row.Scan(&f.ID, &f.Name, &f.Content, &f.CreatedAt, &f.UpdatedAt); errors.Is(err, sql.ErrNoRows) {
		return File{}, ErrNotFound
	} else if err != nil {
		return File{}, errors.New("read file")
	}
	return f, nil
}
