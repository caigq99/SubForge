package storage

import (
	"context"
	"strings"
	"testing"
)

func TestFileStorageCRUDAndValidation(t *testing.T) {
	db := openDefaultSchema(t)
	defer db.Close()

	content := "  中文🙂\r\n" + strings.Repeat("long-line ", 4000) + "\n  "
	created, err := CreateFile(context.Background(), db, File{Name: "  source  ", Content: content})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != 1 || created.Name != "source" || created.Content != content || created.CreatedAt != created.UpdatedAt {
		t.Fatalf("created=%+v", created)
	}
	listed, err := ListFiles(context.Background(), db)
	if err != nil || len(listed) != 1 || listed[0].Content != content {
		t.Fatalf("listed=%+v err=%v", listed, err)
	}
	updated, err := UpdateFile(context.Background(), db, created.ID, File{Name: "updated", Content: "\tnew\r\n"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "updated" || updated.Content != "\tnew\r\n" || updated.UpdatedAt <= created.UpdatedAt {
		t.Fatalf("updated=%+v", updated)
	}

	if _, err := CreateFile(context.Background(), db, File{Name: "empty", Content: ""}); err != nil {
		t.Fatalf("empty content rejected: %v", err)
	}
	for name, content := range map[string]string{
		"nul":       "ok\x00sentinel",
		"control":   "ok\x01sentinel",
		"del":       "ok\x7fsentinel",
		"too-large": strings.Repeat("a", MaxFileContentBytes+1),
	} {
		_, err := CreateFile(context.Background(), db, File{Name: name, Content: content})
		if err == nil {
			t.Fatalf("%s content accepted", name)
		}
		validation, ok := err.(*ValidationError)
		if !ok || validation.Field != "content" {
			t.Fatalf("%s error=%T %v", name, err, err)
		}
	}
	if _, err := CreateFile(context.Background(), db, File{Name: "invalid-utf8", Content: string([]byte{0xff})}); err == nil {
		t.Fatal("invalid UTF-8 content accepted")
	} else if validation, ok := err.(*ValidationError); !ok || validation.Field != "content" {
		t.Fatalf("invalid UTF-8 error=%T %v", err, err)
	}
	if _, err := CreateFile(context.Background(), db, File{Name: "updated", Content: "other"}); err != ErrConflict {
		t.Fatalf("duplicate error=%v", err)
	}
	if _, err := UpdateFile(context.Background(), db, created.ID, File{Name: "empty", Content: "other"}); err != ErrConflict {
		t.Fatalf("update conflict error=%v", err)
	}

	if err := DeleteFile(context.Background(), db, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := GetFile(context.Background(), db, created.ID); err != ErrNotFound {
		t.Fatalf("get after delete=%v", err)
	}
	if err := DeleteFile(context.Background(), db, created.ID); err != ErrNotFound {
		t.Fatalf("second delete=%v", err)
	}
}
