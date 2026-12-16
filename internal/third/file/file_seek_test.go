//go:build !js

package file

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultFileStartSeekReadsFromOffset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "seek.txt")
	if err := os.WriteFile(path, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}

	f, err := Open(&UploadFileReq{Filepath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if err := f.StartSeek(3); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	n, err := io.ReadFull(f, buf)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(buf) || string(buf) != "3456" {
		t.Fatalf("unexpected bytes: n=%d buf=%q", n, string(buf))
	}
}
