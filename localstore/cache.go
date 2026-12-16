// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

package localstore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// CacheManager owns regenerable data: avatars, thumbnails, video previews and
// temporary decode output. It never stores durable resources; those live under
// resources/ and are only removed by explicit account data deletion.
type CacheManager struct {
	paths   *Paths
	account string
	dir     string
	maxSize int64
	ttl     time.Duration
	now     func() time.Time

	mu      sync.Mutex
	entries map[string]*CacheEntry
	total   int64
	hits    int64
	misses  int64
	evicted int64
}

// CacheEntry is the in-memory index record for one cached file.
type CacheEntry struct {
	Key       string
	Path      string
	Size      int64
	LastUsed  time.Time
	ExpiresAt time.Time
	Pinned    int
}

// ErrCacheFull means a single entry can never fit the configured capacity.
var ErrCacheFull = errors.New("localstore: cache entry larger than capacity")

// NewCacheManager builds a manager for one local account. maxSize <= 0 keeps
// the default of 256 MiB, ttl <= 0 defaults to 24h.
func NewCacheManager(paths *Paths, localAccountID string, maxSize int64, ttl time.Duration) (*CacheManager, error) {
	if paths == nil {
		return nil, errors.New("localstore: nil paths")
	}
	if err := EnsureDirs(paths.CacheDir(localAccountID)); err != nil {
		return nil, err
	}
	if maxSize <= 0 {
		maxSize = 256 << 20
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &CacheManager{
		paths:   paths,
		account: localAccountID,
		dir:     paths.CacheDir(localAccountID),
		maxSize: maxSize,
		ttl:     ttl,
		now:     time.Now,
		entries: make(map[string]*CacheEntry),
	}, nil
}

// SetClock overrides the time source; used by tests.
func (c *CacheManager) SetClock(now func() time.Time) { c.now = now }

func (c *CacheManager) filePath(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:])[:32]+".cache")
}

// Store writes an entry and evicts least recently used entries until it fits.
func (c *CacheManager) Store(key string, data []byte) (*CacheEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	size := int64(len(data))
	if size > c.maxSize {
		return nil, ErrCacheFull
	}
	if err := c.evictLocked(size, ""); err != nil {
		return nil, err
	}
	path := c.filePath(key)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	entry := &CacheEntry{Key: key, Path: path, Size: size, LastUsed: c.now(), ExpiresAt: c.now().Add(c.ttl)}
	if old, ok := c.entries[key]; ok {
		c.total -= old.Size
	}
	c.entries[key] = entry
	c.total += size
	c.saveIndexLocked()
	return entry, nil
}

// Get returns the cached payload. Missing or expired entries report false.
func (c *CacheManager) Get(key string) ([]byte, bool) {
	c.mu.Lock()
	entry, ok := c.entries[key]
	if !ok {
		c.misses++
		c.mu.Unlock()
		return nil, false
	}
	if c.now().After(entry.ExpiresAt) {
		c.removeLocked(key)
		c.misses++
		c.mu.Unlock()
		return nil, false
	}
	entry.LastUsed = c.now()
	data, err := os.ReadFile(entry.Path)
	c.mu.Unlock()
	if err != nil {
		c.mu.Lock()
		c.removeLocked(key)
		c.misses++
		c.mu.Unlock()
		return nil, false
	}
	c.mu.Lock()
	c.hits++
	c.mu.Unlock()
	return data, true
}

// Path returns the cached file path for streaming reads.
func (c *CacheManager) Path(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return "", false
	}
	if c.now().After(entry.ExpiresAt) {
		c.removeLocked(key)
		return "", false
	}
	return entry.Path, true
}

// Pin protects an entry from eviction while it is being read or decoded.
func (c *CacheManager) Pin(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return false
	}
	entry.Pinned++
	return true
}

// Unpin releases a previous Pin.
func (c *CacheManager) Unpin(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.entries[key]; ok && entry.Pinned > 0 {
		entry.Pinned--
	}
}

// Remove deletes one entry from the index and the filesystem.
func (c *CacheManager) Remove(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.entries[key]; !ok {
		return false
	}
	c.removeLocked(key)
	return true
}

// PurgeAccount drops the whole cache directory. Durable resources are untouched.
func (c *CacheManager) PurgeAccount() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]*CacheEntry)
	c.total = 0
	_ = os.Remove(c.indexPath())
	return os.RemoveAll(c.dir)
}

