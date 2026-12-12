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

	"github.com/aim-im/aim-core-sdk/v3/pkg/constant"
)

func TestDatabaseFilePathMigratesLegacyFile(t *testing.T) {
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
	d := &DataBase{loginUserID: "u_a", dbDir: dir}
	got, err := d.databaseFilePath(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "AIM_"+constant.BigVersion+"_u_a.db")
	if got != want {
		t.Fatalf("path = %s, want %s", got, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("migrated file missing: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy file still exists: %v", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(want + suffix); err != nil {
			t.Fatalf("migrated sidecar %s missing: %v", suffix, err)
		}
		if _, err := os.Stat(legacy + suffix); !os.IsNotExist(err) {
			t.Fatalf("legacy sidecar %s still exists: %v", suffix, err)
		}
	}
}

func TestDatabaseFilePathPrefersExistingAIMFile(t *testing.T) {
	dir := t.TempDir()
	aim := filepath.Join(dir, "AIM_"+constant.BigVersion+"_u_a.db")
	legacy := filepath.Join(dir, "OpenIM_"+constant.BigVersion+"_u_a.db")
	if err := os.WriteFile(aim, []byte("aim"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := &DataBase{loginUserID: "u_a", dbDir: dir}
	got, err := d.databaseFilePath(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got != aim {
		t.Fatalf("path = %s, want %s", got, aim)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Fatalf("legacy file should be left untouched: %v", err)
	}
}
