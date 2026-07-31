package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/saola-ai/saola/internal/manifest"
)

// fakeFetcher serves canned tar.gz bodies (or errors) keyed by
// "owner/repo@ref", so tests never touch the network.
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

// buildTarGz builds a tar.gz with a single wrapping top-level directory
// (mirroring GitHub codeload tarballs) containing the given files.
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

func TestInstallAllSucceed(t *testing.T) {
	baseDir := t.TempDir()
	m := &manifest.Manifest{
		Version: 1,
		Artifacts: []manifest.Artifact{
			{Name: "skill-go", Type: "skill", Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"},
			{Name: "policy-security", Type: "policy", Package: "github.com/saola-ai/policy-security", Version: "v1.0.0"},
		},
	}
	fetcher := &fakeFetcher{bodies: map[string][]byte{
		"saola-ai/skill-go@v2.1.0":        buildTarGz(t, "skill-go-2.1.0", map[string]string{"SKILL.md": "hello"}),
		"saola-ai/policy-security@v1.0.0": buildTarGz(t, "policy-security-1.0.0", map[string]string{"POLICY.md": "world"}),
	}}

	results := Install(context.Background(), m, Options{Fetcher: fetcher, BaseDir: baseDir})

	if len(results) != 2 {
		t.Fatalf("len(results) = %d, want 2", len(results))
	}
	for _, r := range results {
		if r.Err != nil {
			t.Errorf("result[%s].Err = %v, want nil", r.Name, r.Err)
		}
	}
	if err := results.Err(); err != nil {
		t.Errorf("results.Err() = %v, want nil", err)
	}

	got, err := os.ReadFile(filepath.Join(baseDir, "skills", "skill-go", "SKILL.md"))
	if err != nil || string(got) != "hello" {
		t.Errorf("skills/skill-go/SKILL.md = %q, %v; want %q, nil", got, err, "hello")
	}
	got, err = os.ReadFile(filepath.Join(baseDir, "policies", "policy-security", "POLICY.md"))
	if err != nil || string(got) != "world" {
		t.Errorf("policies/policy-security/POLICY.md = %q, %v; want %q, nil", got, err, "world")
	}
}

func TestInstallContinuesPastFailure(t *testing.T) {
	baseDir := t.TempDir()
	m := &manifest.Manifest{
		Version: 1,
		Artifacts: []manifest.Artifact{
			{Name: "skill-broken", Type: "skill", Package: "github.com/saola-ai/skill-broken", Version: "v1.0.0"},
			{Name: "skill-go", Type: "skill", Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"},
		},
	}
	fetcher := &fakeFetcher{
		errs: map[string]error{
			"saola-ai/skill-broken@v1.0.0": errors.New("tag not found"),
		},
		bodies: map[string][]byte{
			"saola-ai/skill-go@v2.1.0": buildTarGz(t, "skill-go-2.1.0", map[string]string{"SKILL.md": "hello"}),
		},
	}

	results := Install(context.Background(), m, Options{Fetcher: fetcher, BaseDir: baseDir})

	if len(results) != 2 {
		t.Fatalf("len(results) = %d, want 2", len(results))
	}
	if results[0].Err == nil {
		t.Error("results[0].Err = nil, want error for skill-broken")
	}
	if results[1].Err != nil {
		t.Errorf("results[1].Err = %v, want nil for skill-go", results[1].Err)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "skills", "skill-go", "SKILL.md")); err != nil {
		t.Errorf("skill-go should still be installed despite skill-broken failing: %v", err)
	}
	if results.Err() == nil {
		t.Error("results.Err() = nil, want non-nil since one artifact failed")
	}
}

func TestTargetDirPluralization(t *testing.T) {
	tests := []struct {
		typ  string
		want string
	}{
		{"skill", filepath.Join("base", "skills", "name")},
		{"policy", filepath.Join("base", "policies", "name")},
		{"rule", filepath.Join("base", "rules", "name")},
	}
	for _, tt := range tests {
		a := manifest.Artifact{Name: "name", Type: tt.typ}
		got, err := TargetDir("base", a)
		if err != nil {
			t.Fatalf("TargetDir(%q) error = %v, want nil", tt.typ, err)
		}
		if got != tt.want {
			t.Errorf("TargetDir(%q) = %q, want %q", tt.typ, got, tt.want)
		}
	}
}

func TestTargetDirRejectsPathTraversal(t *testing.T) {
	tests := []string{"..", "../evil", "../../etc", "a/../../b"}
	for _, name := range tests {
		t.Run(name, func(t *testing.T) {
			a := manifest.Artifact{Name: name, Type: "skill"}
			if _, err := TargetDir("base", a); err == nil {
				t.Errorf("TargetDir() error = nil, want error for artifact name %q", name)
			}
		})
	}
}

// TestInstallRejectsPathTraversalArtifactName reproduces the path-traversal
// vulnerability found in code review: an artifact whose Name escapes
// baseDir must never cause Install to touch anything outside it, even if
// Manifest.Validate() were somehow bypassed by a caller constructing a
// Manifest directly.
func TestInstallRejectsPathTraversalArtifactName(t *testing.T) {
	root := t.TempDir()
	baseDir := filepath.Join(root, "sandbox")
	victimPath := filepath.Join(root, "victim.txt")
	if err := os.WriteFile(victimPath, []byte("keep me"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	m := &manifest.Manifest{
		Version: 2,
		Artifacts: []manifest.Artifact{
			{Name: "../victim.txt", Type: "skill", Package: "github.com/x/y", Version: "v1.0.0"},
		},
	}
	fetcher := &fakeFetcher{bodies: map[string][]byte{
		"x/y@v1.0.0": buildTarGz(t, "y-1.0.0", map[string]string{"SKILL.md": "hi"}),
	}}

	results := Install(context.Background(), m, Options{Fetcher: fetcher, BaseDir: baseDir})
	if err := results.Err(); err == nil {
		t.Fatal("Install() error = nil, want error for a path-traversal artifact name")
	}

	got, err := os.ReadFile(victimPath)
	if err != nil {
		t.Fatalf("victim file outside baseDir was removed or is unreadable: %v", err)
	}
	if string(got) != "keep me" {
		t.Errorf("victim file content = %q, want unchanged %q", got, "keep me")
	}
}

func TestInstallOverwritesStaleFiles(t *testing.T) {
	baseDir := t.TempDir()
	skillDir := filepath.Join(baseDir, "skills", "skill-go")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "old.txt"), []byte("stale"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	m := &manifest.Manifest{
		Version: 1,
		Artifacts: []manifest.Artifact{
			{Name: "skill-go", Type: "skill", Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"},
		},
	}
	fetcher := &fakeFetcher{bodies: map[string][]byte{
		"saola-ai/skill-go@v2.1.0": buildTarGz(t, "skill-go-2.1.0", map[string]string{"SKILL.md": "new"}),
	}}

	results := Install(context.Background(), m, Options{Fetcher: fetcher, BaseDir: baseDir})
	if err := results.Err(); err != nil {
		t.Fatalf("Install() error = %v, want nil", err)
	}

	if _, err := os.Stat(filepath.Join(skillDir, "old.txt")); !os.IsNotExist(err) {
		t.Errorf("old.txt should have been removed on overwrite, stat err = %v", err)
	}
	got, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md"))
	if err != nil || string(got) != "new" {
		t.Errorf("SKILL.md = %q, %v; want %q, nil", got, err, "new")
	}
}
