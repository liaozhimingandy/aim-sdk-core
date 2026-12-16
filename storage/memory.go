package storage

import (
	"context"
	"sort"
	"strings"
	"sync"
)

// Memory is an in-memory Storage implementation for tests and non-persistent runtimes.
type Memory struct {
	mu     sync.Mutex
	opened bool
	closed bool
	client string
	data   map[string][]byte
}

func NewMemory() *Memory {
	return &Memory{data: make(map[string][]byte)}
}

func (m *Memory) Open(ctx context.Context, opts Options) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if m.opened {
		return nil
	}
	m.opened = true
	m.client = opts.ClientID
	if m.data == nil {
		m.data = make(map[string][]byte)
	}
	return nil
}

func (m *Memory) Close(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return nil
}

func (m *Memory) Ping(ctx context.Context) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if !m.opened {
		return ErrNotOpen
	}
	return nil
}

func (m *Memory) checkOpenLocked() error {
	if m.closed {
		return ErrClosed
	}
	if !m.opened {
		return ErrNotOpen
	}
	return nil
}

func (m *Memory) KV() KV {
	return &memoryKV{m: m}
}

func copyBytes(b []byte) []byte {
	if b == nil {
		return nil
	}
	cp := make([]byte, len(b))
	copy(cp, b)
	return cp
}

type memoryKV struct {
	m *Memory
}

func (k *memoryKV) Get(ctx context.Context, key string) ([]byte, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	k.m.mu.Lock()
	defer k.m.mu.Unlock()
	if err := k.m.checkOpenLocked(); err != nil {
		return nil, err
	}
	v, ok := k.m.data[key]
	if !ok {
		return nil, ErrNotFound
	}
	return copyBytes(v), nil
}

func (k *memoryKV) Set(ctx context.Context, key string, value []byte) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if key == "" {
		return ErrUnsupported
	}
	k.m.mu.Lock()
	defer k.m.mu.Unlock()
	if err := k.m.checkOpenLocked(); err != nil {
		return err
	}
	k.m.data[key] = copyBytes(value)
	return nil
}

func (k *memoryKV) Delete(ctx context.Context, key string) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	k.m.mu.Lock()
	defer k.m.mu.Unlock()
	if err := k.m.checkOpenLocked(); err != nil {
		return err
	}
	delete(k.m.data, key)
	return nil
}

func (k *memoryKV) List(ctx context.Context, prefix string) ([]Entry, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	k.m.mu.Lock()
	defer k.m.mu.Unlock()
	if err := k.m.checkOpenLocked(); err != nil {
		return nil, err
	}
	out := make([]Entry, 0)
	for key, v := range k.m.data {
		if strings.HasPrefix(key, prefix) {
			out = append(out, Entry{Key: key, Value: copyBytes(v)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// Transaction serializes against the whole memory store and commits atomically.
func (m *Memory) Transaction(ctx context.Context, fn func(Tx) error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkOpenLocked(); err != nil {
		return err
	}
	working := make(map[string][]byte, len(m.data))
	for k, v := range m.data {
		working[k] = copyBytes(v)
	}
	tx := &memoryTx{parent: m, data: working}
	if fn != nil {
		if err := fn(tx); err != nil {
			tx.rolledBack = true
			return err
		}
	}
	if tx.done {
		if tx.rolledBack {
			return nil
		}
		return nil
	}
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	m.data = tx.data
	tx.committed = true
	tx.done = true
	return nil
}

type memoryTx struct {
	parent     *Memory
	data       map[string][]byte
	committed  bool
	rolledBack bool
	done       bool
}

type memoryTxKV struct{ tx *memoryTx }

func (t *memoryTx) KV() KV { return &memoryTxKV{tx: t} }

func (t *memoryTx) Commit() error {
	if t.done {
		if t.committed {
			return nil
		}
		return ErrTxClosed
	}
	t.committed = true
	t.done = true
	t.parent.data = t.data
	return nil
}

func (t *memoryTx) Rollback() error {
	if t.done {
		if t.rolledBack {
			return nil
		}
		return ErrTxClosed
	}
	t.rolledBack = true
	t.done = true
	return nil
}

func (k *memoryTxKV) Get(ctx context.Context, key string) ([]byte, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if k.tx.done {
		return nil, ErrTxClosed
	}
	v, ok := k.tx.data[key]
	if !ok {
		return nil, ErrNotFound
	}
	return copyBytes(v), nil
}

func (k *memoryTxKV) Set(ctx context.Context, key string, value []byte) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if k.tx.done {
		return ErrTxClosed
	}
	k.tx.data[key] = copyBytes(value)
	return nil
}

func (k *memoryTxKV) Delete(ctx context.Context, key string) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if k.tx.done {
		return ErrTxClosed
	}
	delete(k.tx.data, key)
	return nil
}

func (k *memoryTxKV) List(ctx context.Context, prefix string) ([]Entry, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if k.tx.done {
		return nil, ErrTxClosed
	}
	out := make([]Entry, 0)
	for key, v := range k.tx.data {
		if strings.HasPrefix(key, prefix) {
			out = append(out, Entry{Key: key, Value: copyBytes(v)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}
