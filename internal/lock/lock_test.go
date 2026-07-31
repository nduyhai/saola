package lock

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"sort"
	"strings"
	"testing"

	"github.com/saola-ai/saola/internal/graph"
	"github.com/saola-ai/saola/internal/manifest"
	"github.com/saola-ai/saola/internal/provider"
	"github.com/saola-ai/saola/internal/resolver"
)

func coord(pkg, version string) provider.Coordinates {
	return provider.Coordinates{Package: pkg, Version: version}
}

func dep(pkg, version string) manifest.Dependency {
	return manifest.Dependency{Package: pkg, Version: version}
}

// buildTarGz builds a minimal gzip-compressed tarball wrapping every file
// under "bundle/", mirroring the wrapping top-level directory every real
// codeload tarball has (internal/archive.ExtractTarGz strips exactly one
// such leading path component).
func buildTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, name := range names {
		body := files[name]
		hdr := &tar.Header{Name: "bundle/" + name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("WriteHeader(%q): %v", name, err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatalf("Write body for %q: %v", name, err)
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

func memEntry(pkg, version string, bundle []byte, deps ...manifest.Dependency) provider.MemoryEntry {
	digest := "commitsha-" + version
	return provider.MemoryEntry{
		Resolved: provider.ResolvedVersion{Package: pkg, Version: version, Digest: digest},
		Manifest: provider.ArtifactManifest{Name: pkg, Type: "skill", Version: version, Dependencies: deps},
		Bundle:   bundle,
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

type artifactSpec struct{ name, pkg, version string }

func specManifest(specs ...artifactSpec) *manifest.Manifest {
	m := &manifest.Manifest{Version: 2}
	for _, p := range specs {
		m.Artifacts = append(m.Artifacts, manifest.Artifact{Name: p.name, Type: "skill", Package: p.pkg, Version: p.version})
	}
	return m
}

func TestManifestDigestInvariantToWhitespaceButSensitiveToContent(t *testing.T) {
	a := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		{Name: "skill-go", Type: "skill", Package: "host/x/a", Version: "v1.0.0"},
	}}
	b := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		{Name: "skill-go", Type: "skill", Package: "host/x/a", Version: "v1.0.0"},
	}}

	digestA, err := ManifestDigest(a)
	if err != nil {
		t.Fatalf("ManifestDigest(a) error = %v", err)
	}
	digestB, err := ManifestDigest(b)
	if err != nil {
		t.Fatalf("ManifestDigest(b) error = %v", err)
	}
	if digestA != digestB {
		t.Errorf("ManifestDigest differs for semantically identical manifests: %q != %q", digestA, digestB)
	}

	c := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		{Name: "skill-go", Type: "skill", Package: "host/x/a", Version: "v2.0.0"},
	}}
	digestC, err := ManifestDigest(c)
	if err != nil {
		t.Fatalf("ManifestDigest(c) error = %v", err)
	}
	if digestA == digestC {
		t.Error("ManifestDigest did not change when artifact version changed")
	}
}

func TestManifestDigestSensitiveToDependencyChanges(t *testing.T) {
	a := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		{Name: "x", Type: "skill", Package: "host/x/a", Version: "v1.0.0"},
	}}
	b := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		{Name: "x", Type: "skill", Package: "host/x/a", Version: "v1.0.0", Dependencies: []manifest.Dependency{dep("host/x/b", "v1.0.0")}},
	}}

	digestA, err := ManifestDigest(a)
	if err != nil {
		t.Fatalf("ManifestDigest(a) error = %v", err)
	}
	digestB, err := ManifestDigest(b)
	if err != nil {
		t.Fatalf("ManifestDigest(b) error = %v", err)
	}
	if digestA == digestB {
		t.Error("ManifestDigest did not change when a dependency declaration was added")
	}
}

func TestValidateOK(t *testing.T) {
	m := specManifest(artifactSpec{"a", "host/x/a", "v1.0.0"})
	digest, err := ManifestDigest(m)
	if err != nil {
		t.Fatalf("ManifestDigest: %v", err)
	}
	l := &Lock{Version: FormatVersion, ManifestDigest: digest}

	if err := Validate(m, l); err != nil {
		t.Errorf("Validate() error = %v, want nil", err)
	}
}

