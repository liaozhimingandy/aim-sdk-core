package rtc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"aim/aim-sdk-core/transport"
)

// JoinToken 是 AIM Server 签发的 LiveKit 接入信息。Token 绑定 room 与 identity。
type JoinToken struct {
	CallID    string `json:"callID"`
	RoomName  string `json:"roomName"`
	Identity  string `json:"identity"`
	URL       string `json:"url"`
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expiresAt"`
}

// ServerCall 是服务端通话记录。
type ServerCall struct {
	CallID       string `json:"callID"`
	RoomName     string `json:"roomName"`
	CallType     int16  `json:"callType"`
	CallerID     string `json:"callerID"`
	CalleeID     string `json:"calleeID"`
	CallerDevice string `json:"callerDevice"`
	CalleeDevice string `json:"calleeDevice"`
	State        int16  `json:"state"`
	EndReason    string `json:"endReason"`
	CreateTime   int64  `json:"createTime"`
	UpdateTime   int64  `json:"updateTime"`
	AnsweredTime int64  `json:"answeredTime"`
	EndTime      int64  `json:"endTime"`
}

// Signaling 是通话信令层抽象：生产实现是 HTTPClient，测试可以替换为内存实现。
type Signaling interface {
	StartCall(ctx context.Context, calleeID string, callType CallType, deviceID string) (*ServerCall, error)
	AcceptCall(ctx context.Context, callID, deviceID string) (*ServerCall, *JoinToken, error)
	RejectCall(ctx context.Context, callID, reason string) (*ServerCall, error)
	CancelCall(ctx context.Context, callID string) (*ServerCall, error)
	EndCall(ctx context.Context, callID, reason string) (*ServerCall, error)
	GetCall(ctx context.Context, callID string) (*ServerCall, error)
	ListIncoming(ctx context.Context) ([]*ServerCall, error)
	GetToken(ctx context.Context, callID, deviceID string) (*JoinToken, error)
}

// TokenSource is satisfied by core.TokenManager. RTC shares the client's single token state.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
	Refresh(ctx context.Context, failedToken string) (string, error)
}

// HTTPClient 通过 AIM Server 的 /rtc/* 接口推进通话状态。
type HTTPClient struct {
	baseURL     string
	token       string
	tokenSource TokenSource
	http        *http.Client
	opID        func() string
}

type HTTPClientOption func(*HTTPClient)

// WithHTTPClient 允许注入自定义 http.Client（例如设置代理或测试 transport）。
func WithHTTPClient(client *http.Client) HTTPClientOption {
	return func(c *HTTPClient) { c.http = client }
}

// WithTokenSource makes RTC use the unified TokenProvider instead of a static token.
func WithTokenSource(ts TokenSource) HTTPClientOption {
	return func(c *HTTPClient) { c.tokenSource = ts }
}

