package core

import (
	"context"
	"errors"
	"sync"
)

// State is the single client lifecycle state owned by Lifecycle.
type State string

const (
	StateCreated    State = "created"
	StateStarting   State = "starting"
	StateReady      State = "ready"
	StateLoggingIn  State = "logging_in"
	StateLoggedIn   State = "logged_in"
	StateLoggingOut State = "logging_out"
	StateClosing    State = "closing"
	StateClosed     State = "closed"
)

var (
	ErrClosed          = errors.New("core: client closed")
	ErrNotStarted      = errors.New("core: client not started")
	ErrNotLoggedIn     = errors.New("core: not logged in")
	ErrAlreadyLoggedIn = errors.New("core: already logged in")
	ErrInvalidState    = errors.New("core: invalid lifecycle state")
)

// Lifecycle serializes lifecycle operations and provides idempotent Start/Close.
type Lifecycle struct {
	opMu    sync.Mutex // serializes operations
	stateMu sync.RWMutex
	state   State
}

func NewLifecycle() *Lifecycle { return &Lifecycle{state: StateCreated} }

func (l *Lifecycle) State() State {
	l.stateMu.RLock()
	defer l.stateMu.RUnlock()
	return l.state
}

func (l *Lifecycle) set(s State) {
	l.stateMu.Lock()
	l.state = s
	l.stateMu.Unlock()
}

func (l *Lifecycle) currentError(act string) error {
	switch l.State() {
	case StateClosed, StateClosing:
		return ErrClosed
	case StateCreated:
		return ErrNotStarted
	}
	return nil
}

// Start transitions Created -> Starting -> Ready. Repeated Start is idempotent.
func (l *Lifecycle) Start(ctx context.Context, fn func(context.Context) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return IsContextError(ctx, err)
	}
	l.opMu.Lock()
	defer l.opMu.Unlock()
	switch l.State() {
	case StateReady, StateLoggedIn:
		return nil
	case StateClosed, StateClosing:
		return ErrClosed
	case StateCreated:
		// continue
	default:
		return ErrInvalidState
	}
	l.set(StateStarting)
	if fn != nil {
		if err := fn(ctx); err != nil {
			l.set(StateCreated)
			return err
		}
	}
	l.set(StateReady)
	return nil
}

// Login transitions Ready -> LoggingIn -> LoggedIn. Duplicate Login returns ErrAlreadyLoggedIn.
func (l *Lifecycle) Login(ctx context.Context, fn func(context.Context) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return IsContextError(ctx, err)
	}
	l.opMu.Lock()
	defer l.opMu.Unlock()
	switch l.State() {
	case StateLoggedIn, StateLoggingIn:
		return ErrAlreadyLoggedIn
	case StateCreated, StateStarting:
		return ErrNotStarted
	case StateClosing, StateClosed:
		return ErrClosed
	case StateReady:
	default:
		return ErrInvalidState
	}
	l.set(StateLoggingIn)
	if fn != nil {
		if err := fn(ctx); err != nil {
			l.set(StateReady)
			return err
		}
	}
	l.set(StateLoggedIn)
	return nil
}

// Logout transitions LoggedIn -> LoggingOut -> Ready. Logout when already Ready is a no-op.
func (l *Lifecycle) Logout(ctx context.Context, fn func(context.Context) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return IsContextError(ctx, err)
	}
	l.opMu.Lock()
	defer l.opMu.Unlock()
	switch l.State() {
	case StateReady:
		return nil
	case StateCreated, StateStarting:
		return ErrNotStarted
	case StateClosing, StateClosed:
		return ErrClosed
	case StateLoggedIn:
	default:
		return ErrInvalidState
	}
	l.set(StateLoggingOut)
	if fn != nil {
		if err := fn(ctx); err != nil {
			l.set(StateLoggedIn)
			return err
		}
	}
	l.set(StateReady)
	return nil
}

// Close transitions any non-closed state -> Closing -> Closed. Repeated Close is a no-op.
// The callback receives the previous state so cleanup can decide whether a logout is needed.
func (l *Lifecycle) Close(ctx context.Context, fn func(prev State, ctx context.Context) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return IsContextError(ctx, err)
	}
	l.opMu.Lock()
	defer l.opMu.Unlock()
	if l.State() == StateClosed {
		return nil
	}
	prev := l.State()
	l.set(StateClosing)
	var err error
	if fn != nil {
		err = fn(prev, ctx)
	}
	l.set(StateClosed)
	return err
}
