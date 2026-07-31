package manifest

import (
	"os"
	"strings"
	"testing"
)

func mustOpen(t *testing.T, path string) *os.File {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestParseValidManifest(t *testing.T) {
	f := mustOpen(t, "testdata/valid.yaml")

	m, err := Parse(f)
	if err != nil {
		t.Fatalf("Parse() error = %v, want nil", err)
	}

	if m.Version != 1 {
		t.Errorf("Version = %d, want 1", m.Version)
	}
	if len(m.Artifacts) != 3 {
		t.Fatalf("len(Artifacts) = %d, want 3", len(m.Artifacts))
	}

	want := Artifact{Name: "skill-go", Type: "skill", Repo: "saola-ai/skill-go", Version: "v2.1.0"}
	if got := m.Artifacts[0]; got != want {
		t.Errorf("Artifacts[0] = %+v, want %+v", got, want)
	}
}

func TestParseMalformedYAML(t *testing.T) {
	_, err := Parse(strings.NewReader("artifacts: [this is not: valid: yaml"))
	if err == nil {
		t.Fatal("Parse() error = nil, want error for malformed YAML")
	}
}

func TestValidateValidManifest(t *testing.T) {
	f := mustOpen(t, "testdata/valid.yaml")
	m, err := Parse(f)
	if err != nil {
		t.Fatalf("Parse() error = %v, want nil", err)
	}

	if err := m.Validate(); err != nil {
		t.Errorf("Validate() error = %v, want nil", err)
	}
}

func TestValidateInvalidManifest(t *testing.T) {
	f := mustOpen(t, "testdata/invalid.yaml")
	m, err := Parse(f)
	if err != nil {
		t.Fatalf("Parse() error = %v, want nil", err)
	}

	err = m.Validate()
	if err == nil {
		t.Fatal("Validate() error = nil, want error")
	}

	msg := err.Error()
	if !strings.Contains(msg, "version") {
		t.Errorf("Validate() error = %q, want it to mention missing version", msg)
	}
	if !strings.Contains(msg, "type") {
		t.Errorf("Validate() error = %q, want it to mention invalid type", msg)
	}
}

func TestValidateDuplicateNames(t *testing.T) {
	m := &Manifest{
		Version: 1,
		Artifacts: []Artifact{
			{Name: "skill-go", Type: "skill", Repo: "saola-ai/skill-go", Version: "v1.0.0"},
			{Name: "skill-go", Type: "policy", Repo: "saola-ai/other-repo", Version: "v1.0.0"},
		},
	}

	err := m.Validate()
	if err == nil {
		t.Fatal("Validate() error = nil, want error for duplicate artifact names")
	}
	if !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("Validate() error = %q, want it to mention duplicate name", err.Error())
	}
}

func TestValidateUnsupportedSchemaVersion(t *testing.T) {
	m := &Manifest{
		Version: 2,
		Artifacts: []Artifact{
			{Name: "skill-go", Type: "skill", Repo: "saola-ai/skill-go", Version: "v1.0.0"},
		},
	}

	err := m.Validate()
	if err == nil {
		t.Fatal("Validate() error = nil, want error for unsupported schema version")
	}
}

func TestValidateMissingRepo(t *testing.T) {
	m := &Manifest{
		Version: 1,
		Artifacts: []Artifact{
			{Name: "skill-go", Type: "skill", Version: "v1.0.0"},
		},
	}

	err := m.Validate()
	if err == nil {
		t.Fatal("Validate() error = nil, want error for missing repo")
	}
	if !strings.Contains(err.Error(), "repo") {
		t.Errorf("Validate() error = %q, want it to mention missing repo", err.Error())
	}
}
