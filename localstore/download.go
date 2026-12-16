// Copyright © 2023 OpenIM SDK. All rights reserved.
// Licensed under the Apache License, Version 2.0.

package localstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Download states. The strings are identical to the public status names used
// by native bindings.
const (
	DownloadNotStarted = "NOT_STARTED"
	Downloading        = "DOWNLOADING"
	DownloadPaused     = "PAUSED"
	DownloadCompleted  = "COMPLETED"
	DownloadFailed     = "FAILED"
	DownloadCancelled  = "CANCELLED"
)

// ErrDiskFull is returned before a download starts when the target disk cannot
// hold the expected payload.
var ErrDiskFull = errors.New("localstore: not enough free disk space")

// DownloadRequest describes one encrypted resource download.
type DownloadRequest struct {
	ResourceID string // opaque server resource id, also the container AAD
	Kind       string // images | videos | audio | files | avatars | thumbnails
	Size       int64  // expected plaintext size, 0 when unknown
	SHA256     string // optional hex digest of the plaintext
	FileName   string // optional stable file name; defaults to the resource id
}

// Fetcher streams the encrypted ciphertext of a resource. offset allows
// resuming without re-downloading the whole object. total is the ciphertext
// length when the server reports it, otherwise -1.
type Fetcher interface {
	Fetch(ctx context.Context, resourceID string, offset int64, w io.Writer) (written int64, total int64, err error)
}

// DownloadTask is a single resource download. It is safe for concurrent use.
type DownloadTask struct {
	mgr *DownloadManager
	req DownloadRequest

	mu       sync.Mutex
	state    string
	bytes    int64 // ciphertext bytes on disk
	total    int64
	plain    int64
	attempts int
	err      string
	path     string
	cancel   context.CancelFunc
	done     chan struct{}
}

// DownloadStatus is an immutable snapshot handed to callers.
type DownloadStatus struct {
	ResourceID string  `json:"resourceId"`
	Kind       string  `json:"kind"`
	State      string  `json:"state"`
	Bytes      int64   `json:"bytes"`
	Total      int64   `json:"total"`
	PlainSize  int64   `json:"plainSize"`
	Attempts   int     `json:"attempts"`
	Error      string  `json:"error,omitempty"`
	Path       string  `json:"path,omitempty"`
	Progress   float64 `json:"progress"`
}

// DownloadManager owns resumable, idempotent, authenticated downloads for one
// local account. Every finished resource is decrypted, verified and only then
// renamed into the durable resources tree.
type DownloadManager struct {
	paths    *Paths
	account  string
	keys     KeyProvider
	fetcher  Fetcher
	maxTries int
	margin   int64

	freeSpace func(dir string) (int64, error)

	mu    sync.Mutex
	tasks map[string]*DownloadTask
}

func NewDownloadManager(paths *Paths, localAccountID string, keys KeyProvider, fetcher Fetcher) (*DownloadManager, error) {
	if paths == nil || fetcher == nil {
		return nil, errors.New("localstore: download manager needs paths and fetcher")
	}
	if err := EnsureDirs(paths.DownloadsDir(localAccountID)); err != nil {
		return nil, err
	}
	return &DownloadManager{
		paths:     paths,
		account:   localAccountID,
		keys:      keys,
		fetcher:   fetcher,
		maxTries:  3,
		margin:    16 << 20,
		freeSpace: freeSpaceOnDisk,
		tasks:     make(map[string]*DownloadTask),
	}, nil
}

// Start begins a download or returns the existing task for the same resource.
func (m *DownloadManager) Start(ctx context.Context, req DownloadRequest) (*DownloadTask, error) {
	if err := ValidateLocalAccountID(m.account); err != nil {
		return nil, err
	}
	if req.ResourceID == "" {
		return nil, errors.New("localstore: empty resource id")
	}
	if !validResourceKind(req.Kind) {
		return nil, fmt.Errorf("localstore: unknown resource kind %q", req.Kind)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.tasks[req.ResourceID]; ok {
		return t, nil
	}
	t := &DownloadTask{mgr: m, req: req, state: DownloadNotStarted, total: -1, done: make(chan struct{})}
	m.tasks[req.ResourceID] = t
	go t.run(ctx)
	return t, nil
}

// Task returns the task for a resource id, if any.
func (m *DownloadManager) Task(resourceID string) (*DownloadTask, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[resourceID]
	return t, ok
}

// States exposes a snapshot of every known download.
func (m *DownloadManager) States() []DownloadStatus {
	m.mu.Lock()
	tasks := make([]*DownloadTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		tasks = append(tasks, t)
	}
	m.mu.Unlock()
	out := make([]DownloadStatus, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, t.Status())
	}
	return out
}

