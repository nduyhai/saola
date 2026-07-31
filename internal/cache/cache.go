// Package cache implements a content-addressed local store for downloaded
// artifact bundles, keyed by their checksum (as recorded in a saola.lock
// Entry) rather than by name or version. Identical content is stored once;
// verification happens as an inseparable part of writing an entry, not as
// a separate step — a mismatched write is never visible at its final path.
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Cache is a content-addressed local artifact store.
type Cache struct {
	// Root is the cache's root directory. If empty, a default under the
	// user's cache directory is used.
	Root string
}

func (c *Cache) root() string {
	if c.Root != "" {
		return c.Root
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "saola")
}

// splitChecksum parses a "algo:hex" checksum string, as produced by
// internal/lock's Generate.
func splitChecksum(checksum string) (algo, hexDigest string, err error) {
	parts := strings.SplitN(checksum, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("invalid checksum %q, want \"algo:hex\"", checksum)
	}
	return parts[0], parts[1], nil
}

func (c *Cache) path(checksum string) (string, error) {
	algo, hexDigest, err := splitChecksum(checksum)
	if err != nil {
		return "", err
	}
	if algo != "sha256" {
		return "", fmt.Errorf("unsupported checksum algorithm %q", algo)
	}
	return filepath.Join(c.root(), algo, hexDigest), nil
}

// Has reports whether checksum is already cached.
func (c *Cache) Has(checksum string) (bool, error) {
	path, err := c.path(checksum)
	if err != nil {
		return false, err
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// Open returns a reader for the cached content of checksum. The caller
// must close it.
func (c *Cache) Open(checksum string) (io.ReadCloser, error) {
	path, err := c.path(checksum)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open cache entry %s: %w", checksum, err)
	}
	return f, nil
}

// Put atomically stores data under checksum. It streams data through both
// a temp file (in the same directory as the final path) and a SHA-256
// hash simultaneously, and only renames the temp file into its final
// content-addressed path if the computed hash matches checksum. A crash or
// error mid-write can never leave a corrupt or mismatched entry visible at
// the final path — the temp file is removed instead.
func (c *Cache) Put(checksum string, data io.Reader) error {
	algo, wantHex, err := splitChecksum(checksum)
	if err != nil {
		return err
	}
	if algo != "sha256" {
		return fmt.Errorf("unsupported checksum algorithm %q", algo)
	}

	dir := filepath.Join(c.root(), algo)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create cache dir: %w", err)
	}

	tmp, err := os.CreateTemp(dir, "tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) // no-op once the rename below succeeds

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), data); err != nil {
		tmp.Close()
		return fmt.Errorf("write cache entry: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write cache entry: %w", err)
	}

	gotHex := hex.EncodeToString(h.Sum(nil))
	if gotHex != wantHex {
		return fmt.Errorf("checksum mismatch: want sha256:%s, got sha256:%s", wantHex, gotHex)
	}

	finalPath := filepath.Join(dir, wantHex)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return fmt.Errorf("place cache entry: %w", err)
	}
	return nil
}
