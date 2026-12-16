// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

//go:build !js
// +build !js

package localstore

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestNewLocalAccountIDFormat(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		id, err := NewLocalAccountID()
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateLocalAccountID(id); err != nil {
			t.Fatalf("invalid uuid %q: %v", id, err)
		}
		if seen[id] {
			t.Fatalf("duplicate uuid %q", id)
		}
		seen[id] = true
	}
}

func TestResolveAccountIsStableAndIdempotent(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.ResolveAccount(context.Background(), "aim_user_a")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.ResolveAccount(context.Background(), "aim_user_a")
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("id changed: %s != %s", first, second)
	}
	other, err := store.ResolveAccount(context.Background(), "aim_user_b")
	if err != nil {
		t.Fatal(err)
	}
	if other == first {
		t.Fatal("different user ids must map to different accounts")
	}

	// Reopen simulates app restart / logout + login.
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, err := reopened.ResolveAccount(context.Background(), "aim_user_a")
	if err != nil {
		t.Fatal(err)
	}
	if again != first {
		t.Fatalf("id changed after restart: %s != %s", again, first)
	}
}

func TestResolveAccountConcurrentSingleID(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ids := make(chan string, 100)
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := store.ResolveAccount(context.Background(), "aim_user_concurrent")
			if err != nil {
				t.Error(err)
				return
			}
			ids <- id
		}()
	}
	wg.Wait()
	close(ids)
	unique := map[string]bool{}
	for id := range ids {
		unique[id] = true
	}
	if len(unique) != 1 {
		t.Fatalf("concurrent resolution produced %d ids: %v", len(unique), unique)
	}
}

func TestRegistryIsEncryptedAndDetectsCorruption(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ResolveAccount(context.Background(), "aim_user_secret"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(store.Paths.AccountRegistryPath())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("aim_user_secret")) || bytes.Contains(raw, []byte("userId")) {
		t.Fatal("registry file leaks user id or schema in plaintext")
	}

	corrupted := append([]byte(nil), raw...)
	corrupted[len(corrupted)-1] ^= 0xff
	if err := os.WriteFile(store.Paths.AccountRegistryPath(), corrupted, 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := again.ResolveAccount(context.Background(), "aim_user_secret"); !errors.Is(err, ErrRegistryCorrupt) {
		t.Fatalf("corrupt registry must not silently create a new id, got %v", err)
	}
}

func TestPathLayoutIsLowerCase(t *testing.T) {
	dir := t.TempDir()
	paths := NewPaths(dir)
	if !strings.HasSuffix(paths.RootDir(), AppDirName) {
		t.Fatalf("root = %s", paths.RootDir())
	}
	for _, name := range []string{
		paths.AccountsDir(), paths.SystemDir(), paths.AccountRegistryPath(),
		paths.DatabasePath("7a2c91f4-5e8b-4d31-a6f2-9c8b7e5d1023"),
		paths.ResourcesDir("7a2c91f4-5e8b-4d31-a6f2-9c8b7e5d1023"),
		paths.CacheDir("7a2c91f4-5e8b-4d31-a6f2-9c8b7e5d1023"),
		paths.DownloadsDir("7a2c91f4-5e8b-4d31-a6f2-9c8b7e5d1023"),
	} {
		base := strings.TrimPrefix(name, dir+string(filepath.Separator))
		if base != strings.ToLower(base) {
			t.Fatalf("%s is not lower case", base)
		}
	}
}

func TestRemoveAccountDataKeepsOtherAccounts(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	idA, _, err := store.PrepareDatabase(context.Background(), "aim_user_a")
	if err != nil {
		t.Fatal(err)
	}
	idB, _, err := store.PrepareDatabase(context.Background(), "aim_user_b")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Paths.DatabasePath(idA), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveAccountData(context.Background(), idA); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.Paths.AccountDir(idA)); !os.IsNotExist(err) {
		t.Fatal("account dir still exists")
	}
	if _, err := os.Stat(store.Paths.AccountDir(idB)); err != nil {
		t.Fatalf("other account removed: %v", err)
	}
}
