// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

//go:build !js
// +build !js

package localstore

import (
	"os"
	"path/filepath"
	"runtime"
)

// DefaultRootDir resolves the platform application data directory:
//   - windows: %LOCALAPPDATA%/aim
//   - darwin:  ~/Library/Application Support/aim
//   - linux:   $XDG_DATA_HOME/aim or ~/.local/share/aim
func DefaultRootDir() string {
	switch runtime.GOOS {
	case "windows":
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			return filepath.Join(dir, AppDirName)
		}
	case "darwin":
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, "Library", "Application Support", AppDirName)
		}
	default:
		if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
			return filepath.Join(dir, AppDirName)
		}
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, ".local", "share", AppDirName)
		}
	}
	return AppDirName
}

// DefaultCacheRootDir resolves the platform cache directory used for
// regenerable data outside the per-account persistent tree.
func DefaultCacheRootDir() string {
	switch runtime.GOOS {
	case "windows":
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			return filepath.Join(dir, AppDirName, "cache")
		}
	case "darwin":
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, "Library", "Caches", AppDirName)
		}
	default:
		if dir := os.Getenv("XDG_CACHE_HOME"); dir != "" {
			return filepath.Join(dir, AppDirName)
		}
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, ".cache", AppDirName)
		}
	}
	return filepath.Join(AppDirName, "cache")
}

// EnsureDirs creates every directory with 0700 permissions.
func EnsureDirs(dirs ...string) error {
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	return nil
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
