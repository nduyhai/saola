package install

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/saola-ai/saola/internal/manifest"
)

func mkArtifactDir(t *testing.T, baseDir, typeDir, name string) {
	t.Helper()
	dir := filepath.Join(baseDir, typeDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "marker.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func TestPruneRemovesStaleKeepsDeclared(t *testing.T) {
	baseDir := t.TempDir()
	mkArtifactDir(t, baseDir, "skills", "skill-go")
	mkArtifactDir(t, baseDir, "skills", "skill-old")
	mkArtifactDir(t, baseDir, "policies", "policy-old")

	m := &manifest.Manifest{
		Version: 1,
		Artifacts: []manifest.Artifact{
			{Name: "skill-go", Type: "skill", Package: "github.com/saola-ai/skill-go", Version: "v1.0.0"},
		},
	}

	removed, err := Prune(baseDir, m)
	if err != nil {
		t.Fatalf("Prune() error = %v, want nil", err)
	}

	sort.Strings(removed)
	want := []string{"policy-old", "skill-old"}
	if len(removed) != len(want) {
		t.Fatalf("removed = %v, want %v", removed, want)
	}
	for i, name := range want {
		if removed[i] != name {
			t.Errorf("removed = %v, want %v", removed, want)
			break
		}
	}

	if _, err := os.Stat(filepath.Join(baseDir, "skills", "skill-go")); err != nil {
		t.Errorf("skill-go should be kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "skills", "skill-old")); !os.IsNotExist(err) {
		t.Errorf("skill-old should have been removed, stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "policies", "policy-old")); !os.IsNotExist(err) {
		t.Errorf("policy-old should have been removed, stat err = %v", err)
	}
}

func TestPruneMissingTypeDirIsNoOp(t *testing.T) {
	baseDir := t.TempDir() // nothing installed yet

	m := &manifest.Manifest{
		Version: 1,
		Artifacts: []manifest.Artifact{
			{Name: "skill-go", Type: "skill", Package: "github.com/saola-ai/skill-go", Version: "v1.0.0"},
		},
	}

	removed, err := Prune(baseDir, m)
	if err != nil {
		t.Fatalf("Prune() error = %v, want nil for missing type directories", err)
	}
	if len(removed) != 0 {
		t.Errorf("removed = %v, want empty", removed)
	}
}

func TestPruneAllDeclaredKeepsEverything(t *testing.T) {
	baseDir := t.TempDir()
	mkArtifactDir(t, baseDir, "skills", "skill-go")

	m := &manifest.Manifest{
		Version: 1,
		Artifacts: []manifest.Artifact{
			{Name: "skill-go", Type: "skill", Package: "github.com/saola-ai/skill-go", Version: "v1.0.0"},
		},
	}

	removed, err := Prune(baseDir, m)
	if err != nil {
		t.Fatalf("Prune() error = %v, want nil", err)
	}
	if len(removed) != 0 {
		t.Errorf("removed = %v, want empty", removed)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "skills", "skill-go")); err != nil {
		t.Errorf("skill-go should be kept: %v", err)
	}
}
