// Copyright © 2023 OpenIM SDK. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

//go:build !js
// +build !js

package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"aim/aim-sdk-core/localstore"
	"aim/aim-sdk-core/pkg/constant"
)

func TestDatabaseFilePathAdoptsLegacyFiles(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "OpenIM_"+constant.BigVersion+"_u_a.db")
	if err := os.WriteFile(legacy, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.WriteFile(legacy+suffix, []byte(suffix), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	store, err := localstore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	accountID, dbPath, err := store.PrepareDatabase(context.Background(), "u_a")
	if err != nil {
		t.Fatal(err)
	}
	if err := localstore.ValidateLocalAccountID(accountID); err != nil {
		t.Fatalf("account id %q invalid: %v", accountID, err)
	}
	want := filepath.Join(dir, "aim", "accounts", accountID, "aim.db")
	if dbPath != want {
		t.Fatalf("path = %s, want %s", dbPath, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("adopted database missing: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy file still exists: %v", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(want + suffix); err != nil {
			t.Fatalf("adopted sidecar %s missing: %v", suffix, err)
		}
		if _, err := os.Stat(legacy + suffix); !os.IsNotExist(err) {
			t.Fatalf("legacy sidecar %s still exists: %v", suffix, err)
		}
	}

	// The mapping must be stable across restarts.
	again, err := localstore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := again.PrepareDatabase(context.Background(), "u_a")
	if err != nil {
		t.Fatal(err)
	}
	if got != accountID {
		t.Fatalf("account id changed across restart: %s != %s", got, accountID)
	}
}

func TestDatabaseFilePathKeepsAIMFileUntouched(t *testing.T) {
	dir := t.TempDir()
	store, err := localstore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	accountID, dbPath, err := store.PrepareDatabase(context.Background(), "u_a")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dbPath, []byte("aim"), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(dir, "AIM_"+constant.BigVersion+"_u_a.db")
	if err := os.WriteFile(legacy, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}

	again, err := localstore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	gotID, gotPath, err := again.PrepareDatabase(context.Background(), "u_a")
	if err != nil {
		t.Fatal(err)
	}
	if gotID != accountID || gotPath != dbPath {
		t.Fatalf("account changed: %s/%s", gotID, gotPath)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Fatalf("legacy file should be left untouched: %v", err)
	}
}
