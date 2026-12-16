// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

package localstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func sealBytes(t *testing.T, key []byte, id string, plain []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	seeker := &memSeeker{Buffer: &buf}
	if _, err := SealResource(seeker, bytes.NewReader(plain), key, id); err != nil {
		t.Fatalf("seal: %v", err)
	}
	return buf.Bytes()
}

// memSeeker adapts bytes.Buffer to io.WriteSeeker for tests.
type memSeeker struct {
	*bytes.Buffer
}

func (m *memSeeker) Seek(offset int64, whence int) (int64, error) {
	return int64(m.Len()), nil
}

func (m *memSeeker) WriteAt(p []byte, off int64) (int, error) {
	if int(off)+len(p) > m.Len() {
		m.Buffer.Write(make([]byte, int(off)+len(p)-m.Len()))
	}
	copy(m.Buffer.Bytes()[off:], p)
	return len(p), nil
}

func TestSealResourcePerResourceDEKAndTamper(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	plain := bytes.Repeat([]byte("aim-resource-"), 20000)
	one := sealBytes(t, key, "res-a", plain)
	two := sealBytes(t, key, "res-a", plain)
	if bytes.Equal(one[:64], two[:64]) {
		t.Fatal("two seals of the same resource must not share header bytes (per-resource DEK)")
	}

	var out bytes.Buffer
	if _, err := OpenResource(&out, bytes.NewReader(one), key, "res-a"); err != nil {
		t.Fatalf("open: %v", err)
	}
	if !bytes.Equal(out.Bytes(), plain) {
		t.Fatal("round trip mismatch")
	}

	wrong := bytes.Repeat([]byte{9}, 32)
	if _, err := OpenResource(io.Discard, bytes.NewReader(one), wrong, "res-a"); !errors.Is(err, ErrResourceAuth) {
		t.Fatalf("wrong key error = %v, want ErrResourceAuth", err)
	}
	if _, err := OpenResource(io.Discard, bytes.NewReader(one), key, "res-b"); err == nil {
		t.Fatal("resource id swap must be rejected")
	}

	tampered := append([]byte(nil), one...)
	tampered[len(tampered)-5] ^= 0xff
	if _, err := OpenResource(io.Discard, bytes.NewReader(tampered), key, "res-a"); !errors.Is(err, ErrResourceAuth) {
		t.Fatalf("tamper error = %v, want ErrResourceAuth", err)
	}
}

func TestSealResourceRejectsTruncation(t *testing.T) {
	key := bytes.Repeat([]byte{3}, 32)
	plain := bytes.Repeat([]byte("x"), resourceV2ChunkSize+17)
	blob := sealBytes(t, key, "res-trunc", plain)
	// Drop the last chunk record entirely: the declared plaintext size no
	// longer matches what was authenticated.
	cut := blob[:len(blob)-resourceV2ChunkSize-40]
	if _, err := OpenResource(io.Discard, bytes.NewReader(cut), key, "res-trunc"); !errors.Is(err, ErrResourceAuth) {
		t.Fatalf("truncation error = %v, want ErrResourceAuth", err)
	}
}

func TestCacheLRUEvictionAndPin(t *testing.T) {
	paths := NewPaths(t.TempDir())
	id := "11111111-1111-4111-8111-111111111111"
	cache, err := NewCacheManager(paths, id, 80, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"a", "b"} {
		if _, err := cache.Store(k, bytes.Repeat([]byte(k), 40)); err != nil {
			t.Fatalf("store %s: %v", k, err)
		}
	}
	if _, ok := cache.Get("a"); !ok {
		t.Fatal("recent entry missing")
	}
	if _, err := cache.Store("c", bytes.Repeat([]byte("c"), 40)); err != nil {
		t.Fatalf("store c: %v", err)
	}
	if st := cache.Stats(); st.Bytes > 80 {
		t.Fatalf("cache over capacity: %+v", st)
	}
	if _, ok := cache.Get("b"); ok {
		t.Fatal("expected the least recently used entry b to be evicted")
	}
	if _, ok := cache.Get("a"); !ok {
		t.Fatal("entry a should survive")
	}
	if !cache.Pin("a") {
		t.Fatal("pin failed")
	}
	_, _ = cache.Store("d", bytes.Repeat([]byte("d"), 40))
	if _, ok := cache.Path("a"); !ok {
		t.Fatal("pinned entry must survive eviction")
	}
	cache.Unpin("a")
	st := cache.Stats()
	if st.Hits == 0 || st.Evicted == 0 {
		t.Fatalf("stats not accounting: %+v", st)
	}
}

