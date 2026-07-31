package resolver

import (
	"context"
	"fmt"
	"math/rand"
	"testing"

	"github.com/saola-ai/saola/internal/manifest"
	"github.com/saola-ai/saola/internal/provider"
)

// buildRandomDAG builds a deterministic random DAG of numNodes packages,
// where each node i>0 may depend on 0..maxDeps randomly chosen
// lower-indexed nodes — acyclic by construction, since every edge points
// strictly backward in index order.
func buildRandomDAG(rng *rand.Rand, numNodes, maxDeps int) (map[provider.Coordinates]provider.MemoryEntry, []provider.Coordinates) {
	names := make([]string, numNodes)
	for i := range names {
		names[i] = fmt.Sprintf("host/x/pkg%d", i)
	}

	entries := make(map[provider.Coordinates]provider.MemoryEntry, numNodes)
	roots := make([]provider.Coordinates, numNodes)

	for i := 0; i < numNodes; i++ {
		var deps []manifest.Dependency
		if i > 0 {
			n := rng.Intn(maxDeps + 1)
			candidates := rng.Perm(i)
			if n > len(candidates) {
				n = len(candidates)
			}
			for _, idx := range candidates[:n] {
				deps = append(deps, manifest.Dependency{Package: names[idx], Version: "v1.0.0"})
			}
		}
		c := provider.Coordinates{Package: names[i], Version: "v1.0.0"}
		entries[c] = entry(names[i], "v1.0.0", deps...)
		roots[i] = c
	}

	return entries, roots
}

func TestPropertyNoDuplicatesAndValidTopologicalOrder(t *testing.T) {
	for _, seed := range []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10} {
		seed := seed
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			entries, roots := buildRandomDAG(rng, 15, 3)

			r := New(provider.NewMemoryProvider(entries))
			result, err := r.Resolve(context.Background(), roots)
			if err != nil {
				t.Fatalf("Resolve() error = %v, want nil for an acyclic graph", err)
			}

			if len(result) != len(roots) {
				t.Fatalf("len(result) = %d, want %d (one entry per node, no duplicates, none missing)", len(result), len(roots))
			}

			position := make(map[string]int, len(result))
			seen := make(map[string]bool, len(result))
			for i, ra := range result {
				pkg := ra.Coordinates.Package
				if seen[pkg] {
					t.Fatalf("package %s appears more than once in result", pkg)
				}
				seen[pkg] = true
				position[pkg] = i
			}

			for _, ra := range result {
				for _, d := range ra.Manifest.Dependencies {
					if position[d.Package] > position[ra.Coordinates.Package] {
						t.Errorf("dependency %s resolved after its dependent %s — invalid topological order",
							d.Package, ra.Coordinates.Package)
					}
				}
			}
		})
	}
}

func TestPropertyDeterministicAcrossRepeatedCalls(t *testing.T) {
	for _, seed := range []int64{1, 2, 3, 4, 5} {
		seed := seed
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			entries, roots := buildRandomDAG(rng, 12, 3)
			r := New(provider.NewMemoryProvider(entries))

			first, err := r.Resolve(context.Background(), roots)
			if err != nil {
				t.Fatalf("Resolve() error = %v, want nil", err)
			}
			second, err := r.Resolve(context.Background(), roots)
			if err != nil {
				t.Fatalf("Resolve() (second call) error = %v, want nil", err)
			}

			if len(first) != len(second) {
				t.Fatalf("first has %d entries, second has %d — not deterministic", len(first), len(second))
			}
			for i := range first {
				if first[i].Coordinates != second[i].Coordinates {
					t.Fatalf("order differs at index %d: first=%v second=%v", i, first[i].Coordinates, second[i].Coordinates)
				}
			}
		})
	}
}

func TestPropertyCycleAlwaysDetectedWhenBackEdgeAdded(t *testing.T) {
	for _, seed := range []int64{1, 2, 3, 4, 5} {
		seed := seed
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			entries, roots := buildRandomDAG(rng, 10, 2)

			// A single forward edge doesn't guarantee a cycle unless there's
			// already a path back — whether the last node happens to depend
			// (transitively) on the first is random. So force both halves of
			// a 2-node cycle explicitly: last -> first (a normal backward
			// edge, supplementing whatever last already depends on) and
			// first -> last (the forward edge that closes the loop).
			first := roots[0]
			last := roots[len(roots)-1]

			eLast := entries[last]
			eLast.Manifest.Dependencies = append(eLast.Manifest.Dependencies, manifest.Dependency{
				Package: first.Package, Version: first.Version,
			})
			entries[last] = eLast

			eFirst := entries[first]
			eFirst.Manifest.Dependencies = append(eFirst.Manifest.Dependencies, manifest.Dependency{
				Package: last.Package, Version: last.Version,
			})
			entries[first] = eFirst

			r := New(provider.NewMemoryProvider(entries))
			_, err := r.Resolve(context.Background(), roots)
			if err == nil {
				t.Fatal("Resolve() error = nil, want a cycle error after injecting a guaranteed 2-node cycle")
			}
		})
	}
}