// Wait blocks until the task settles, honouring ctx.
func (t *DownloadTask) Wait(ctx context.Context) (string, error) {
	select {
	case <-t.done:
		st := t.Status()
		if st.State == DownloadCompleted {
			return st.Path, nil
		}
		if st.Error != "" {
			return "", errors.New(st.Error)
		}
		return "", fmt.Errorf("localstore: download ended in state %s", st.State)
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (t *DownloadTask) Status() DownloadStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := DownloadStatus{ResourceID: t.req.ResourceID, Kind: t.req.Kind, State: t.state, Bytes: t.bytes, Total: t.total, PlainSize: t.plain, Attempts: t.attempts, Error: t.err, Path: t.path}
	if t.total > 0 {
		st.Progress = float64(t.bytes) / float64(t.total)
	}
	return st
}

// Pause stops an in-flight download but keeps the .part file for resume.
func (t *DownloadTask) Pause() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state != Downloading || t.cancel == nil {
		return false
	}
	t.cancel()
	t.state = DownloadPaused
	return true
}

// Cancel aborts a download and removes partial data.
func (t *DownloadTask) Cancel() error {
	t.mu.Lock()
	if t.state == DownloadCompleted || t.state == DownloadCancelled {
		t.mu.Unlock()
		return nil
	}
	if t.cancel != nil {
		t.cancel()
	}
	t.state = DownloadCancelled
	t.mu.Unlock()
	_ = os.Remove(t.partPath())
	return nil
}

// Resume restarts a paused or failed download from the existing .part file.
func (t *DownloadTask) Resume(ctx context.Context) error {
	t.mu.Lock()
	if t.state != DownloadPaused && t.state != DownloadFailed {
		t.mu.Unlock()
		return fmt.Errorf("localstore: cannot resume download in state %s", t.state)
	}
	t.state = DownloadNotStarted
	t.err = ""
	t.done = make(chan struct{})
	t.mu.Unlock()
	go t.run(ctx)
	return nil
}

func (t *DownloadTask) partPath() string {
	return filepath.Join(t.mgr.paths.DownloadsDir(t.mgr.account), t.req.ResourceID+".part")
}

func (t *DownloadTask) run(parent context.Context) {
	m := t.mgr
	defer func() {
		t.mu.Lock()
		close(t.done)
		if t.state == Downloading {
			t.state = DownloadFailed
		}
		t.mu.Unlock()
	}()

	key, err := ResourceKey(m.keys, m.account)
	if err != nil {
		t.fail(err)
		return
	}

	part := t.partPath()
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.fail(err)
		return
	}
	info, _ := f.Stat()
	start := int64(0)
	if info != nil {
		start = info.Size()
	}

	if t.req.Size > 0 {
		need := t.req.Size - start + m.margin
		if free, err := m.freeSpace(m.paths.DownloadsDir(m.account)); err == nil && free < need {
			_ = f.Close()
			t.fail(ErrDiskFull)
			return
		}
	}

	ctx, cancel := context.WithCancel(parent)
	t.mu.Lock()
	t.cancel = cancel
	t.state = Downloading
	t.bytes = start
	t.attempts++
	t.mu.Unlock()

	var total int64
	var fetchErr error
	pw := &progressWriter{w: f, base: start, onWrite: func(n int64) {
		t.mu.Lock()
		t.bytes = n
		t.mu.Unlock()
	}}
	for attempt := 0; attempt < m.maxTries; attempt++ {
		_, total, fetchErr = m.fetcher.Fetch(ctx, t.req.ResourceID, start, pw)
		t.mu.Lock()
		t.total = total
		t.attempts = attempt + 1
		t.mu.Unlock()
		if fetchErr == nil {
			break
		}
		if ctx.Err() != nil {
			break
		}
		select {
		case <-time.After(time.Duration(attempt+1) * 200 * time.Millisecond):
		case <-ctx.Done():
		}
	}
	_ = f.Close()
	if fetchErr != nil {
		if ctx.Err() != nil {
			t.mu.Lock()
			if t.state == Downloading {
				t.state = DownloadPaused
			}
			t.mu.Unlock()
			return
		}
		t.fail(fetchErr)
		return
	}

	finalPath, err := m.finalize(part, key, &t.req)
	if err != nil {
		t.fail(err)
		return
	}
	t.mu.Lock()
	t.state = DownloadCompleted
	t.path = finalPath
	var plain int64
	if fi, err := os.Stat(finalPath); err == nil {
		plain = fi.Size()
	}
	t.plain = plain
	t.mu.Unlock()
}

