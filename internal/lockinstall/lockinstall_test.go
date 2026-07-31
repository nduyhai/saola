package lockinstall

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/saola-ai/saola/internal/archive"
	"github.com/saola-ai/saola/internal/install"
	"github.com/saola-ai/saola/internal/lock"
	"github.com/saola-ai/saola/internal/manifest"
	"github.com/saola-ai/saola/internal/provider"
	"github.com/saola-ai/saola/internal/treedigest"
)

func buildTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, body := range files {
		hdr := &tar.Header{Name: "bundle/" + name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("WriteHeader: %v", err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatalf("Write: %v", err)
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

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func contentDigestOfBundle(t *testing.T, bundle []byte) string {
	t.Helper()
	dir := t.TempDir()
	if err := archive.ExtractTarGz(bytes.NewReader(bundle), dir); err != nil {
		t.Fatalf("extract fixture bundle: %v", err)
	}
	d, err := treedigest.Hash(dir)
	if err != nil {
		t.Fatalf("treedigest.Hash: %v", err)
	}
	return d
}

// fakeProvider serves a canned bundle for every DownloadBundle call and
// records every ResolvedVersion.Digest it was asked to download — so
// tests can assert the immutable commit was used, not the mutable tag.
type fakeProvider struct {
	provider.ArtifactProvider
	bundle          []byte
	downloadDigests []string
}

func (p *fakeProvider) DownloadBundle(_ context.Context, resolved provider.ResolvedVersion) (io.ReadCloser, error) {
	p.downloadDigests = append(p.downloadDigests, resolved.Digest)
	return io.NopCloser(bytes.NewReader(p.bundle)), nil
}

func newFakeProvider(bundle []byte, _ string) *fakeProvider {
	return &fakeProvider{bundle: bundle}
}

// multiFakeProvider serves the same canned bundle regardless of which
// coordinate is requested, for tests with more than one artifact.
type multiFakeProvider struct {
	provider.ArtifactProvider
	bundle []byte
}

func (p *multiFakeProvider) DownloadBundle(context.Context, provider.ResolvedVersion) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(p.bundle)), nil
}

func newMultiFakeProvider(bundle []byte) *multiFakeProvider {
	return &multiFakeProvider{bundle: bundle}
}

func TestInstallValidLockInstall(t *testing.T) {
	m, l, bundle := oneArtifactFixture(t)
	p := newFakeProvider(bundle, l.Artifacts[0].Commit)
	baseDir := t.TempDir()

	results := Install(context.Background(), m, l, Options{Provider: p, BaseDir: baseDir})
	if err := results.Err(); err != nil {
		t.Fatalf("Install() error = %v, want nil", err)
	}
	if len(p.downloadDigests) != 1 || p.downloadDigests[0] != l.Artifacts[0].Commit {
		t.Errorf("downloadDigests = %v, want [%q] (the resolved commit, not the tag)", p.downloadDigests, l.Artifacts[0].Commit)
	}

	dir, err := install.TargetDir(baseDir, m.Artifacts[0])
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

func TestInstallArchiveDigestMismatch(t *testing.T) {
	m, l, bundle := oneArtifactFixture(t)
	l.Artifacts[0].ArchiveDigest = "sha256:0000000000000000000000000000000000000000000000000000000000ff"
	p := newFakeProvider(bundle, l.Artifacts[0].Commit)
	baseDir := t.TempDir()

	results := Install(context.Background(), m, l, Options{Provider: p, BaseDir: baseDir})
	if err := results.Err(); err == nil {
		t.Fatal("Install() error = nil, want archive digest mismatch error")
	}
}

func TestInstallContentDigestMismatch(t *testing.T) {
	m, l, bundle := oneArtifactFixture(t)
	l.Artifacts[0].ContentDigest = "sha256:0000000000000000000000000000000000000000000000000000000000ff"
	p := newFakeProvider(bundle, l.Artifacts[0].Commit)
	baseDir := t.TempDir()

	results := Install(context.Background(), m, l, Options{Provider: p, BaseDir: baseDir})
	if err := results.Err(); err == nil {
		t.Fatal("Install() error = nil, want content digest mismatch error")
	}
}

func TestInstallDoesNotReplaceExistingDirectoryOnFailure(t *testing.T) {
	m, l, bundle := oneArtifactFixture(t)
	l.Artifacts[0].ContentDigest = "sha256:0000000000000000000000000000000000000000000000000000000000ff" // force failure
	p := newFakeProvider(bundle, l.Artifacts[0].Commit)
	baseDir := t.TempDir()

	dir, err := install.TargetDir(baseDir, m.Artifacts[0])
	if err != nil {
		t.Fatalf("TargetDir: %v", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SENTINEL.md"), []byte("do-not-touch"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	results := Install(context.Background(), m, l, Options{Provider: p, BaseDir: baseDir})
	if results.Err() == nil {
		t.Fatal("Install() error = nil, want an error")
	}

	got, err := os.ReadFile(filepath.Join(dir, "SENTINEL.md"))
	if err != nil {
		t.Fatalf("sentinel file was removed on failure: %v", err)
	}
	if string(got) != "do-not-touch" {
		t.Errorf("sentinel content = %q, want unchanged", got)
	}
}

func TestInstallLockEntryWithNoManifestArtifact(t *testing.T) {
	m, l, bundle := oneArtifactFixture(t)
	l.Artifacts[0].Name = "ghost" // no manifest artifact named "ghost"
	p := newFakeProvider(bundle, l.Artifacts[0].Commit)

	results := Install(context.Background(), m, l, Options{Provider: p, BaseDir: t.TempDir()})
	if results.Err() == nil {
		t.Fatal("Install() error = nil, want error for a lock entry with no manifest artifact")
	}
}

func TestInstallContinuesPastOneFailure(t *testing.T) {
	m, l, bundle := twoArtifactFixture(t)
	l.Artifacts[1].ArchiveDigest = "sha256:0000000000000000000000000000000000000000000000000000000000ff" // second fails
	p := newMultiFakeProvider(bundle)

	results := Install(context.Background(), m, l, Options{Provider: p, BaseDir: t.TempDir()})
	if len(results) != 2 {
		t.Fatalf("len(results) = %d, want 2", len(results))
	}
	if results[0].Err != nil {
		t.Errorf("results[0].Err = %v, want nil", results[0].Err)
	}
	if results[1].Err == nil {
		t.Error("results[1].Err = nil, want an error")
	}
}

func oneArtifactFixture(t *testing.T) (*manifest.Manifest, *lock.Lock, []byte) {
	t.Helper()
	bundle := buildTarGz(t, map[string]string{"SKILL.md": "hello"})
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		{Name: "skill-go", Type: "skill", Package: "github.com/x/skill-go", Version: "v1.0.0"},
	}}
	contentDigest := contentDigestOfBundle(t, bundle)
	l := &lock.Lock{
		Version: lock.FormatVersion,
		Artifacts: []lock.Entry{{
			Name: "skill-go", Type: "skill", Package: "github.com/x/skill-go", Version: "v1.0.0",
			Commit:        "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
			ArchiveDigest: sha256Hex(bundle),
			ContentDigest: contentDigest,
		}},
	}
	return m, l, bundle
}

func twoArtifactFixture(t *testing.T) (*manifest.Manifest, *lock.Lock, []byte) {
	t.Helper()
	bundle := buildTarGz(t, map[string]string{"SKILL.md": "hello"})
	contentDigest := contentDigestOfBundle(t, bundle)
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		{Name: "skill-a", Type: "skill", Package: "github.com/x/skill-a", Version: "v1.0.0"},
		{Name: "skill-b", Type: "skill", Package: "github.com/x/skill-b", Version: "v1.0.0"},
	}}
	l := &lock.Lock{
		Version: lock.FormatVersion,
		Artifacts: []lock.Entry{
			{Name: "skill-a", Type: "skill", Package: "github.com/x/skill-a", Version: "v1.0.0", Commit: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ArchiveDigest: sha256Hex(bundle), ContentDigest: contentDigest},
			{Name: "skill-b", Type: "skill", Package: "github.com/x/skill-b", Version: "v1.0.0", Commit: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", ArchiveDigest: sha256Hex(bundle), ContentDigest: contentDigest},
		},
	}
	return m, l, bundle
}
