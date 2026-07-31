// Package graph builds a canonical, deterministic dependency graph purely
// from a manifest's own declared artifacts and their direct dependency
// declarations. It has no dependency on Cobra, filesystem operations,
// HTTP, or GitHub response types — its only input is an already-parsed
// *manifest.Manifest.
//
// The graph is closed: every dependency target must exactly match some
// other top-level artifact's package+version coordinate declared in the
// same manifest. This phase does not discover dependencies remotely or
// from downloaded artifact content — see docs/adr/0002 for the rationale.
package graph

import (
	"errors"
	"fmt"
	"sort"

	"github.com/nduyhai/saola/internal/manifest"
)

// Node is one artifact in the dependency graph, identified by its
// canonical package coordinate (package path + exact version) rather than
// its manifest-author-chosen Name.
type Node struct {
	Package      string
	Version      string
	Name         string
	Dependencies []manifest.Dependency
}

// Graph is a validated, deterministic dependency graph.
type Graph struct {
	nodes     map[manifest.Dependency]Node
	order     []manifest.Dependency    // sorted by (Package, Version); canonical order
	byPackage map[string]manifest.Dependency
}

// Nodes returns every node in the graph, sorted by (Package, Version)
// regardless of the order artifacts were declared in the manifest.
func (g *Graph) Nodes() []Node {
	nodes := make([]Node, len(g.order))
	for i, c := range g.order {
		nodes[i] = g.nodes[c]
	}
	return nodes
}

// DuplicateDeclarationError indicates two or more top-level artifacts
// (different Names) declare the identical package+version coordinate.
type DuplicateDeclarationError struct {
	Package string
	Version string
	Names   []string // sorted
}

func (e *DuplicateDeclarationError) Error() string {
	return fmt.Sprintf("duplicate declaration of %s@%s by artifacts: %v", e.Package, e.Version, e.Names)
}

// VersionRequest names one requester of a specific version of a package.
type VersionRequest struct {
	Version     string
	RequestedBy string
}

// VersionConflictError indicates the same package is referenced (as a
// root artifact and/or as a dependency target) at more than one distinct
// version.
type VersionConflictError struct {
	Package  string
	Requests []VersionRequest // sorted by (Version, RequestedBy)
}

func (e *VersionConflictError) Error() string {
	return fmt.Sprintf("version conflict for %s: %v", e.Package, e.Requests)
}

// UnknownDependencyError indicates a dependency declaration refers to a
// package+version that no top-level manifest artifact declares. Saola does
// not perform remote dependency discovery in this phase — see
// docs/adr/0002.
type UnknownDependencyError struct {
	Package     string
	Version     string
	RequestedBy string
}

func (e *UnknownDependencyError) Error() string {
	return fmt.Sprintf("unknown dependency %s@%s requested by %s (not declared as a top-level artifact in this manifest)", e.Package, e.Version, e.RequestedBy)
}

// CycleError indicates a dependency cycle was detected. Path lists the
// packages in the cycle, in traversal order, ending back at the package
// that closes the loop.
type CycleError struct {
	Path []string
}

func (e *CycleError) Error() string {
	out := ""
	for i, p := range e.Path {
		if i > 0 {
			out += " -> "
		}
		out += p
	}
	return "dependency cycle detected: " + out
}

func less(a, b manifest.Dependency) bool {
	if a.Package != b.Package {
		return a.Package < b.Package
	}
	return a.Version < b.Version
}

// Build constructs a validated Graph from m. Duplicate-declaration,
// version-conflict, and unknown-dependency violations are aggregated (via
// errors.Join) so every issue is reported in one pass.
func Build(m *manifest.Manifest) (*Graph, error) {
	byCoordinate := make(map[manifest.Dependency][]string, len(m.Artifacts))
	for _, a := range m.Artifacts {
		c := manifest.Dependency{Package: a.Package, Version: a.Version}
		byCoordinate[c] = append(byCoordinate[c], a.Name)
	}

	var errs []error
	errs = append(errs, duplicateDeclarationErrors(byCoordinate)...)

	packageVersions, requesters := collectVersionRequests(m)
	conflictErrs, conflictedPackages := versionConflictErrors(packageVersions, requesters)
	errs = append(errs, conflictErrs...)

	errs = append(errs, unknownDependencyErrors(m, byCoordinate, conflictedPackages)...)

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	g := construct(m, byCoordinate)
	if err := g.detectCycles(); err != nil {
		return nil, err
	}
	return g, nil
}

