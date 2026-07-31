package verify

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nduyhai/saola/internal/install"
	"github.com/nduyhai/saola/internal/lock"
	"github.com/nduyhai/saola/internal/manifest"
	"github.com/nduyhai/saola/internal/treedigest"
)

func writeInstalledArtifact(t *testing.T, baseDir string, a manifest.Artifact, files map[string]string) string {
	t.Helper()
	dir, err := install.TargetDir(baseDir, a)
	if err != nil {
		t.Fatalf("TargetDir: %v", err)
	}
	for name, content := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
	return dir
}

func contentDigestOf(t *testing.T, dir string) string {
	t.Helper()
	d, err := treedigest.Hash(dir)
	if err != nil {
		t.Fatalf("treedigest.Hash: %v", err)
	}
	return d
}

func oneArtifactManifest() *manifest.Manifest {
	return &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		{Name: "skill-go", Type: "skill", Package: "github.com/x/skill-go", Version: "v1.0.0"},
	}}
}

func validLockFor(t *testing.T, m *manifest.Manifest, baseDir string, files map[string]string) *lock.Lock {
	t.Helper()
	digest, err := lock.ManifestDigest(m)
	if err != nil {
		t.Fatalf("ManifestDigest: %v", err)
	}
	a := m.Artifacts[0]
	dir := writeInstalledArtifact(t, baseDir, a, files)
	contentDigest := contentDigestOf(t, dir)

	return &lock.Lock{
		Version:        lock.FormatVersion,
		ManifestDigest: digest,
		Artifacts: []lock.Entry{
			{
				Name:          a.Name,
				Type:          a.Type,
				Package:       a.Package,
				Version:       a.Version,
				Commit:        "0123456789abcdef0123456789abcdef01234567",
				ArchiveDigest: "sha256:" + fortyZeroesPlus("a"),
				ContentDigest: contentDigest,
			},
		},
	}
}

// fortyZeroesPlus returns a syntactically valid 64-hex-char digest body,
// varying only the last character so different callers can build distinct
// (but still valid-format) digests.
func fortyZeroesPlus(lastChar string) string {
	return "00000000000000000000000000000000000000000000000000000000000" + lastChar
}

func TestVerifyOK(t *testing.T) {
	m := oneArtifactManifest()
	baseDir := t.TempDir()
	l := validLockFor(t, m, baseDir, map[string]string{"SKILL.md": "hello"})

	result, err := Run(m, l, Options{BaseDir: baseDir})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if len(result.Artifacts) != 1 {
		t.Fatalf("len(Artifacts) = %d, want 1", len(result.Artifacts))
	}
	if result.Artifacts[0].Status != StatusOK {
		t.Errorf("Status = %q, want %q (detail: %s)", result.Artifacts[0].Status, StatusOK, result.Artifacts[0].Detail)
	}
	if !result.OK() {
		t.Error("Result.OK() = false, want true")
	}
}

