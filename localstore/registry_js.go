// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

//go:build js && wasm
// +build js,wasm

package localstore

import (
	"context"
	"errors"
)

// ErrWebRegistryUnsupported documents that the browser registry lives in
// IndexedDB and is implemented by the JS bridge, not by Go file IO.
var ErrWebRegistryUnsupported = errors.New("localstore: web account registry is implemented by the JS IndexedDB bridge")

// Account mirrors the native registry entry for Web callers.
type Account struct {
	LocalAccountID string `json:"localAccountId"`
	UserID         string `json:"userId"`
	CreatedAt      string `json:"createdAt"`
	UpdatedAt      string `json:"updatedAt"`
}

// Registry is a placeholder on Web; the JS bridge owns the encrypted registry.
type Registry struct{ paths *Paths }

func OpenRegistry(paths *Paths) (*Registry, error) { return &Registry{paths: paths}, nil }

func (r *Registry) ResolveAccount(userID string) (string, error) {
	return "", ErrWebRegistryUnsupported
}

func (r *Registry) ListAccounts() ([]Account, error) { return nil, ErrWebRegistryUnsupported }

func (r *Registry) RemoveAccount(localAccountID string) error { return ErrWebRegistryUnsupported }

// Store is a placeholder on Web.
type Store struct {
	Paths    *Paths
	Registry *Registry
}

func Open(dataDir string) (*Store, error) {
	paths := NewPaths(dataDir)
	return &Store{Paths: paths, Registry: &Registry{paths: paths}}, nil
}

func (s *Store) ResolveAccount(_ context.Context, userID string) (string, error) {
	return "", ErrWebRegistryUnsupported
}
