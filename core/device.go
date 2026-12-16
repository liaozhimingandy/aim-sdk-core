package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	ErrDeviceStore = errors.New("core: device store")
	ErrNotFound    = errors.New("core: not found")
)

// DeviceStore persists installation identity. Device ID is not an authentication credential.
type DeviceStore interface {
	Load(ctx context.Context) (string, error)
	Save(ctx context.Context, id string) error
}

// DeviceLoaderCreator is implemented by stores that can atomically load-or-create.
type DeviceLoaderCreator interface {
	LoadOrCreate(ctx context.Context, generate func() (string, error)) (string, bool, error)
}

// FileDeviceStore persists a Device ID in a 0600 file under DataDir (or a custom path).
type FileDeviceStore struct {
	Path string
	mu   sync.Mutex
}

func NewFileDeviceStore(path string) *FileDeviceStore { return &FileDeviceStore{Path: path} }

func (s *FileDeviceStore) Load(ctx context.Context) (string, error) {
	if ctx != nil && ctx.Err() != nil {
		return "", IsContextError(ctx, ctx.Err())
	}
	b, err := os.ReadFile(s.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("%w: read %s: %v", ErrDeviceStore, s.Path, err)
	}
	id := strings.TrimSpace(string(b))
	if err := ValidateDeviceID(id); err != nil {
		return "", fmt.Errorf("%w: %v", ErrDeviceStore, err)
	}
	return id, nil
}

