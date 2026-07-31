// Package archive extracts gzip-compressed tarballs, stripping the single
// wrapping top-level directory that GitHub's codeload tarballs always have.
package archive

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ExtractTarGz extracts a gzip-compressed tar stream into destDir, stripping
// the archive's single top-level directory component (e.g. GitHub tarballs
// wrap everything in "{repo}-{tag}/"). destDir is created if it does not
// already exist.
//
// Symlink and hardlink entries are rejected, and any entry that would
// resolve outside destDir is rejected, to guard against zip-slip style
// path traversal from a malicious or misconfigured upstream archive.
func ExtractTarGz(r io.Reader, destDir string) error {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return fmt.Errorf("extract: create dest dir: %w", err)
	}

	gr, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("extract: read gzip stream: %w", err)
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("extract: read tar entry: %w", err)
		}

		rel, skip := stripTopLevel(hdr.Name)
		if skip {
			continue
		}

		target, err := safeJoin(destDir, rel)
		if err != nil {
			return fmt.Errorf("extract %q: %w", hdr.Name, err)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("extract %q: %w", hdr.Name, err)
			}
		case tar.TypeReg:
			if err := extractFile(tr, target, hdr); err != nil {
				return fmt.Errorf("extract %q: %w", hdr.Name, err)
			}
		case tar.TypeSymlink, tar.TypeLink:
			return fmt.Errorf("extract %q: link entries are not supported", hdr.Name)
		default:
			// Ignore anything else (char/block devices, fifos, etc.) —
			// artifacts have no legitimate use for them.
		}
	}
}

// stripTopLevel removes the first path segment from name. skip is true when
// name has no remaining path after stripping (i.e. it was the wrapping
// top-level directory entry itself, which the caller should not recreate).
func stripTopLevel(name string) (rel string, skip bool) {
	name = strings.TrimPrefix(name, "./")
	parts := strings.SplitN(name, "/", 2)
	if len(parts) < 2 || parts[1] == "" {
		return "", true
	}
	return parts[1], false
}

// safeJoin joins destDir and rel, returning an error if the resulting path
// would escape destDir.
func safeJoin(destDir, rel string) (string, error) {
	target := filepath.Join(destDir, rel)
	cleanDest := filepath.Clean(destDir)
	if target != cleanDest && !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
		return "", fmt.Errorf("path escapes destination directory")
	}
	return target, nil
}

func extractFile(r io.Reader, target string, hdr *tar.Header) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}

	mode := os.FileMode(hdr.Mode) & 0o777
	if mode == 0 {
		mode = 0o644
	}

	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer f.Close()

	if _, err := io.Copy(f, r); err != nil {
		return err
	}
	return nil
}
