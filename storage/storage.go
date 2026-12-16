// Package storage defines the platform-neutral storage contract.
// Message database schema and synchronization protocols are intentionally NOT redefined here.
package storage

import (
	"context"
	"errors"
)

var (
	ErrNotFound    = errors.New("storage: not found")
	ErrClosed      = errors.New("storage: closed")
	ErrNotOpen     = errors.New("storage: not open")
	ErrUnsupported = errors.New("storage: unsupported")
	ErrTxClosed    = errors.New("storage: transaction closed")
)

// Options configures a storage instance. ClientID namespaces per-client metadata.
type Options struct {
	DataDir  string
	ClientID string
	UserID   string
	DSN      string
}

// Reader reads key/value entries bound to one client namespace.
type Reader interface {
	Get(ctx context.Context, key string) ([]byte, error)
	List(ctx context.Context, prefix string) ([]Entry, error)
}

// Writer mutates key/value entries bound to one client namespace.
type Writer interface {
	Set(ctx context.Context, key string, value []byte) error
	Delete(ctx context.Context, key string) error
}

// KV is a namespaced key/value capability.
type KV interface {
	Reader
	Writer
}

type Entry struct {
	Key   string
	Value []byte
}

// Tx is a storage transaction. Only keys through Tx.KV participate in the transaction.
type Tx interface {
	KV() KV
	Commit() error
	Rollback() error
}

// Storage is the unified storage contract. Implementations may be SQLite, IndexedDB,
// or in-memory for tests; existing IM message persistence remains in pkg/db.
type Storage interface {
	Open(ctx context.Context, opts Options) error
	Close(ctx context.Context) error
	Ping(ctx context.Context) error
	KV() KV
	Transaction(ctx context.Context, fn func(Tx) error) error
}