func TestValidateRejectsUnsupportedVersion(t *testing.T) {
	m := specManifest(artifactSpec{"a", "host/x/a", "v1.0.0"})
	l := &Lock{Version: 999}

	if err := Validate(m, l); err == nil {
		t.Fatal("Validate() error = nil, want error for unsupported lock version")
	}
}

func TestValidateRejectsStaleManifestDigest(t *testing.T) {
	m := specManifest(artifactSpec{"a", "host/x/a", "v1.0.0"})
	l := &Lock{Version: FormatVersion, ManifestDigest: "sha256:stale"}

	if err := Validate(m, l); err == nil {
		t.Fatal("Validate() error = nil, want error for a stale manifest digest")
	}
}

func TestGenerateRecordsAllFields(t *testing.T) {
	bundleA := buildTarGz(t, map[string]string{"a.txt": "a-content"})
	bundleB := buildTarGz(t, map[string]string{"b.txt": "b-content"})
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", bundleA, dep("host/x/b", "v1.0.0")),
		coord("host/x/b", "v1.0.0"): memEntry("host/x/b", "v1.0.0", bundleB),
	}
	p := provider.NewMemoryProvider(entries)
	resolved, err := resolver.New(p).Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}

	m := specManifest(
		artifactSpec{"a", "host/x/a", "v1.0.0"},
		artifactSpec{"b", "host/x/b", "v1.0.0"},
	)

	l, err := Generate(context.Background(), m, resolved, p)
	if err != nil {
		t.Fatalf("Generate() error = %v, want nil", err)
	}

	if l.Version != FormatVersion {
		t.Errorf("Version = %d, want %d", l.Version, FormatVersion)
	}
	wantManifestDigest, err := ManifestDigest(m)
	if err != nil {
		t.Fatalf("ManifestDigest() error = %v", err)
	}
	if l.ManifestDigest != wantManifestDigest {
		t.Errorf("ManifestDigest = %q, want %q", l.ManifestDigest, wantManifestDigest)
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
	if entryA.Type != "skill" {
		t.Errorf("entryA.Type = %q, want %q", entryA.Type, "skill")
	}
	if entryA.Commit != "commitsha-v1.0.0" {
		t.Errorf("entryA.Commit = %q, want %q", entryA.Commit, "commitsha-v1.0.0")
	}
	if want := sha256Hex(bundleA); entryA.ArchiveDigest != want {
		t.Errorf("entryA.ArchiveDigest = %q, want %q", entryA.ArchiveDigest, want)
	}
	if entryA.ContentDigest == "" {
		t.Error("entryA.ContentDigest is empty")
	}
	if want := sha256Hex(bundleB); entryB.ArchiveDigest != want {
		t.Errorf("entryB.ArchiveDigest = %q, want %q", entryB.ArchiveDigest, want)
	}
}

func TestGenerateContentDigestReflectsExtractedFiles(t *testing.T) {
	bundle := buildTarGz(t, map[string]string{"same-name.txt": "version-1"})
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", bundle),
	}
	p := provider.NewMemoryProvider(entries)
	resolved, err := resolver.New(p).Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	m := specManifest(artifactSpec{"a", "host/x/a", "v1.0.0"})
	l, err := Generate(context.Background(), m, resolved, p)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	bundle2 := buildTarGz(t, map[string]string{"same-name.txt": "version-2"})
	entries2 := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", bundle2),
	}
	p2 := provider.NewMemoryProvider(entries2)
	resolved2, err := resolver.New(p2).Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	l2, err := Generate(context.Background(), m, resolved2, p2)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	if l.Artifacts[0].ContentDigest == l2.Artifacts[0].ContentDigest {
		t.Error("ContentDigest did not change when extracted file content changed")
	}
}

