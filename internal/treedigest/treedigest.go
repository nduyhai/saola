// Package treedigest computes a deterministic content digest for a
// directory tree, independent of filesystem iteration order, timestamps,
// or permissions.
package treedigest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// fileHash pairs a normalized relative path with its content's SHA-256 hex
// digest.
type fileHash struct {
	relPath string
	hexSum  string
}

// Hash computes a deterministic digest of every regular file under root,
// keyed by its content and its path relative to root (normalized to
// forward slashes regardless of OS). Entries are sorted by relative path
// before the final digest is computed, so two trees with identical file
// paths and content always produce the same digest regardless of
// filesystem iteration or creation order.
//
// Empty directories do not affect the digest — only regular files
// contribute. A symlink anywhere in the tree is rejected outright, since a
// symlink's target is filesystem-specific and unsafe to represent in a
// portable digest.
func Hash(root string) (string, error) {
	var files []fileHash

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to hash symlink %q", path)
		}
		if d.IsDir() {
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("relative path for %q: %w", path, err)
		}
		rel = filepath.ToSlash(rel)

		hexSum, err := hashFile(path)
		if err != nil {
			return err
		}

		files = append(files, fileHash{relPath: rel, hexSum: hexSum})
		return nil
	})
	if err != nil {
		return "", err
	}

	sort.Slice(files, func(i, j int) bool { return files[i].relPath < files[j].relPath })

	var b strings.Builder
	for _, f := range files {
		b.WriteString(f.hexSum)
		b.WriteString("  ")
		b.WriteString(f.relPath)
		b.WriteString("\n")
	}

	sum := sha256.Sum256([]byte(b.String()))
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open %q: %w", path, err)
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("read %q: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