func (t *DownloadTask) fail(err error) {
	t.mu.Lock()
	t.state = DownloadFailed
	t.err = err.Error()
	t.mu.Unlock()
}

// finalize decrypts the .part file, verifies size and digest, and atomically
// moves the plaintext into resources/<kind>/. The original ciphertext is kept
// only until the rename succeeds.
func (m *DownloadManager) finalize(part string, key []byte, req *DownloadRequest) (string, error) {
	src, err := os.Open(part)
	if err != nil {
		return "", err
	}
	defer src.Close()

	dir := m.paths.ResourceDir(m.account, req.Kind)
	if err := EnsureDirs(dir); err != nil {
		return "", err
	}
	name := req.ResourceID
	if req.FileName != "" {
		name = sanitizeName(req.FileName)
	}
	tmp := filepath.Join(dir, "."+name+".dec.tmp")
	dst, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	meta, err := OpenResource(dst, src, key, req.ResourceID)
	if err != nil {
		_ = dst.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	if err := dst.Sync(); err != nil {
		_ = dst.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	_ = dst.Close()
	if req.Size > 0 && meta.PlainSize != req.Size {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("localstore: resource size mismatch: got %d want %d", meta.PlainSize, req.Size)
	}
	if req.SHA256 != "" {
		sum, err := fileSHA256(tmp)
		if err != nil {
			_ = os.Remove(tmp)
			return "", err
		}
		if !strings.EqualFold(sum, req.SHA256) {
			_ = os.Remove(tmp)
			return "", errors.New("localstore: resource digest mismatch")
		}
	}
	final := filepath.Join(dir, name)
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	// Close the ciphertext handle before deleting it: Windows refuses to
	// unlink an open file.
	_ = src.Close()
	_ = os.Remove(part)
	return final, nil
}

// CleanupPartials removes abandoned .part files for the account.
func (m *DownloadManager) CleanupPartials() error {
	dir := m.paths.DownloadsDir(m.account)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, de := range entries {
		if strings.HasSuffix(de.Name(), ".part") {
			_ = os.Remove(filepath.Join(dir, de.Name()))
		}
	}
	return nil
}

// PersistState writes the download state file so a restart can report
// interrupted downloads instead of silently forgetting them.
func (m *DownloadManager) PersistState() error {
	b, err := json.MarshalIndent(m.States(), "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(m.paths.DownloadsDir(m.account), "state.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func validResourceKind(kind string) bool {
	switch kind {
	case ImagesDirName, VideosDirName, AudioDirName, FilesDirName, AvatarsDirName, ThumbnailsDirName, PreviewsDirName:
		return true
	}
	return false
}

func sanitizeName(name string) string {
	name = filepath.Base(name)
	repl := strings.NewReplacer("/", "_", "\\", "_", ":", "_")
	return repl.Replace(name)
}

// progressWriter reports the on-disk ciphertext position while streaming.
type progressWriter struct {
	w       io.Writer
	base    int64
	written int64
	onWrite func(int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.written += int64(n)
	if p.onWrite != nil {
		p.onWrite(p.base + p.written)
	}
	return n, err
}
