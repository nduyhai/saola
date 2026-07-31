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
