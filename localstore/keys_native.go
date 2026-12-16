// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

//go:build !js
// +build !js

package localstore

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
)

// FileKeyProvider stores 32-byte keys as 0600 files. It is the fallback when no
// platform keystore is injected and must not be described as hardware security.
type FileKeyProvider struct {
	dir string
}

func currentKeyProvider(paths *Paths) KeyProvider {
	keyProviderMu.RLock()
	kp := keyProviderOverride
	keyProviderMu.RUnlock()
	if kp != nil {
		return kp
	}
	if platform := platformKeyProvider(paths); platform != nil {
		return platform
	}
	return &FileKeyProvider{dir: paths.KeysDir()}
}

func (f *FileKeyProvider) GetKey(name string) ([]byte, error) {
	if err := EnsureDirs(f.dir); err != nil {
		return nil, err
	}
	path := filepath.Join(f.dir, name+".key")
	if b, err := os.ReadFile(path); err == nil {
		if len(b) != 32 {
			return nil, errors.New("localstore: key file has unexpected size")
		}
		return b, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, key, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	return key, nil
}
