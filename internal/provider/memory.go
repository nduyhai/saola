package provider

import (
	"bytes"
	"context"
	"fmt"
	"io"
)

// MemoryEntry is the canned data a MemoryProvider returns for one set of
// Coordinates.
type MemoryEntry struct {
	Resolved   ResolvedVersion
	Manifest   ArtifactManifest
	Bundle     []byte
	Provenance Provenance
}

// MemoryProvider is an in-memory ArtifactProvider backed by canned entries.
// It exists so domain logic and tests can depend on ArtifactProvider without
// a real registry backend.
type MemoryProvider struct {
	entries map[Coordinates]MemoryEntry
}

var _ ArtifactProvider = (*MemoryProvider)(nil)

// NewMemoryProvider builds a MemoryProvider serving entries, keyed by the
// Coordinates each entry corresponds to.
func NewMemoryProvider(entries map[Coordinates]MemoryEntry) *MemoryProvider {
	return &MemoryProvider{entries: entries}
}

func (p *MemoryProvider) lookup(pkg, version string) (MemoryEntry, error) {
	e, ok := p.entries[Coordinates{Package: pkg, Version: version}]
	if !ok {
		return MemoryEntry{}, fmt.Errorf("memory provider: no entry for %s@%s", pkg, version)
	}
	return e, nil
}

// ResolveVersion implements ArtifactProvider.
func (p *MemoryProvider) ResolveVersion(_ context.Context, coords Coordinates) (ResolvedVersion, error) {
	e, err := p.lookup(coords.Package, coords.Version)
	if err != nil {
		return ResolvedVersion{}, err
	}
	return e.Resolved, nil
}

// FetchManifest implements ArtifactProvider.
func (p *MemoryProvider) FetchManifest(_ context.Context, resolved ResolvedVersion) (ArtifactManifest, error) {
	e, err := p.lookup(resolved.Package, resolved.Version)
	if err != nil {
		return ArtifactManifest{}, err
	}
	return e.Manifest, nil
}

// DownloadBundle implements ArtifactProvider.
func (p *MemoryProvider) DownloadBundle(_ context.Context, resolved ResolvedVersion) (io.ReadCloser, error) {
	e, err := p.lookup(resolved.Package, resolved.Version)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(e.Bundle)), nil
}

// Provenance implements ArtifactProvider.
func (p *MemoryProvider) Provenance(_ context.Context, resolved ResolvedVersion) (Provenance, error) {
	e, err := p.lookup(resolved.Package, resolved.Version)
	if err != nil {
		return Provenance{}, err
	}
	return e.Provenance, nil
}
