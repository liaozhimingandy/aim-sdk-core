// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

//go:build windows && !js
// +build windows,!js

package localstore

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DPAPIKeyProvider protects keys with the Windows Data Protection API, scoped
// to the current user. Files are useless when copied to another account or
// machine. It replaces the plain 0600 file provider on Windows.
type DPAPIKeyProvider struct {
	Dir string
}

func platformKeyProvider(paths *Paths) KeyProvider {
	return &DPAPIKeyProvider{Dir: paths.KeysDir()}
}

func dpapiEntropy(name string) []byte { return []byte("aim.localstore.dpapi.v1|" + name) }

func (d *DPAPIKeyProvider) GetKey(name string) ([]byte, error) {
	if d == nil || d.Dir == "" {
		return nil, ErrKeyUnavailable
	}
	if err := EnsureDirs(d.Dir); err != nil {
		return nil, err
	}
	path := filepath.Join(d.Dir, name+".dpapi")
	if b, err := os.ReadFile(path); err == nil {
		plain, err := dpapiUnprotect(b, name)
		if err != nil {
			return nil, err
		}
		if len(plain) != 32 {
			return nil, errors.New("localstore: dpapi key has unexpected size")
		}
		return plain, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	blob, err := dpapiProtect(key, name)
	if err != nil {
		return nil, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, blob, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	return key, nil
}

func dpapiProtect(plain []byte, name string) ([]byte, error) {
	entropy := dpapiEntropy(name)
	in := windows.DataBlob{Size: uint32(len(plain)), Data: &plain[0]}
	ent := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, &ent, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return blobCopy(&out), nil
}

func dpapiUnprotect(blob []byte, name string) ([]byte, error) {
	if len(blob) == 0 {
		return nil, errors.New("localstore: empty dpapi blob")
	}
	entropy := dpapiEntropy(name)
	in := windows.DataBlob{Size: uint32(len(blob)), Data: &blob[0]}
	ent := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, &ent, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return blobCopy(&out), nil
}

// blobCopy copies a DPAPI output blob before LocalFree releases its memory.
func blobCopy(b *windows.DataBlob) []byte {
	dst := make([]byte, b.Size)
	copy(dst, unsafe.Slice(b.Data, b.Size))
	return dst
}
