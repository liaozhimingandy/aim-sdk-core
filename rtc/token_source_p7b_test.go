package rtc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

type fakeTokenSource struct {
	token    atomic.Value
	refresh  atomic.Int32
	fail     bool
	lastFail string
}

func (f *fakeTokenSource) Token(context.Context) (string, error) {
	return f.token.Load().(string), nil
}

func (f *fakeTokenSource) Refresh(_ context.Context, failedToken string) (string, error) {
	f.refresh.Add(1)
	f.lastFail = failedToken
	if f.fail {
		return "", errors.New("refresh failed")
	}
	next := "fresh-token"
	f.token.Store(next)
	return next, nil
}

func TestHTTPClientUsesSharedTokenSourceAndRefreshesOnInvalidToken(t *testing.T) {
	var calls atomic.Int32
	var seenTokens [2]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		idx := int(calls.Add(1)) - 1
		if idx < len(seenTokens) {
			seenTokens[idx] = r.Header.Get("token")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"errCode": 1501,
			"errMsg":  "token invalid",
		})
	}))
	defer server.Close()

	src := &fakeTokenSource{}
	src.token.Store("stale-token")
	c := NewHTTPClient(server.URL, "static-ignored", WithTokenSource(src))
	if _, err := c.GetCall(context.Background(), "call-1"); err == nil {
		t.Fatal("expected token-invalid error after one refresh")
	}
	if calls.Load() != 2 {
		t.Fatalf("requests = %d, want 2 (initial + retry)", calls.Load())
	}
	if src.refresh.Load() != 1 || src.lastFail != "stale-token" {
		t.Fatalf("refresh calls = %d failedToken=%q", src.refresh.Load(), src.lastFail)
	}
	if seenTokens[0] != "stale-token" || seenTokens[1] != "fresh-token" {
		t.Fatalf("tokens on wire = %#v", seenTokens)
	}
}

func TestHTTPClientTokenSourceRefreshFailureSurfacesError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{"errCode": 1501, "errMsg": "invalid"})
	}))
	defer server.Close()
	src := &fakeTokenSource{fail: true}
	src.token.Store("stale-token")
	c := NewHTTPClient(server.URL, "", WithTokenSource(src))
	_, err := c.GetCall(context.Background(), "call-1")
	if err == nil {
		t.Fatal("expected error when refresh fails")
	}
	if src.refresh.Load() != 1 {
		t.Fatalf("refresh calls = %d, want 1", src.refresh.Load())
	}
}
