package installer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/nduyhai/saola/internal/cache"
	"github.com/nduyhai/saola/internal/lock"
	"github.com/nduyhai/saola/internal/provider"
	"github.com/nduyhai/saola/internal/resolver"
)

func coord(pkg, version string) provider.Coordinates {
	return provider.Coordinates{Package: pkg, Version: version}
}

func memEntry(pkg, version, bundle string) provider.MemoryEntry {
	digest := "sha1:" + version
	return provider.MemoryEntry{
		Resolved: provider.ResolvedVersion{Package: pkg, Version: version, Digest: digest},
		Manifest: provider.ArtifactManifest{Name: pkg, Type: "skill", Version: version},
		Bundle:   []byte(bundle),
		Provenance: provider.Provenance{
			Provider:  "memory",
			SourceURL: "memory://" + pkg,
			Digest:    digest,
		},
	}
}

func sha256Checksum(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}

const singleArtifactManifest = `version: 2
artifacts:
  - name: skill-go
    type: skill
    package: github.com/saola-ai/skill-go
    version: v1.0.0
`

const twoArtifactManifest = `version: 2
artifacts:
  - name: skill-go
    type: skill
    package: github.com/saola-ai/skill-go
    version: v1.0.0
  - name: skill-broken
    type: skill
    package: github.com/saola-ai/skill-broken
    version: v1.0.0
`

// trackingProvider wraps a MemoryProvider and counts calls to
// ResolveVersion/FetchManifest/DownloadBundle, so tests can assert that
// reading an existing lock skips resolution entirely, and that a cache hit
// skips downloading entirely.
type trackingProvider struct {
	*provider.MemoryProvider
	resolveCalls       int
	fetchManifestCalls int
	downloadCalls      int
}

func (t *trackingProvider) ResolveVersion(ctx context.Context, coords provider.Coordinates) (provider.ResolvedVersion, error) {
	t.resolveCalls++
	return t.MemoryProvider.ResolveVersion(ctx, coords)
}

func (t *trackingProvider) FetchManifest(ctx context.Context, resolved provider.ResolvedVersion) (provider.ArtifactManifest, error) {
	t.fetchManifestCalls++
	return t.MemoryProvider.FetchManifest(ctx, resolved)
}

func (t *trackingProvider) DownloadBundle(ctx context.Context, resolved provider.ResolvedVersion) (io.ReadCloser, error) {
	t.downloadCalls++
	return t.MemoryProvider.DownloadBundle(ctx, resolved)
}

// selectiveBrokenProvider fails DownloadBundle for exactly one package,
// delegating everything else to the wrapped MemoryProvider.
type selectiveBrokenProvider struct {
	*provider.MemoryProvider
	brokenPackage string
}

func (p *selectiveBrokenProvider) DownloadBundle(ctx context.Context, resolved provider.ResolvedVersion) (io.ReadCloser, error) {
	if resolved.Package == p.brokenPackage {
		return nil, errors.New("simulated download failure")
	}
	return p.MemoryProvider.DownloadBundle(ctx, resolved)
}

func TestRunFreshResolveAndWritesLock(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "saola.yaml")
	lockPath := filepath.Join(dir, "saola.lock")
	writeFile(t, manifestPath, singleArtifactManifest)

	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("github.com/saola-ai/skill-go", "v1.0.0"): memEntry("github.com/saola-ai/skill-go", "v1.0.0", "bundle-a"),
	}
	p := provider.NewMemoryProvider(entries)
	c := &cache.Cache{Root: t.TempDir()}

	report, err := Run(context.Background(), RunOptions{ManifestPath: manifestPath, LockPath: lockPath, Provider: p, Cache: c})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if err := report.Err(); err != nil {
		t.Fatalf("report.Err() = %v, want nil", err)
	}
	if report.LockSource != "resolved" {
		t.Errorf("LockSource = %q, want %q", report.LockSource, "resolved")
	}
	if len(report.Artifacts) != 1 {
		t.Fatalf("len(Artifacts) = %d, want 1", len(report.Artifacts))
	}
	if report.Artifacts[0].Source != "fetched" {
		t.Errorf("Artifacts[0].Source = %q, want %q", report.Artifacts[0].Source, "fetched")
	}

	if _, err := os.Stat(lockPath); err != nil {
		t.Errorf("saola.lock was not written: %v", err)
	}

	checksum := sha256Checksum([]byte("bundle-a"))
	has, err := c.Has(checksum)
	if err != nil {
		t.Fatalf("Has() error = %v", err)
	}
	if !has {
		t.Error("Has() = false, want the fetched artifact to be cached")
	}

	// The cache stores the exact bundle bytes — no extraction happened.
	// ("bundle-a" isn't valid gzip; if Run had tried to extract it, this
	// would already have failed above with a gzip-format error.)
	rc, err := c.Open(checksum)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer rc.Close()
	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	if string(got) != "bundle-a" {
		t.Errorf("cached content = %q, want %q", got, "bundle-a")
	}
}

