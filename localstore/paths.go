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

// Package localstore owns AIM's local account identity, path and encryption
// primitives. Business modules must not assemble filesystem paths themselves.
package localstore

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Layout constants. Every directory and file AIM creates is lower case.
const (
	AppDirName        = "aim"
	AccountsDirName   = "accounts"
	SystemDirName     = "system"
	DatabaseFileName  = "aim.db"
	RegistryFileName  = "account_registry.db"
	ResourcesDirName  = "resources"
	CacheDirName      = "cache"
	DownloadsDirName  = "downloads"
	ImagesDirName     = "images"
	VideosDirName     = "videos"
	AudioDirName      = "audio"
	FilesDirName      = "files"
	ThumbnailsDirName = "thumbnails"
	AvatarsDirName    = "avatars"
	PreviewsDirName   = "previews"
	TemporaryDirName  = "temporary"
	KeysDirName       = "keys"
)

// Paths is the logical AIM storage layout rooted at one application root.
// It never touches the filesystem except in Ensure* helpers.
type Paths struct {
	root string
}

// NewPaths builds the layout for the given application data directory. When
// dataDir already ends with "aim" it is used as the root as-is; otherwise an
// "aim" child directory is created so the on-disk root name is predictable.
// An empty dataDir falls back to the platform default root.
func NewPaths(dataDir string) *Paths {
	root := cleanRoot(dataDir)
	return &Paths{root: root}
}

func cleanRoot(dataDir string) string {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		dir = DefaultRootDir()
	}
	dir = filepath.Clean(dir)
	if strings.EqualFold(filepath.Base(dir), AppDirName) {
		return dir
	}
	return filepath.Join(dir, AppDirName)
}

// RootDir is the AIM application data root.
func (p *Paths) RootDir() string { return p.root }

// AccountsDir holds one directory per LocalAccountID.
func (p *Paths) AccountsDir() string { return filepath.Join(p.root, AccountsDirName) }

// SystemDir holds application-level data such as the account registry.
func (p *Paths) SystemDir() string { return filepath.Join(p.root, SystemDirName) }

// AccountRegistryPath is the encrypted AIM UserID -> LocalAccountID registry.
func (p *Paths) AccountRegistryPath() string {
	return filepath.Join(p.SystemDir(), RegistryFileName)
}

// AccountDir is the data space of one local account.
func (p *Paths) AccountDir(localAccountID string) string {
	return filepath.Join(p.AccountsDir(), localAccountID)
}

// DatabasePath is the per-account SQLite database, always named aim.db.
func (p *Paths) DatabasePath(localAccountID string) string {
	return filepath.Join(p.AccountDir(localAccountID), DatabaseFileName)
}

func (p *Paths) ResourcesDir(localAccountID string) string {
	return filepath.Join(p.AccountDir(localAccountID), ResourcesDirName)
}

func (p *Paths) ResourceDir(localAccountID, kind string) string {
	return filepath.Join(p.ResourcesDir(localAccountID), kind)
}

func (p *Paths) CacheDir(localAccountID string) string {
	return filepath.Join(p.AccountDir(localAccountID), CacheDirName)
}

func (p *Paths) DownloadsDir(localAccountID string) string {
	return filepath.Join(p.AccountDir(localAccountID), DownloadsDirName)
}

func (p *Paths) KeysDir() string { return filepath.Join(p.SystemDir(), KeysDirName) }

// AccountLayout returns every per-account directory that must exist before the
// account data space is usable.
func (p *Paths) AccountLayout(localAccountID string) []string {
	return []string{
		p.AccountDir(localAccountID),
		p.ResourcesDir(localAccountID),
		p.ResourceDir(localAccountID, ImagesDirName),
		p.ResourceDir(localAccountID, VideosDirName),
		p.ResourceDir(localAccountID, AudioDirName),
		p.ResourceDir(localAccountID, FilesDirName),
		p.ResourceDir(localAccountID, ThumbnailsDirName),
		p.ResourceDir(localAccountID, AvatarsDirName),
		p.CacheDir(localAccountID),
		filepath.Join(p.CacheDir(localAccountID), PreviewsDirName),
		filepath.Join(p.CacheDir(localAccountID), TemporaryDirName),
		p.DownloadsDir(localAccountID),
	}
}

// ValidateLocalAccountID rejects anything that is not a lower-case UUIDv4.
func ValidateLocalAccountID(id string) error {
	if len(id) != 36 {
		return fmt.Errorf("local account id %q is not a uuid", id)
	}
	if id != strings.ToLower(id) {
		return fmt.Errorf("local account id %q must be lower case", id)
	}
	for i, r := range id {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return fmt.Errorf("local account id %q has a malformed separator", id)
			}
		default:
			if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
				return fmt.Errorf("local account id %q is not hexadecimal", id)
			}
		}
	}
	if id[14] != '4' {
		return fmt.Errorf("local account id %q is not a uuid v4", id)
	}
	return nil
}
