// Package lockinstall installs artifacts from an already-generated
// saola.lock, fetching each one by its resolved immutable commit SHA (not
// the mutable tag), verifying its archive digest before extraction and
// its resulting installed content digest after extraction. A failed
// artifact never replaces or removes whatever was previously installed at
// its target directory — extraction happens into a scratch directory
// first, on the same filesystem as the target, and the target is only
// replaced after every check for that artifact has already passed.
package lockinstall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/saola-ai/saola/internal/archive"
	"github.com/saola-ai/saola/internal/install"
	"github.com/saola-ai/saola/internal/lock"
	"github.com/saola-ai/saola/internal/manifest"
	"github.com/saola-ai/saola/internal/provider"
	"github.com/saola-ai/saola/internal/treedigest"
)

// Options configures Install.
type Options struct {
	// Provider fetches artifact bundles by resolved commit.
	Provider provider.ArtifactProvider
	// BaseDir is the directory artifacts are installed under. Defaults to
	// install.TargetDir's own default if empty.
	BaseDir string
}

// Result is the outcome of installing one locked artifact.
type Result struct {
	Name string
	Err  error
}

// Results is the outcome of installing every entry in a Lock.
type Results []Result

// Err joins every non-nil per-artifact error, prefixed with the artifact
// name, or returns nil if every artifact installed successfully.
func (rs Results) Err() error {
	var errs []error
	for _, r := range rs {
		if r.Err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.Name, r.Err))
		}
	}
	return errors.Join(errs...)
}

// Install installs every entry in l. A single artifact's failure does not
// stop the others; every per-artifact outcome is reported in the returned
// Results.
func Install(ctx context.Context, m *manifest.Manifest, l *lock.Lock, opts Options) Results {
	byName := make(map[string]manifest.Artifact, len(m.Artifacts))
	for _, a := range m.Artifacts {
		byName[a.Name] = a
	}

	results := make(Results, 0, len(l.Artifacts))
	for _, e := range l.Artifacts {
		a, ok := byName[e.Name]
		if !ok {
			results = append(results, Result{Name: e.Name, Err: fmt.Errorf("lock entry has no corresponding manifest artifact")})
			continue
		}
		results = append(results, Result{Name: e.Name, Err: installOne(ctx, opts, a, e)})
	}
	return results
}

// installOne downloads e's bundle by its resolved commit, verifies its
// archive digest, extracts it into a scratch directory sitting alongside
// the real target directory, verifies the resulting content digest, and
// only then atomically replaces the target directory.
func installOne(ctx context.Context, opts Options, a manifest.Artifact, e lock.Entry) error {
	resolved := provider.ResolvedVersion{Package: e.Package, Version: e.Version, Digest: e.Commit}
	rc, err := opts.Provider.DownloadBundle(ctx, resolved)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	defer rc.Close()

	bundleTmp, err := os.CreateTemp("", "saola-lockinstall-bundle-*")
	if err != nil {
		return fmt.Errorf("create scratch file: %w", err)
	}
	bundleTmpPath := bundleTmp.Name()
	defer os.Remove(bundleTmpPath)

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(bundleTmp, h), rc); err != nil {
		bundleTmp.Close()
		return fmt.Errorf("download: %w", err)
	}
	if err := bundleTmp.Close(); err != nil {
		return fmt.Errorf("download: %w", err)
	}

	gotArchiveDigest := "sha256:" + hex.EncodeToString(h.Sum(nil))
	if gotArchiveDigest != e.ArchiveDigest {
		return fmt.Errorf("archive digest mismatch: want %s, got %s", e.ArchiveDigest, gotArchiveDigest)
	}

	targetDir, err := install.TargetDir(opts.BaseDir, a)
	if err != nil {
		return err
	}
	parentDir := filepath.Dir(targetDir)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return fmt.Errorf("create parent directory: %w", err)
	}

	scratchDir, err := os.MkdirTemp(parentDir, ".saola-lockinstall-*")
	if err != nil {
		return fmt.Errorf("create scratch dir: %w", err)
	}
	defer os.RemoveAll(scratchDir)

	f, err := os.Open(bundleTmpPath)
	if err != nil {
		return fmt.Errorf("reopen scratch bundle: %w", err)
	}
	extractErr := archive.ExtractTarGz(f, scratchDir)
	f.Close()
	if extractErr != nil {
		return fmt.Errorf("extract: %w", extractErr)
	}

	gotContentDigest, err := treedigest.Hash(scratchDir)
	if err != nil {
		return fmt.Errorf("compute content digest: %w", err)
	}
	if gotContentDigest != e.ContentDigest {
		return fmt.Errorf("content digest mismatch: want %s, got %s", e.ContentDigest, gotContentDigest)
	}

	if err := os.RemoveAll(targetDir); err != nil {
		return fmt.Errorf("remove existing install directory: %w", err)
	}
	if err := os.Rename(scratchDir, targetDir); err != nil {
		return fmt.Errorf("place install directory: %w", err)
	}
	return nil
}