// NewHTTPClient 创建服务端信令客户端。token 是 AIM 用户 token。
func NewHTTPClient(baseURL, token string, opts ...HTTPClientOption) *HTTPClient {
	c := &HTTPClient{
		baseURL: strings.TrimSuffix(baseURL, "/"),
		token:   token,
		http: transport.NewStdHTTPClient(transport.StdOptions{
			Timeout:             20 * time.Second,
			MaxIdleConns:        20,
			MaxIdleConnsPerHost: 10,
			IdleConnTimeout:     90 * time.Second,
			TLSHandshakeTimeout: 5 * time.Second,
		}),
		opID: defaultOpID,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func defaultOpID() string {
	return fmt.Sprintf("aim-rtc-%d", time.Now().UnixNano())
}

type apiEnvelope struct {
	ErrCode int             `json:"errCode"`
	ErrMsg  string          `json:"errMsg"`
	Data    json.RawMessage `json:"data"`
}

func (c *HTTPClient) post(ctx context.Context, path string, body any) (json.RawMessage, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	token := c.token
	for attempt := 0; attempt < 2; attempt++ {
		if c.tokenSource != nil {
			t, err := c.tokenSource.Token(ctx)
			if err != nil {
				return nil, err
			}
			token = t
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("token", token)
		req.Header.Set("operationID", c.opID())
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		var env apiEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			if resp.StatusCode == http.StatusUnauthorized && attempt == 0 && c.tokenSource != nil {
				if _, rerr := c.tokenSource.Refresh(ctx, token); rerr == nil {
					continue
				}
			}
			return nil, fmt.Errorf("rtc: decode response (http %d): %w", resp.StatusCode, err)
		}
		if attempt == 0 && c.tokenSource != nil && (resp.StatusCode == http.StatusUnauthorized || isTokenInvalidCode(env.ErrCode)) {
			if newToken, rerr := c.tokenSource.Refresh(ctx, token); rerr == nil && newToken != "" && newToken != token {
				token = newToken
				continue
			}
		}
		if env.ErrCode != 0 {
			return nil, mapServerError(env.ErrCode, env.ErrMsg)
		}
		return env.Data, nil
	}
	return nil, mapServerError(1501, "token invalid")
}

func isTokenInvalidCode(code int) bool {
	return code == 1501 || code == 1502 || code == 1507
}

func mapServerError(code int, msg string) error {
	// RTC 错误码 1801-1807 是与长连接网关 1601-1604 区分的独立段。
	// 旧服务端把 160x 传给 errs 时会因码值未注册而退化成 500，这里不再兼容旧值。
	switch code {
	case 1801:
		return fmt.Errorf("%w: %s", ErrCallNotFound, msg)
	case 1802:
		return fmt.Errorf("%w: %s", ErrIllegalTransition, msg)
	case 1803:
		return fmt.Errorf("%w: %s", ErrNoPermission, msg)
	case 1804:
		return fmt.Errorf("%w: %s", ErrCallBusy, msg)
	case 1805:
		return fmt.Errorf("%w: %s", ErrCallTerminated, msg)
	case 1806:
		return fmt.Errorf("%w: %s", ErrRTCDisabled, msg)
	case 1807:
		return fmt.Errorf("%w: %s", ErrInvalidArgs, msg)
	case 1808:
		return fmt.Errorf("%w: %s", ErrDeviceUnauthorized, msg)
	case 1809:
		return fmt.Errorf("%w: %s", ErrGroupCallNotFound, msg)
	case 1810:
		return fmt.Errorf("%w: %s", ErrGroupCallFull, msg)
	case 1811:
		return fmt.Errorf("%w: %s", ErrGroupCallActive, msg)
	case 1812:
		return fmt.Errorf("%w: %s", ErrNotGroupMember, msg)
	case 1813:
		return fmt.Errorf("%w: %s", ErrGroupCallForbidden, msg)
	default:
		return fmt.Errorf("rtc: server error %d: %s", code, msg)
	}
}

func (c *HTTPClient) StartCall(ctx context.Context, calleeID string, callType CallType, deviceID string) (*ServerCall, error) {
	data, err := c.post(ctx, "/rtc/start_call", map[string]any{
		"calleeID": calleeID, "callType": int16(callType), "deviceID": deviceID,
	})
	if err != nil {
		return nil, err
	}
	var out struct {
		Call ServerCall `json:"call"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out.Call, nil
}

func (c *HTTPClient) AcceptCall(ctx context.Context, callID, deviceID string) (*ServerCall, *JoinToken, error) {
	data, err := c.post(ctx, "/rtc/accept_call", map[string]any{"callID": callID, "deviceID": deviceID})
	if err != nil {
		return nil, nil, err
	}
	var out struct {
		Call ServerCall `json:"call"`
		Join *JoinToken `json:"join"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, nil, err
	}
	return &out.Call, out.Join, nil
}

func (c *HTTPClient) RejectCall(ctx context.Context, callID, reason string) (*ServerCall, error) {
	return c.callAction(ctx, "/rtc/reject_call", map[string]any{"callID": callID, "reason": reason})
}

func (c *HTTPClient) CancelCall(ctx context.Context, callID string) (*ServerCall, error) {
	return c.callAction(ctx, "/rtc/cancel_call", map[string]any{"callID": callID})
}

func (c *HTTPClient) EndCall(ctx context.Context, callID, reason string) (*ServerCall, error) {
	return c.callAction(ctx, "/rtc/end_call", map[string]any{"callID": callID, "reason": reason})
}

func (c *HTTPClient) callAction(ctx context.Context, path string, body map[string]any) (*ServerCall, error) {
	data, err := c.post(ctx, path, body)
	if err != nil {
		return nil, err
	}
	var out struct {
		Call ServerCall `json:"call"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out.Call, nil
}

func (c *HTTPClient) GetCall(ctx context.Context, callID string) (*ServerCall, error) {
	data, err := c.post(ctx, "/rtc/get_call_state", map[string]any{"callID": callID})
	if err != nil {
		return nil, err
	}
	var out struct {
		Call ServerCall `json:"call"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out.Call, nil
}

func (c *HTTPClient) ListIncoming(ctx context.Context) ([]*ServerCall, error) {
	data, err := c.post(ctx, "/rtc/get_incoming_calls", map[string]any{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Calls []*ServerCall `json:"calls"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out.Calls, nil
}

func (c *HTTPClient) GetToken(ctx context.Context, callID, deviceID string) (*JoinToken, error) {
	data, err := c.post(ctx, "/rtc/get_token", map[string]any{"callID": callID, "deviceID": deviceID})
	if err != nil {
		return nil, err
	}
	var join JoinToken
	if err := json.Unmarshal(data, &join); err != nil {
		return nil, err
	}
	return &join, nil
}
