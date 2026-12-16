//go:build !js

package sqlite_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"aim/aim-sdk-core/storage"
	"aim/aim-sdk-core/storage/sqlite"
	"aim/aim-sdk-core/storage/storagetest"
)

func TestSQLiteContractAndIsolation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "shared.sqlite3")
	factory := func(t *testing.T, clientID string) (storage.Storage, storage.Options) {
		return sqlite.New(), storage.Options{DSN: dbPath, ClientID: clientID}
	}
	storagetest.RunContract(t, factory)
	storagetest.RunIsolation(t, factory)
}

func TestSQLitePersistenceAcrossRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s1 := sqlite.New()
	if err := s1.Open(ctx, storage.Options{DataDir: dir, ClientID: "install-a"}); err != nil {
		t.Fatal(err)
	}
	if err := s1.KV().Set(ctx, "k", []byte("persisted")); err != nil {
		t.Fatal(err)
	}
	if err := s1.Close(ctx); err != nil {
		t.Fatal(err)
	}
	s2 := sqlite.New()
	if err := s2.Open(ctx, storage.Options{DataDir: dir, ClientID: "install-a"}); err != nil {
		t.Fatal(err)
	}
	defer s2.Close(ctx)
	v, err := s2.KV().Get(ctx, "k")
	if err != nil || string(v) != "persisted" {
		t.Fatalf("value after restart = %q, %v", v, err)
	}
}

func TestSQLitePreservesExistingLegacyTables(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dsn := filepath.Join(dir, "legacy.db")
	raw, err := sql.Open("sqlite3", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE local_chat_logs (client_msg_id TEXT PRIMARY KEY, seq INTEGER, content TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO local_chat_logs(client_msg_id, seq, content) VALUES('m1', 42, 'hello')`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	st := sqlite.New()
	if err := st.Open(ctx, storage.Options{DSN: dsn, ClientID: "c1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.KV().Set(ctx, "meta", []byte("v")); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(ctx); err != nil {
		t.Fatal(err)
	}

	raw, err = sql.Open("sqlite3", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var seq int
	var content string
	if err := raw.QueryRow(`SELECT seq, content FROM local_chat_logs WHERE client_msg_id='m1'`).Scan(&seq, &content); err != nil {
		t.Fatalf("legacy row missing after storage open: %v", err)
	}
	if seq != 42 || content != "hello" {
		t.Fatalf("legacy row changed: %d %q", seq, content)
	}
}
