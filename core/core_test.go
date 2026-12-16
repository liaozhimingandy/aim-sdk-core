package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type captureLogger struct {
	mu     sync.Mutex
	fields []Field
	err    error
}

func (l *captureLogger) record(fields []Field, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fields = append(l.fields, fields...)
	if err != nil {
		l.err = err
	}
}
func (l *captureLogger) Debug(_ context.Context, _ string, f ...Field)            { l.record(f, nil) }
func (l *captureLogger) Info(_ context.Context, _ string, f ...Field)             { l.record(f, nil) }
func (l *captureLogger) Warn(_ context.Context, _ string, f ...Field)             { l.record(f, nil) }
func (l *captureLogger) Error(_ context.Context, _ string, err error, f ...Field) { l.record(f, err) }
func (l *captureLogger) With(f ...Field) Logger                                   { return &prefixed{parent: l, base: f} }

type prefixed struct {
	parent *captureLogger
	base   []Field
}

func (p *prefixed) Debug(_ context.Context, _ string, f ...Field) {
	p.parent.record(append(append([]Field{}, p.base...), f...), nil)
}
func (p *prefixed) Info(_ context.Context, _ string, f ...Field) {
	p.parent.record(append(append([]Field{}, p.base...), f...), nil)
}
func (p *prefixed) Warn(_ context.Context, _ string, f ...Field) {
	p.parent.record(append(append([]Field{}, p.base...), f...), nil)
}
func (p *prefixed) Error(_ context.Context, _ string, err error, f ...Field) {
	p.parent.record(append(append([]Field{}, p.base...), f...), err)
}
func (p *prefixed) With(f ...Field) Logger {
	return &prefixed{parent: p.parent, base: append(append([]Field{}, p.base...), f...)}
}

