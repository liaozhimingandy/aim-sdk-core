//go:build js && wasm

package unified

import (
	"context"
	"encoding/base64"
	"strings"
	"syscall/js"

	"aim/aim-sdk-core/storage"
)

// localStorageStorage 把 storage.KV 映射到浏览器 localStorage。
//
// 选择 localStorage 而非 IndexedDB 的原因：Go 侧 storage 接口是同步契约，
// IndexedDB 只有异步 API；localStorage 是同步的，能在 Go 里安全实现。
// 容量约 5MB，适合 SDK 元数据/设备身份/Token 缓存，不承载消息历史（消息历史在
// pkg/db 的既有链路）。若宿主需要更大容量，可通过 WithStorage 注入自己的实现。
type localStorageStorage struct {
	ns   string
	open bool
	// useMem 为 true 表示运行环境没有 localStorage（例如 Node/Worker），退回内存存储，
	// 保证 SDK 在无浏览器存储的环境仍可启动；持久化能力由宿主自行注入。
	useMem bool
	mem    map[string][]byte
}

func defaultStorage() storage.Storage { return &localStorageStorage{} }

func (s *localStorageStorage) storage() js.Value {
	ls := js.Global().Get("localStorage")
	if ls.IsUndefined() || ls.IsNull() {
		return js.Undefined()
	}
	return ls
}

func (s *localStorageStorage) key(k string) string { return "aim:" + s.ns + ":" + k }

func (s *localStorageStorage) prefixKey() string { return "aim:" + s.ns + ":" }

func (s *localStorageStorage) Open(_ context.Context, opts storage.Options) error {
	s.ns = opts.ClientID
	if s.ns == "" {
		s.ns = "default"
	}
	if u := opts.UserID; u != "" {
		s.ns += ":" + u
	}
	s.open = true
	if s.storage().IsUndefined() {
		s.useMem = true
		s.mem = map[string][]byte{}
	}
	return nil
}

func (s *localStorageStorage) Close(context.Context) error {
	s.open = false
	return nil
}

func (s *localStorageStorage) Ping(context.Context) error {
	if !s.open {
		return storage.ErrNotOpen
	}
	return nil
}

func (s *localStorageStorage) KV() storage.KV { return s }

func (s *localStorageStorage) Get(_ context.Context, key string) ([]byte, error) {
	if !s.open {
		return nil, storage.ErrNotOpen
	}
	ls := s.storage()
	if s.useMem || ls.IsUndefined() {
		if v, ok := s.mem[key]; ok {
			return v, nil
		}
		return nil, storage.ErrNotFound
	}
	v := ls.Call("getItem", s.key(key))
	if v.IsNull() || v.IsUndefined() {
		return nil, storage.ErrNotFound
	}
	raw, err := base64.StdEncoding.DecodeString(v.String())
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func (s *localStorageStorage) Set(_ context.Context, key string, value []byte) error {
	if !s.open {
		return storage.ErrNotOpen
	}
	ls := s.storage()
	if s.useMem || ls.IsUndefined() {
		if s.mem == nil {
			s.mem = map[string][]byte{}
		}
		s.mem[key] = append([]byte(nil), value...)
		return nil
	}
	ls.Call("setItem", s.key(key), base64.StdEncoding.EncodeToString(value))
	return nil
}

func (s *localStorageStorage) Delete(_ context.Context, key string) error {
	if !s.open {
		return storage.ErrNotOpen
	}
	ls := s.storage()
	if s.useMem || ls.IsUndefined() {
		delete(s.mem, key)
		return nil
	}
	ls.Call("removeItem", s.key(key))
	return nil
}

func (s *localStorageStorage) List(_ context.Context, prefix string) ([]storage.Entry, error) {
	if !s.open {
		return nil, storage.ErrNotOpen
	}
	ls := s.storage()
	if s.useMem || ls.IsUndefined() {
		out := make([]storage.Entry, 0, len(s.mem))
		for k, v := range s.mem {
			if strings.HasPrefix(k, prefix) {
				out = append(out, storage.Entry{Key: k, Value: v})
			}
		}
		return out, nil
	}
	full := s.prefixKey() + prefix
	n := ls.Get("length").Int()
	out := make([]storage.Entry, 0, n)
	for i := 0; i < n; i++ {
		k := ls.Call("key", i)
		if k.IsNull() || k.IsUndefined() {
			continue
		}
		ks := k.String()
		if !strings.HasPrefix(ks, full) {
			continue
		}
		v := ls.Call("getItem", ks)
		if v.IsNull() || v.IsUndefined() {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(v.String())
		if err != nil {
			continue
		}
		out = append(out, storage.Entry{Key: strings.TrimPrefix(ks, s.prefixKey()), Value: raw})
	}
	return out, nil
}

// Transaction 用「先读旧值、提交时统一写」模拟，没有跨标签页锁。
// SDK 只用它保存少量元数据，不承担消息级一致性。
func (s *localStorageStorage) Transaction(ctx context.Context, fn func(storage.Tx) error) error {
	tx := &localStorageTx{s: s, writes: map[string]storage.Entry{}}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

type localStorageTx struct {
	s      *localStorageStorage
	writes map[string]storage.Entry
	done   bool
}

func (t *localStorageTx) KV() storage.KV { return &localStorageTxKV{tx: t} }

func (t *localStorageTx) Commit() error {
	if t.done {
		return storage.ErrTxClosed
	}
	t.done = true
	for _, w := range t.writes {
		if w.Value == nil {
			if err := t.s.Delete(context.Background(), w.Key); err != nil {
				return err
			}
			continue
		}
		if err := t.s.Set(context.Background(), w.Key, w.Value); err != nil {
			return err
		}
	}
	return nil
}

func (t *localStorageTx) Rollback() error {
	if t.done {
		return storage.ErrTxClosed
	}
	t.done = true
	t.writes = map[string]storage.Entry{}
	return nil
}

type localStorageTxKV struct{ tx *localStorageTx }

func (k *localStorageTxKV) Get(ctx context.Context, key string) ([]byte, error) {
	if e, ok := k.tx.writes[key]; ok {
		if e.Value == nil {
			return nil, storage.ErrNotFound
		}
		return e.Value, nil
	}
	return k.tx.s.Get(ctx, key)
}

func (k *localStorageTxKV) Set(_ context.Context, key string, value []byte) error {
	k.tx.writes[key] = storage.Entry{Key: key, Value: value}
	return nil
}

func (k *localStorageTxKV) Delete(_ context.Context, key string) error {
	k.tx.writes[key] = storage.Entry{Key: key}
	return nil
}

func (k *localStorageTxKV) List(ctx context.Context, prefix string) ([]storage.Entry, error) {
	base, err := k.tx.s.List(ctx, prefix)
	if err != nil {
		return nil, err
	}
	merged := map[string][]byte{}
	for _, e := range base {
		merged[e.Key] = e.Value
	}
	for key, e := range k.tx.writes {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		merged[key] = e.Value
	}
	out := make([]storage.Entry, 0, len(merged))
	for key, v := range merged {
		if v == nil {
			continue
		}
		out = append(out, storage.Entry{Key: key, Value: v})
	}
	return out, nil
}
