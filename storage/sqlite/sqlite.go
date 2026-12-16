//go:build !js

// Package sqlite implements storage.Storage on top of the existing SQLite driver.
// It stores only per-client metadata in aim_storage_kv and never alters legacy IM message tables.
package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "github.com/mattn/go-sqlite3"

	"aim/aim-sdk-core/storage"
)

const schema = `CREATE TABLE IF NOT EXISTS aim_storage_kv (
	client_id TEXT NOT NULL,
	key TEXT NOT NULL,
	value BLOB NOT NULL,
	PRIMARY KEY (client_id, key)
)`

type Store struct {
	mu       sync.RWMutex
	db       *sql.DB
	opened   bool
	closed   bool
	clientID string
}

func New() *Store { return &Store{} }

func normalizeClientID(id string) string {
	if strings.TrimSpace(id) == "" {
		return "default"
	}
	return id
}

func buildDSN(opts storage.Options) (string, error) {
	dsn := strings.TrimSpace(opts.DSN)
	if dsn == "" {
		if strings.TrimSpace(opts.DataDir) == "" {
			return "", errors.New("storage/sqlite: DataDir or DSN is required")
		}
		if err := os.MkdirAll(opts.DataDir, 0o700); err != nil {
			return "", fmt.Errorf("storage/sqlite: mkdir: %w", err)
		}
		dsn = filepath.Join(opts.DataDir, "aim_storage.sqlite3")
	}
	if !strings.Contains(dsn, "_busy_timeout") {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		dsn += sep + "_busy_timeout=5000&_journal_mode=WAL&_synchronous=NORMAL&_foreign_keys=on"
	}
	return dsn, nil
}

func (s *Store) Open(ctx context.Context, opts storage.Options) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return storage.ErrClosed
	}
	if s.opened {
		return nil
	}
	dsn, err := buildDSN(opts)
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return fmt.Errorf("storage/sqlite: open: %w", err)
	}
	// Single connection serializes access and avoids SQLITE_BUSY for concurrent transactions.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return fmt.Errorf("storage/sqlite: ping: %w", err)
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return fmt.Errorf("storage/sqlite: schema: %w", err)
	}
	s.db = db
	s.opened = true
	s.clientID = normalizeClientID(opts.ClientID)
	return nil
}

func (s *Store) Close(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.db != nil {
		err := s.db.Close()
		s.db = nil
		return err
	}
	return nil
}

func (s *Store) Ping(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.checkLocked(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("storage/sqlite: ping: %w", err)
	}
	return nil
}

func (s *Store) checkLocked() error {
	if s.closed {
		return storage.ErrClosed
	}
	if !s.opened || s.db == nil {
		return storage.ErrNotOpen
	}
	return nil
}

func (s *Store) KV() storage.KV {
	return &kvHandle{store: s}
}

func (s *Store) Transaction(ctx context.Context, fn func(storage.Tx) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.checkLocked(); err != nil {
		return err
	}
	sqlTx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("storage/sqlite: begin: %w", err)
	}
	tx := &sqliteTx{tx: sqlTx, clientID: s.clientID}
	defer func() {
		if r := recover(); r != nil {
			_ = tx.rollback()
			panic(r)
		}
	}()
	if fn != nil {
		if err := fn(tx); err != nil {
			_ = tx.rollback()
			if tx.committed || tx.rolledBack {
				return err
			}
			return err
		}
	}
	if tx.done() {
		return nil
	}
	if err := tx.Commit(); err != nil {
		_ = tx.rollback()
		return err
	}
	return nil
}

type kvHandle struct{ store *Store }

func (k *kvHandle) Get(ctx context.Context, key string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	k.store.mu.RLock()
	defer k.store.mu.RUnlock()
	if err := k.store.checkLocked(); err != nil {
		return nil, err
	}
	var value []byte
	err := k.store.db.QueryRowContext(ctx, `SELECT value FROM aim_storage_kv WHERE client_id=? AND key=?`, k.store.clientID, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, storage.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("storage/sqlite: get: %w", err)
	}
	return bytes.Clone(value), nil
}

func (k *kvHandle) Set(ctx context.Context, key string, value []byte) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if key == "" {
		return storage.ErrUnsupported
	}
	k.store.mu.RLock()
	defer k.store.mu.RUnlock()
	if err := k.store.checkLocked(); err != nil {
		return err
	}
	_, err := k.store.db.ExecContext(ctx, `INSERT INTO aim_storage_kv(client_id, key, value) VALUES(?,?,?)
		ON CONFLICT(client_id, key) DO UPDATE SET value=excluded.value`, k.store.clientID, key, value)
	if err != nil {
		return fmt.Errorf("storage/sqlite: set: %w", err)
	}
	return nil
}