func TestErrorsWrapAndCode(t *testing.T) {
	cause := errors.New("boom")
	err := NewError(KindTransport, 1507, "op-1", "failed", cause)
	if !errors.Is(err, cause) {
		t.Fatal("cause not wrapped")
	}
	if Code(err) != 1507 {
		t.Fatalf("code=%d", Code(err))
	}
	wrapped := WrapError(err, KindTransport, "op-2", "outer")
	if Code(wrapped) != 1507 || !strings.Contains(wrapped.Error(), "outer") {
		t.Fatalf("unexpected wrap: %v", wrapped)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if ce := IsContextError(ctx, ctx.Err()); ce == nil || Code(ce) != 0 {
		t.Fatalf("context mapping failed: %v", ce)
	}
	if e, ok := AsError(IsContextError(context.Background(), context.DeadlineExceeded)); !ok || e.Kind != KindTimeout {
		t.Fatalf("timeout mapping failed: %v", e)
	}
}

func TestLoggerRedactsSensitiveFields(t *testing.T) {
	cap := &captureLogger{}
	log := NewSanitizingLogger(cap).With(Field{Key: "component", Value: "client"})
	log.Error(context.Background(), "failed", errors.New("x"),
		Field{Key: "token", Value: "tok-abc"},
		Field{Key: "Authorization", Value: "Bearer xyz"},
		Field{Key: "api_key", Value: "k"},
		Field{Key: "header", Value: "Bearer leak"},
		Field{Key: "userID", Value: "u1"},
	)
	if len(cap.fields) != 6 {
		t.Fatalf("fields=%v", cap.fields)
	}
	if cap.fields[0].Key != "component" || cap.fields[0].Value != "client" {
		t.Fatalf("base field lost: %+v", cap.fields[0])
	}
	for _, f := range cap.fields[1:5] {
		if f.Value != "[REDACTED]" {
			t.Fatalf("sensitive field not redacted: %+v", f)
		}
	}
	if cap.fields[5].Value != "u1" {
		t.Fatalf("non-sensitive field changed: %+v", cap.fields[5])
	}
	if cap.err == nil {
		t.Fatal("error context not preserved")
	}
}

func TestConfigValidate(t *testing.T) {
	cfg := Config{}
	if err := cfg.Validate(); err == nil {
		t.Fatal("empty config should fail")
	}
	cfg = Config{APIURL: " http://x ", WSURL: " ws://x ", PlatformID: 5}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if cfg.APIURL != "http://x" || cfg.WSURL != "ws://x" || cfg.DefaultOperationID() != "aim-sdk" {
		t.Fatalf("unexpected normalize: %+v", cfg)
	}
}

func TestLifecycleTransitionsAndIdempotency(t *testing.T) {
	ctx := context.Background()
	l := NewLifecycle()
	if l.State() != StateCreated {
		t.Fatalf("state=%s", l.State())
	}
	if err := l.Login(ctx, nil); !errors.Is(err, ErrNotStarted) {
		t.Fatalf("login before start: %v", err)
	}
	calls := 0
	if err := l.Start(ctx, func(context.Context) error { calls++; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := l.Start(ctx, func(context.Context) error { calls++; return nil }); err != nil {
		t.Fatal(err)
	}
	if l.State() != StateReady || calls != 1 {
		t.Fatalf("repeated start not idempotent: state=%s calls=%d", l.State(), calls)
	}
	if err := l.Login(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if l.State() != StateLoggedIn {
		t.Fatal("not logged in")
	}
	if err := l.Login(ctx, nil); !errors.Is(err, ErrAlreadyLoggedIn) {
		t.Fatalf("duplicate login: %v", err)
	}
	if err := l.Logout(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := l.Logout(ctx, nil); err != nil {
		t.Fatalf("repeated logout: %v", err)
	}
	if l.State() != StateReady {
		t.Fatalf("state=%s", l.State())
	}
	if err := l.Close(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(ctx, nil); err != nil {
		t.Fatalf("repeated close: %v", err)
	}
	if l.State() != StateClosed {
		t.Fatalf("state=%s", l.State())
	}
	if err := l.Start(ctx, nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("start after close: %v", err)
	}
}

func TestLifecycleRollbackAndContextCancel(t *testing.T) {
	ctx := context.Background()
	l := NewLifecycle()
	fail := errors.New("start failed")
	if err := l.Start(ctx, func(context.Context) error { return fail }); !errors.Is(err, fail) {
		t.Fatalf("err=%v", err)
	}
	if l.State() != StateCreated {
		t.Fatalf("start failure did not roll back: %s", l.State())
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := l.Start(cctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled start: %v", err)
	}
	if l.State() != StateCreated {
		t.Fatalf("canceled start changed state: %s", l.State())
	}
	if err := l.Start(ctx, nil); err != nil {
		t.Fatal(err)
	}
	failLogin := errors.New("login failed")
	if err := l.Login(ctx, func(context.Context) error { return failLogin }); !errors.Is(err, failLogin) {
		t.Fatal(err)
	}
	if l.State() != StateReady {
		t.Fatalf("login failure did not roll back: %s", l.State())
	}
	// Cancellation observed by callback rolls back to Ready.
	cctx, cancel = context.WithCancel(ctx)
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()
	if err := l.Login(cctx, func(c context.Context) error { <-c.Done(); return c.Err() }); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled login, got %v", err)
	}
	if l.State() != StateReady {
		t.Fatalf("canceled login changed state: %s", l.State())
	}
	if err := l.Login(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := l.Logout(ctx, func(c context.Context) error { return failLogin }); !errors.Is(err, failLogin) {
		t.Fatal(err)
	}
	if l.State() != StateLoggedIn {
		t.Fatalf("logout failure did not roll back: %s", l.State())
	}
}

func TestLifecycleConcurrentStartClose(t *testing.T) {
	l := NewLifecycle()
	var starts int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := l.Start(context.Background(), func(context.Context) error {
				atomic.AddInt32(&starts, 1)
				time.Sleep(time.Millisecond)
				return nil
			}); err != nil {
				t.Errorf("start: %v", err)
			}
		}()
	}
	wg.Wait()
	if atomic.LoadInt32(&starts) != 1 {
		t.Fatalf("start callback ran %d times", starts)
	}
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := l.Close(context.Background(), nil); err != nil {
				t.Errorf("close: %v", err)
			}
		}()
	}
	wg.Wait()
	if l.State() != StateClosed {
		t.Fatalf("state=%s", l.State())
	}
}

func TestTokenProviderSingleFlightAndErrors(t *testing.T) {
	tp := NewTokenProvider()
	tp.SetToken("old", time.Now().Add(time.Hour))
	tp.SetUserID("u1")
	if tp.UserID() != "u1" {
		t.Fatal("user id")
	}
	var refreshCount int32
	gate := make(chan struct{})
	tp.SetRefreshFunc(func(ctx context.Context, cur string) (TokenUpdate, error) {
		atomic.AddInt32(&refreshCount, 1)
		<-gate
		if cur != "old" {
			t.Errorf("current=%q", cur)
		}
		return TokenUpdate{Token: "new", ExpiresAt: time.Now().Add(time.Hour)}, nil
	})
	var wg sync.WaitGroup
	results := make(chan string, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok, err := tp.Refresh(context.Background(), "old")
			if err != nil {
				t.Errorf("refresh: %v", err)
				return
			}
			results <- tok
		}()
	}
	time.Sleep(20 * time.Millisecond)
	close(gate)
	wg.Wait()
	close(results)
	for tok := range results {
		if tok != "new" {
			t.Fatalf("token=%q", tok)
		}
	}
	if atomic.LoadInt32(&refreshCount) != 1 {
		t.Fatalf("refresh count=%d", refreshCount)
	}
	got, err := tp.Token(context.Background())
	if err != nil || got != "new" {
		t.Fatalf("token=%q err=%v", got, err)
	}
	// No refresh needed when token differs from failed token.
	if tok, err := tp.Refresh(context.Background(), "old"); err != nil || tok != "new" {
		t.Fatalf("stale failed token refresh=%q,%v", tok, err)
	}
	if atomic.LoadInt32(&refreshCount) != 1 {
		t.Fatal("unnecessary refresh")
	}

	// Refresh failure is explicit.
	tp.SetToken("bad", time.Time{})
	tp.SetRefreshFunc(func(context.Context, string) (TokenUpdate, error) {
		return TokenUpdate{}, errors.New("boom")
	})
	if _, err := tp.Refresh(context.Background(), "bad"); err == nil || !errors.Is(err, ErrTokenRefresh) {
		t.Fatalf("expected refresh error, got %v", err)
	}
	// Missing refresh callback.
	tp2 := NewTokenProvider()
	tp2.SetToken("x", time.Time{})
	if _, err := tp2.Refresh(context.Background(), "x"); !errors.Is(err, ErrTokenRefresh) {
		t.Fatalf("expected unavailable refresh error, got %v", err)
	}
	// Expired without refresh callback.
	tp2.SetToken("expired", time.Now().Add(-time.Second))
	if _, err := tp2.Token(context.Background()); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expected expired, got %v", err)
	}
	tp2.Clear()
	if _, err := tp2.Token(context.Background()); !errors.Is(err, ErrTokenMissing) {
		t.Fatalf("expected missing, got %v", err)
	}
}

func TestTokenRefreshContextCancel(t *testing.T) {
	tp := NewTokenProvider()
	tp.SetToken("old", time.Time{})
	started := make(chan struct{})
	finished := make(chan struct{})
	tp.SetRefreshFunc(func(ctx context.Context, _ string) (TokenUpdate, error) {
		close(started)
		<-ctx.Done()
		close(finished)
		return TokenUpdate{}, ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := tp.Refresh(ctx, "old")
		done <- err
	}()
	<-started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected canceled, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("refresh did not return on cancellation")
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("refresh callback context was not canceled")
	}
}

func TestTokenGenerationDoesNotOverwriteManualUpdate(t *testing.T) {
	tp := NewTokenProvider()
	tp.SetToken("old", time.Time{})
	gate := make(chan struct{})
	started := make(chan struct{})
	tp.SetRefreshFunc(func(context.Context, string) (TokenUpdate, error) {
		close(started)
		<-gate
		return TokenUpdate{Token: "stale", ExpiresAt: time.Now().Add(time.Hour)}, nil
	})
	done := make(chan string, 1)
	go func() {
		tok, _ := tp.Refresh(context.Background(), "old")
		done <- tok
	}()
	<-started
	tp.SetToken("manual", time.Now().Add(time.Hour))
	close(gate)
	if tok := <-done; tok != "manual" {
		t.Fatalf("manual token overwritten: %q", tok)
	}
	if tp.Peek() != "manual" {
		t.Fatalf("peek=%q", tp.Peek())
	}
}

type failingDeviceStore struct{ err error }

func (s failingDeviceStore) Load(context.Context) (string, error) { return "", s.err }
func (s failingDeviceStore) Save(context.Context, string) error   { return s.err }

func TestDevicePersistenceAndIsolation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d1, err := NewDevice(ctx, DeviceConfig{DataDir: dir, PlatformID: 5})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := NewDevice(ctx, DeviceConfig{DataDir: dir, PlatformID: 5})
	if err != nil {
		t.Fatal(err)
	}
	if d1.ID() != d2.ID() || d1.ID() == "" {
		t.Fatalf("same install changed device id: %q vs %q", d1.ID(), d2.ID())
	}
	d3, err := NewDevice(ctx, DeviceConfig{DataDir: t.TempDir(), PlatformID: 5})
	if err != nil {
		t.Fatal(err)
	}
	if d3.ID() == d1.ID() {
		t.Fatal("different install dirs produced identical device id")
	}
	// Different clients with independent stores are isolated.
	c1, err := NewDevice(ctx, DeviceConfig{Store: NewMemoryDeviceStore(), PlatformID: 5})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := NewDevice(ctx, DeviceConfig{Store: NewMemoryDeviceStore(), PlatformID: 5})
	if err != nil {
		t.Fatal(err)
	}
	if c1.ID() == c2.ID() {
		t.Fatal("independent device stores produced same id")
	}
	// Explicit legacy override is preserved.
	o, err := NewDevice(ctx, DeviceConfig{ExplicitID: "custom-device", DataDir: dir})
	if err != nil || o.ID() != "custom-device" {
		t.Fatalf("explicit id: %v %v", o, err)
	}
	if _, err := NewDevice(ctx, DeviceConfig{ExplicitID: "   "}); err == nil {
		t.Fatal("invalid explicit id accepted")
	}
	// Storage failure must be reported.
	if _, err := NewDevice(ctx, DeviceConfig{Store: failingDeviceStore{err: errors.New("disk full")}}); !errors.Is(err, ErrDeviceStore) {
		t.Fatalf("expected device store error, got %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := NewDevice(cctx, DeviceConfig{DataDir: dir}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled, got %v", err)
	}
}

func TestDeviceConcurrentLoadOrCreate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device_id")
	store := NewFileDeviceStore(path)
	var wg sync.WaitGroup
	ids := make(chan string, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, _, err := store.LoadOrCreate(context.Background(), generateDeviceID)
			if err != nil {
				t.Errorf("load or create: %v", err)
				return
			}
			ids <- id
		}()
	}
	wg.Wait()
	close(ids)
	var first string
	for id := range ids {
		if first == "" {
			first = id
		} else if id != first {
			t.Fatalf("concurrent init got different ids: %q vs %q", first, id)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("device file permissions too open: %o", info.Mode().Perm())
	}
}