func buildGraphEntries(name string) map[provider.Coordinates]provider.MemoryEntry {
	switch name {
	case "chain":
		return map[provider.Coordinates]provider.MemoryEntry{
			coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", []byte{}, dep("host/x/b", "v1.0.0")),
			coord("host/x/b", "v1.0.0"): memEntry("host/x/b", "v1.0.0", []byte{}, dep("host/x/c", "v1.0.0")),
			coord("host/x/c", "v1.0.0"): memEntry("host/x/c", "v1.0.0", []byte{}),
		}
	case "diamond":
		return map[provider.Coordinates]provider.MemoryEntry{
			coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", []byte{}, dep("host/x/b", "v1.0.0"), dep("host/x/c", "v1.0.0")),
			coord("host/x/b", "v1.0.0"): memEntry("host/x/b", "v1.0.0", []byte{}, dep("host/x/d", "v1.0.0")),
			coord("host/x/c", "v1.0.0"): memEntry("host/x/c", "v1.0.0", []byte{}, dep("host/x/d", "v1.0.0")),
			coord("host/x/d", "v1.0.0"): memEntry("host/x/d", "v1.0.0", []byte{}),
		}
	default: // "multi-root"
		return map[provider.Coordinates]provider.MemoryEntry{
			coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", []byte{}),
			coord("host/x/b", "v1.0.0"): memEntry("host/x/b", "v1.0.0", []byte{}),
		}
	}
}

// tarGzEntries rebuilds buildGraphEntries with real tar.gz bundles (so
// Generate's content-digest extraction succeeds), keyed the same way.
func tarGzEntries(t *testing.T, name string) map[provider.Coordinates]provider.MemoryEntry {
	t.Helper()
	raw := buildGraphEntries(name)
	out := make(map[provider.Coordinates]provider.MemoryEntry, len(raw))
	for c, e := range raw {
		e.Bundle = buildTarGz(t, map[string]string{"f.txt": c.Package})
		out[c] = e
	}
	return out
}

func rootsFor(name string) []provider.Coordinates {
	switch name {
	case "multi-root":
		return []provider.Coordinates{coord("host/x/a", "v1.0.0"), coord("host/x/b", "v1.0.0")}
	default:
		return []provider.Coordinates{coord("host/x/a", "v1.0.0")}
	}
}

func manifestFor(name string) *manifest.Manifest {
	switch name {
	case "chain":
		return specManifest(
			artifactSpec{"a", "host/x/a", "v1.0.0"},
			artifactSpec{"b", "host/x/b", "v1.0.0"},
			artifactSpec{"c", "host/x/c", "v1.0.0"},
		)
	case "diamond":
		return specManifest(
			artifactSpec{"a", "host/x/a", "v1.0.0"},
			artifactSpec{"b", "host/x/b", "v1.0.0"},
			artifactSpec{"c", "host/x/c", "v1.0.0"},
			artifactSpec{"d", "host/x/d", "v1.0.0"},
		)
	default: // "multi-root"
		return specManifest(
			artifactSpec{"a", "host/x/a", "v1.0.0"},
			artifactSpec{"b", "host/x/b", "v1.0.0"},
		)
	}
}

