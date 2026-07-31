package graph

import (
	"fmt"
	"sort"

	"github.com/saola-ai/saola/internal/manifest"
)

// UnknownPackageError indicates a package passed to Why isn't declared as
// a top-level artifact anywhere in the manifest.
type UnknownPackageError struct {
	Package string
}

func (e *UnknownPackageError) Error() string {
	return fmt.Sprintf("unknown package %q (not declared as a top-level artifact in this manifest)", e.Package)
}

// WhyResult explains why a package appears in the dependency graph.
type WhyResult struct {
	Package        string
	Version        string
	Name           string
	DeclaredDirect bool
	// Paths is every distinct dependency path from a different root
	// artifact to this package, sorted deterministically (shortest first,
	// then lexicographically by each hop's package).
	Paths [][]manifest.Dependency
}

// Why reports every dependency path from another root artifact to pkg,
// plus whether pkg is itself declared directly (always true if found,
// since every node in this closed graph model is a top-level artifact).
// It returns an *UnknownPackageError if pkg isn't declared anywhere.
func (g *Graph) Why(pkg string) (WhyResult, error) {
	target, ok := g.byPackage[pkg]
	if !ok {
		return WhyResult{}, &UnknownPackageError{Package: pkg}
	}

	result := WhyResult{
		Package:        target.Package,
		Version:        target.Version,
		Name:           g.nodes[target].Name,
		DeclaredDirect: true,
	}

	var allPaths [][]manifest.Dependency
	for _, root := range g.order {
		if root == target {
			continue
		}
		allPaths = append(allPaths, g.pathsTo(root, target)...)
	}

	sort.Slice(allPaths, func(i, j int) bool {
		a, b := allPaths[i], allPaths[j]
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		for k := range a {
			if a[k] != b[k] {
				return less(a[k], b[k])
			}
		}
		return false
	})

	result.Paths = allPaths
	return result, nil
}

// pathsTo enumerates every simple path from `from` to `target` following
// dependency edges. The graph is already validated acyclic (Build runs
// cycle detection before a Graph is ever returned), so this always
// terminates without needing a visited guard.
func (g *Graph) pathsTo(from, target manifest.Dependency) [][]manifest.Dependency {
	var results [][]manifest.Dependency

	var walk func(current manifest.Dependency, path []manifest.Dependency)
	walk = func(current manifest.Dependency, path []manifest.Dependency) {
		path = appendCoord(path, current)
		if current == target {
			results = append(results, path)
			return
		}
		for _, dep := range g.nodes[current].Dependencies {
			walk(dep, path)
		}
	}

	walk(from, nil)
	return results
}

// appendCoord returns a new slice — path with c appended — without
// aliasing path's backing array, so sibling recursive calls sharing the
// same parent path can't corrupt each other's view of it.
func appendCoord(path []manifest.Dependency, c manifest.Dependency) []manifest.Dependency {
	newPath := make([]manifest.Dependency, len(path)+1)
	copy(newPath, path)
	newPath[len(path)] = c
	return newPath
}
