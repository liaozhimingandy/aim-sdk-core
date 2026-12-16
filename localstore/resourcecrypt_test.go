// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

//go:build !js
// +build !js

package localstore

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResourceFileRoundTripAndTamperDetection(t *testing.T) {
	dir := t.TempDir()
	kp := &FileKeyProvider{dir: filepath.Join(dir, "keys")}
	id := "7a2c91f4-5e8b-4d31-a6f2-9c8b7e5d1023"
	key, err := ResourceKey(kp, id)
	if err != nil {
		t.Fatal(err)
	}

	plain := bytes.Repeat([]byte("aim-resource-payload-"), 9000) // > 64KiB, multi chunk
	var enc bytes.Buffer
	if err := EncryptResourceFile(&enc, bytes.NewReader(plain), key); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(enc.Bytes(), []byte(resourceMagic)) {
		t.Fatal("missing resource magic header")
	}
	if bytes.Contains(enc.Bytes(), []byte("aim-resource-payload")) {
		t.Fatal("resource file leaks plaintext")
	}

	var dec bytes.Buffer
	if err := DecryptResourceFile(&dec, bytes.NewReader(enc.Bytes()), key); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(dec.Bytes(), plain) {
		t.Fatal("round trip mismatch")
	}

	wrong, err := ResourceKey(&FileKeyProvider{dir: filepath.Join(dir, "keys2")}, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := DecryptResourceFile(&bytes.Buffer{}, bytes.NewReader(enc.Bytes()), wrong); !errors.Is(err, ErrResourceAuth) {
		t.Fatalf("wrong key must fail authentication, got %v", err)
	}

	corrupted := append([]byte(nil), enc.Bytes()...)
	corrupted[len(corrupted)-1] ^= 0xff
	if err := DecryptResourceFile(&bytes.Buffer{}, bytes.NewReader(corrupted), key); !errors.Is(err, ErrResourceAuth) {
		t.Fatalf("tampered chunk must fail authentication, got %v", err)
	}
}

func TestResourceKeyIsPerAccount(t *testing.T) {
	dir := t.TempDir()
	kp := &FileKeyProvider{dir: dir}
	a, err := ResourceKey(kp, "7a2c91f4-5e8b-4d31-a6f2-9c8b7e5d1023")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ResourceKey(kp, "0b1d2e3f-4a5b-4c6d-8e7f-9a0b1c2d3e4f")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a, b) {
		t.Fatal("account resource keys must differ")
	}
}

func TestKeyFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix mode bits are not enforced on windows")
	}
	dir := t.TempDir()
	kp := &FileKeyProvider{dir: dir}
	if _, err := kp.GetKey("account_registry"); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, "account_registry.key"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm()&0o077 != 0 {
		t.Fatalf("key file is group/world readable: %v", st.Mode())
	}
}
