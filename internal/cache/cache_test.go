package cache

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sha256Checksum(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func TestCachePutAndOpen(t *testing.T) {
	c := &Cache{Root: t.TempDir()}
	data := []byte("hello world")
	checksum := sha256Checksum(data)

	if err := c.Put(checksum, bytes.NewReader(data)); err != nil {
		t.Fatalf("Put() error = %v, want nil", err)
	}

	has, err := c.Has(checksum)
	if err != nil {
		t.Fatalf("Has() error = %v, want nil", err)
	}
	if !has {
		t.Fatal("Has() = false, want true after Put")
	}

	rc, err := c.Open(checksum)
	if err != nil {
		t.Fatalf("Open() error = %v, want nil", err)
	}
	defer rc.Close()

	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	if string(got) != string(data) {
		t.Errorf("content = %q, want %q", got, data)
	}
}

func TestCachePutChecksumMismatchRejected(t *testing.T) {
	root := t.TempDir()
	c := &Cache{Root: root}
	data := []byte("hello world")
	wrongChecksum := sha256Checksum([]byte("not the same data"))

	err := c.Put(wrongChecksum, bytes.NewReader(data))
	if err == nil {
		t.Fatal("Put() error = nil, want error for checksum mismatch")
	}

	has, err := c.Has(wrongChecksum)
	if err != nil {
		t.Fatalf("Has() error = %v, want nil", err)
	}
	if has {
		t.Error("Has() = true, want false — mismatched content must never be placed at its final path")
	}

	// No leftover temp files should remain in the cache directory.
	algoDir := filepath.Join(root, "sha256")
	entries, err := os.ReadDir(algoDir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("ReadDir() error = %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "tmp-") {
			t.Errorf("leftover temp file %q found after a failed Put", e.Name())
		}
	}
}

func TestCacheHasMissingChecksum(t *testing.T) {
	c := &Cache{Root: t.TempDir()}
	has, err := c.Has(sha256Checksum([]byte("never stored")))
	if err != nil {
		t.Fatalf("Has() error = %v, want nil", err)
	}
	if has {
		t.Error("Has() = true, want false for a checksum never Put")
	}
}

func TestCacheOpenMissingChecksum(t *testing.T) {
	c := &Cache{Root: t.TempDir()}
	_, err := c.Open(sha256Checksum([]byte("never stored")))
	if err == nil {
		t.Fatal("Open() error = nil, want error for a checksum never Put")
	}
}

func TestCacheRejectsUnsupportedAlgorithm(t *testing.T) {
	c := &Cache{Root: t.TempDir()}
	err := c.Put("md5:abcd1234", bytes.NewReader([]byte("data")))
	if err == nil {
		t.Fatal("Put() error = nil, want error for unsupported checksum algorithm")
	}
}

func TestCacheHasInvalidChecksumFormat(t *testing.T) {
	c := &Cache{Root: t.TempDir()}
	if _, err := c.Has("not-a-valid-checksum"); err == nil {
		t.Error("Has() error = nil, want error for a checksum with no \"algo:hex\" separator")
	}
	if _, err := c.Has("md5:abcd1234"); err == nil {
		t.Error("Has() error = nil, want error for an unsupported algorithm")
	}
}

func TestCacheOpenInvalidChecksumFormat(t *testing.T) {
	c := &Cache{Root: t.TempDir()}
	if _, err := c.Open("not-a-valid-checksum"); err == nil {
		t.Error("Open() error = nil, want error for a checksum with no \"algo:hex\" separator")
	}
}

func TestCacheDefaultRoot(t *testing.T) {
	c := &Cache{}
	root := c.root()
	if root == "" {
		t.Fatal("root() = \"\", want a non-empty default")
	}
	if !strings.Contains(root, "saola") {
		t.Errorf("root() = %q, want it to contain \"saola\"", root)
	}
}
