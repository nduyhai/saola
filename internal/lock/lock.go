// Package lock generates and parses saola.lock: a deterministic snapshot
// of a resolved dependency graph, recording each artifact's exact
// coordinate, resolved commit SHA, and both an archive digest (of the raw
// downloaded bundle) and a content digest (of the bundle's extracted file
// tree), plus a digest of the manifest content the lock was generated
// from. See docs/adr/0003 for the format rationale.
package lock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/saola-ai/saola/internal/archive"
	"github.com/saola-ai/saola/internal/graph"
	"github.com/saola-ai/saola/internal/manifest"
	"github.com/saola-ai/saola/internal/provider"
	"github.com/saola-ai/saola/internal/resolver"
	"github.com/saola-ai/saola/internal/treedigest"
	"gopkg.in/yaml.v3"
)

// FormatVersion is the saola.lock schema version.
const FormatVersion = 1

// Lock is a deterministic snapshot of a fully-resolved dependency graph.
type Lock struct {
	Version        int     `yaml:"version"`
	ManifestDigest string  `yaml:"manifestDigest"`
	Artifacts      []Entry `yaml:"artifacts"`
}

// Entry records one resolved artifact.
type Entry struct {
	Name    string `yaml:"name"`
	Type    string `yaml:"type"`
	Package string `yaml:"package"`
	Version string `yaml:"version"`
	// Commit is the resolved, immutable Git commit SHA the requested
	// Version tag pointed to at lock time.
	Commit string `yaml:"commit"`
	// ArchiveDigest is a SHA-256 digest of the raw downloaded bundle bytes,
	// formatted as "sha256:<hex>".
	ArchiveDigest string `yaml:"archiveDigest"`
	// ContentDigest is a SHA-256 digest of the bundle's extracted file
	// tree (see internal/treedigest), formatted as "sha256:<hex>". It is
	// computed once, at lock time, by extracting the bundle into a scratch
	// directory purely to hash it — never installed there — so later
	// verification always compares installed content against a value fixed
	// independently of the install step that produced it.
	ContentDigest string `yaml:"contentDigest"`
}

// Validate checks that l's schema version is supported and that its
// recorded manifest digest matches m's current semantic content. It
// returns an error describing which check failed, or nil if l is
// consistent with m. It performs no I/O and never mutates l or m.
func Validate(m *manifest.Manifest, l *Lock) error {
	if l.Version != FormatVersion {
		return fmt.Errorf("unsupported lock version %d (expected %d)", l.Version, FormatVersion)
	}
	wantDigest, err := ManifestDigest(m)
	if err != nil {
		return err
	}
	if l.ManifestDigest != wantDigest {
		return fmt.Errorf("stale lock: manifest digest %s does not match lock's recorded digest %s (run saola lock)", wantDigest, l.ManifestDigest)
	}
	return nil
}

