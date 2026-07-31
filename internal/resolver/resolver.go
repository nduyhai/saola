// Package resolver walks an artifact's transitive dependency graph via an
// ArtifactProvider, producing a deterministic, dependency-first resolution
// or an explicit cycle/conflict error. It has no network concerns of its
// own — it depends only on the ArtifactProvider interface.
package resolver

import (
	"context"
	"fmt"
	"strings"

	"github.com/saola-ai/saola/internal/provider"
)

// rootRequirer names the origin of a root Coordinates, for error messages.
const rootRequirer = "the project"

// Version identifies which resolver algorithm version produced a given
// resolution. Consumers (e.g. a lock file) record this so a future change
// to resolution semantics is explicit rather than silent.
const Version = "1"

// ResolvedArtifact is one node in a resolved dependency graph.
type ResolvedArtifact struct {
	Coordinates provider.Coordinates
	Resolved    provider.ResolvedVersion
	Manifest    provider.ArtifactManifest
}

// CycleError indicates a dependency cycle was detected. Path lists the
// packages in the cycle, in traversal order, ending back at the package
// that closes the loop.
type CycleError struct {
	Path []string
}

func (e *CycleError) Error() string {
	return fmt.Sprintf("dependency cycle detected: %s", strings.Join(e.Path, " -> "))
}

// ConflictError indicates two requirers pinned the same package to
// different versions.
type ConflictError struct {
	Package         string
	Version         string
	RequiredBy      string
	OtherVersion    string
	OtherRequiredBy string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("version conflict for %s: %s requires %s, but %s requires %s",
		e.Package, e.RequiredBy, e.Version, e.OtherRequiredBy, e.OtherVersion)
}

// Resolver walks an artifact's transitive dependencies via an
// ArtifactProvider.
type Resolver struct {
	Provider provider.ArtifactProvider
}

// New builds a Resolver backed by p.
func New(p provider.ArtifactProvider) *Resolver {
	return &Resolver{Provider: p}
}

// claim records which requirer first pinned a package to a version.
type claim struct {
	version    string
	requiredBy string
}

type resolveState struct {
	provider provider.ArtifactProvider
	claims   map[string]claim
	onStack  map[string]bool
	order    []ResolvedArtifact
}

// Resolve walks the transitive dependency graph starting from roots,
// returning a dependency-first (topological) ordered list — every
// dependency appears before whatever depends on it — or the first
// cycle/conflict/provider error encountered.
func (r *Resolver) Resolve(ctx context.Context, roots []provider.Coordinates) ([]ResolvedArtifact, error) {
	s := &resolveState{
		provider: r.Provider,
		claims:   make(map[string]claim),
		onStack:  make(map[string]bool),
	}

	for _, root := range roots {
		if err := s.visit(ctx, root, rootRequirer, nil); err != nil {
			return nil, err
		}
	}

	return s.order, nil
}

func (s *resolveState) visit(ctx context.Context, coords provider.Coordinates, requiredBy string, path []string) error {
	pkg := coords.Package

	if s.onStack[pkg] {
		return &CycleError{Path: appendPath(path, pkg)}
	}

	if existing, ok := s.claims[pkg]; ok {
		if existing.version != coords.Version {
			return &ConflictError{
				Package:         pkg,
				Version:         existing.version,
				RequiredBy:      existing.requiredBy,
				OtherVersion:    coords.Version,
				OtherRequiredBy: requiredBy,
			}
		}
		return nil
	}

	s.claims[pkg] = claim{version: coords.Version, requiredBy: requiredBy}
	s.onStack[pkg] = true
	defer delete(s.onStack, pkg)

	resolved, err := s.provider.ResolveVersion(ctx, coords)
	if err != nil {
		return fmt.Errorf("resolve %s@%s: %w", pkg, coords.Version, err)
	}

	m, err := s.provider.FetchManifest(ctx, resolved)
	if err != nil {
		return fmt.Errorf("fetch manifest %s@%s: %w", pkg, coords.Version, err)
	}

	childPath := appendPath(path, pkg)
	for _, d := range m.Dependencies {
		depCoords := provider.Coordinates{Package: d.Package, Version: d.Version}
		if err := s.visit(ctx, depCoords, pkg, childPath); err != nil {
			return err
		}
	}

	s.order = append(s.order, ResolvedArtifact{Coordinates: coords, Resolved: resolved, Manifest: m})
	return nil
}

// appendPath returns a new slice — path with pkg appended — without
// aliasing path's backing array, so sibling recursive calls sharing the
// same parent path can't corrupt each other's view of it.
func appendPath(path []string, pkg string) []string {
	newPath := make([]string, len(path)+1)
	copy(newPath, path)
	newPath[len(path)] = pkg
	return newPath
}
