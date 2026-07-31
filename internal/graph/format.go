package graph

import (
	"encoding/json"
	"fmt"
	"strings"
)

// FormatText renders g as a deterministic, human-readable adjacency
// listing: every node (sorted by package+version), followed by its own
// sorted direct dependencies, or "(no dependencies)" if it has none.
func FormatText(g *Graph) string {
	var b strings.Builder
	for _, n := range g.Nodes() {
		fmt.Fprintf(&b, "%s@%s (%s)\n", n.Package, n.Version, n.Name)
		if len(n.Dependencies) == 0 {
			b.WriteString("  (no dependencies)\n")
			continue
		}
		for _, d := range n.Dependencies {
			fmt.Fprintf(&b, "  -> %s@%s\n", d.Package, d.Version)
		}
	}
	return b.String()
}

// jsonGraph is the documented, deterministic JSON schema for a Graph:
//
//	{
//	  "nodes": [
//	    {
//	      "package": "host/owner/repo",
//	      "version": "vX.Y.Z",
//	      "name": "artifact name",
//	      "dependencies": [{"package": "...", "version": "..."}, ...]
//	    },
//	    ...
//	  ]
//	}
//
// nodes is always sorted by (package, version); each node's dependencies
// list is sorted the same way. dependencies is always an array, never
// null, even when a node has none.
type jsonGraph struct {
	Nodes []jsonNode `json:"nodes"`
}

type jsonNode struct {
	Package      string           `json:"package"`
	Version      string           `json:"version"`
	Name         string           `json:"name"`
	Dependencies []jsonDependency `json:"dependencies"`
}

type jsonDependency struct {
	Package string `json:"package"`
	Version string `json:"version"`
}

// FormatWhy renders a WhyResult as deterministic, human-readable text.
func FormatWhy(r WhyResult) string {
	var b strings.Builder
	if r.DeclaredDirect {
		fmt.Fprintf(&b, "%s@%s (%s) is declared directly as a top-level artifact.\n", r.Package, r.Version, r.Name)
	}
	if len(r.Paths) == 0 {
		b.WriteString("No other artifact depends on it.\n")
		return b.String()
	}
	fmt.Fprintf(&b, "Reached via %d dependency path(s):\n", len(r.Paths))
	for _, path := range r.Paths {
		for i, c := range path {
			if i > 0 {
				b.WriteString(" -> ")
			}
			fmt.Fprintf(&b, "%s@%s", c.Package, c.Version)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// MarshalJSON renders g as indented, deterministic JSON per the jsonGraph
// schema documented above.
func MarshalJSON(g *Graph) ([]byte, error) {
	nodes := g.Nodes()
	out := jsonGraph{Nodes: make([]jsonNode, len(nodes))}
	for i, n := range nodes {
		deps := make([]jsonDependency, len(n.Dependencies))
		for j, d := range n.Dependencies {
			deps[j] = jsonDependency{Package: d.Package, Version: d.Version}
		}
		out.Nodes[i] = jsonNode{
			Package:      n.Package,
			Version:      n.Version,
			Name:         n.Name,
			Dependencies: deps,
		}
	}
	return json.MarshalIndent(out, "", "  ")
}