func TestMarshalByteIdenticalAcrossRepeatedGeneration(t *testing.T) {
	for _, name := range []string{"chain", "diamond", "multi-root"} {
		name := name
		t.Run(name, func(t *testing.T) {
			entries := tarGzEntries(t, name)
			roots := rootsFor(name)
			m := manifestFor(name)

			gen := func() []byte {
				p := provider.NewMemoryProvider(entries)
				resolved, err := resolver.New(p).Resolve(context.Background(), roots)
				if err != nil {
					t.Fatalf("Resolve() error = %v, want nil", err)
				}
				l, err := Generate(context.Background(), m, resolved, p)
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

func TestGeneratePropagatesDigestError(t *testing.T) {
	m := specManifest(artifactSpec{"missing", "host/x/missing", "v1.0.0"})
	p := provider.NewMemoryProvider(nil) // no entries -> every lookup fails
	resolved := []resolver.ResolvedArtifact{
		{Coordinates: coord("host/x/missing", "v1.0.0"), Resolved: provider.ResolvedVersion{Package: "host/x/missing", Version: "v1.0.0"}},
	}

	_, err := Generate(context.Background(), m, resolved, p)
	if err == nil {
		t.Fatal("Generate() error = nil, want error when DownloadBundle fails")
	}
	if !strings.Contains(err.Error(), "host/x/missing") {
		t.Errorf("error = %q, want it to mention host/x/missing", err.Error())
	}
}

// brokenDownloadProvider wraps a MemoryProvider but always fails
// DownloadBundle.
type brokenDownloadProvider struct {
	*provider.MemoryProvider
}

func (b *brokenDownloadProvider) DownloadBundle(context.Context, provider.ResolvedVersion) (io.ReadCloser, error) {
	return nil, errors.New("simulated download failure")
}

func TestGeneratePropagatesChecksumError(t *testing.T) {
	bundle := buildTarGz(t, map[string]string{"a.txt": "a"})
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", bundle),
	}
	p := &brokenDownloadProvider{MemoryProvider: provider.NewMemoryProvider(entries)}

	resolved, err := resolver.New(p).Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}

	m := specManifest(artifactSpec{"a", "host/x/a", "v1.0.0"})
	_, err = Generate(context.Background(), m, resolved, p)
	if err == nil {
		t.Fatal("Generate() error = nil, want error when DownloadBundle fails")
	}
	if !strings.Contains(err.Error(), "host/x/a") {
		t.Errorf("error = %q, want it to mention host/x/a", err.Error())
	}
}

func TestResolveGraphMatchesCanonicalOrder(t *testing.T) {
	entries := tarGzEntries(t, "chain")
	m := manifestFor("chain")

	graphResult, err := graph.Build(m)
	if err != nil {
		t.Fatalf("graph.Build() error = %v", err)
	}

	p := provider.NewMemoryProvider(entries)
	resolved, err := ResolveGraph(context.Background(), m, graphResult, p)
	if err != nil {
		t.Fatalf("ResolveGraph() error = %v", err)
	}
	if len(resolved) != 3 {
		t.Fatalf("len(resolved) = %d, want 3", len(resolved))
	}
	// graph.Nodes() is sorted by (Package, Version): a, b, c.
	if resolved[0].Coordinates.Package != "host/x/a" || resolved[1].Coordinates.Package != "host/x/b" || resolved[2].Coordinates.Package != "host/x/c" {
		t.Errorf("order = %v, want [a, b, c] sorted by coordinate", resolved)
	}
	for _, ra := range resolved {
		if ra.Manifest.Type != "skill" {
			t.Errorf("Manifest.Type = %q, want %q for %s", ra.Manifest.Type, "skill", ra.Coordinates.Package)
		}
	}
}

func TestResolveGraphPropagatesResolveError(t *testing.T) {
	m := manifestFor("multi-root")
	graphResult, err := graph.Build(m)
	if err != nil {
		t.Fatalf("graph.Build() error = %v", err)
	}

	p := provider.NewMemoryProvider(nil) // no entries -> ResolveVersion fails
	if _, err := ResolveGraph(context.Background(), m, graphResult, p); err == nil {
		t.Fatal("ResolveGraph() error = nil, want error when ResolveVersion fails")
	}
}

func TestParseRoundTripsWithMarshal(t *testing.T) {
	bundleA := buildTarGz(t, map[string]string{"a.txt": "a"})
	bundleB := buildTarGz(t, map[string]string{"b.txt": "b"})
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): memEntry("host/x/a", "v1.0.0", bundleA, dep("host/x/b", "v1.0.0")),
		coord("host/x/b", "v1.0.0"): memEntry("host/x/b", "v1.0.0", bundleB),
	}
	p := provider.NewMemoryProvider(entries)
	resolved, err := resolver.New(p).Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}
	m := specManifest(
		artifactSpec{"a", "host/x/a", "v1.0.0"},
		artifactSpec{"b", "host/x/b", "v1.0.0"},
	)
	original, err := Generate(context.Background(), m, resolved, p)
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

	if parsed.Version != original.Version || parsed.ManifestDigest != original.ManifestDigest {
		t.Errorf("parsed top-level fields = %+v, want to match original %+v", parsed, original)
	}
	if len(parsed.Artifacts) != len(original.Artifacts) {
		t.Fatalf("len(parsed.Artifacts) = %d, want %d", len(parsed.Artifacts), len(original.Artifacts))
	}
	for i := range original.Artifacts {
		o, pa := original.Artifacts[i], parsed.Artifacts[i]
		if o != pa {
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
