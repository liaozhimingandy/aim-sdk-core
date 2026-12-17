// Package transport provides the shared HTTP transport abstraction.
package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"aim/aim-sdk-core/core"
)

// TokenSource is satisfied by *core.TokenManager.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
	Refresh(ctx context.Context, failedToken string) (string, error)
}

// HTTP is the injectable transport surface.
type HTTP interface {
	Do(ctx context.Context, req *http.Request) (*http.Response, error)
	DoJSON(ctx context.Context, req JSONRequest, out any) error
	DoRaw(ctx context.Context, req RawRequest) (*http.Response, error)
	Client() *http.Client
}

type Config struct {
	BaseURL          string
	Timeout          time.Duration
	HTTPClient       *http.Client
	TokenSource      TokenSource
	Logger           core.Logger
	UserAgent        string
	MaxResponseBytes int64
	// TLSCAPem optionally appends a root CA bundle to the system pool.
	TLSCAPem string
}

type Client struct {
	baseURL    string
	token      TokenSource
	logger     core.Logger
	userAgent  string
	maxBody    int64
	jsonClient *http.Client
	rawClient  *http.Client
	injected   bool
}

type JSONRequest struct {
	Method      string
	Path        string
	Body        any
	Headers     map[string]string
	OperationID string
	Auth        *bool // nil means attach token when configured
}

type RawRequest struct {
	Method        string
	URL           string
	Headers       map[string]string
	Body          io.Reader
	ContentLength int64
	OperationID   string
	Auth          bool
}

type UploadRequest struct {
	Method        string
	URL           string
	Headers       map[string]string
	Body          io.Reader
	ContentLength int64
	OperationID   string
}

// StatusError reports a non-2xx HTTP response.
type StatusError struct {
	StatusCode  int
	Body        []byte
	OperationID string
}

func (e *StatusError) Error() string {
	body := strings.TrimSpace(string(e.Body))
	if len(body) > 512 {
		body = body[:512] + "..."
	}
	if body != "" {
		return fmt.Sprintf("transport: http status %d: %s", e.StatusCode, body)
	}
	return fmt.Sprintf("transport: http status %d", e.StatusCode)
}

func New(cfg Config) *Client {
	logger := core.NewSanitizingLogger(cfg.Logger)
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.MaxResponseBytes <= 0 {
		cfg.MaxResponseBytes = 8 << 20
	}
	c := &Client{
		baseURL:   strings.TrimSuffix(strings.TrimSpace(cfg.BaseURL), "/"),
		token:     cfg.TokenSource,
		logger:    logger,
		userAgent: cfg.UserAgent,
		maxBody:   cfg.MaxResponseBytes,
	}
	if cfg.HTTPClient != nil {
		c.jsonClient = cfg.HTTPClient
		c.rawClient = cfg.HTTPClient
		c.injected = true
		return c
	}
	std := NewStdHTTPClient(StdOptions{
		TLSCAPem:              cfg.TLSCAPem,
		Timeout:               cfg.Timeout,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: cfg.Timeout,
	})
	// Uploads use per-request context deadlines instead of a global client timeout.
	raw := NewStdHTTPClient(StdOptions{
		TLSCAPem:              cfg.TLSCAPem,
		Timeout:             0,
		MaxIdleConns:        50,
		MaxIdleConnsPerHost: 10,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 5 * time.Second,
	})
	c.jsonClient = std
	c.rawClient = raw
	return c
}

// StdOptions configures a shared managed *http.Client.
type StdOptions struct {
	Timeout               time.Duration
	MaxIdleConns          int
	MaxIdleConnsPerHost   int
	IdleConnTimeout       time.Duration
	TLSHandshakeTimeout   time.Duration
	ExpectContinueTimeout time.Duration
	ResponseHeaderTimeout time.Duration
	// TLSCAPem optionally appends private root CAs to the system pool.
	TLSCAPem string
}

// NewStdHTTPClient centralizes default transport tuning so callers do not duplicate clients.
func NewStdHTTPClient(opts StdOptions) *http.Client {
	if tr, ok := http.DefaultTransport.(*http.Transport); ok {
		cloned := tr.Clone()
		if opts.MaxIdleConns > 0 {
			cloned.MaxIdleConns = opts.MaxIdleConns
		}
		if opts.MaxIdleConnsPerHost > 0 {
			cloned.MaxIdleConnsPerHost = opts.MaxIdleConnsPerHost
		}
		if opts.IdleConnTimeout > 0 {
			cloned.IdleConnTimeout = opts.IdleConnTimeout
		}
		if opts.TLSHandshakeTimeout > 0 {
			cloned.TLSHandshakeTimeout = opts.TLSHandshakeTimeout
		}
		if opts.ExpectContinueTimeout > 0 {
			cloned.ExpectContinueTimeout = opts.ExpectContinueTimeout
		}
		if opts.ResponseHeaderTimeout > 0 {
			cloned.ResponseHeaderTimeout = opts.ResponseHeaderTimeout
		}
		if tlsCfg, err := core.NewTLSConfig(opts.TLSCAPem); err == nil && tlsCfg != nil {
			cloned.TLSClientConfig = tlsCfg
		}
		return &http.Client{Timeout: opts.Timeout, Transport: cloned}
	}
	return &http.Client{Timeout: opts.Timeout}
}

func (c *Client) Client() *http.Client { return c.jsonClient }

func (c *Client) HasInjectedClient() bool { return c.injected }

