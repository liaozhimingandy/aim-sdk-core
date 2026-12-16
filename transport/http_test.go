package transport_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aim/aim-sdk-core/core"
	"aim/aim-sdk-core/transport"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDoJSONAuthHeadersAndDecode(t *testing.T) {
	var gotToken, gotOp string
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("token")
		gotOp = r.Header.Get("operationID")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"data":{"value":7}}`))
	}))
	defer srv.Close()
	tp := core.NewTokenProvider()
	tp.SetToken("tok-123", time.Now().Add(time.Hour))
	c := transport.New(transport.Config{BaseURL: srv.URL, TokenSource: tp})
	var out struct {
		OK   bool `json:"ok"`
		Data struct {
			Value int `json:"value"`
		} `json:"data"`
	}
	if err := c.DoJSON(context.Background(), transport.JSONRequest{Method: "POST", Path: "/api/test", Body: map[string]any{"a": 1}, OperationID: "op-1"}, &out); err != nil {
		t.Fatal(err)
	}
	if gotToken != "tok-123" || gotOp != "op-1" || !strings.Contains(gotBody, `"a":1`) {
		t.Fatalf("unexpected request token=%q op=%q body=%q", gotToken, gotOp, gotBody)
	}
	if !out.OK || out.Data.Value != 7 {
		t.Fatalf("unexpected decode: %+v", out)
	}
}

func TestDoJSONNoAuthForExternal(t *testing.T) {
	var sawToken bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawToken = r.Header.Get("token") != ""
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	tp := core.NewTokenProvider()
	tp.SetToken("secret-token", time.Now().Add(time.Hour))
	c := transport.New(transport.Config{BaseURL: srv.URL, TokenSource: tp})
	no := false
	if err := c.DoJSON(context.Background(), transport.JSONRequest{Path: "/x", Auth: &no}, nil); err != nil {
		t.Fatal(err)
	}
	if sawToken {
		t.Fatal("token leaked to external request")
	}
}

func TestInjectedHTTPClientAndStatusError(t *testing.T) {
	var calls int32
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		atomic.AddInt32(&calls, 1)
		if r.URL.Path == "/fail" {
			return &http.Response{StatusCode: 502, Body: io.NopCloser(strings.NewReader("bad gateway")), Header: make(http.Header)}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`)), Header: make(http.Header)}, nil
	})
	hc := &http.Client{Transport: rt}
	c := transport.New(transport.Config{BaseURL: "http://example.invalid", HTTPClient: hc})
	if !c.HasInjectedClient() || c.Client() != hc {
		t.Fatal("injected client not used")
	}
	if err := c.DoJSON(context.Background(), transport.JSONRequest{Path: "/ok"}, nil); err != nil {
		t.Fatal(err)
	}
	err := c.DoJSON(context.Background(), transport.JSONRequest{Path: "/fail"}, nil)
	var se *transport.StatusError
	if !errors.As(err, &se) || se.StatusCode != 502 {
		t.Fatalf("expected status error, got %v", err)
	}
	if atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestContextCancelAndTimeoutError(t *testing.T) {
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	c := transport.New(transport.Config{BaseURL: "http://example.invalid", HTTPClient: &http.Client{Transport: rt}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := c.DoJSON(ctx, transport.JSONRequest{Path: "/x"}, nil)
	if !errors.Is(err, context.Canceled) && core.Code(err) != 0 {
		t.Fatalf("expected context error, got %v", err)
	}
	if e, ok := core.AsError(err); !ok || e.Kind != core.KindCanceled {
		t.Fatalf("expected canceled kind, got %v", err)
	}
}

func TestUploadStreamsWithoutGlobalTimeoutAndNoAuth(t *testing.T) {
	var gotAuth bool
	var gotBody string
	var gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("token") != ""
		gotMethod = r.Method
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	tp := core.NewTokenProvider()
	tp.SetToken("secret", time.Now().Add(time.Hour))
	c := transport.New(transport.Config{BaseURL: srv.URL, TokenSource: tp, Timeout: 20 * time.Millisecond})
	resp, err := c.Upload(context.Background(), transport.UploadRequest{
		URL:           srv.URL + "/bucket/object?sign=1",
		Body:          strings.NewReader(strings.Repeat("x", 1024)),
		ContentLength: 1024,
		Headers:       map[string]string{"X-Test": "1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if gotAuth || gotMethod != putMethod() || len(gotBody) != 1024 {
		t.Fatalf("upload auth=%v method=%s len=%d", gotAuth, gotMethod, len(gotBody))
	}
}

func putMethod() string { return http.MethodPut }

func TestConcurrentDoJSON(t *testing.T) {
	var n int32
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		atomic.AddInt32(&n, 1)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`)), Header: make(http.Header)}, nil
	})
	c := transport.New(transport.Config{BaseURL: "http://example.invalid", HTTPClient: &http.Client{Transport: rt}})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.DoJSON(context.Background(), transport.JSONRequest{Path: "/x"}, nil); err != nil {
				t.Errorf("request failed: %v", err)
			}
		}()
	}
	wg.Wait()
	if atomic.LoadInt32(&n) != 20 {
		t.Fatalf("requests=%d", n)
	}
}