func (k *kvHandle) Delete(ctx context.Context, key string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	k.store.mu.RLock()
	defer k.store.mu.RUnlock()
	if err := k.store.checkLocked(); err != nil {
		return err
	}
	_, err := k.store.db.ExecContext(ctx, `DELETE FROM aim_storage_kv WHERE client_id=? AND key=?`, k.store.clientID, key)
	if err != nil {
		return fmt.Errorf("storage/sqlite: delete: %w", err)
	}
	return nil
}

func (k *kvHandle) List(ctx context.Context, prefix string) ([]storage.Entry, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	k.store.mu.RLock()
	defer k.store.mu.RUnlock()
	if err := k.store.checkLocked(); err != nil {
		return nil, err
	}
	rows, err := k.store.db.QueryContext(ctx, `SELECT key, value FROM aim_storage_kv WHERE client_id=? ORDER BY key`, k.store.clientID)
	if err != nil {
		return nil, fmt.Errorf("storage/sqlite: list: %w", err)
	}
	defer rows.Close()
	out := make([]storage.Entry, 0)
	for rows.Next() {
		var key string
		var value []byte
		if err := rows.Scan(&key, &value); err != nil {
			return nil, fmt.Errorf("storage/sqlite: list scan: %w", err)
		}
		if strings.HasPrefix(key, prefix) {
			out = append(out, storage.Entry{Key: key, Value: bytes.Clone(value)})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage/sqlite: list rows: %w", err)
	}
	return out, nil
}

type sqliteTx struct {
	tx         *sql.Tx
	clientID   string
	mu         sync.Mutex
	committed  bool
	rolledBack bool
	closed     bool
}

func (t *sqliteTx) done() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closed
}

func (t *sqliteTx) KV() storage.KV { return &sqliteTxKV{tx: t} }

func (t *sqliteTx) Commit() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		if t.committed {
			return nil
		}
		return storage.ErrTxClosed
	}
	if err := t.tx.Commit(); err != nil {
		return fmt.Errorf("storage/sqlite: commit: %w", err)
	}
	t.committed = true
	t.closed = true
	return nil
}

func (t *sqliteTx) Rollback() error {
	return t.rollback()
}

func (t *sqliteTx) rollback() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil
	}
	t.rolledBack = true
	t.closed = true
	return t.tx.Rollback()
}

type sqliteTxKV struct{ tx *sqliteTx }

func (k *sqliteTxKV) check(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	k.tx.mu.Lock()
	closed := k.tx.closed
	k.tx.mu.Unlock()
	if closed {
		return storage.ErrTxClosed
	}
	return nil
}

func (k *sqliteTxKV) Get(ctx context.Context, key string) ([]byte, error) {
	if err := k.check(ctx); err != nil {
		return nil, err
	}
	var value []byte
	err := k.tx.tx.QueryRowContext(ctx, `SELECT value FROM aim_storage_kv WHERE client_id=? AND key=?`, k.tx.clientID, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, storage.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("storage/sqlite: tx get: %w", err)
	}
	return bytes.Clone(value), nil
}

func (k *sqliteTxKV) Set(ctx context.Context, key string, value []byte) error {
	if err := k.check(ctx); err != nil {
		return err
	}
	if key == "" {
		return storage.ErrUnsupported
	}
	_, err := k.tx.tx.ExecContext(ctx, `INSERT INTO aim_storage_kv(client_id, key, value) VALUES(?,?,?)
		ON CONFLICT(client_id, key) DO UPDATE SET value=excluded.value`, k.tx.clientID, key, value)
	if err != nil {
		return fmt.Errorf("storage/sqlite: tx set: %w", err)
	}
	return nil
}

func (k *sqliteTxKV) Delete(ctx context.Context, key string) error {
	if err := k.check(ctx); err != nil {
		return err
	}
	_, err := k.tx.tx.ExecContext(ctx, `DELETE FROM aim_storage_kv WHERE client_id=? AND key=?`, k.tx.clientID, key)
	if err != nil {
		return fmt.Errorf("storage/sqlite: tx delete: %w", err)
	}
	return nil
}

func (k *sqliteTxKV) List(ctx context.Context, prefix string) ([]storage.Entry, error) {
	if err := k.check(ctx); err != nil {
		return nil, err
	}
	rows, err := k.tx.tx.QueryContext(ctx, `SELECT key, value FROM aim_storage_kv WHERE client_id=? ORDER BY key`, k.tx.clientID)
	if err != nil {
		return nil, fmt.Errorf("storage/sqlite: tx list: %w", err)
	}
	defer rows.Close()
	out := make([]storage.Entry, 0)
	for rows.Next() {
		var key string
		var value []byte
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		if strings.HasPrefix(key, prefix) {
			out = append(out, storage.Entry{Key: key, Value: bytes.Clone(value)})
		}
	}
	return out, rows.Err()
}