func (c *Client) resolve(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", core.NewError(core.KindInvalidArgument, 0, "", "empty request url", nil)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", core.NewError(core.KindInvalidArgument, 0, "", "invalid request url", err)
	}
	if u.IsAbs() {
		return u.String(), nil
	}
	if c.baseURL == "" {
		return "", core.NewError(core.KindInvalidArgument, 0, "", "relative url without baseURL", nil)
	}
	if strings.HasPrefix(raw, "/") {
		return c.baseURL + raw, nil
	}
	return c.baseURL + "/" + raw, nil
}

func (c *Client) authToken(ctx context.Context, opID string) (string, error) {
	if c.token == nil {
		return "", nil
	}
	tok, err := c.token.Token(ctx)
	if err != nil {
		return "", core.WrapError(err, core.KindTokenInvalid, opID, "resolve token failed")
	}
	return tok, nil
}

// Do sends a request with context and (when configured) a unified token header.
func (c *Client) Do(ctx context.Context, req *http.Request) (*http.Response, error) {
	if req == nil {
		return nil, core.NewError(core.KindInvalidArgument, 0, "", "nil request", nil)
	}
	return c.do(ctx, req, true, c.jsonClient)
}

func (c *Client) do(ctx context.Context, req *http.Request, auth bool, client *http.Client) (*http.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, core.IsContextError(ctx, err)
	}
	req = req.WithContext(ctx)
	if c.userAgent != "" && req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	if auth && req.Header.Get("token") == "" && c.token != nil {
		tok, err := c.authToken(ctx, req.Header.Get("operationID"))
		if err != nil {
			return nil, err
		}
		if tok != "" {
			req.Header.Set("token", tok)
		}
	}
	if client == nil {
		client = c.jsonClient
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, core.IsContextError(ctx, ctxErr)
		}
		var netErr interface{ Timeout() bool }
		if errors.As(err, &netErr) && netErr.Timeout() {
			return nil, core.NewError(core.KindTimeout, 0, req.Header.Get("operationID"), "http request timeout", err)
		}
		return nil, core.NewError(core.KindTransport, 0, req.Header.Get("operationID"), "http request failed", err)
	}
	return resp, nil
}

// DoJSON sends an optional JSON body and decodes a successful JSON response into out.
func (c *Client) DoJSON(ctx context.Context, req JSONRequest, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	method := req.Method
	if method == "" {
		method = http.MethodPost
	}
	target, err := c.resolve(req.Path)
	if err != nil {
		return err
	}
	var body io.Reader
	if req.Body != nil {
		payload, err := json.Marshal(req.Body)
		if err != nil {
			return core.NewError(core.KindInvalidArgument, 0, req.OperationID, "marshal request failed", err)
		}
		body = bytes.NewReader(payload)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return core.NewError(core.KindInvalidArgument, 0, req.OperationID, "create request failed", err)
	}
	if req.Body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	if req.OperationID != "" {
		httpReq.Header.Set("operationID", req.OperationID)
	}
	httpReq.Header.Set("Accept", "application/json")
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}
	useAuth := true
	if req.Auth != nil {
		useAuth = *req.Auth
	}
	resp, err := c.do(ctx, httpReq, useAuth, c.jsonClient)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	limited := io.LimitReader(resp.Body, c.maxBody+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return core.IsContextError(ctx, ctxErr)
		}
		return core.NewError(core.KindTransport, 0, req.OperationID, "read response failed", err)
	}
	if int64(len(raw)) > c.maxBody {
		return core.NewError(core.KindTransport, 0, req.OperationID, "response too large", nil)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &StatusError{StatusCode: resp.StatusCode, Body: raw, OperationID: req.OperationID}
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return core.NewError(core.KindTransport, 0, req.OperationID, "decode response failed", err)
	}
	return nil
}

// DoRaw sends a streaming request without a global client timeout.
// Auth is opt-in to avoid leaking AIM tokens to presigned external URLs.
func (c *Client) DoRaw(ctx context.Context, req RawRequest) (*http.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	target, err := c.resolve(req.URL)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, target, req.Body)
	if err != nil {
		return nil, core.NewError(core.KindInvalidArgument, 0, req.OperationID, "create request failed", err)
	}
	if req.ContentLength > 0 {
		httpReq.ContentLength = req.ContentLength
	}
	if req.OperationID != "" {
		httpReq.Header.Set("operationID", req.OperationID)
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}
	resp, err := c.do(ctx, httpReq, req.Auth, c.rawClient)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		return nil, &StatusError{StatusCode: resp.StatusCode, Body: raw, OperationID: req.OperationID}
	}
	return resp, nil
}

// Upload sends a streaming request (default PUT) to an arbitrary URL. Tokens are not attached by default.
func (c *Client) Upload(ctx context.Context, req UploadRequest) (*http.Response, error) {
	method := req.Method
	if method == "" {
		method = http.MethodPut
	}
	return c.DoRaw(ctx, RawRequest{
		Method:        method,
		URL:           req.URL,
		Headers:       req.Headers,
		Body:          req.Body,
		ContentLength: req.ContentLength,
		OperationID:   req.OperationID,
		Auth:          false,
	})
}

// Download fetches a URL (for example a presigned object URL) without attaching AIM tokens.
func (c *Client) Download(ctx context.Context, rawURL string, headers map[string]string) (*http.Response, error) {
	return c.DoRaw(ctx, RawRequest{Method: http.MethodGet, URL: rawURL, Headers: headers, Auth: false})
}

// RefreshToken delegates to the configured unified TokenProvider.
func (c *Client) RefreshToken(ctx context.Context, failed string) (string, error) {
	if c.token == nil {
		return "", core.NewError(core.KindTokenRefresh, 0, "", "no token source configured", nil)
	}
	return c.token.Refresh(ctx, failed)
}

