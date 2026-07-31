// Package provider defines the ArtifactProvider domain interface: the
// pipeline for resolving an artifact's version, fetching its own
// self-declared manifest, downloading its bundle, and recording provenance.
// It is provider-agnostic — a concrete backend (GitHub, GitLab, etc.) is a
// separate implementation of this interface, not yet provided here.
package provider

import (
	"context"
	"io"
	"time"

	"github.com/saola-ai/saola/internal/manifest"
)

// Coordinates identifies an artifact to resolve, by its package path
// (host/owner/repo) and requested version.
type Coordinates struct {
	Package string
	Version string
}

// ResolvedVersion is immutable version metadata: a specific, unchangeable
// reference (Digest) that the requested Version resolves to, distinguishing
// it from a mutable tag that could be force-moved upstream.
type ResolvedVersion struct {
	Package    string
	Version    string
	Digest     string
	ResolvedAt time.Time
}

// ArtifactManifest is the artifact's own self-declared metadata — its name,
// type, version, and direct dependencies — fetched from a well-known file in
// the artifact's own repository, analogous to Go's "$module/@v/$version.mod"
// proxy endpoint. It is distinct from the consuming project's saola.yaml.
type ArtifactManifest struct {
	Name         string                `yaml:"name"`
	Type         string                `yaml:"type"`
	Version      string                `yaml:"version"`
	Dependencies []manifest.Dependency `yaml:"dependencies,omitempty"`
}

// Provenance records where and how an artifact was obtained, for audit.
type Provenance struct {
	Provider  string
	SourceURL string
	Digest    string
	FetchedAt time.Time
}

// ArtifactProvider resolves, describes, and downloads artifacts from a
// registry backend. Every method after ResolveVersion is keyed off the
// ResolvedVersion it returned, not the original Coordinates.
type ArtifactProvider interface {
	// ResolveVersion resolves coords to immutable version metadata.
	ResolveVersion(ctx context.Context, coords Coordinates) (ResolvedVersion, error)
	// FetchManifest fetches the artifact's own self-declared manifest at
	// the resolved version.
	FetchManifest(ctx context.Context, resolved ResolvedVersion) (ArtifactManifest, error)
	// DownloadBundle downloads the artifact's bundle at the resolved
	// version. The caller must close the returned ReadCloser.
	DownloadBundle(ctx context.Context, resolved ResolvedVersion) (io.ReadCloser, error)
	// Provenance returns audit metadata for the resolved version.
	Provenance(ctx context.Context, resolved ResolvedVersion) (Provenance, error)
}