func TestCacheExpiryAndResourceIsolation(t *testing.T) {
	paths := NewPaths(t.TempDir())
	id := "22222222-2222-4222-8222-222222222222"
	cache, err := NewCacheManager(paths, id, 0, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cache.SetClock(func() time.Time { return now })
	if _, err := cache.Store("preview", []byte("data")); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if _, ok := cache.Get("preview"); ok {
		t.Fatal("expired entry still readable")
	}

	resDir := paths.ResourceDir(id, ImagesDirName)
	if err := EnsureDirs(resDir); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(resDir, "keep.bin")
	if err := os.WriteFile(keep, []byte("durable"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cache.PurgeAccount(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("cache purge must not delete durable resources")
	}
	if IsPersistentResource(paths, id, filepath.Join(paths.CacheDir(id), "x.cache")) {
		t.Fatal("cache path reported as persistent")
	}
}

// fakeFetcher streams a pre-sealed ciphertext blob and honours offsets.
type fakeFetcher struct {
	blob    []byte
	chunk   int
	delay   time.Duration
	pauseAt int64
	calls   int
	mu      sync.Mutex
}

func (f *fakeFetcher) Fetch(ctx context.Context, id string, offset int64, w io.Writer) (int64, int64, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if offset > int64(len(f.blob)) {
		return 0, 0, errors.New("offset beyond blob")
	}
	var written int64
	for pos := offset; pos < int64(len(f.blob)); {
		n := int64(f.chunk)
		if n <= 0 || pos+n > int64(len(f.blob)) {
			n = int64(len(f.blob)) - pos
		}
		m, err := w.Write(f.blob[pos : pos+n])
		written += int64(m)
		if err != nil {
			return written, int64(len(f.blob)), err
		}
		pos += int64(m)
		if f.delay > 0 {
			select {
			case <-time.After(f.delay):
			case <-ctx.Done():
				return written, int64(len(f.blob)), context.Canceled
			}
		}
	}
	return written, int64(len(f.blob)), nil
}

func TestDownloadPauseResumeAndAtomicFinalize(t *testing.T) {
	paths := NewPaths(t.TempDir())
	id := "33333333-3333-4333-8333-333333333333"
	rk, _ := ResourceKey(fixedKeyProvider{bytes.Repeat([]byte{5}, 32)}, id)
	key := rk
	plain := bytes.Repeat([]byte("download-"), 50000)
	blob := sealBytes(t, key, "res-dl", plain)
	if _, err := OpenResource(io.Discard, bytes.NewReader(blob), key, "res-dl"); err != nil {
		t.Fatalf("sealed blob does not reopen: %v", err)
	}
	sum := sha256.Sum256(plain)

	ff := &fakeFetcher{blob: blob, chunk: 1024, delay: 3 * time.Millisecond}
	mgr, err := NewDownloadManager(paths, id, fixedKeyProvider{bytes.Repeat([]byte{5}, 32)}, ff)
	if err != nil {
		t.Fatal(err)
	}
	task, err := mgr.Start(context.Background(), DownloadRequest{ResourceID: "res-dl", Kind: ImagesDirName, Size: int64(len(plain)), SHA256: hex.EncodeToString(sum[:])})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		st := task.Status()
		if st.Bytes > 0 && st.State == Downloading {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("download never started: %+v", st)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !task.Pause() {
		t.Fatal("pause rejected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = task.Wait(ctx)
	if st := task.Status(); st.State != DownloadPaused {
		t.Fatalf("state = %s, want PAUSED (%s)", st.State, st.Error)
	}
	part := filepath.Join(paths.DownloadsDir(id), "res-dl.part")
	info, err := os.Stat(part)
	if err != nil {
		t.Fatalf("part file missing: %v", err)
	}
	firstSize := info.Size()

	ff.delay = 0
	if err := task.Resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	path, err := task.Wait(context.Background())
	if err != nil {
		partData, _ := os.ReadFile(filepath.Join(paths.DownloadsDir(id), "res-dl.part"))
		first := -1
		for i := 0; i < len(partData) && i < len(blob); i++ {
			if partData[i] != blob[i] {
				first = i
				break
				}
		}
		t.Fatalf("resume wait: %v (part=%d blob=%d firstdiff=%d calls=%d)", err, len(partData), len(blob), first, ff.calls)
	}
	if !strings.HasSuffix(path, "res-dl") {
		t.Fatalf("final path = %s", path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatal("decrypted payload mismatch")
	}
	if _, err := os.Stat(part); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("part file must be removed after finalize")
	}
	if ff.calls < 2 {
		t.Fatal("resume must issue a second fetch")
	}
	if firstSize <= 0 {
		t.Fatal("pause must keep partial ciphertext")
	}
	if st := task.Status(); st.State != DownloadCompleted {
		t.Fatalf("final state = %+v", st)
	}
}

func TestDownloadDigestMismatchAndDiskFull(t *testing.T) {
	paths := NewPaths(t.TempDir())
	id := "44444444-4444-4444-8444-444444444444"
	rk, _ := ResourceKey(fixedKeyProvider{bytes.Repeat([]byte{6}, 32)}, id)
	key := rk
	plain := []byte("payload")
	blob := sealBytes(t, key, "res-bad", plain)
	mgr, err := NewDownloadManager(paths, id, fixedKeyProvider{bytes.Repeat([]byte{6}, 32)}, &fakeFetcher{blob: blob})
	if err != nil {
		t.Fatal(err)
	}
	task, err := mgr.Start(context.Background(), DownloadRequest{ResourceID: "res-bad", Kind: FilesDirName, SHA256: "deadbeef"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := task.Wait(context.Background()); err == nil {
		t.Fatal("digest mismatch must fail the download")
	}

	mgr.freeSpace = func(string) (int64, error) { return 1, nil }
	ff := &fakeFetcher{blob: blob}
	mgr2, _ := NewDownloadManager(paths, id, fixedKeyProvider{bytes.Repeat([]byte{6}, 32)}, ff)
	mgr2.freeSpace = func(string) (int64, error) { return 1, nil }
	task2, err := mgr2.Start(context.Background(), DownloadRequest{ResourceID: "res-full", Kind: FilesDirName, Size: 512 << 20})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = task2.Wait(context.Background())
	if !strings.Contains(task2.Status().Error, "disk") {
		t.Fatalf("expected ErrDiskFull, got %+v", task2.Status())
	}
}

func TestDownloadIdempotentConcurrentStart(t *testing.T) {
	paths := NewPaths(t.TempDir())
	id := "55555555-5555-4555-8555-555555555555"
	rk, _ := ResourceKey(fixedKeyProvider{bytes.Repeat([]byte{8}, 32)}, id)
	key := rk
	blob := sealBytes(t, key, "res-one", []byte("single"))
	ff := &fakeFetcher{blob: blob}
	mgr, err := NewDownloadManager(paths, id, fixedKeyProvider{bytes.Repeat([]byte{8}, 32)}, ff)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	tasks := make(chan *DownloadTask, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			task, err := mgr.Start(context.Background(), DownloadRequest{ResourceID: "res-one", Kind: FilesDirName})
			if err != nil {
				t.Error(err)
				return
			}
			tasks <- task
		}()
	}
	wg.Wait()
	close(tasks)
	var first *DownloadTask
	for task := range tasks {
		if first == nil {
			first = task
		} else if task != first {
			t.Fatal("concurrent starts must dedupe to one task")
		}
	}
	if _, err := first.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ff.calls != 1 {
		t.Fatalf("fetch calls = %d, want 1", ff.calls)
	}
}

func TestDPAPIKeyStableAndIsolated(t *testing.T) {
	paths := NewPaths(t.TempDir())
	p := platformKeyProvider(paths)
	if p == nil {
		t.Skip("no platform key provider on this target")
	}
	a, err := p.GetKey("account")
	if err != nil {
		t.Fatalf("get key: %v", err)
	}
	b, err := platformKeyProvider(paths).GetKey("account")
	if err != nil {
		t.Fatalf("reopen key: %v", err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("platform key must be stable across instances")
	}
	c, err := platformKeyProvider(paths).GetKey("other")
	if err != nil {
		t.Fatalf("get second key: %v", err)
	}
	if bytes.Equal(a, c) {
		t.Fatal("keys for different names must differ")
	}
	blob, err := os.ReadFile(filepath.Join(paths.KeysDir(), "account.dpapi"))
	if err != nil {
		t.Skip("platform provider is not DPAPI here")
	}
	if bytes.Contains(blob, a) {
		t.Fatal("DPAPI blob must not contain the raw key")
	}
}

type fixedKeyProvider struct{ key []byte }

func (f fixedKeyProvider) GetKey(string) ([]byte, error) { return f.key, nil }
