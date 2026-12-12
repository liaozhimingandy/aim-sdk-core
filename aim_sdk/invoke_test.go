package aim_sdk

import (
	"strings"
	"testing"
	"time"
)

type testResultCallback struct {
	success string
	errCode int32
	errMsg  string
}

func (c *testResultCallback) OnSuccess(data string) { c.success = data }
func (c *testResultCallback) OnError(errCode int32, errMsg string) {
	c.errCode = errCode
	c.errMsg = errMsg
}
func (c *testResultCallback) OnProgress(progress int) {}

type signalResultCallback struct {
	testResultCallback
	done chan struct{}
}

func (c *signalResultCallback) OnSuccess(data string) {
	c.testResultCallback.OnSuccess(data)
	close(c.done)
}

func (c *signalResultCallback) OnError(errCode int32, errMsg string) {
	c.testResultCallback.OnError(errCode, errMsg)
	close(c.done)
}

func TestInvokeSyncMethod(t *testing.T) {
	result, err := Invoke(nil, "op", "GetSdkVersion", "")
	if err != nil {
		t.Fatalf("Invoke GetSdkVersion: %v", err)
	}
	if result == "" {
		t.Fatal("Invoke GetSdkVersion returned empty")
	}
}

func TestInvokeUnknownMethod(t *testing.T) {
	_, err := Invoke(nil, "op", "NoSuchMethod", "")
	if err == nil || !strings.Contains(err.Error(), "unknown method") {
		t.Fatalf("expected unknown method error, got %v", err)
	}
}

func TestInvokeAsyncMethodRequiresInitializedSDK(t *testing.T) {
	callback := &signalResultCallback{done: make(chan struct{})}
	_, err := Invoke(callback, "op", "Login", `["user","token"]`)
	if err != nil {
		t.Fatalf("Invoke Login returned local error: %v", err)
	}
	select {
	case <-callback.done:
	case <-time.After(2 * time.Second):
		t.Fatal("Login without InitSDK did not report an error")
	}
	if callback.errMsg == "" && callback.success != "" {
		t.Fatalf("unexpected success result %q", callback.success)
	}
}

func TestMethodKind(t *testing.T) {
	if got := MethodKind("Login"); got != "async" {
		t.Fatalf("Login kind = %q, want async", got)
	}
	if got := MethodKind("GetSdkVersion"); got != "sync" {
		t.Fatalf("GetSdkVersion kind = %q, want sync", got)
	}
	if got := MethodKind("NoSuchMethod"); got != "" {
		t.Fatalf("unknown kind = %q, want empty", got)
	}
}
