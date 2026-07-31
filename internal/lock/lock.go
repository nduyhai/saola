// Package lock generates saola.lock: a deterministic snapshot of a resolved
// dependency graph, recording each artifact's exact coordinate, source,
// resolved commit/release identifier, bundle checksum, and direct
// dependencies, plus which resolver version produced the graph.
package lock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"

	"github.com/nduyhai/saola/internal/manifest"
	"github.com/nduyhai/saola/internal/provider"
	"github.com/nduyhai/saola/internal/resolver"
	"gopkg.in/yaml.v3"
)

// FormatVersion is the saola.lock schema version, independent of
// resolver.Version (which identifies the algorithm that produced the
// graph, not the file format that records it).
const FormatVersion = 1

// Lock is a deterministic snapshot of a fully-resolved dependency graph.
type Lock struct {
	LockVersion     int     `yaml:"lockVersion"`
	ResolverVersion string  `yaml:"resolverVersion"`
	Artifacts       []Entry `yaml:"artifacts"`
}

// Entry records one resolved artifact.
type Entry struct {
	// Package and Version are the exact artifact coordinate.
	Package string `yaml:"package"`
	Version string `yaml:"version"`
	// Source is where the artifact was fetched from.
	Source string `yaml:"source"`
	// Digest is the resolved commit or release identifier — an immutable
	// reference, distinct from the mutable Version tag.
	Digest string `yaml:"digest"`
	// Checksum is a SHA-256 digest of the downloaded bundle, formatted as
	// "sha256:<hex>".
	Checksum string `yaml:"checksum"`
	// Dependencies are this artifact's own direct dependencies.
	Dependencies []manifest.Dependency `yaml:"dependencies,omitempty"`
}

// Generate builds a Lock from an already-resolved dependency graph,
// downloading and checksumming each artifact's bundle via p. The resulting
// Lock serializes deterministically: Marshal on two Locks built from the
// same resolved graph always produces byte-identical output, since Lock
// and Entry contain only scalars and ordered slices (no maps), and the
// resolved slice's order is itself already deterministic.
func Generate(ctx context.Context, resolved []resolver.ResolvedArtifact, p provider.ArtifactProvider) (*Lock, error) {
	entries := make([]Entry, 0, len(resolved))

	for _, ra := range resolved {
		prov, err := p.Provenance(ctx, ra.Resolved)
		if err != nil {
			return nil, fmt.Errorf("provenance for %s@%s: %w", ra.Coordinates.Package, ra.Coordinates.Version, err)
		}

		checksum, err := checksumBundle(ctx, p, ra.Resolved)
		if err != nil {
			return nil, fmt.Errorf("checksum for %s@%s: %w", ra.Coordinates.Package, ra.Coordinates.Version, err)
		}

		entries = append(entries, Entry{
			Package:      ra.Coordinates.Package,
			Version:      ra.Coordinates.Version,
			Source:       prov.SourceURL,
			Digest:       ra.Resolved.Digest,
			Checksum:     checksum,
			Dependencies: ra.Manifest.Dependencies,
		})
	}

	return &Lock{
		LockVersion:     FormatVersion,
		ResolverVersion: resolver.Version,
		Artifacts:       entries,
	}, nil
}

func checksumBundle(ctx context.Context, p provider.ArtifactProvider, resolved provider.ResolvedVersion) (string, error) {
	rc, err := p.DownloadBundle(ctx, resolved)
	if err != nil {
		return "", err
	}
	defer rc.Close()

	h := sha256.New()
	if _, err := io.Copy(h, rc); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// Marshal serializes l as YAML. Calling Marshal on two Locks built from the
// same resolved graph always produces byte-identical output.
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