func TestVerifyMissing(t *testing.T) {
	m := oneArtifactManifest()
	baseDir := t.TempDir()
	l := validLockFor(t, m, baseDir, map[string]string{"SKILL.md": "hello"})

	// Remove the installed directory after the lock was generated against it.
	dir, err := install.TargetDir(baseDir, m.Artifacts[0])
	if err != nil {
		t.Fatalf("TargetDir: %v", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}

	result, err := Run(m, l, Options{BaseDir: baseDir})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if result.Artifacts[0].Status != StatusMissing {
		t.Errorf("Status = %q, want %q", result.Artifacts[0].Status, StatusMissing)
	}
	if result.OK() {
		t.Error("Result.OK() = true, want false")
	}
}

func TestVerifyModifiedFile(t *testing.T) {
	m := oneArtifactManifest()
	baseDir := t.TempDir()
	l := validLockFor(t, m, baseDir, map[string]string{"SKILL.md": "hello"})

	dir, _ := install.TargetDir(baseDir, m.Artifacts[0])
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("tampered"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	result, err := Run(m, l, Options{BaseDir: baseDir})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if result.Artifacts[0].Status != StatusModified {
		t.Errorf("Status = %q, want %q", result.Artifacts[0].Status, StatusModified)
	}
}

func TestVerifyAddedFile(t *testing.T) {
	m := oneArtifactManifest()
	baseDir := t.TempDir()
	l := validLockFor(t, m, baseDir, map[string]string{"SKILL.md": "hello"})

	dir, _ := install.TargetDir(baseDir, m.Artifacts[0])
	if err := os.WriteFile(filepath.Join(dir, "EXTRA.md"), []byte("surprise"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	result, err := Run(m, l, Options{BaseDir: baseDir})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if result.Artifacts[0].Status != StatusModified {
		t.Errorf("Status = %q, want %q", result.Artifacts[0].Status, StatusModified)
	}
}

func TestVerifyRemovedFile(t *testing.T) {
	m := oneArtifactManifest()
	baseDir := t.TempDir()
	l := validLockFor(t, m, baseDir, map[string]string{"SKILL.md": "hello", "extra.md": "bye"})

	dir, _ := install.TargetDir(baseDir, m.Artifacts[0])
	if err := os.Remove(filepath.Join(dir, "extra.md")); err != nil {
		t.Fatalf("Remove: %v", err)
	}

	result, err := Run(m, l, Options{BaseDir: baseDir})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if result.Artifacts[0].Status != StatusModified {
		t.Errorf("Status = %q, want %q", result.Artifacts[0].Status, StatusModified)
	}
}

func TestVerifyUnexpectedLockEntry(t *testing.T) {
	m := oneArtifactManifest()
	baseDir := t.TempDir()
	l := validLockFor(t, m, baseDir, map[string]string{"SKILL.md": "hello"})
	l.Artifacts = append(l.Artifacts, lock.Entry{
		Name: "ghost", Type: "skill", Package: "github.com/x/ghost", Version: "v1.0.0",
		Commit: "0123456789abcdef0123456789abcdef01234567", ArchiveDigest: "sha256:" + fortyZeroesPlus("b"), ContentDigest: "sha256:" + fortyZeroesPlus("c"),
	})

	result, err := Run(m, l, Options{BaseDir: baseDir})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if len(result.Artifacts) != 2 {
		t.Fatalf("len(Artifacts) = %d, want 2", len(result.Artifacts))
	}
	var ghost *ArtifactResult
	for i := range result.Artifacts {
		if result.Artifacts[i].Name == "ghost" {
			ghost = &result.Artifacts[i]
		}
	}
	if ghost == nil || ghost.Status != StatusUnexpected {
		t.Errorf("ghost entry = %+v, want Status=%q", ghost, StatusUnexpected)
	}
}

func TestVerifyLockMismatchNoCorrespondingEntry(t *testing.T) {
	m := oneArtifactManifest()
	baseDir := t.TempDir()
	l := &lock.Lock{Version: lock.FormatVersion}
	digest, err := lock.ManifestDigest(m)
	if err != nil {
		t.Fatalf("ManifestDigest: %v", err)
	}
	l.ManifestDigest = digest // matches, but no artifacts recorded at all

	result, err := Run(m, l, Options{BaseDir: baseDir})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if result.Artifacts[0].Status != StatusLockMismatch {
		t.Errorf("Status = %q, want %q", result.Artifacts[0].Status, StatusLockMismatch)
	}
}

func TestVerifyLockMismatchFieldMismatch(t *testing.T) {
	m := oneArtifactManifest()
	baseDir := t.TempDir()
	l := validLockFor(t, m, baseDir, map[string]string{"SKILL.md": "hello"})
	l.Artifacts[0].Version = "v9.9.9" // manifest still declares v1.0.0

	result, err := Run(m, l, Options{BaseDir: baseDir})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if result.Artifacts[0].Status != StatusLockMismatch {
		t.Errorf("Status = %q, want %q", result.Artifacts[0].Status, StatusLockMismatch)
	}
}

func TestVerifyLockMismatchMalformedCommit(t *testing.T) {
	m := oneArtifactManifest()
	baseDir := t.TempDir()
	l := validLockFor(t, m, baseDir, map[string]string{"SKILL.md": "hello"})
	l.Artifacts[0].Commit = "not-a-sha"

	result, err := Run(m, l, Options{BaseDir: baseDir})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if result.Artifacts[0].Status != StatusLockMismatch {
		t.Errorf("Status = %q, want %q", result.Artifacts[0].Status, StatusLockMismatch)
	}
}

func TestVerifyLockMismatchMalformedDigest(t *testing.T) {
	m := oneArtifactManifest()
	baseDir := t.TempDir()
	l := validLockFor(t, m, baseDir, map[string]string{"SKILL.md": "hello"})
	l.Artifacts[0].ArchiveDigest = "md5:deadbeef"

	result, err := Run(m, l, Options{BaseDir: baseDir})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if result.Artifacts[0].Status != StatusLockMismatch {
		t.Errorf("Status = %q, want %q", result.Artifacts[0].Status, StatusLockMismatch)
	}
}

func TestVerifyDuplicateLockEntryIsError(t *testing.T) {
	m := oneArtifactManifest()
	baseDir := t.TempDir()
	l := validLockFor(t, m, baseDir, map[string]string{"SKILL.md": "hello"})
	l.Artifacts = append(l.Artifacts, l.Artifacts[0])

	_, err := Run(m, l, Options{BaseDir: baseDir})
	if err == nil {
		t.Fatal("Run() error = nil, want error for duplicate lock entry")
	}
}

func TestVerifyStaleManifestDigestIsError(t *testing.T) {
	m := oneArtifactManifest()
	baseDir := t.TempDir()
	l := validLockFor(t, m, baseDir, map[string]string{"SKILL.md": "hello"})
	l.ManifestDigest = "sha256:" + fortyZeroesPlus("9") // deliberately wrong

	_, err := Run(m, l, Options{BaseDir: baseDir})
	if err == nil {
		t.Fatal("Run() error = nil, want error for stale manifest digest")
	}
}

func TestVerifyUnsupportedLockVersionIsError(t *testing.T) {
	m := oneArtifactManifest()
	baseDir := t.TempDir()
	l := validLockFor(t, m, baseDir, map[string]string{"SKILL.md": "hello"})
	l.Version = 999

	_, err := Run(m, l, Options{BaseDir: baseDir})
	if err == nil {
		t.Fatal("Run() error = nil, want error for unsupported lock version")
	}
}

func TestVerifyInvalidGraphIsError(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		{Name: "a", Type: "skill", Package: "github.com/x/a", Version: "v1.0.0"},
		{Name: "a-copy", Type: "skill", Package: "github.com/x/a", Version: "v1.0.0"},
	}}
	l := &lock.Lock{Version: lock.FormatVersion}

	_, err := Run(m, l, Options{BaseDir: t.TempDir()})
	if err == nil {
		t.Fatal("Run() error = nil, want error for an invalid dependency graph")
	}
}