func TestRunReadsExistingLockWithoutResolving(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "saola.yaml")
	lockPath := filepath.Join(dir, "saola.lock")
	writeFile(t, manifestPath, singleArtifactManifest)

	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("github.com/saola-ai/skill-go", "v1.0.0"): memEntry("github.com/saola-ai/skill-go", "v1.0.0", "bundle-a"),
	}
	basep := provider.NewMemoryProvider(entries)

	// Pre-generate and write the lock using the plain provider.
	resolved, err := resolver.New(basep).Resolve(context.Background(), []provider.Coordinates{coord("github.com/saola-ai/skill-go", "v1.0.0")})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	l, err := lock.Generate(context.Background(), resolved, basep)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	data, err := l.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	writeFile(t, lockPath, string(data))

	tp := &trackingProvider{MemoryProvider: basep}
	c := &cache.Cache{Root: t.TempDir()}

	report, err := Run(context.Background(), RunOptions{ManifestPath: manifestPath, LockPath: lockPath, Provider: tp, Cache: c})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if report.LockSource != "existing" {
		t.Errorf("LockSource = %q, want %q", report.LockSource, "existing")
	}
	if tp.resolveCalls != 0 || tp.fetchManifestCalls != 0 {
		t.Errorf("resolveCalls=%d fetchManifestCalls=%d, want 0/0 — an existing lock must not trigger resolution", tp.resolveCalls, tp.fetchManifestCalls)
	}
	if tp.downloadCalls != 1 {
		t.Errorf("downloadCalls = %d, want 1", tp.downloadCalls)
	}
}

func TestRunSkipsCachedArtifacts(t *testing.T) {
	// A cache hit only avoids a download in the *fetch* step. When there is
	// no existing lock, lock.Generate itself must download each bundle
	// once to compute its checksum, regardless of cache state — so this
	// scenario requires a pre-existing lock (matching
	// TestRunReadsExistingLockWithoutResolving) to actually exercise the
	// cache-skip path with zero downloads.
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "saola.yaml")
	lockPath := filepath.Join(dir, "saola.lock")
	writeFile(t, manifestPath, singleArtifactManifest)

	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("github.com/saola-ai/skill-go", "v1.0.0"): memEntry("github.com/saola-ai/skill-go", "v1.0.0", "bundle-a"),
	}
	basep := provider.NewMemoryProvider(entries)

	resolved, err := resolver.New(basep).Resolve(context.Background(), []provider.Coordinates{coord("github.com/saola-ai/skill-go", "v1.0.0")})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	l, err := lock.Generate(context.Background(), resolved, basep)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	data, err := l.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	writeFile(t, lockPath, string(data))

	tp := &trackingProvider{MemoryProvider: basep}
	c := &cache.Cache{Root: t.TempDir()}

	// Pre-populate the cache with the exact bytes the artifact would
	// otherwise be fetched as.
	checksum := sha256Checksum([]byte("bundle-a"))
	if err := c.Put(checksum, bytes.NewReader([]byte("bundle-a"))); err != nil {
		t.Fatalf("cache setup Put() error = %v", err)
	}

	report, err := Run(context.Background(), RunOptions{ManifestPath: manifestPath, LockPath: lockPath, Provider: tp, Cache: c})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if tp.downloadCalls != 0 {
		t.Errorf("downloadCalls = %d, want 0 — the artifact was already cached and the lock already existed", tp.downloadCalls)
	}
	if len(report.Artifacts) != 1 || report.Artifacts[0].Source != "cache" {
		t.Errorf("Artifacts = %+v, want one entry with Source=cache", report.Artifacts)
	}
}

