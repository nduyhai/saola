// Package installer orchestrates the full installation pipeline: read
// saola.yaml, resolve or read saola.lock, fetch missing artifacts, verify
// their checksums, atomically place them in a content-addressed cache, and
// report the outcome. It never extracts or executes an artifact's
// content — only its raw bundle bytes ever reach the cache.
package installer

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/saola-ai/saola/internal/cache"
	"github.com/saola-ai/saola/internal/lock"
	"github.com/saola-ai/saola/internal/manifest"
	"github.com/saola-ai/saola/internal/provider"
	"github.com/saola-ai/saola/internal/resolver"
)

// RunOptions configures Run.
type RunOptions struct {
	// ManifestPath is the saola.yaml to read.
	ManifestPath string
	// LockPath is the saola.lock to read if present, or to write after a
	// fresh resolution if not.
	LockPath string
	// Provider resolves and fetches artifacts.
	Provider provider.ArtifactProvider
	// Cache is the content-addressed local store fetched bundles are
	// placed in.
	Cache *cache.Cache
}

// ArtifactReport is the outcome of installing a single artifact.
type ArtifactReport struct {
	Package  string
	Version  string
	Checksum string
	// Source is "cache" if the artifact was already cached, or "fetched"
	// if it was just downloaded.
	Source string
	Err    error
}

// Report is the outcome of a full installation run.
type Report struct {
	// LockSource is "existing" if saola.lock was read as-is, or
	// "resolved" if it did not exist and was freshly generated.
	LockSource string
	Artifacts  []ArtifactReport
}

// Err joins every artifact's non-nil error, or returns nil if all
// artifacts installed successfully.
func (r *Report) Err() error {
	var errs []error
	for _, a := range r.Artifacts {
		if a.Err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", a.Package, a.Err))
		}
	}
	return errors.Join(errs...)
}

// Run executes the full installation pipeline. A single artifact's
// failure does not stop the others — every per-artifact outcome is
// reported in the returned Report, whose Err() joins all failures. Run
// itself returns a non-nil error only for a failure in reading/writing
// saola.yaml or saola.lock, or resolving the graph — not for individual
// artifact fetch/verify failures.
func Run(ctx context.Context, opts RunOptions) (*Report, error) {
	m, err := loadManifest(opts.ManifestPath)
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}

	l, lockSource, err := resolveOrReadLock(ctx, m, opts)
	if err != nil {
		return nil, err
	}

	report := &Report{LockSource: lockSource}
	for _, entry := range l.Artifacts {
		report.Artifacts = append(report.Artifacts, installArtifact(ctx, opts, entry))
	}
	return report, nil
}

func loadManifest(path string) (*manifest.Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	m, err := manifest.Parse(f)
	if err != nil {
		return nil, err
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return m, nil
}

// resolveOrReadLock reads saola.lock from opts.LockPath if it exists, or
// resolves the manifest's artifacts fresh and writes the result to
// opts.LockPath if it does not.
func resolveOrReadLock(ctx context.Context, m *manifest.Manifest, opts RunOptions) (*lock.Lock, string, error) {
	f, err := os.Open(opts.LockPath)
	if err == nil {
		defer f.Close()
		l, err := lock.Parse(f)
		if err != nil {
			return nil, "", fmt.Errorf("parse lock: %w", err)
		}
		return l, "existing", nil
	}
	if !os.IsNotExist(err) {
		return nil, "", fmt.Errorf("read lock: %w", err)
	}

	roots := make([]provider.Coordinates, 0, len(m.Artifacts))
	for _, a := range m.Artifacts {
		roots = append(roots, provider.Coordinates{Package: a.Package, Version: a.Version})
	}

	resolved, err := resolver.New(opts.Provider).Resolve(ctx, roots)
	if err != nil {
		return nil, "", fmt.Errorf("resolve dependency graph: %w", err)
	}

	l, err := lock.Generate(ctx, m, resolved, opts.Provider)
	if err != nil {
		return nil, "", fmt.Errorf("generate lock: %w", err)
	}

	data, err := l.Marshal()
	if err != nil {
		return nil, "", fmt.Errorf("marshal lock: %w", err)
	}
	if err := os.WriteFile(opts.LockPath, data, 0o644); err != nil {
		return nil, "", fmt.Errorf("write lock: %w", err)
	}

	return l, "resolved", nil
}

// installArtifact fetches (or reuses from cache) a single locked artifact.
func installArtifact(ctx context.Context, opts RunOptions, entry lock.Entry) ArtifactReport {
	report := ArtifactReport{Package: entry.Package, Version: entry.Version, Checksum: entry.ArchiveDigest}

	has, err := opts.Cache.Has(entry.ArchiveDigest)
	if err != nil {
		report.Err = fmt.Errorf("check cache: %w", err)
		return report
	}
	if has {
		report.Source = "cache"
		return report
	}

	resolved := provider.ResolvedVersion{Package: entry.Package, Version: entry.Version, Digest: entry.Commit}
	rc, err := opts.Provider.DownloadBundle(ctx, resolved)
	if err != nil {
		report.Err = fmt.Errorf("download: %w", err)
		return report
	}
	defer rc.Close()

	if err := opts.Cache.Put(entry.ArchiveDigest, rc); err != nil {
		report.Err = fmt.Errorf("cache: %w", err)
		return report
	}

	report.Source = "fetched"
	return report
}
