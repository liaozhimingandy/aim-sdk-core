package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrTokenMissing       = errors.New("core: token missing")
	ErrTokenExpired       = errors.New("core: token expired")
	ErrTokenRefresh       = errors.New("core: token refresh failed")
	ErrRefreshUnavailable = errors.New("core: token refresh not configured")
)

// TokenUpdate is returned by a refresh callback. RefreshToken is optional.
type TokenUpdate struct {
	Token        string
	RefreshToken string
	ExpiresAt    time.Time
}

// RefreshFunc refreshes an expired or rejected token without changing the server protocol.
type RefreshFunc func(ctx context.Context, currentToken string) (TokenUpdate, error)

// TokenProvider is the unified contract shared by IM and RTC.
type TokenProvider interface {
	Token(ctx context.Context) (string, error)
	Refresh(ctx context.Context, failedToken string) (string, error)
	SetToken(token string, expiresAt time.Time)
	Clear()
	UserID() string
}

type refreshCall struct {
	done  chan struct{}
	token string
	err   error
}

// TokenManager is a concurrency-safe TokenProvider with single-flight refresh.
type TokenManager struct {
	mu           sync.Mutex
	userID       string
	token        string
	refreshToken string
	expiresAt    time.Time
	refreshFn    RefreshFunc
	inflight     *refreshCall
	gen          uint64
}

func NewTokenProvider() *TokenManager {
	return &TokenManager{}
}

// SetRefreshFunc configures lazy/single-flight refresh. Passing nil disables refresh.
func (p *TokenManager) SetRefreshFunc(fn RefreshFunc) {
	p.mu.Lock()
	p.refreshFn = fn
	p.mu.Unlock()
}

func (p *TokenManager) SetUserID(userID string) {
	p.mu.Lock()
	p.userID = userID
	p.mu.Unlock()
}

func (p *TokenManager) UserID() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.userID
}

func (p *TokenManager) SetToken(token string, expiresAt time.Time) {
	p.mu.Lock()
	p.gen++
	p.token = token
	p.expiresAt = expiresAt
	p.mu.Unlock()
}

func (p *TokenManager) Clear() {
	p.mu.Lock()
	p.gen++
	p.userID = ""
	p.token = ""
	p.refreshToken = ""
	p.expiresAt = time.Time{}
	p.mu.Unlock()
}

// Peek returns the current token without refresh; used only by legacy compatibility getters.
func (p *TokenManager) Peek() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.token
}

func (p *TokenManager) expiredLocked() bool {
	return !p.expiresAt.IsZero() && !time.Now().Before(p.expiresAt)
}

// Token returns a valid token, refreshing once if it is expired and a refresh func is configured.
func (p *TokenManager) Token(ctx context.Context) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", IsContextError(ctx, err)
	}
	p.mu.Lock()
	tok := p.token
	expired := p.expiredLocked()
	hasRefresh := p.refreshFn != nil
	if tok == "" {
		p.mu.Unlock()
		return "", NewError(KindTokenInvalid, 0, "", "token missing", ErrTokenMissing)
	}
	if !expired {
		p.mu.Unlock()
		return tok, nil
	}
	if !hasRefresh {
		p.mu.Unlock()
		return "", NewError(KindTokenInvalid, 0, "", "token expired", ErrTokenExpired)
	}
	p.mu.Unlock()
	return p.Refresh(ctx, tok)
}

// Refresh performs a single-flight refresh keyed by the rejected token.
func (p *TokenManager) Refresh(ctx context.Context, failedToken string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", IsContextError(ctx, err)
	}
	p.mu.Lock()
	if p.token != "" && p.token != failedToken {
		tok := p.token
		p.mu.Unlock()
		return tok, nil
	}
	fn := p.refreshFn
	if fn == nil {
		p.mu.Unlock()
		return "", NewError(KindTokenRefresh, 0, "", "token refresh not configured", fmt.Errorf("%w: %w", ErrTokenRefresh, ErrRefreshUnavailable))
	}
	if p.inflight != nil {
		call := p.inflight
		p.mu.Unlock()
		select {
		case <-call.done:
			return call.token, call.err
		case <-ctx.Done():
			return "", IsContextError(ctx, ctx.Err())
		}
	}
	call := &refreshCall{done: make(chan struct{})}
	p.inflight = call
	cur := p.token
	gen := p.gen
	p.mu.Unlock()

	go func() {
		update, err := fn(ctx, cur)
		p.mu.Lock()
		if err == nil && update.Token == "" {
			err = errors.New("empty token returned")
		}
		if err != nil {
			wrapped := NewError(KindTokenRefresh, 0, "", "token refresh failed", fmt.Errorf("%w: %v", ErrTokenRefresh, err))
			call.err = wrapped
			call.token = ""
		} else {
			// A manual SetToken/Clear while refreshing updates generation; do not overwrite newer state.
			if p.gen == gen {
				p.token = update.Token
				p.expiresAt = update.ExpiresAt
				if update.RefreshToken != "" {
					p.refreshToken = update.RefreshToken
				}
				call.token = update.Token
			} else {
				call.token = p.token
				if call.token == "" {
					call.err = NewError(KindTokenRefresh, 0, "", "token cleared while refreshing", ErrTokenMissing)
				}
			}
		}
		if p.inflight == call {
			p.inflight = nil
		}
		close(call.done)
		p.mu.Unlock()
	}()

	select {
	case <-call.done:
		return call.token, call.err
	case <-ctx.Done():
		return "", IsContextError(ctx, ctx.Err())
	}
}
