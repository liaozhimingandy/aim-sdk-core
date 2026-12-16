package client

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"aim/aim-sdk-core/aim_sdk_callback"
)

// TestP7BRInvokeWithDefaultRunnerUsesLegacyRegistry 验证未注入 InvokeRunner 时，
// IM.InvokeWith 与旧 aim_sdk.Invoke 的行为、错误文案完全一致。
func TestP7BRInvokeWithDefaultRunnerUsesLegacyRegistry(t *testing.T) {
	ctx := context.Background()
	c, err := NewClient(testConfig(&fakeIMRuntime{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := c.Login(ctx, "u-invoke", "tok-invoke"); err != nil {
		t.Fatalf("login: %v", err)
	}

	out, err := c.IM().InvokeWith(ctx, "GetSdkVersion", "")
	if err != nil {
		t.Fatalf("GetSdkVersion via invoke: %v", err)
	}
	if out == "" {
		t.Fatal("GetSdkVersion returned empty string")
	}

	if _, err := c.IM().InvokeWith(ctx, "NotExistMethod", ""); err == nil ||
		!strings.Contains(err.Error(), "unknown method") {
		t.Fatalf("unknown method error = %v, want unknown method", err)
	}

	if _, err := c.IM().InvokeWith(ctx, "SendMessage", "[]"); err == nil ||
		!strings.Contains(err.Error(), "requires a message callback") {
		t.Fatalf("async method without callback error = %v, want requires a message callback", err)
	}

	if _, err := c.IM().InvokeWith(ctx, "", ""); err == nil {
		t.Fatal("empty method should fail")
	}

	if err := c.Close(ctx); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := c.IM().InvokeWith(ctx, "GetSdkVersion", ""); !errors.Is(err, ErrNotInitialized) {
		t.Fatalf("invoke after close error = %v, want ErrNotInitialized", err)
	}
}

type invokeRecorder struct {
	mu     sync.Mutex
	calls  []string
	err    error
	prefix string
}

func (r *invokeRecorder) runner(ctx context.Context, method, argsJSON string,
	cb aim_sdk_callback.SendMsgCallBack) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	r.mu.Lock()
	r.calls = append(r.calls, method+"|"+argsJSON)
	r.mu.Unlock()
	if r.err != nil {
		return "", r.err
	}
	return fmt.Sprintf("%s:%s", r.prefix, method), nil
}

func (r *invokeRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

// TestP7BRInvokeRunnerIsolation 验证两个 Client 各自的 InvokeRunner 互不共享：
// 调用只落在自己的调度器，且不依赖 aim_sdk 的全局注册表。
func TestP7BRInvokeRunnerIsolation(t *testing.T) {
	ctx := context.Background()
	recA := &invokeRecorder{prefix: "A"}
	recB := &invokeRecorder{prefix: "B"}

	cfgA := testConfig(&fakeIMRuntime{})
	cfgA.InvokeRunner = recA.runner
	cfgB := testConfig(&fakeIMRuntime{})
	cfgB.InvokeRunner = recB.runner
	// 默认 Client 不注入，用于对照旧注册表路径。
	cfgC := testConfig(&fakeIMRuntime{})

	cA, err := NewClient(cfgA)
	if err != nil {
		t.Fatal(err)
	}
	cB, err := NewClient(cfgB)
	if err != nil {
		t.Fatal(err)
	}
	cC, err := NewClient(cfgC)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range []*Client{cA, cB, cC} {
		if err := c.Start(ctx); err != nil {
			t.Fatalf("client %d start: %v", i, err)
		}
	}
	for i, c := range []*Client{cA, cB, cC} {
		if err := c.Login(ctx, fmt.Sprintf("u-%d", i), "tok"); err != nil {
			t.Fatalf("client %d login: %v", i, err)
		}
	}

	outA, err := cA.IM().InvokeWith(ctx, "CustomApiA", `{"v":1}`)
	if err != nil {
		t.Fatalf("A invoke: %v", err)
	}
	if outA != "A:CustomApiA" {
		t.Fatalf("A invoke result = %q", outA)
	}
	outB, err := cB.IM().InvokeWith(ctx, "CustomApiB", "null")
	if err != nil {
		t.Fatalf("B invoke: %v", err)
	}
	if outB != "B:CustomApiB" {
		t.Fatalf("B invoke result = %q", outB)
	}

	if got := recA.snapshot(); len(got) != 1 || got[0] != `CustomApiA|{"v":1}` {
		t.Fatalf("A runner calls = %v", got)
	}
	if got := recB.snapshot(); len(got) != 1 || got[0] != "CustomApiB|null" {
		t.Fatalf("B runner calls = %v", got)
	}

	// 自定义方法在默认 Client 上不存在（旧注册表仍生效）。
	if _, err := cC.IM().InvokeWith(ctx, "CustomApiA", ""); err == nil ||
		!strings.Contains(err.Error(), "unknown method") {
		t.Fatalf("default runner unknown method error = %v", err)
	}

	// 调度器错误按原样上浮。
	recA.err = errors.New("runner boom")
	if _, err := cA.IM().InvokeWith(ctx, "AnyApi", ""); err == nil ||
		!strings.Contains(err.Error(), "runner boom") {
		t.Fatalf("runner error = %v", err)
	}
	recA.err = nil

	// ctx 取消不会被调度器吞掉。
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := cB.IM().InvokeWith(cctx, "AnyApi", ""); err == nil {
		t.Fatal("canceled ctx should fail")
	}

	for _, c := range []*Client{cA, cB, cC} {
		if err := c.Close(ctx); err != nil {
			t.Fatalf("close: %v", err)
		}
	}
}
