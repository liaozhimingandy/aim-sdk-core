// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

//go:build !js
// +build !js

package localstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Store is the single entry point the SDK uses for local account spaces.
type Store struct {
	Paths    *Paths
	Registry *Registry
	dataDir  string
}

// Open prepares the application data root and loads the encrypted registry.
func Open(dataDir string) (*Store, error) {
	paths := NewPaths(dataDir)
	if err := EnsureDirs(paths.RootDir(), paths.AccountsDir(), paths.SystemDir()); err != nil {
		return nil, err
	}
	reg, err := OpenRegistry(paths)
	if err != nil {
		return nil, err
	}
	return &Store{Paths: paths, Registry: reg, dataDir: strings.TrimSpace(dataDir)}, nil
}

// ResolveAccount maps an AIM UserID to its stable LocalAccountID.
func (s *Store) ResolveAccount(ctx context.Context, userID string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return s.Registry.ResolveAccount(userID)
}

// PrepareDatabase resolves the account and guarantees the account layout plus
// the per-account database path. Existing legacy databases are adopted by
// moving (never copying or deleting) the file and its WAL/SHM sidecars into the
// new account directory so no user data is lost.
func (s *Store) PrepareDatabase(ctx context.Context, userID string) (string, string, error) {
	id, err := s.ResolveAccount(ctx, userID)
	if err != nil {
		return "", "", err
	}
	if err := EnsureDirs(s.Paths.AccountLayout(id)...); err != nil {
		return "", "", err
	}
	dbPath := s.Paths.DatabasePath(id)
	if err := s.adoptLegacyDatabase(userID, id, dbPath); err != nil {
		return "", "", err
	}
	return id, dbPath, nil
}

func (s *Store) adoptLegacyDatabase(userID, id, dbPath string) error {
	if fileExists(dbPath) {
		return nil
	}
	for _, dir := range s.legacyDirs() {
		matches, err := filepath.Glob(filepath.Join(dir, "*_"+escapeGlob(userID)+".db"))
		if err != nil {
			return err
		}
		for _, legacy := range matches {
			base := filepath.Base(legacy)
			if !strings.HasPrefix(base, "AIM_") && !strings.HasPrefix(base, "OpenIM_") {
				continue
			}
			if err := ensureParentDir(dbPath); err != nil {
				return err
			}
			for _, suffix := range []string{"-wal", "-shm"} {
				if fileExists(legacy + suffix) {
					if err := os.Rename(legacy+suffix, dbPath+suffix); err != nil {
						return fmt.Errorf("localstore: adopt legacy sidecar %s: %w", suffix, err)
					}
				}
			}
			if err := os.Rename(legacy, dbPath); err != nil {
				return fmt.Errorf("localstore: adopt legacy database: %w", err)
			}
			_ = s.Registry.UpdateAccount(id, func(a *Account) {
				a.LegacyDatabaseName = base
			})
			return nil
		}
	}
	return nil
}

func (s *Store) legacyDirs() []string {
	dirs := []string{s.Paths.RootDir()}
	if s.dataDir != "" {
		dirs = append(dirs, filepath.Clean(s.dataDir))
	}
	return dirs
}

func escapeGlob(s string) string {
	replacer := strings.NewReplacer("*", "\\*", "?", "\\?", "[", "\\[", "]", "\\]")
	return replacer.Replace(s)
}

func ensureParentDir(path string) error {
	return os.MkdirAll(filepath.Dir(path), 0o700)
}

// RemoveAccountData deletes one local account data space. It must only be
// called after an explicit user confirmation; the registry mapping is removed
// last so a partial failure can be retried.
func (s *Store) RemoveAccountData(ctx context.Context, localAccountID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ValidateLocalAccountID(localAccountID); err != nil {
		return err
	}
	dir := s.Paths.AccountDir(localAccountID)
	if _, err := os.Stat(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return s.Registry.RemoveAccount(localAccountID)
}
