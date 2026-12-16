// Package storagetest provides reusable contract tests for storage.Storage implementations.
package storagetest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"aim/aim-sdk-core/storage"
)

// Factory creates a fresh (not yet opened) store and its Open options for a client ID.
// Factories backed by a shared database may return the same DSN with different ClientID.
type Factory func(t *testing.T, clientID string) (storage.Storage, storage.Options)

func RunContract(t *testing.T, factory Factory) {
	t.Helper()
	ctx := context.Background()
	st, opts := factory(t, "client-a")
	opts.ClientID = "client-a"
	if err := st.Open(ctx, opts); err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := st.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	kv := st.KV()
	if _, err := kv.Get(ctx, "missing"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
	if err := kv.Set(ctx, "a", []byte("1")); err != nil {
		t.Fatal(err)
	}
	if err := kv.Set(ctx, "b", []byte("2")); err != nil {
		t.Fatal(err)
	}
	if v, err := kv.Get(ctx, "a"); err != nil || !bytes.Equal(v, []byte("1")) {
		t.Fatalf("get a = %q, %v", v, err)
	}
	entries, err := kv.List(ctx, "a")
	if err != nil || len(entries) != 1 || entries[0].Key != "a" {
		t.Fatalf("list prefix: %v, %v", entries, err)
	}
	if err := kv.Delete(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := kv.Get(ctx, "a"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("deleted key still present: %v", err)
	}
	// Large binary value round trip.
	blob := bytes.Repeat([]byte{0, 1, 2, 255}, 2048)
	if err := kv.Set(ctx, "blob", blob); err != nil {
		t.Fatal(err)
	}
	if got, err := kv.Get(ctx, "blob"); err != nil || !bytes.Equal(got, blob) {
		t.Fatalf("blob mismatch: len=%d err=%v", len(got), err)
	}
	// Prefix with SQL wildcard characters must be literal.
	if err := kv.Set(ctx, "weird_%_key", []byte("w")); err != nil {
		t.Fatal(err)
	}
	weird, err := kv.List(ctx, "weird_%")
	if err != nil || len(weird) != 1 || !strings.HasPrefix(weird[0].Key, "weird_%") {
		t.Fatalf("wildcard prefix list: %v %v", weird, err)
	}

	// Transaction rollback.
	sentinel := errors.New("rollback")
	err = st.Transaction(ctx, func(tx storage.Tx) error {
		if err := tx.KV().Set(ctx, "tx", []byte("v")); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel, got %v", err)
	}
	if _, err := kv.Get(ctx, "tx"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("rolled back key visible: %v", err)
	}

	// Transaction commit via return and explicit methods.
	if err := st.Transaction(ctx, func(tx storage.Tx) error {
		if err := tx.KV().Set(ctx, "tx", []byte("v")); err != nil {
			return err
		}
		return tx.KV().Set(ctx, "tx2", []byte("v2"))
	}); err != nil {
		t.Fatalf("commit tx: %v", err)
	}
	if v, err := kv.Get(ctx, "tx"); err != nil || !bytes.Equal(v, []byte("v")) {
		t.Fatalf("committed key = %q, %v", v, err)
	}
	if err := st.Transaction(ctx, func(tx storage.Tx) error {
		if err := tx.KV().Set(ctx, "explicit", []byte("1")); err != nil {
			return err
		}
		return tx.Commit()
	}); err != nil {
		t.Fatalf("explicit commit: %v", err)
	}
	if err := st.Transaction(ctx, func(tx storage.Tx) error {
		_ = tx.KV().Set(ctx, "explicit-rb", []byte("1"))
		return tx.Rollback()
	}); err != nil {
		t.Fatalf("explicit rollback: %v", err)
	}
	if _, err := kv.Get(ctx, "explicit-rb"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("explicit rollback leaked key: %v", err)
	}

	// Concurrent access and transactions.
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := 0; i < 16; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			k := fmt.Sprintf("concurrent-%d", i)
			for j := 0; j < 10; j++ {
				if err := kv.Set(ctx, k, []byte(fmt.Sprintf("%d-%d", i, j))); err != nil {
					errs <- err
					return
				}
				if _, err := kv.Get(ctx, k); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	for i := 0; i < 8; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := st.Transaction(ctx, func(tx storage.Tx) error {
				return tx.KV().Set(ctx, fmt.Sprintf("cftx-%d", i), []byte("x"))
			})
			if err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent access: %v", err)
	}

	// Context cancellation.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := kv.Get(cctx, "tx"); err == nil {
		t.Fatal("expected context error")
	}

	// Close and idempotency.
	if err := st.Close(ctx); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := st.Close(ctx); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if err := st.Ping(ctx); !errors.Is(err, storage.ErrClosed) {
		t.Fatalf("ping after close: %v", err)
	}
	if _, err := kv.Get(ctx, "tx"); !errors.Is(err, storage.ErrClosed) {
		t.Fatalf("get after close: %v", err)
	}
}

func RunIsolation(t *testing.T, factory Factory) {
	t.Helper()
	ctx := context.Background()
	a, oa := factory(t, "client-a")
	b, ob := factory(t, "client-b")
	oa.ClientID = "client-a"
	ob.ClientID = "client-b"
	if err := a.Open(ctx, oa); err != nil {
		t.Fatal(err)
	}
	if err := b.Open(ctx, ob); err != nil {
		t.Fatal(err)
	}
	defer a.Close(ctx)
	defer b.Close(ctx)
	if err := a.KV().Set(ctx, "same-key", []byte("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.KV().Get(ctx, "same-key"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("client b saw client a data: %v", err)
	}
	if err := b.KV().Set(ctx, "same-key", []byte("b")); err != nil {
		t.Fatal(err)
	}
	va, _ := a.KV().Get(ctx, "same-key")
	vb, _ := b.KV().Get(ctx, "same-key")
	if !bytes.Equal(va, []byte("a")) || !bytes.Equal(vb, []byte("b")) {
		t.Fatalf("isolation broken: a=%q b=%q", va, vb)
	}
}
