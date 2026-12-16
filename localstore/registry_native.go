// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

//go:build !js
// +build !js

package localstore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// ErrRegistryCorrupt is returned when the registry file exists but cannot be
// authenticated or decoded. Callers must never silently create a new account
// space in this situation.
var ErrRegistryCorrupt = errors.New("localstore: account registry corrupt or unreadable")

const (
	registryVersion = 1
	registryAAD     = "aim.account-registry.v1"
	registryKeyName = "account_registry"
)

// Account is one AIM UserID -> LocalAccountID mapping.
type Account struct {
	LocalAccountID string    `json:"localAccountId"`
	UserID         string    `json:"userId"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
	// LegacyDatabaseName records a pre-existing database file that was adopted
	// during migration. It is metadata only and never exposed to UI.
	LegacyDatabaseName string `json:"legacyDatabaseName,omitempty"`
}

type registryDocument struct {
	Version  int       `json:"version"`
	Accounts []Account `json:"accounts"`
}

// Registry is the encrypted local account registry shared by all SDK modules.
type Registry struct {
	paths *Paths
	mu    sync.Mutex
	now   func() time.Time
}

// OpenRegistry returns a registry bound to the given layout.
func OpenRegistry(paths *Paths) (*Registry, error) {
	if paths == nil {
		return nil, errors.New("localstore: nil paths")
	}
	if err := EnsureDirs(paths.SystemDir()); err != nil {
		return nil, err
	}
	return &Registry{paths: paths, now: time.Now}, nil
}

// ResolveAccount returns the stable LocalAccountID for userID, creating it once
// under a cross-process lock. It is idempotent and concurrency safe.
func (r *Registry) ResolveAccount(userID string) (string, error) {
	if userID == "" {
		return "", errors.New("localstore: empty user id")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	unlock, err := r.lock()
	if err != nil {
		return "", err
	}
	defer unlock()

	doc, err := r.load()
	if err != nil {
		return "", err
	}
	for _, a := range doc.Accounts {
		if a.UserID == userID {
			if err := ValidateLocalAccountID(a.LocalAccountID); err != nil {
				return "", fmt.Errorf("%w: %v", ErrRegistryCorrupt, err)
			}
			return a.LocalAccountID, nil
		}
	}
	id, err := NewLocalAccountID()
	if err != nil {
		return "", err
	}
	now := r.now().UTC()
	doc.Accounts = append(doc.Accounts, Account{
		LocalAccountID: id,
		UserID:         userID,
		CreatedAt:      now,
		UpdatedAt:      now,
	})
	if err := r.save(doc); err != nil {
		return "", err
	}
	return id, nil
}

// UpdateAccount stores non-identity metadata for an existing mapping.
func (r *Registry) UpdateAccount(id string, mutate func(*Account)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	unlock, err := r.lock()
	if err != nil {
		return err
	}
	defer unlock()
	doc, err := r.load()
	if err != nil {
		return err
	}
	for i := range doc.Accounts {
		if doc.Accounts[i].LocalAccountID == id {
			mutate(&doc.Accounts[i])
			doc.Accounts[i].LocalAccountID = id
			doc.Accounts[i].UpdatedAt = r.now().UTC()
			return r.save(doc)
		}
	}
	return fmt.Errorf("localstore: account %s not found", id)
}

// GetAccount looks up one mapping.
func (r *Registry) GetAccount(userID string) (Account, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	doc, err := r.load()
	if err != nil {
		return Account{}, false, err
	}
	for _, a := range doc.Accounts {
		if a.UserID == userID {
			return a, true, nil
		}
	}
	return Account{}, false, nil
}

// ListAccounts returns all mappings sorted by creation time.
func (r *Registry) ListAccounts() ([]Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	doc, err := r.load()
	if err != nil {
		return nil, err
	}
	out := append([]Account(nil), doc.Accounts...)
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

// RemoveAccount drops one mapping. It does not delete account data; callers
// must obtain explicit user confirmation and remove data separately.
func (r *Registry) RemoveAccount(localAccountID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	unlock, err := r.lock()
	if err != nil {
		return err
	}
	defer unlock()
	doc, err := r.load()
	if err != nil {
		return err
	}
	out := doc.Accounts[:0]
	for _, a := range doc.Accounts {
		if a.LocalAccountID != localAccountID {
			out = append(out, a)
		}
	}
	doc.Accounts = out
	return r.save(doc)
}

func (r *Registry) lock() (func(), error) {
	lockPath := r.paths.AccountRegistryPath() + ".lock"
	deadline := time.Now().Add(2 * time.Second)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = f.Close()
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, errors.New("localstore: account registry lock timeout")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (r *Registry) load() (*registryDocument, error) {
	path := r.paths.AccountRegistryPath()
	ciphertext, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &registryDocument{Version: registryVersion}, nil
	}
	if err != nil {
		return nil, err
	}
	key, err := currentKeyProvider(r.paths).GetKey(registryKeyName)
	if err != nil {
		return nil, err
	}
	plain, err := decryptGCM(key, ciphertext, registryAAD)
	if err != nil {
		return nil, ErrRegistryCorrupt
	}
	doc := &registryDocument{}
	if err := json.Unmarshal(plain, doc); err != nil {
		return nil, ErrRegistryCorrupt
	}
	if doc.Version != registryVersion {
		return nil, fmt.Errorf("%w: unsupported registry version %d", ErrRegistryCorrupt, doc.Version)
	}
	return doc, nil
}

func (r *Registry) save(doc *registryDocument) error {
	if err := EnsureDirs(r.paths.SystemDir()); err != nil {
		return err
	}
	plain, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	key, err := currentKeyProvider(r.paths).GetKey(registryKeyName)
	if err != nil {
		return err
	}
	ciphertext, err := encryptGCM(key, plain, registryAAD)
	if err != nil {
		return err
	}
	path := r.paths.AccountRegistryPath()
	tmp := fmt.Sprintf("%s.%d.tmp", path, time.Now().UnixNano())
	if err := os.WriteFile(tmp, ciphertext, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func encryptGCM(key, plaintext []byte, aad string) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plaintext, []byte(aad)), nil
}

func decryptGCM(key, ciphertext []byte, aad string) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(ciphertext) < gcm.NonceSize() {
		return nil, errors.New("ciphertext too short")
	}
	nonce, body := ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():]
	return gcm.Open(nil, nonce, body, []byte(aad))
}

// registryFileName is exposed for tests.
func (r *Registry) registryFileName() string { return filepath.Base(r.paths.AccountRegistryPath()) }