// ManifestDigest computes a deterministic digest of m's semantic content —
// artifact identity, type, version, and dependency declarations — from a
// canonical JSON encoding of the parsed struct, not the raw YAML file
// bytes. This makes the digest invariant to comments, whitespace, and key
// ordering in the source file, while still changing whenever the
// manifest's actual meaning changes: struct field order is fixed by Go's
// encoding/json, and Manifest contains no maps, so encoding the same
// parsed value always produces byte-identical JSON.
func ManifestDigest(m *manifest.Manifest) (string, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("canonicalize manifest: %w", err)
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// ResolveGraph resolves every node in a closed dependency graph (see
// internal/graph) directly against p, without walking transitive
// dependencies via internal/resolver — the graph's own closure (see
// docs/adr/0002) already proves there is nothing transitively
// undiscovered beyond what the manifest declares. Each node's
// dependencies are taken directly from the corresponding manifest
// artifact rather than refetched from the provider's own FetchManifest.
func ResolveGraph(ctx context.Context, m *manifest.Manifest, g *graph.Graph, p provider.ArtifactProvider) ([]resolver.ResolvedArtifact, error) {
	byCoordinate := make(map[manifest.Dependency]manifest.Artifact, len(m.Artifacts))
	for _, a := range m.Artifacts {
		byCoordinate[manifest.Dependency{Package: a.Package, Version: a.Version}] = a
	}

	nodes := g.Nodes()
	out := make([]resolver.ResolvedArtifact, 0, len(nodes))
	for _, n := range nodes {
		key := manifest.Dependency{Package: n.Package, Version: n.Version}
		a, ok := byCoordinate[key]
		if !ok {
			return nil, fmt.Errorf("resolve graph: %s@%s has no corresponding top-level artifact", n.Package, n.Version)
		}

		coords := provider.Coordinates{Package: a.Package, Version: a.Version}
		resolved, err := p.ResolveVersion(ctx, coords)
		if err != nil {
			return nil, fmt.Errorf("resolve %s@%s: %w", a.Package, a.Version, err)
		}

		out = append(out, resolver.ResolvedArtifact{
			Coordinates: coords,
			Resolved:    resolved,
			Manifest: provider.ArtifactManifest{
				Name:         a.Name,
				Type:         a.Type,
				Version:      a.Version,
				Dependencies: a.Dependencies,
			},
		})
	}
	return out, nil
}

// Generate builds a Lock from an already-resolved set of artifacts,
// downloading and digesting each one's bundle via p. resolved's order is
// preserved as given — callers are responsible for supplying a
// deterministic order (resolver.Resolve's dependency-first order, or
// ResolveGraph's canonical-coordinate order). The resulting Lock
// serializes deterministically: Marshal on two Locks built from the same
// manifest and the same resolved artifacts always produces byte-identical
// output, since Lock and Entry contain only scalars and ordered slices (no
// maps).
func Generate(ctx context.Context, m *manifest.Manifest, resolved []resolver.ResolvedArtifact, p provider.ArtifactProvider) (*Lock, error) {
	manifestDigest, err := ManifestDigest(m)
	if err != nil {
		return nil, err
	}

	entries := make([]Entry, 0, len(resolved))
	for _, ra := range resolved {
		archiveDigest, contentDigest, err := digestBundle(ctx, p, ra.Resolved)
		if err != nil {
			return nil, fmt.Errorf("digest %s@%s: %w", ra.Coordinates.Package, ra.Coordinates.Version, err)
		}

		entries = append(entries, Entry{
			Name:          ra.Manifest.Name,
			Type:          ra.Manifest.Type,
			Package:       ra.Coordinates.Package,
			Version:       ra.Coordinates.Version,
			Commit:        ra.Resolved.Digest,
			ArchiveDigest: archiveDigest,
			ContentDigest: contentDigest,
		})
	}

	return &Lock{
		Version:        FormatVersion,
		ManifestDigest: manifestDigest,
		Artifacts:      entries,
	}, nil
}

// digestBundle downloads resolved's bundle, computing its raw archive
// digest, then extracts it into a scratch directory purely to compute its
// content digest via internal/treedigest — never installing it anywhere.
func digestBundle(ctx context.Context, p provider.ArtifactProvider, resolved provider.ResolvedVersion) (archiveDigest, contentDigest string, err error) {
	rc, err := p.DownloadBundle(ctx, resolved)
	if err != nil {
		return "", "", err
	}
	defer rc.Close()

	tmpFile, err := os.CreateTemp("", "saola-lock-bundle-*")
	if err != nil {
		return "", "", fmt.Errorf("create scratch file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmpFile, h), rc); err != nil {
		tmpFile.Close()
		return "", "", fmt.Errorf("write scratch bundle: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return "", "", fmt.Errorf("write scratch bundle: %w", err)
	}
	archiveDigest = "sha256:" + hex.EncodeToString(h.Sum(nil))

	scratchDir, err := os.MkdirTemp("", "saola-lock-extract-*")
	if err != nil {
		return "", "", fmt.Errorf("create scratch dir: %w", err)
	}
	defer os.RemoveAll(scratchDir)

	f, err := os.Open(tmpPath)
	if err != nil {
		return "", "", fmt.Errorf("reopen scratch bundle: %w", err)
	}
	defer f.Close()

	if err := archive.ExtractTarGz(f, scratchDir); err != nil {
		return "", "", fmt.Errorf("extract for content digest: %w", err)
	}

	contentDigest, err = treedigest.Hash(scratchDir)
	if err != nil {
		return "", "", fmt.Errorf("compute content digest: %w", err)
	}

	return archiveDigest, contentDigest, nil
}

// Marshal serializes l as YAML. Calling Marshal on two Locks built from
// the same manifest and resolved artifacts always produces byte-identical
// output.
func (l *Lock) Marshal() ([]byte, error) {
	return yaml.Marshal(l)
}

// Parse decodes a saola.lock file from r.
func Parse(r io.Reader) (*Lock, error) {
	var l Lock
	if err := yaml.NewDecoder(r).Decode(&l); err != nil {
		return nil, fmt.Errorf("parse lock: %w", err)
	}
	return &l, nil
}
