package lock

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/nduyhai/saola/internal/manifest"
	"github.com/nduyhai/saola/internal/provider"
	"github.com/nduyhai/saola/internal/resolver"
)

func coord(pkg, version string) provider.Coordinates {
	return provider.Coordinates{Package: pkg, Version: version}
}

func dep(pkg, version string) manifest.Dependency {
	return manifest.Dependency{Package: pkg, Version: version}
}

func memEntry(pkg, version, bundle string, deps ...manifest.Dependency) provider.MemoryEntry {
	digest := "sha1:" + version
	return provider.MemoryEntry{
		Resolved: provider.ResolvedVersion{Package: pkg, Version: version, Digest: digest},
		Manifest: provider.ArtifactManifest{Name: pkg, Type: "skill", Version: version, Dependencies: deps},
		Bundle:   []byte(bundle),
		Provenance: provider.Provenance{
			Provider:  "memory",
			SourceURL: "memory://" + pkg,
			Digest:    digest,
		},
	}
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func TestGenerateRecordsAllFields(t *testing.T) {
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", "bundle-a", dep("host/x/b", "v1.0.0")),
		coord("host/x/b", "v1.0.0"): memEntry("host/x/b", "v1.0.0", "bundle-b"),
	}
	p := provider.NewMemoryProvider(entries)
	resolved, err := resolver.New(p).Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}

	l, err := Generate(context.Background(), resolved, p)
	if err != nil {
		t.Fatalf("Generate() error = %v, want nil", err)
	}

	if l.LockVersion != FormatVersion {
		t.Errorf("LockVersion = %d, want %d", l.LockVersion, FormatVersion)
	}
	if l.ResolverVersion != resolver.Version {
		t.Errorf("ResolverVersion = %q, want %q", l.ResolverVersion, resolver.Version)
	}
	if len(l.Artifacts) != 2 {
		t.Fatalf("len(Artifacts) = %d, want 2", len(l.Artifacts))
	}

	// Dependency-first order: b before a.
	entryB, entryA := l.Artifacts[0], l.Artifacts[1]

	if entryB.Package != "host/x/b" || entryA.Package != "host/x/a" {
		t.Fatalf("order = [%s, %s], want [host/x/b, host/x/a]", entryB.Package, entryA.Package)
	}
	if entryA.Version != "v1.0.0" {
		t.Errorf("entryA.Version = %q, want v1.0.0", entryA.Version)
	}
	if entryA.Source != "memory://host/x/a" {
		t.Errorf("entryA.Source = %q, want %q", entryA.Source, "memory://host/x/a")
	}
	if entryA.Digest != "sha1:v1.0.0" {
		t.Errorf("entryA.Digest = %q, want %q", entryA.Digest, "sha1:v1.0.0")
	}
	if want := sha256Hex([]byte("bundle-a")); entryA.Checksum != want {
		t.Errorf("entryA.Checksum = %q, want %q", entryA.Checksum, want)
	}
	if len(entryA.Dependencies) != 1 || entryA.Dependencies[0].Package != "host/x/b" {
		t.Errorf("entryA.Dependencies = %+v, want one dependency on host/x/b", entryA.Dependencies)
	}
	if want := sha256Hex([]byte("bundle-b")); entryB.Checksum != want {
		t.Errorf("entryB.Checksum = %q, want %q", entryB.Checksum, want)
	}
}

func buildGraph(name string) map[provider.Coordinates]provider.MemoryEntry {
	switch name {
	case "chain":
		return map[provider.Coordinates]provider.MemoryEntry{
			coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", "bundle-a", dep("host/x/b", "v1.0.0")),
			coord("host/x/b", "v1.0.0"): memEntry("host/x/b", "v1.0.0", "bundle-b", dep("host/x/c", "v1.0.0")),
			coord("host/x/c", "v1.0.0"): memEntry("host/x/c", "v1.0.0", "bundle-c"),
		}
	case "diamond":
		return map[provider.Coordinates]provider.MemoryEntry{
			coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", "bundle-a", dep("host/x/b", "v1.0.0"), dep("host/x/c", "v1.0.0")),
			coord("host/x/b", "v1.0.0"): memEntry("host/x/b", "v1.0.0", "bundle-b", dep("host/x/d", "v1.0.0")),
			coord("host/x/c", "v1.0.0"): memEntry("host/x/c", "v1.0.0", "bundle-c", dep("host/x/d", "v1.0.0")),
			coord("host/x/d", "v1.0.0"): memEntry("host/x/d", "v1.0.0", "bundle-d"),
		}
	default: // "multi-root"
		return map[provider.Coordinates]provider.MemoryEntry{
			coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", "bundle-a"),
			coord("host/x/b", "v1.0.0"): memEntry("host/x/b", "v1.0.0", "bundle-b"),
		}
	}
}

