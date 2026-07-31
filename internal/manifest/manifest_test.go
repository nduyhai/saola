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

	if m.Version != 2 {
		t.Errorf("Version = %d, want 2", m.Version)
	}
	if len(m.Artifacts) != 3 {
		t.Fatalf("len(Artifacts) = %d, want 3", len(m.Artifacts))
	}

	want := Artifact{Name: "skill-go", Type: "skill", Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"}
	if got := m.Artifacts[0]; got.Name != want.Name || got.Type != want.Type || got.Package != want.Package || got.Version != want.Version {
		t.Errorf("Artifacts[0] = %+v, want %+v", got, want)
	}

	// The third artifact declares a direct dependency in the fixture.
	last := m.Artifacts[2]
	if len(last.Dependencies) != 1 {
		t.Fatalf("Artifacts[2].Dependencies = %+v, want 1 entry", last.Dependencies)
	}
	if last.Dependencies[0].Package != "github.com/saola-ai/policy-security" || last.Dependencies[0].Version != "v1.0.0" {
		t.Errorf("Artifacts[2].Dependencies[0] = %+v, want package=github.com/saola-ai/policy-security version=v1.0.0", last.Dependencies[0])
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
		t.Errorf("Validate() error = %q, want it to mention missing/invalid version", msg)
	}
	if !strings.Contains(msg, "type") {
		t.Errorf("Validate() error = %q, want it to mention invalid type", msg)
	}
}

func TestValidateDuplicateNames(t *testing.T) {
	m := &Manifest{
		Version: 2,
		Artifacts: []Artifact{
			{Name: "skill-go", Type: "skill", Package: "github.com/saola-ai/skill-go", Version: "v1.0.0"},
			{Name: "skill-go", Type: "policy", Package: "github.com/saola-ai/other-repo", Version: "v1.0.0"},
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
		Version: 1,
		Artifacts: []Artifact{
			{Name: "skill-go", Type: "skill", Package: "github.com/saola-ai/skill-go", Version: "v1.0.0"},
		},
	}

	err := m.Validate()
	if err == nil {
		t.Fatal("Validate() error = nil, want error for unsupported schema version")
	}
}

func TestValidateMissingPackage(t *testing.T) {
	m := &Manifest{
		Version: 2,
		Artifacts: []Artifact{
			{Name: "skill-go", Type: "skill", Version: "v1.0.0"},
		},
	}

	err := m.Validate()
	if err == nil {
		t.Fatal("Validate() error = nil, want error for missing package")
	}
	if !strings.Contains(err.Error(), "package") {
		t.Errorf("Validate() error = %q, want it to mention missing package", err.Error())
	}
}

func TestValidateRejectsUnsafeArtifactName(t *testing.T) {
	tests := []struct {
		name     string
		artifact string // the Artifact.Name under test
		wantErr  bool
	}{
		{"simple name", "skill-go", false},
		{"single char", "a", false},
		{"dots and underscores", "name.with_parts-123", false},
		{"parent dir traversal", "..", true},
		{"current dir", ".", true},
		{"traversal with suffix", "../evil", true},
		{"forward slash", "a/b", true},
		{"backslash", `a\b`, true},
		{"leading dot", ".hidden", true},
		{"leading dash", "-flag-like", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &Manifest{
				Version: 2,
				Artifacts: []Artifact{
					{Name: tt.artifact, Type: "skill", Package: "github.com/saola-ai/skill-go", Version: "v1.0.0"},
				},
			}
			err := m.Validate()
			if tt.wantErr && err == nil {
				t.Fatalf("Validate() error = nil, want error for artifact name %q", tt.artifact)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("Validate() error = %v, want nil for artifact name %q", err, tt.artifact)
			}
		})
	}
}

func TestValidatePackageWrongShape(t *testing.T) {
	tests := []struct {
		name    string
		pkg     string
		wantErr string
	}{
		{"too few segments", "saola-ai/skill-go", "host/owner/repo"},
		{"too many segments", "github.com/saola-ai/skill-go/extra", "host/owner/repo"},
		{"host has no dot", "github/saola-ai/skill-go", "domain"},
		{"unsupported host", "gitlab.com/saola-ai/skill-go", "unsupported provider"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &Manifest{
				Version: 2,
				Artifacts: []Artifact{
					{Name: "skill-go", Type: "skill", Package: tt.pkg, Version: "v1.0.0"},
				},
			}
			err := m.Validate()
			if err == nil {
				t.Fatalf("Validate() error = nil, want error for package %q", tt.pkg)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Validate() error = %q, want it to contain %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestValidateVersionMustBeExactSemver(t *testing.T) {
	tests := []struct {
		name    string
		version string
		wantErr bool
	}{
		{"valid exact semver", "v2.1.0", false},
		{"valid with prerelease", "v1.0.0-beta.1", false},
		{"missing v prefix", "2.1.0", true},
		{"caret range", "^1.2.3", true},
		{"tilde range", "~1.2.3", true},
		{"not semver at all", "latest", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &Manifest{
				Version: 2,
				Artifacts: []Artifact{
					{Name: "skill-go", Type: "skill", Package: "github.com/saola-ai/skill-go", Version: tt.version},
				},
			}
			err := m.Validate()
			if tt.wantErr && err == nil {
				t.Fatalf("Validate() error = nil, want error for version %q", tt.version)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("Validate() error = %v, want nil for version %q", err, tt.version)
			}
		})
	}
}

func TestValidateDependencies(t *testing.T) {
	t.Run("valid dependency", func(t *testing.T) {
		m := &Manifest{
			Version: 2,
			Artifacts: []Artifact{
				{
					Name: "skill-go", Type: "skill", Package: "github.com/saola-ai/skill-go", Version: "v1.0.0",
					Dependencies: []Dependency{
						{Package: "github.com/saola-ai/policy-security", Version: "v1.0.0"},
					},
				},
			},
		}
		if err := m.Validate(); err != nil {
			t.Errorf("Validate() error = %v, want nil", err)
		}
	})

	t.Run("dependency missing version", func(t *testing.T) {
		m := &Manifest{
			Version: 2,
			Artifacts: []Artifact{
				{
					Name: "skill-go", Type: "skill", Package: "github.com/saola-ai/skill-go", Version: "v1.0.0",
					Dependencies: []Dependency{
						{Package: "github.com/saola-ai/policy-security"},
					},
				},
			},
		}
		err := m.Validate()
		if err == nil {
			t.Fatal("Validate() error = nil, want error for dependency missing version")
		}
		if !strings.Contains(err.Error(), "dependency[0]") {
			t.Errorf("Validate() error = %q, want it to reference dependency[0]", err.Error())
		}
	})

	t.Run("dependency invalid package", func(t *testing.T) {
		m := &Manifest{
			Version: 2,
			Artifacts: []Artifact{
				{
					Name: "skill-go", Type: "skill", Package: "github.com/saola-ai/skill-go", Version: "v1.0.0",
					Dependencies: []Dependency{
						{Package: "not-a-valid-package", Version: "v1.0.0"},
					},
				},
			},
		}
		err := m.Validate()
		if err == nil {
			t.Fatal("Validate() error = nil, want error for dependency with invalid package")
		}
		if !strings.Contains(err.Error(), "dependency[0]") {
			t.Errorf("Validate() error = %q, want it to reference dependency[0]", err.Error())
		}
	})
}