// detectCycles walks every node via DFS, reporting the first cycle found
// (an on-stack check performed before the visited check, so a node still
// mid-recursion is always treated as a cycle rather than a harmless
// revisit).
func (g *Graph) detectCycles() error {
	onStack := make(map[manifest.Dependency]bool)
	visited := make(map[manifest.Dependency]bool)

	var visit func(c manifest.Dependency, path []string) error
	visit = func(c manifest.Dependency, path []string) error {
		if onStack[c] {
			return &CycleError{Path: appendPath(path, c.Package)}
		}
		if visited[c] {
			return nil
		}

		onStack[c] = true
		defer delete(onStack, c)

		newPath := appendPath(path, c.Package)
		for _, dep := range g.nodes[c].Dependencies {
			if err := visit(dep, newPath); err != nil {
				return err
			}
		}

		visited[c] = true
		return nil
	}

	for _, c := range g.order {
		if !visited[c] {
			if err := visit(c, nil); err != nil {
				return err
			}
		}
	}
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

func duplicateDeclarationErrors(byCoordinate map[manifest.Dependency][]string) []error {
	var coords []manifest.Dependency
	for c := range byCoordinate {
		coords = append(coords, c)
	}
	sort.Slice(coords, func(i, j int) bool { return less(coords[i], coords[j]) })

	var errs []error
	for _, c := range coords {
		names := byCoordinate[c]
		if len(names) <= 1 {
			continue
		}
		sorted := append([]string(nil), names...)
		sort.Strings(sorted)
		errs = append(errs, &DuplicateDeclarationError{Package: c.Package, Version: c.Version, Names: sorted})
	}
	return errs
}

func collectVersionRequests(m *manifest.Manifest) (map[string]map[string]bool, map[manifest.Dependency][]string) {
	packageVersions := make(map[string]map[string]bool)
	requesters := make(map[manifest.Dependency][]string)

	add := func(pkg, version, requestedBy string) {
		if packageVersions[pkg] == nil {
			packageVersions[pkg] = make(map[string]bool)
		}
		packageVersions[pkg][version] = true
		c := manifest.Dependency{Package: pkg, Version: version}
		requesters[c] = append(requesters[c], requestedBy)
	}

	for _, a := range m.Artifacts {
		add(a.Package, a.Version, "root:"+a.Name)
	}
	for _, a := range m.Artifacts {
		for _, d := range a.Dependencies {
			add(d.Package, d.Version, "dependency of "+a.Name)
		}
	}

	return packageVersions, requesters
}

func versionConflictErrors(packageVersions map[string]map[string]bool, requesters map[manifest.Dependency][]string) ([]error, map[string]bool) {
	var packages []string
	for pkg := range packageVersions {
		packages = append(packages, pkg)
	}
	sort.Strings(packages)

	var errs []error
	conflicted := make(map[string]bool)
	for _, pkg := range packages {
		versions := packageVersions[pkg]
		if len(versions) <= 1 {
			continue
		}
		conflicted[pkg] = true

		var versionList []string
		for v := range versions {
			versionList = append(versionList, v)
		}
		sort.Strings(versionList)

		var requests []VersionRequest
		for _, v := range versionList {
			by := append([]string(nil), requesters[manifest.Dependency{Package: pkg, Version: v}]...)
			sort.Strings(by)
			for _, b := range by {
				requests = append(requests, VersionRequest{Version: v, RequestedBy: b})
			}
		}
		errs = append(errs, &VersionConflictError{Package: pkg, Requests: requests})
	}
	return errs, conflicted
}

func unknownDependencyErrors(m *manifest.Manifest, byCoordinate map[manifest.Dependency][]string, conflictedPackages map[string]bool) []error {
	type unknown struct {
		pkg, version, requestedBy string
	}
	var found []unknown
	for _, a := range m.Artifacts {
		for _, d := range a.Dependencies {
			c := manifest.Dependency{Package: d.Package, Version: d.Version}
			if _, ok := byCoordinate[c]; ok {
				continue // matches a declared top-level artifact exactly
			}
			if conflictedPackages[d.Package] {
				continue // already reported as a version conflict — same root cause
			}
			found = append(found, unknown{pkg: d.Package, version: d.Version, requestedBy: "dependency of " + a.Name})
		}
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].pkg != found[j].pkg {
			return found[i].pkg < found[j].pkg
		}
		if found[i].version != found[j].version {
			return found[i].version < found[j].version
		}
		return found[i].requestedBy < found[j].requestedBy
	})

	var errs []error
	for _, u := range found {
		errs = append(errs, &UnknownDependencyError{Package: u.pkg, Version: u.version, RequestedBy: u.requestedBy})
	}
	return errs
}

func construct(m *manifest.Manifest, byCoordinate map[manifest.Dependency][]string) *Graph {
	nameFor := make(map[manifest.Dependency]string, len(m.Artifacts))
	depsFor := make(map[manifest.Dependency][]manifest.Dependency, len(m.Artifacts))
	for _, a := range m.Artifacts {
		c := manifest.Dependency{Package: a.Package, Version: a.Version}
		nameFor[c] = a.Name
		deps := append([]manifest.Dependency(nil), a.Dependencies...)
		sort.Slice(deps, func(i, j int) bool { return less(deps[i], deps[j]) })
		depsFor[c] = dedupe(deps)
	}

	var order []manifest.Dependency
	for c := range byCoordinate {
		order = append(order, c)
	}
	sort.Slice(order, func(i, j int) bool { return less(order[i], order[j]) })

	nodes := make(map[manifest.Dependency]Node, len(order))
	byPackage := make(map[string]manifest.Dependency, len(order))
	for _, c := range order {
		nodes[c] = Node{
			Package:      c.Package,
			Version:      c.Version,
			Name:         nameFor[c],
			Dependencies: depsFor[c],
		}
		byPackage[c.Package] = c
	}

	return &Graph{nodes: nodes, order: order, byPackage: byPackage}
}

func dedupe(deps []manifest.Dependency) []manifest.Dependency {
	if len(deps) == 0 {
		return nil
	}
	out := deps[:1]
	for _, d := range deps[1:] {
		if d != out[len(out)-1] {
			out = append(out, d)
		}
	}
	return out
}
