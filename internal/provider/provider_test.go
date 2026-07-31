package provider

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/saola-ai/saola/internal/manifest"
)

func testEntries() map[Coordinates]MemoryEntry {
	coords := Coordinates{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"}
	resolvedAt := time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC)

	return map[Coordinates]MemoryEntry{
		coords: {
			Resolved: ResolvedVersion{
				Package:    coords.Package,
				Version:    coords.Version,
				Digest:     "sha1:abc123",
				ResolvedAt: resolvedAt,
			},
			Manifest: ArtifactManifest{
				Name:    "skill-go",
				Type:    "skill",
				Version: coords.Version,
				Dependencies: []manifest.Dependency{
					{Package: "github.com/saola-ai/policy-security", Version: "v1.0.0"},
				},
			},
			Bundle: []byte("fake bundle bytes"),
			Provenance: Provenance{
				Provider:  "memory",
				SourceURL: "memory://github.com/saola-ai/skill-go",
				Digest:    "sha1:abc123",
				FetchedAt: resolvedAt,
			},
		},
	}
}

func TestMemoryProviderImplementsArtifactProvider(t *testing.T) {
	var _ ArtifactProvider = NewMemoryProvider(nil)
}

func TestMemoryProviderResolveVersion(t *testing.T) {
	p := NewMemoryProvider(testEntries())
	coords := Coordinates{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"}

	resolved, err := p.ResolveVersion(context.Background(), coords)
	if err != nil {
		t.Fatalf("ResolveVersion() error = %v, want nil", err)
	}
	if resolved.Digest != "sha1:abc123" {
		t.Errorf("Digest = %q, want %q", resolved.Digest, "sha1:abc123")
	}
	if resolved.Package != coords.Package || resolved.Version != coords.Version {
		t.Errorf("resolved = %+v, want Package=%q Version=%q", resolved, coords.Package, coords.Version)
	}
}

func TestMemoryProviderResolveVersionNotFound(t *testing.T) {
	p := NewMemoryProvider(testEntries())
	_, err := p.ResolveVersion(context.Background(), Coordinates{Package: "github.com/nope/nope", Version: "v9.9.9"})
	if err == nil {
		t.Fatal("ResolveVersion() error = nil, want error for unknown coordinates")
	}
}

func TestMemoryProviderFetchManifest(t *testing.T) {
	p := NewMemoryProvider(testEntries())
	coords := Coordinates{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"}

	resolved, err := p.ResolveVersion(context.Background(), coords)
	if err != nil {
		t.Fatalf("ResolveVersion() error = %v, want nil", err)
	}

	m, err := p.FetchManifest(context.Background(), resolved)
	if err != nil {
		t.Fatalf("FetchManifest() error = %v, want nil", err)
	}
	if m.Name != "skill-go" || m.Type != "skill" || m.Version != "v2.1.0" {
		t.Errorf("manifest = %+v, want Name=skill-go Type=skill Version=v2.1.0", m)
	}
	if len(m.Dependencies) != 1 || m.Dependencies[0].Package != "github.com/saola-ai/policy-security" {
		t.Errorf("Dependencies = %+v, want one dependency on policy-security", m.Dependencies)
	}
}

func TestMemoryProviderFetchManifestNotFound(t *testing.T) {
	p := NewMemoryProvider(testEntries())
	badResolved := ResolvedVersion{Package: "github.com/nope/nope", Version: "v9.9.9"}
	if _, err := p.FetchManifest(context.Background(), badResolved); err == nil {
		t.Fatal("FetchManifest() error = nil, want error for unknown resolved version")
	}
}

func TestMemoryProviderDownloadBundle(t *testing.T) {
	p := NewMemoryProvider(testEntries())
	coords := Coordinates{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"}

	resolved, err := p.ResolveVersion(context.Background(), coords)
	if err != nil {
		t.Fatalf("ResolveVersion() error = %v, want nil", err)
	}

	rc, err := p.DownloadBundle(context.Background(), resolved)
	if err != nil {
		t.Fatalf("DownloadBundle() error = %v, want nil", err)
	}
	defer rc.Close()

	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	if string(got) != "fake bundle bytes" {
		t.Errorf("bundle = %q, want %q", got, "fake bundle bytes")
	}
}

func TestMemoryProviderDownloadBundleNotFound(t *testing.T) {
	p := NewMemoryProvider(testEntries())
	badResolved := ResolvedVersion{Package: "github.com/nope/nope", Version: "v9.9.9"}
	if _, err := p.DownloadBundle(context.Background(), badResolved); err == nil {
		t.Fatal("DownloadBundle() error = nil, want error for unknown resolved version")
	}
}

func TestMemoryProviderProvenance(t *testing.T) {
	p := NewMemoryProvider(testEntries())
	coords := Coordinates{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"}

	resolved, err := p.ResolveVersion(context.Background(), coords)
	if err != nil {
		t.Fatalf("ResolveVersion() error = %v, want nil", err)
	}

	prov, err := p.Provenance(context.Background(), resolved)
	if err != nil {
		t.Fatalf("Provenance() error = %v, want nil", err)
	}
	if prov.Provider != "memory" {
		t.Errorf("Provider = %q, want %q", prov.Provider, "memory")
	}
	if prov.Digest != "sha1:abc123" {
		t.Errorf("Digest = %q, want %q", prov.Digest, "sha1:abc123")
	}
	if prov.SourceURL == "" {
		t.Error("SourceURL is empty, want non-empty")
	}
	if prov.FetchedAt.IsZero() {
		t.Error("FetchedAt is zero, want non-zero")
	}
}

func TestMemoryProviderProvenanceNotFound(t *testing.T) {
	p := NewMemoryProvider(testEntries())
	badResolved := ResolvedVersion{Package: "github.com/nope/nope", Version: "v9.9.9"}
	if _, err := p.Provenance(context.Background(), badResolved); err == nil {
		t.Fatal("Provenance() error = nil, want error for unknown resolved version")
	}
}