func TestRunContinuesPastFailureAndReportsError(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "saola.yaml")
	lockPath := filepath.Join(dir, "saola.lock")
	writeFile(t, manifestPath, twoArtifactManifest)

	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("github.com/saola-ai/skill-go", "v1.0.0"):     memEntry("github.com/saola-ai/skill-go", "v1.0.0", "bundle-a"),
		coord("github.com/saola-ai/skill-broken", "v1.0.0"): memEntry("github.com/saola-ai/skill-broken", "v1.0.0", "bundle-b"),
	}
	basep := provider.NewMemoryProvider(entries)

	resolved, err := resolver.New(basep).Resolve(context.Background(), []provider.Coordinates{
		coord("github.com/saola-ai/skill-go", "v1.0.0"),
		coord("github.com/saola-ai/skill-broken", "v1.0.0"),
	})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	l, err := lock.Generate(context.Background(), resolved, basep)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	data, err := l.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	writeFile(t, lockPath, string(data))

	brokenP := &selectiveBrokenProvider{MemoryProvider: basep, brokenPackage: "github.com/saola-ai/skill-broken"}
	c := &cache.Cache{Root: t.TempDir()}

	report, err := Run(context.Background(), RunOptions{ManifestPath: manifestPath, LockPath: lockPath, Provider: brokenP, Cache: c})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil (per-artifact failures are reported, not fatal)", err)
	}
	if report.Err() == nil {
		t.Fatal("report.Err() = nil, want a non-nil aggregated error")
	}
	if len(report.Artifacts) != 2 {
		t.Fatalf("len(Artifacts) = %d, want 2", len(report.Artifacts))
	}

	var okArtifact, failedArtifact *ArtifactReport
	for i := range report.Artifacts {
		a := &report.Artifacts[i]
		if a.Package == "github.com/saola-ai/skill-go" {
			okArtifact = a
		}
		if a.Package == "github.com/saola-ai/skill-broken" {
			failedArtifact = a
		}
	}
	if okArtifact == nil || okArtifact.Err != nil {
		t.Errorf("okArtifact = %+v, want a successful entry for skill-go", okArtifact)
	}
	if failedArtifact == nil || failedArtifact.Err == nil {
		t.Errorf("failedArtifact = %+v, want a failed entry for skill-broken", failedArtifact)
	}
}

func TestRunMissingManifestFile(t *testing.T) {
	dir := t.TempDir()
	_, err := Run(context.Background(), RunOptions{
		ManifestPath: filepath.Join(dir, "does-not-exist.yaml"),
		LockPath:     filepath.Join(dir, "saola.lock"),
		Provider:     provider.NewMemoryProvider(nil),
		Cache:        &cache.Cache{Root: t.TempDir()},
	})
	if err == nil {
		t.Fatal("Run() error = nil, want error for a missing manifest file")
	}
}

func TestRunInvalidManifest(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "saola.yaml")
	// version 1 is no longer a supported schema version.
	writeFile(t, manifestPath, "version: 1\nartifacts: []\n")

	_, err := Run(context.Background(), RunOptions{
		ManifestPath: manifestPath,
		LockPath:     filepath.Join(dir, "saola.lock"),
		Provider:     provider.NewMemoryProvider(nil),
		Cache:        &cache.Cache{Root: t.TempDir()},
	})
	if err == nil {
		t.Fatal("Run() error = nil, want error for an invalid manifest")
	}
}

func TestRunMalformedExistingLock(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "saola.yaml")
	lockPath := filepath.Join(dir, "saola.lock")
	writeFile(t, manifestPath, singleArtifactManifest)
	writeFile(t, lockPath, "artifacts: [this is not: valid: yaml")

	_, err := Run(context.Background(), RunOptions{
		ManifestPath: manifestPath,
		LockPath:     lockPath,
		Provider:     provider.NewMemoryProvider(nil),
		Cache:        &cache.Cache{Root: t.TempDir()},
	})
	if err == nil {
		t.Fatal("Run() error = nil, want error for a malformed existing lock file")
	}
}

func TestRunResolveFailurePropagates(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "saola.yaml")
	writeFile(t, manifestPath, singleArtifactManifest)

	// No matching entry configured in the fake provider, so resolution
	// itself fails before any lock can be produced.
	p := provider.NewMemoryProvider(nil)

	_, err := Run(context.Background(), RunOptions{
		ManifestPath: manifestPath,
		LockPath:     filepath.Join(dir, "saola.lock"),
		Provider:     p,
		Cache:        &cache.Cache{Root: t.TempDir()},
	})
	if err == nil {
		t.Fatal("Run() error = nil, want error when resolution fails")
	}
}
