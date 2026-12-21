package storage

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func openDefaultSchema(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "schema.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(context.Background(), db, DefaultMigrations); err != nil {
		_ = db.Close()
		t.Fatalf("default migration: %v", err)
	}
	return db
}

func TestSchemaTablesAndConstraints(t *testing.T) {
	db := openDefaultSchema(t)
	defer db.Close()
	tables := []string{"subscriptions", "collections", "files", "collection_sources", "snapshots", "share_tokens", "settings", "sessions", "subscription_cache"}
	indexes := []string{"idx_collection_sources_subscription_id", "idx_collection_sources_file_id", "idx_snapshots_collection_id", "idx_snapshots_one_current", "idx_share_tokens_collection_id", "idx_share_tokens_expires_at", "idx_sessions_expires_at", "idx_subscription_cache_expires_at"}
	for _, item := range append(tables, indexes...) {
		var count int
		kind := "table"
		if len(item) >= 4 && item[:4] == "idx_" {
			kind = "index"
		}
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = ? AND name = ?`, kind, item).Scan(&count); err != nil || count != 1 {
			t.Errorf("%s %q count=%d err=%v", kind, item, count, err)
		}
	}
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("foreign_key_check returned a violation")
	}
}

func TestSchemaForeignKeysAndCascade(t *testing.T) {
	db := openDefaultSchema(t)
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO collection_sources(collection_id,source_type,subscription_id,position) VALUES(999,'subscription',999,0)`); err == nil {
		t.Fatal("orphan collection source accepted")
	}
	if _, err := db.Exec(`INSERT INTO subscription_cache(subscription_id,body,fetched_at,expires_at) VALUES(999,'','now','later')`); err == nil {
		t.Fatal("orphan cache accepted")
	}
	if _, err := db.Exec(`INSERT INTO collections(name) VALUES('valid collection')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO collection_sources(collection_id,source_type,subscription_id,position) VALUES(1,'subscription',999,0)`); err == nil {
		t.Fatal("missing subscription reference accepted")
	}
	_, err := db.Exec(`INSERT INTO collections(name) VALUES('c'); INSERT INTO subscriptions(name,source_type,url) VALUES('s','remote','https://example.invalid'); INSERT INTO files(name,content) VALUES('f','text'); INSERT INTO collection_sources(collection_id,source_type,subscription_id,position) VALUES(1,'subscription',1,0); INSERT INTO collection_sources(collection_id,source_type,file_id,position) VALUES(1,'file',1,1); INSERT INTO snapshots(collection_id,producer,version,status,is_current) VALUES(1,'clash',1,'ready',1); INSERT INTO share_tokens(collection_id,token_hash) VALUES(1,'hash');`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM collections WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"collection_sources", "snapshots", "share_tokens"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s remaining=%d err=%v", table, n, err)
		}
	}
}

func TestSchemaUniqueChecksAndDefaults(t *testing.T) {
	db := openDefaultSchema(t)
	defer db.Close()
	mustFail := func(label, sql string) {
		t.Helper()
		if _, err := db.Exec(sql); err == nil {
			t.Errorf("%s unexpectedly succeeded", label)
		}
	}
	if _, err := db.Exec(`INSERT INTO collections(name) VALUES('c'); INSERT INTO subscriptions(name,source_type,url) VALUES('s','remote','https://example.invalid'); INSERT INTO files(name,content) VALUES('f','text')`); err != nil {
		t.Fatal(err)
	}
	mustFail("duplicate subscription name", `INSERT INTO subscriptions(name,source_type,url) VALUES('s','remote','https://example.invalid')`)
	mustFail("duplicate collection name", `INSERT INTO collections(name) VALUES('c')`)
	mustFail("duplicate file name", `INSERT INTO files(name,content) VALUES('f','x')`)
	mustFail("invalid source type", `INSERT INTO subscriptions(name,source_type,content) VALUES('bad','other','x')`)
	mustFail("inconsistent source", `INSERT INTO subscriptions(name,source_type,url) VALUES('bad2','text','https://example.invalid')`)
	mustFail("invalid boolean", `INSERT INTO subscriptions(name,source_type,url,enabled) VALUES('bad3','remote','https://example.invalid',2)`)
	mustFail("invalid JSON", `INSERT INTO collections(name,config_json) VALUES('bad','{')`)
	mustFail("bad source reference", `INSERT INTO collection_sources(collection_id,source_type,subscription_id,position) VALUES(1,'file',1,0)`)
	if _, err := db.Exec(`INSERT INTO collection_sources(collection_id,source_type,subscription_id,position) VALUES(1,'subscription',1,0)`); err != nil {
		t.Fatal(err)
	}
	mustFail("duplicate source position", `INSERT INTO collection_sources(collection_id,source_type,file_id,position) VALUES(1,'file',1,0)`)
	mustFail("negative source position", `INSERT INTO collection_sources(collection_id,source_type,file_id,position) VALUES(1,'file',1,-1)`)
	mustFail("duplicate token", `INSERT INTO share_tokens(collection_id,token_hash) VALUES(1,'same'); INSERT INTO share_tokens(collection_id,token_hash) VALUES(1,'same')`)
	if _, err := db.Exec(`INSERT INTO share_tokens(collection_id,token_hash) VALUES(1,'token1'); INSERT INTO sessions(session_hash,expires_at,csrf_hash) VALUES('session1','later','csrf1')`); err != nil {
		t.Fatal(err)
	}
	mustFail("duplicate session", `INSERT INTO sessions(session_hash,expires_at,csrf_hash) VALUES('session1','later','csrf2')`)
	mustFail("invalid producer", `INSERT INTO snapshots(collection_id,producer,version,status) VALUES(1,'other',1,'ready')`)
	mustFail("invalid status", `INSERT INTO snapshots(collection_id,producer,version,status) VALUES(1,'clash',1,'other')`)
	mustFail("duplicate snapshot version", `INSERT INTO snapshots(collection_id,producer,version,status) VALUES(1,'clash',1,'ready'); INSERT INTO snapshots(collection_id,producer,version,status) VALUES(1,'clash',1,'ready')`)
	mustFail("second current snapshot", `INSERT INTO snapshots(collection_id,producer,version,status,is_current) VALUES(1,'v2rayn',1,'ready',1); INSERT INTO snapshots(collection_id,producer,version,status,is_current) VALUES(1,'v2rayn',2,'ready',1)`)
	var enabled int
	var config, options, created string
	if err := db.QueryRow(`SELECT enabled, parse_options_json, created_at FROM subscriptions WHERE id=1`).Scan(&enabled, &options, &created); err != nil {
		t.Fatal(err)
	}
	if enabled != 1 || options != "{}" || created == "" {
		t.Fatalf("defaults enabled=%d options=%q created=%q", enabled, options, created)
	}
	if err := db.QueryRow(`SELECT config_json FROM collections WHERE id=1`).Scan(&config); err != nil || config != "{}" {
		t.Fatalf("config=%q err=%v", config, err)
	}
}

func TestSchemaDefaultMigrationRepeatPreservesData(t *testing.T) {
	db := openDefaultSchema(t)
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO collections(name) VALUES('kept')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(context.Background(), db, DefaultMigrations); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM collections WHERE name='kept'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("preserved rows=%d err=%v", count, err)
	}
}
