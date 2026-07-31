package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/saola-ai/saola/internal/archive"
	"github.com/saola-ai/saola/internal/install"
	"github.com/saola-ai/saola/internal/lock"
	"github.com/saola-ai/saola/internal/manifest"
	"github.com/saola-ai/saola/internal/provider"
	"github.com/saola-ai/saola/internal/treedigest"
)

func TestRunManifestValidateValidManifest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"manifest", "validate", "internal/manifest/testdata/valid.yaml"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "skill-go") {
		t.Errorf("stdout = %q, want it to mention skill-go", stdout.String())
	}
}

func TestRunManifestValidateInvalidManifest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"manifest", "validate", "internal/manifest/testdata/invalid.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "version") {
		t.Errorf("stderr = %q, want it to mention missing version", stderr.String())
	}
}

func TestRunManifestValidateMissingFile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"manifest", "validate", "does/not/exist.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunManifestValidateMissingPathArgDefaultsToSaolaYaml(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"manifest", "validate"}, &stdout, &stderr)

	// No ./saola.yaml exists in the test working directory, so this should
	// hit the file-not-found path (exit 1), proving the default kicked in
	// instead of a usage error (exit 2).
	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunManifestValidateTooManyArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"manifest", "validate", "a", "b"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func TestRunManifestValidateCatchesGraphConflict(t *testing.T) {
	path := writeTempManifest(t, graphConflictManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"manifest", "validate", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "duplicate declaration") {
		t.Errorf("stderr = %q, want it to mention duplicate declaration", stderr.String())
	}
}

func TestRunUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"bogus"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func TestRunNoArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(nil, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

// fakeFetcher serves canned tar.gz bodies (or errors) keyed by
// "owner/repo@ref", so CLI tests never touch the network.
type fakeFetcher struct {
	bodies map[string][]byte
	errs   map[string]error
}

func (f *fakeFetcher) Fetch(_ context.Context, owner, repo, ref string) (io.ReadCloser, error) {
	key := owner + "/" + repo + "@" + ref
	if err, ok := f.errs[key]; ok {
		return nil, err
	}
	body, ok := f.bodies[key]
	if !ok {
		return nil, fmt.Errorf("fakeFetcher: no body configured for %s", key)
	}
	return io.NopCloser(bytes.NewReader(body)), nil
}

func buildTarGz(t *testing.T, topDir string, files map[string]string) []byte {
	t.Helper()

	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)

	if err := tw.WriteHeader(&tar.Header{Name: topDir + "/", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
		t.Fatalf("WriteHeader(topDir): %v", err)
	}
	for name, body := range files {
		hdr := &tar.Header{Name: topDir + "/" + name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("WriteHeader(%q): %v", name, err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatalf("Write(%q): %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar Close: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip Close: %v", err)
	}
	return buf.Bytes()
}

// withFetcher overrides newFetcher/installBaseDir for the duration of a
// test and restores them afterward.
func withFetcher(t *testing.T, f install.Fetcher, baseDir string) {
	t.Helper()
	origFetcher, origBaseDir := newFetcher, installBaseDir
	newFetcher = func() install.Fetcher { return f }
	installBaseDir = baseDir
	t.Cleanup(func() {
		newFetcher = origFetcher
		installBaseDir = origBaseDir
	})
}

func TestRunInstallSuccess(t *testing.T) {
	fetcher := &fakeFetcher{bodies: map[string][]byte{
		"saola-ai/skill-go@v2.1.0": buildTarGz(t, "skill-go-2.1.0", map[string]string{"SKILL.md": "hello"}),
	}}
	withFetcher(t, fetcher, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "internal/install/testdata/install.yaml"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "skill-go") {
		t.Errorf("stdout = %q, want it to mention skill-go", stdout.String())
	}
}

func TestRunInstallPartialFailure(t *testing.T) {
	fetcher := &fakeFetcher{
		bodies: map[string][]byte{
			"saola-ai/skill-go@v2.1.0": buildTarGz(t, "skill-go-2.1.0", map[string]string{"SKILL.md": "hello"}),
		},
		errs: map[string]error{
			"saola-ai/skill-broken@v1.0.0": errors.New("tag not found"),
		},
	}
	withFetcher(t, fetcher, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "internal/install/testdata/install_two.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1; stdout = %s stderr = %s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "skill-broken") {
		t.Errorf("stderr = %q, want it to mention skill-broken", stderr.String())
	}
	if !strings.Contains(stdout.String(), "skill-go") {
		t.Errorf("stdout = %q, want it to still report skill-go", stdout.String())
	}
}

func TestRunInstallInvalidManifest(t *testing.T) {
	fetcher := &fakeFetcher{}
	withFetcher(t, fetcher, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "internal/manifest/testdata/invalid.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunInstallMissingFile(t *testing.T) {
	fetcher := &fakeFetcher{}
	withFetcher(t, fetcher, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "does/not/exist.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunInstallHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "--help"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
	if !strings.Contains(stdout.String(), "saola install") {
		t.Errorf("stdout = %q, want it to mention saola install", stdout.String())
	}
}

func TestRunInstallTooManyArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "a", "b"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func TestRunInstallDefaultsToSaolaYaml(t *testing.T) {
	fetcher := &fakeFetcher{}
	withFetcher(t, fetcher, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"install"}, &stdout, &stderr)

	// No ./saola.yaml exists in the test working directory, so this should
	// hit the file-not-found path (exit 1), proving the default kicked in
	// instead of a usage error (exit 2).
	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunUpdateInstallsAndPrunes(t *testing.T) {
	baseDir := t.TempDir()
	staleDir := filepath.Join(baseDir, "skills", "skill-dead")
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	fetcher := &fakeFetcher{bodies: map[string][]byte{
		"saola-ai/skill-go@v2.1.0": buildTarGz(t, "skill-go-2.1.0", map[string]string{"SKILL.md": "hello"}),
	}}
	withFetcher(t, fetcher, baseDir)

	var stdout, stderr bytes.Buffer
	code := run([]string{"update", "internal/install/testdata/install.yaml"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(baseDir, "skills", "skill-go")); err != nil {
		t.Errorf("skill-go should be installed: %v", err)
	}
	if _, err := os.Stat(staleDir); !os.IsNotExist(err) {
		t.Errorf("skill-dead should have been pruned, stat err = %v", err)
	}
}

func TestRunUpdateFailedInstallDoesNotPrune(t *testing.T) {
	baseDir := t.TempDir()
	staleDir := filepath.Join(baseDir, "skills", "skill-dead")
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	fetcher := &fakeFetcher{
		bodies: map[string][]byte{
			"saola-ai/skill-go@v2.1.0": buildTarGz(t, "skill-go-2.1.0", map[string]string{"SKILL.md": "hello"}),
		},
		errs: map[string]error{
			"saola-ai/skill-broken@v1.0.0": errors.New("tag not found"),
		},
	}
	withFetcher(t, fetcher, baseDir)

	var stdout, stderr bytes.Buffer
	code := run([]string{"update", "internal/install/testdata/install_two.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	if _, err := os.Stat(staleDir); err != nil {
		t.Errorf("skill-dead should NOT be pruned after a failed install, stat err = %v", err)
	}
}

func TestRunUpdateTooManyArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"update", "a", "b"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func TestRunUpdateInvalidManifest(t *testing.T) {
	fetcher := &fakeFetcher{}
	withFetcher(t, fetcher, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"update", "internal/manifest/testdata/invalid.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

const graphManifestYAML = `version: 2
artifacts:
  - name: skill-a
    type: skill
    package: github.com/x/a
    version: v1.0.0
    dependencies:
      - package: github.com/x/b
        version: v1.0.0
  - name: skill-b
    type: skill
    package: github.com/x/b
    version: v1.0.0
`

const graphConflictManifestYAML = `version: 2
artifacts:
  - name: skill-a
    type: skill
    package: github.com/x/a
    version: v1.0.0
    dependencies:
      - package: github.com/x/b
        version: v1.0.0
  - name: skill-b
    type: skill
    package: github.com/x/b
    version: v1.0.0
  - name: skill-b-copy
    type: skill
    package: github.com/x/b
    version: v1.0.0
`

func writeTempManifest(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "saola.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestRunGraphExplicitPathText(t *testing.T) {
	path := writeTempManifest(t, graphManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"graph", path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "github.com/x/a@v1.0.0") {
		t.Errorf("stdout = %q, want it to mention github.com/x/a@v1.0.0", stdout.String())
	}
	if !strings.Contains(stdout.String(), "-> github.com/x/b@v1.0.0") {
		t.Errorf("stdout = %q, want it to show a's dependency on b", stdout.String())
	}
}

func TestRunGraphJSONFormat(t *testing.T) {
	path := writeTempManifest(t, graphManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"graph", "--format", "json", path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"nodes"`) {
		t.Errorf("stdout = %q, want valid JSON containing \"nodes\"", stdout.String())
	}
}

func TestRunGraphUnknownFormat(t *testing.T) {
	path := writeTempManifest(t, graphManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"graph", "--format", "xml", path}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func TestRunGraphTooManyArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"graph", "a", "b"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func TestRunGraphMissingManifestDefaultsToSaolaYaml(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"graph"}, &stdout, &stderr)

	// No ./saola.yaml exists in the test working directory, so this should
	// hit the file-not-found path (exit 1), proving the default kicked in.
	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunGraphMalformedManifest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"graph", "internal/manifest/testdata/invalid.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunGraphValidationError(t *testing.T) {
	path := writeTempManifest(t, graphConflictManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"graph", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "duplicate declaration") {
		t.Errorf("stderr = %q, want it to mention duplicate declaration", stderr.String())
	}
}

func TestRunWhyFound(t *testing.T) {
	path := writeTempManifest(t, graphManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"why", "github.com/x/b", path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "declared directly") {
		t.Errorf("stdout = %q, want it to mention declared directly", stdout.String())
	}
	if !strings.Contains(stdout.String(), "github.com/x/a@v1.0.0 -> github.com/x/b@v1.0.0") {
		t.Errorf("stdout = %q, want it to show the path from a to b", stdout.String())
	}
}

func TestRunWhyUnknownPackage(t *testing.T) {
	path := writeTempManifest(t, graphManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"why", "github.com/x/missing", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunWhyTooManyArgs(t *testing.T) {
	path := writeTempManifest(t, graphManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"why", "github.com/x/a", path, "extra"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func TestRunWhyMissingPackageArg(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"why"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func TestRunWhyMalformedManifest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"why", "github.com/x/a", "internal/manifest/testdata/invalid.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunWhyMissingManifestDefaultsToSaolaYaml(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"why", "github.com/x/a"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

// withProvider overrides newProvider for the duration of a test and
// restores it afterward.
func withProvider(t *testing.T, p provider.ArtifactProvider) {
	t.Helper()
	orig := newProvider
	newProvider = func() provider.ArtifactProvider { return p }
	t.Cleanup(func() { newProvider = orig })
}

// countingProvider wraps an ArtifactProvider and counts ResolveVersion
// calls, so tests can assert that graph validation runs before any
// network-shaped call.
type countingProvider struct {
	provider.ArtifactProvider
	resolveCalls int
}

func (c *countingProvider) ResolveVersion(ctx context.Context, coords provider.Coordinates) (provider.ResolvedVersion, error) {
	c.resolveCalls++
	return c.ArtifactProvider.ResolveVersion(ctx, coords)
}

func graphFixtureProvider(t *testing.T) *provider.MemoryProvider {
	t.Helper()
	entries := map[provider.Coordinates]provider.MemoryEntry{
		{Package: "github.com/x/a", Version: "v1.0.0"}: {
			Resolved:   provider.ResolvedVersion{Package: "github.com/x/a", Version: "v1.0.0", Digest: "commit-a"},
			Manifest:   provider.ArtifactManifest{Name: "skill-a", Type: "skill", Version: "v1.0.0"},
			Bundle:     buildTarGz(t, "bundle", map[string]string{"f.txt": "a"}),
			Provenance: provider.Provenance{Provider: "memory", SourceURL: "memory://a", Digest: "commit-a"},
		},
		{Package: "github.com/x/b", Version: "v1.0.0"}: {
			Resolved:   provider.ResolvedVersion{Package: "github.com/x/b", Version: "v1.0.0", Digest: "commit-b"},
			Manifest:   provider.ArtifactManifest{Name: "skill-b", Type: "skill", Version: "v1.0.0"},
			Bundle:     buildTarGz(t, "bundle", map[string]string{"f.txt": "b"}),
			Provenance: provider.Provenance{Provider: "memory", SourceURL: "memory://b", Digest: "commit-b"},
		},
	}
	return provider.NewMemoryProvider(entries)
}

func TestRunLockWritesLockFile(t *testing.T) {
	path := writeTempManifest(t, graphManifestYAML)
	withProvider(t, graphFixtureProvider(t))

	var stdout, stderr bytes.Buffer
	code := run([]string{"lock", path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}

	lockPath := filepath.Join(filepath.Dir(path), "saola.lock")
	f, err := os.Open(lockPath)
	if err != nil {
		t.Fatalf("saola.lock was not written: %v", err)
	}
	defer f.Close()

	l, err := lock.Parse(f)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if len(l.Artifacts) != 2 {
		t.Fatalf("len(Artifacts) = %d, want 2", len(l.Artifacts))
	}
	if l.ManifestDigest == "" {
		t.Error("ManifestDigest is empty")
	}
}

func TestRunLockDoesNotOverwriteExistingLockOnFailure(t *testing.T) {
	path := writeTempManifest(t, graphManifestYAML)
	withProvider(t, provider.NewMemoryProvider(nil)) // no entries -> resolution fails

	lockPath := filepath.Join(filepath.Dir(path), "saola.lock")
	const sentinel = "version: 1\nmanifestDigest: sha256:sentinel\nartifacts: []\n"
	if err := os.WriteFile(lockPath, []byte(sentinel), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"lock", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	got, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != sentinel {
		t.Errorf("existing lock file was modified on failure: got %q, want unchanged %q", got, sentinel)
	}
}

func TestRunLockValidatesGraphBeforeResolving(t *testing.T) {
	path := writeTempManifest(t, graphConflictManifestYAML)
	cp := &countingProvider{ArtifactProvider: provider.NewMemoryProvider(nil)}
	withProvider(t, cp)

	var stdout, stderr bytes.Buffer
	code := run([]string{"lock", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "duplicate declaration") {
		t.Errorf("stderr = %q, want it to mention duplicate declaration", stderr.String())
	}
	if cp.resolveCalls != 0 {
		t.Errorf("resolveCalls = %d, want 0 — graph validation must run before any resolution", cp.resolveCalls)
	}
}

func TestRunLockMalformedManifest(t *testing.T) {
	withProvider(t, provider.NewMemoryProvider(nil))
	var stdout, stderr bytes.Buffer
	code := run([]string{"lock", "internal/manifest/testdata/invalid.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunLockMissingManifestDefaultsToSaolaYaml(t *testing.T) {
	withProvider(t, provider.NewMemoryProvider(nil))
	var stdout, stderr bytes.Buffer
	code := run([]string{"lock"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunLockHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"lock", "--help"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
	if !strings.Contains(stdout.String(), "saola lock") {
		t.Errorf("stdout = %q, want it to mention saola lock", stdout.String())
	}
}

func TestRunLockTooManyArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"lock", "a", "b"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

// verifyFixture writes a manifest, a matching installed artifact
// directory, and a saola.lock that exactly matches both, returning the
// manifest path and the base install directory to use.
func verifyFixture(t *testing.T) (manifestPath, baseDir string) {
	t.Helper()
	dir := t.TempDir()
	baseDir = filepath.Join(dir, "claude")
	manifestPath = filepath.Join(dir, "saola.yaml")

	const manifestYAML = `version: 2
artifacts:
  - name: skill-go
    type: skill
    package: github.com/x/skill-go
    version: v1.0.0
`
	if err := os.WriteFile(manifestPath, []byte(manifestYAML), 0o644); err != nil {
		t.Fatalf("WriteFile manifest: %v", err)
	}
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		{Name: "skill-go", Type: "skill", Package: "github.com/x/skill-go", Version: "v1.0.0"},
	}}
	a := m.Artifacts[0]

	installDir, err := install.TargetDir(baseDir, a)
	if err != nil {
		t.Fatalf("TargetDir: %v", err)
	}
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(installDir, "SKILL.md"), []byte("hello"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	contentDigest, err := treedigest.Hash(installDir)
	if err != nil {
		t.Fatalf("treedigest.Hash: %v", err)
	}
	manifestDigest, err := lock.ManifestDigest(m)
	if err != nil {
		t.Fatalf("ManifestDigest: %v", err)
	}

	l := &lock.Lock{
		Version:        lock.FormatVersion,
		ManifestDigest: manifestDigest,
		Artifacts: []lock.Entry{{
			Name: a.Name, Type: a.Type, Package: a.Package, Version: a.Version,
			Commit:        "0123456789abcdef0123456789abcdef01234567",
			ArchiveDigest: "sha256:" + strings.Repeat("0", 63) + "a",
			ContentDigest: contentDigest,
		}},
	}
	data, err := l.Marshal()
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	lockPath := filepath.Join(dir, "saola.lock")
	if err := os.WriteFile(lockPath, data, 0o644); err != nil {
		t.Fatalf("WriteFile lock: %v", err)
	}

	return manifestPath, baseDir
}

// withBaseDir overrides installBaseDir for the duration of a test and
// restores it afterward.
func withBaseDir(t *testing.T, baseDir string) {
	t.Helper()
	orig := installBaseDir
	installBaseDir = baseDir
	t.Cleanup(func() { installBaseDir = orig })
}

func TestRunVerifyOK(t *testing.T) {
	path, baseDir := verifyFixture(t)
	withBaseDir(t, baseDir)

	var stdout, stderr bytes.Buffer
	code := run([]string{"verify", path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "ok") {
		t.Errorf("stdout = %q, want it to mention ok", stdout.String())
	}
}

func TestRunVerifyDetectsMissingArtifact(t *testing.T) {
	path, baseDir := verifyFixture(t)
	withBaseDir(t, baseDir)

	installDir, err := install.TargetDir(baseDir, manifest.Artifact{Name: "skill-go", Type: "skill"})
	if err != nil {
		t.Fatalf("TargetDir: %v", err)
	}
	if err := os.RemoveAll(installDir); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"verify", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1; stdout=%s", code, stdout.String())
	}
	if !strings.Contains(stdout.String(), "missing") {
		t.Errorf("stdout = %q, want it to mention missing", stdout.String())
	}
}

func TestRunVerifyLockFileMissing(t *testing.T) {
	path, baseDir := verifyFixture(t)
	withBaseDir(t, baseDir)
	if err := os.Remove(filepath.Join(filepath.Dir(path), "saola.lock")); err != nil {
		t.Fatalf("Remove: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"verify", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunVerifyMalformedManifest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"verify", "internal/manifest/testdata/invalid.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunVerifyMissingManifestDefaultsToSaolaYaml(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"verify"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunVerifyHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"verify", "--help"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
	if !strings.Contains(stdout.String(), "saola verify") {
		t.Errorf("stdout = %q, want it to mention saola verify", stdout.String())
	}
}

func TestRunVerifyTooManyArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"verify", "a", "b"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

// lockInstallFixture writes a manifest and a saola.lock that exactly
// matches a real in-memory bundle, and returns a provider serving that
// bundle for the locked commit, so `saola install --frozen` (and the
// lock-aware non-frozen path) can be exercised without any network.
func lockInstallFixture(t *testing.T) (manifestPath string, p *provider.MemoryProvider) {
	t.Helper()
	dir := t.TempDir()
	manifestPath = filepath.Join(dir, "saola.yaml")

	const manifestYAML = `version: 2
artifacts:
  - name: skill-go
    type: skill
    package: github.com/x/skill-go
    version: v1.0.0
`
	if err := os.WriteFile(manifestPath, []byte(manifestYAML), 0o644); err != nil {
		t.Fatalf("WriteFile manifest: %v", err)
	}
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		{Name: "skill-go", Type: "skill", Package: "github.com/x/skill-go", Version: "v1.0.0"},
	}}

	bundle := buildTarGz(t, "bundle", map[string]string{"SKILL.md": "hello"})
	scratch := t.TempDir()
	if err := archive.ExtractTarGz(bytes.NewReader(bundle), scratch); err != nil {
		t.Fatalf("extract fixture bundle: %v", err)
	}
	contentDigest, err := treedigest.Hash(scratch)
	if err != nil {
		t.Fatalf("treedigest.Hash: %v", err)
	}
	manifestDigest, err := lock.ManifestDigest(m)
	if err != nil {
		t.Fatalf("ManifestDigest: %v", err)
	}

	const commit = "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
	l := &lock.Lock{
		Version:        lock.FormatVersion,
		ManifestDigest: manifestDigest,
		Artifacts: []lock.Entry{{
			Name: "skill-go", Type: "skill", Package: "github.com/x/skill-go", Version: "v1.0.0",
			Commit:        commit,
			ArchiveDigest: sha256HexOf(bundle),
			ContentDigest: contentDigest,
		}},
	}
	data, err := l.Marshal()
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "saola.lock"), data, 0o644); err != nil {
		t.Fatalf("WriteFile lock: %v", err)
	}

	entries := map[provider.Coordinates]provider.MemoryEntry{
		{Package: "github.com/x/skill-go", Version: "v1.0.0"}: {
			Resolved: provider.ResolvedVersion{Package: "github.com/x/skill-go", Version: "v1.0.0", Digest: commit},
			Bundle:   bundle,
		},
	}
	return manifestPath, provider.NewMemoryProvider(entries)
}

func sha256HexOf(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func TestRunInstallFrozenSuccess(t *testing.T) {
	path, p := lockInstallFixture(t)
	withProvider(t, p)
	baseDir := t.TempDir()
	withBaseDir(t, baseDir)

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "--frozen", path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	dir, err := install.TargetDir(baseDir, manifest.Artifact{Name: "skill-go", Type: "skill"})
	if err != nil {
		t.Fatalf("TargetDir: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != "hello" {
		t.Errorf("installed content = %q, want %q", got, "hello")
	}
}

func TestRunInstallFrozenRequiresLock(t *testing.T) {
	path, p := lockInstallFixture(t)
	if err := os.Remove(filepath.Join(filepath.Dir(path), "saola.lock")); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	withProvider(t, p)
	withBaseDir(t, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "--frozen", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "--frozen") {
		t.Errorf("stderr = %q, want it to mention --frozen", stderr.String())
	}
}

func TestRunInstallFrozenRejectsStaleLock(t *testing.T) {
	path, p := lockInstallFixture(t)
	lockPath := filepath.Join(filepath.Dir(path), "saola.lock")
	f, err := os.Open(lockPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	l, err := lock.Parse(f)
	f.Close()
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	l.ManifestDigest = "sha256:" + strings.Repeat("0", 64)
	data, err := l.Marshal()
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if err := os.WriteFile(lockPath, data, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	withProvider(t, p)
	withBaseDir(t, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "--frozen", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunInstallNonFrozenUsesValidLockWhenPresent(t *testing.T) {
	path, p := lockInstallFixture(t)
	withProvider(t, p)
	baseDir := t.TempDir()
	withBaseDir(t, baseDir)
	// A fetcher that always fails proves the tag-based fallback path was
	// never used — the lock-driven path must have installed instead.
	withFetcher(t, &fakeFetcher{}, baseDir)

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	dir, err := install.TargetDir(baseDir, manifest.Artifact{Name: "skill-go", Type: "skill"})
	if err != nil {
		t.Fatalf("TargetDir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
		t.Errorf("installed via lock path: %v", err)
	}
}

func TestRunInstallFallsBackWithNoteWhenLockMissing(t *testing.T) {
	fetcher := &fakeFetcher{bodies: map[string][]byte{
		"saola-ai/skill-go@v2.1.0": buildTarGz(t, "skill-go-2.1.0", map[string]string{"SKILL.md": "hello"}),
	}}
	withFetcher(t, fetcher, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "internal/install/testdata/install.yaml"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "saola lock") {
		t.Errorf("stdout = %q, want an actionable recommendation to run saola lock", stdout.String())
	}
}