func (s *FileDeviceStore) Save(ctx context.Context, id string) error {
	if ctx != nil && ctx.Err() != nil {
		return IsContextError(ctx, ctx.Err())
	}
	if err := ValidateDeviceID(id); err != nil {
		return fmt.Errorf("%w: %v", ErrDeviceStore, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked(id)
}

func (s *FileDeviceStore) saveLocked(id string) error {
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("%w: mkdir %s: %v", ErrDeviceStore, dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".device_id.*")
	if err != nil {
		return fmt.Errorf("%w: create temp: %v", ErrDeviceStore, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("%w: chmod: %v", ErrDeviceStore, err)
	}
	if _, err := tmp.WriteString(id + "\n"); err != nil {
		tmp.Close()
		return fmt.Errorf("%w: write: %v", ErrDeviceStore, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("%w: sync: %v", ErrDeviceStore, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("%w: close: %v", ErrDeviceStore, err)
	}
	if err := os.Rename(tmpName, s.Path); err != nil {
		return fmt.Errorf("%w: rename: %v", ErrDeviceStore, err)
	}
	return nil
}

// LoadOrCreate uses a lock file so concurrent first-time initialization yields one stable ID.
func (s *FileDeviceStore) LoadOrCreate(ctx context.Context, generate func() (string, error)) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, err := s.Load(ctx); err == nil {
		return id, false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return "", false, err
	}
	lockPath := s.Path + ".lock"
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return "", false, fmt.Errorf("%w: mkdir: %v", ErrDeviceStore, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			defer os.Remove(lockPath)
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return "", false, fmt.Errorf("%w: lock: %v", ErrDeviceStore, err)
		}
		if time.Now().After(deadline) {
			return "", false, fmt.Errorf("%w: device id lock timeout", ErrDeviceStore)
		}
		if ctx != nil {
			select {
			case <-ctx.Done():
				return "", false, IsContextError(ctx, ctx.Err())
			case <-time.After(10 * time.Millisecond):
			}
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if id, err := s.Load(ctx); err == nil {
		return id, false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return "", false, err
	}
	id, err := generate()
	if err != nil {
		return "", false, fmt.Errorf("%w: generate: %v", ErrDeviceStore, err)
	}
	if err := s.saveLocked(id); err != nil {
		return "", false, err
	}
	return id, true, nil
}

// MemoryDeviceStore is used by tests and platforms without durable storage.
type MemoryDeviceStore struct {
	mu sync.Mutex
	id string
}

func NewMemoryDeviceStore() *MemoryDeviceStore { return &MemoryDeviceStore{} }

func (s *MemoryDeviceStore) Load(ctx context.Context) (string, error) {
	if ctx != nil && ctx.Err() != nil {
		return "", IsContextError(ctx, ctx.Err())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.id == "" {
		return "", ErrNotFound
	}
	return s.id, nil
}

func (s *MemoryDeviceStore) Save(ctx context.Context, id string) error {
	if ctx != nil && ctx.Err() != nil {
		return IsContextError(ctx, ctx.Err())
	}
	if err := ValidateDeviceID(id); err != nil {
		return fmt.Errorf("%w: %v", ErrDeviceStore, err)
	}
	s.mu.Lock()
	s.id = id
	s.mu.Unlock()
	return nil
}

func (s *MemoryDeviceStore) LoadOrCreate(ctx context.Context, generate func() (string, error)) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx != nil && ctx.Err() != nil {
		return "", false, IsContextError(ctx, ctx.Err())
	}
	if s.id != "" {
		return s.id, false, nil
	}
	id, err := generate()
	if err != nil {
		return "", false, fmt.Errorf("%w: generate: %v", ErrDeviceStore, err)
	}
	s.id = id
	return id, true, nil
}

// DeviceConfig controls device identity initialization.
type DeviceConfig struct {
	ExplicitID string
	Store      DeviceStore
	DataDir    string
	PlatformID int32
	SystemType string
}

// Device is an immutable, isolated device identity owned by one Client.
type Device struct {
	id         string
	platformID int32
	systemType string
	ephemeral  bool
	store      DeviceStore
}

// NewDevice resolves or creates a stable installation Device ID.
func NewDevice(ctx context.Context, cfg DeviceConfig) (*Device, error) {
	if cfg.ExplicitID != "" {
		id := strings.TrimSpace(cfg.ExplicitID)
		if err := ValidateDeviceID(id); err != nil {
			return nil, NewError(KindInvalidArgument, 0, "", "invalid device id", err)
		}
		return &Device{id: id, platformID: cfg.PlatformID, systemType: cfg.SystemType, store: cfg.Store}, nil
	}
	store := cfg.Store
	if store == nil && strings.TrimSpace(cfg.DataDir) != "" {
		store = NewFileDeviceStore(filepath.Join(cfg.DataDir, "device_id"))
	}
	if store == nil {
		id, err := generateDeviceID()
		if err != nil {
			return nil, NewError(KindDeviceStore, 0, "", "generate device id failed", err)
		}
		return &Device{id: id, platformID: cfg.PlatformID, systemType: cfg.SystemType, ephemeral: true}, nil
	}
	var id string
	var created bool
	var err error
	if lc, ok := store.(DeviceLoaderCreator); ok {
		id, created, err = lc.LoadOrCreate(ctx, generateDeviceID)
	} else {
		id, err = store.Load(ctx)
		if errors.Is(err, ErrNotFound) {
			id, err = generateDeviceID()
			if err == nil {
				err = store.Save(ctx, id)
				created = true
			}
		}
	}
	if err != nil {
		return nil, NewError(KindDeviceStore, 0, "", "load or create device id failed", fmt.Errorf("%w: %w", ErrDeviceStore, err))
	}
	if err := ValidateDeviceID(id); err != nil {
		return nil, NewError(KindDeviceStore, 0, "", "invalid persisted device id", err)
	}
	_ = created
	return &Device{id: id, platformID: cfg.PlatformID, systemType: cfg.SystemType, store: store}, nil
}

func (d *Device) ID() string         { return d.id }
func (d *Device) PlatformID() int32  { return d.platformID }
func (d *Device) SystemType() string { return d.systemType }
func (d *Device) Ephemeral() bool    { return d.ephemeral }

// ValidateDeviceID rejects empty/whitespace/control-character IDs. It does not impose UUID format for legacy overrides.
func ValidateDeviceID(id string) error {
	if id == "" || strings.TrimSpace(id) != id {
		return errors.New("device id must be non-empty without surrounding whitespace")
	}
	if len(id) > 256 {
		return errors.New("device id too long")
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return errors.New("device id contains control character")
		}
	}
	return nil
}

func generateDeviceID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	hexStr := hex.EncodeToString(b[:])
	return hexStr[0:8] + "-" + hexStr[8:12] + "-" + hexStr[12:16] + "-" + hexStr[16:20] + "-" + hexStr[20:32], nil
}