func rootsFor(name string, entries map[provider.Coordinates]provider.MemoryEntry) []provider.Coordinates {
	switch name {
	case "multi-root":
		return []provider.Coordinates{coord("host/x/a", "v1.0.0"), coord("host/x/b", "v1.0.0")}
	default:
		return []provider.Coordinates{coord("host/x/a", "v1.0.0")}
	}
}

func TestMarshalByteIdenticalAcrossRepeatedGeneration(t *testing.T) {
	for _, name := range []string{"chain", "diamond", "multi-root"} {
		name := name
		t.Run(name, func(t *testing.T) {
			entries := buildGraph(name)
			roots := rootsFor(name, entries)

			gen := func() []byte {
				p := provider.NewMemoryProvider(entries)
				resolved, err := resolver.New(p).Resolve(context.Background(), roots)
				if err != nil {
					t.Fatalf("Resolve() error = %v, want nil", err)
				}
				l, err := Generate(context.Background(), resolved, p)
				if err != nil {
					t.Fatalf("Generate() error = %v, want nil", err)
				}
				b, err := l.Marshal()
				if err != nil {
					t.Fatalf("Marshal() error = %v, want nil", err)
				}
				return b
			}

			first := gen()
			second := gen()
			if !bytes.Equal(first, second) {
				t.Errorf("Marshal() output differs across repeated generation:\nfirst:\n%s\nsecond:\n%s", first, second)
			}
			if len(first) == 0 {
				t.Error("Marshal() output is empty")
			}
		})
	}
}

func TestGeneratePropagatesProvenanceError(t *testing.T) {
	p := provider.NewMemoryProvider(nil) // no entries -> every lookup fails
	resolved := []resolver.ResolvedArtifact{
		{Coordinates: coord("host/x/missing", "v1.0.0"), Resolved: provider.ResolvedVersion{Package: "host/x/missing", Version: "v1.0.0"}},
	}

	_, err := Generate(context.Background(), resolved, p)
	if err == nil {
		t.Fatal("Generate() error = nil, want error when Provenance fails")
	}
	if !strings.Contains(err.Error(), "host/x/missing") {
		t.Errorf("error = %q, want it to mention host/x/missing", err.Error())
	}
}

// brokenDownloadProvider wraps a MemoryProvider but always fails
// DownloadBundle, to exercise Generate's checksum-error path independently
// of the provenance-error path (which fails earlier for a fully-missing
// entry).
type brokenDownloadProvider struct {
	*provider.MemoryProvider
}

func (b *brokenDownloadProvider) DownloadBundle(context.Context, provider.ResolvedVersion) (io.ReadCloser, error) {
	return nil, errors.New("simulated download failure")
}

func TestGeneratePropagatesChecksumError(t *testing.T) {
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", "bundle-a"),
	}
	p := &brokenDownloadProvider{MemoryProvider: provider.NewMemoryProvider(entries)}

	resolved, err := resolver.New(p).Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}

	_, err = Generate(context.Background(), resolved, p)
	if err == nil {
		t.Fatal("Generate() error = nil, want error when DownloadBundle fails")
	}
	if !strings.Contains(err.Error(), "host/x/a") {
		t.Errorf("error = %q, want it to mention host/x/a", err.Error())
	}
}

func TestParseRoundTripsWithMarshal(t *testing.T) {
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", "bundle-a", dep("host/x/b", "v1.0.0")),
		coord("host/x/b", "v1.0.0"): memEntry("host/x/b", "v1.0.0", "bundle-b"),
	}
	p := provider.NewMemoryProvider(entries)
	resolved, err := resolver.New(p).Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}
	original, err := Generate(context.Background(), resolved, p)
	if err != nil {
		t.Fatalf("Generate() error = %v, want nil", err)
	}

	data, err := original.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v, want nil", err)
	}

	parsed, err := Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("Parse() error = %v, want nil", err)
	}

	if parsed.LockVersion != original.LockVersion || parsed.ResolverVersion != original.ResolverVersion {
		t.Errorf("parsed top-level fields = %+v, want to match original %+v", parsed, original)
	}
	if len(parsed.Artifacts) != len(original.Artifacts) {
		t.Fatalf("len(parsed.Artifacts) = %d, want %d", len(parsed.Artifacts), len(original.Artifacts))
	}
	for i := range original.Artifacts {
		o, pa := original.Artifacts[i], parsed.Artifacts[i]
		if o.Package != pa.Package || o.Version != pa.Version || o.Source != pa.Source || o.Digest != pa.Digest || o.Checksum != pa.Checksum {
			t.Errorf("Artifacts[%d] = %+v, want %+v", i, pa, o)
		}
	}
}

func TestParseMalformedYAML(t *testing.T) {
	_, err := Parse(strings.NewReader("artifacts: [this is not: valid: yaml"))
	if err == nil {
		t.Fatal("Parse() error = nil, want error for malformed YAML")
	}
}