// EvictToCapacity applies TTL and size limits.
func (c *CacheManager) EvictToCapacity() {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.evictLocked(0, "")
	c.saveIndexLocked()
}

func (c *CacheManager) evictLocked(extra int64, keep string) error {
	now := c.now()
	for key, entry := range c.entries {
		if key == keep || entry.Pinned > 0 {
			continue
		}
		if now.After(entry.ExpiresAt) {
			c.removeLocked(key)
		}
	}
	for c.total+extra > c.maxSize {
		victim := ""
		var oldest time.Time
		for key, entry := range c.entries {
			if key == keep || entry.Pinned > 0 {
				continue
			}
			if victim == "" || entry.LastUsed.Before(oldest) {
				victim, oldest = key, entry.LastUsed
			}
		}
		if victim == "" {
			return ErrCacheFull
		}
		c.removeLocked(victim)
		c.evicted++
	}
	return nil
}

func (c *CacheManager) removeLocked(key string) {
	entry, ok := c.entries[key]
	if !ok {
		return
	}
	_ = os.Remove(entry.Path)
	c.total -= entry.Size
	delete(c.entries, key)
}

// CacheStats is a point-in-time snapshot of cache counters.
type CacheStats struct {
	Entries  int
	Bytes    int64
	MaxBytes int64
	Hits     int64
	Misses   int64
	Evicted  int64
}

// Stats reports counters under the lock.
func (c *CacheManager) Stats() CacheStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return CacheStats{Entries: len(c.entries), Bytes: c.total, MaxBytes: c.maxSize, Hits: c.hits, Misses: c.misses, Evicted: c.evicted}
}

// Rebuild restores the index from index.json and drops files that are no
// longer referenced. Cache files themselves are content addressed.
func (c *CacheManager) Rebuild() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	type record struct {
		Key       string    `json:"key"`
		Size      int64     `json:"size"`
		LastUsed  time.Time `json:"lastUsed"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
	var idx struct {
		Entries []record `json:"entries"`
	}
	if b, err := os.ReadFile(c.indexPath()); err == nil {
		_ = json.Unmarshal(b, &idx)
	}
	c.entries = make(map[string]*CacheEntry)
	c.total = 0
	referenced := make(map[string]bool)
	for _, r := range idx.Entries {
		path := c.filePath(r.Key)
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		entry := &CacheEntry{Key: r.Key, Path: path, Size: info.Size(), LastUsed: r.LastUsed, ExpiresAt: r.ExpiresAt}
		c.entries[r.Key] = entry
		c.total += entry.Size
		referenced[filepath.Base(path)] = true
	}
	dirEntries, err := os.ReadDir(c.dir)
	if err != nil {
		return err
	}
	for _, de := range dirEntries {
		if de.IsDir() || filepath.Ext(de.Name()) != ".cache" || referenced[de.Name()] {
			continue
		}
		_ = os.Remove(filepath.Join(c.dir, de.Name()))
	}
	return nil
}

func (c *CacheManager) indexPath() string { return filepath.Join(c.dir, "index.json") }

// saveIndexLocked persists the index so a restart can keep hit accounting.
func (c *CacheManager) saveIndexLocked() {
	type record struct {
		Key       string    `json:"key"`
		Size      int64     `json:"size"`
		LastUsed  time.Time `json:"lastUsed"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
	var idx struct {
		Entries []record `json:"entries"`
	}
	for _, e := range c.entries {
		idx.Entries = append(idx.Entries, record{Key: e.Key, Size: e.Size, LastUsed: e.LastUsed, ExpiresAt: e.ExpiresAt})
	}
	sort.Slice(idx.Entries, func(i, j int) bool { return idx.Entries[i].Key < idx.Entries[j].Key })
	b, err := json.Marshal(idx)
	if err != nil {
		return
	}
	tmp := c.indexPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, c.indexPath())
}

// IsPersistentResource reports whether a path lives outside the cache tree.
func IsPersistentResource(p *Paths, localAccountID, path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	cache, err := filepath.Abs(p.CacheDir(localAccountID))
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(cache, abs)
	return err == nil && (rel == ".." || filepath.IsAbs(rel))
}

// ReadSeekerInto copies r into w and returns the byte count.
func ReadSeekerInto(w io.Writer, r io.Reader) (int64, error) {
	return io.Copy(w, r)
}
