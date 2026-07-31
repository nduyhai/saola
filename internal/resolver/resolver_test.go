package resolver

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/saola-ai/saola/internal/manifest"
	"github.com/saola-ai/saola/internal/provider"
)

func coord(pkg, version string) provider.Coordinates {
	return provider.Coordinates{Package: pkg, Version: version}
}

func dep(pkg, version string) manifest.Dependency {
	return manifest.Dependency{Package: pkg, Version: version}
}

func entry(pkg, version string, deps ...manifest.Dependency) provider.MemoryEntry {
	return provider.MemoryEntry{
		Resolved: provider.ResolvedVersion{Package: pkg, Version: version, Digest: version + "-digest"},
		Manifest: provider.ArtifactManifest{Name: pkg, Type: "skill", Version: version, Dependencies: deps},
		Bundle:   []byte("bundle:" + pkg),
	}
}

func packages(t *testing.T, result []ResolvedArtifact) []string {
	t.Helper()
	names := make([]string, len(result))
	for i, r := range result {
		names[i] = r.Coordinates.Package
	}
	return names
}

func indexOf(names []string, pkg string) int {
	for i, n := range names {
		if n == pkg {
			return i
		}
	}
	return -1
}

func TestResolveLinearChain(t *testing.T) {
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): entry("host/x/a", "v1.0.0", dep("host/x/b", "v1.0.0")),
		coord("host/x/b", "v1.0.0"): entry("host/x/b", "v1.0.0", dep("host/x/c", "v1.0.0")),
		coord("host/x/c", "v1.0.0"): entry("host/x/c", "v1.0.0"),
	}
	r := New(provider.NewMemoryProvider(entries))

	result, err := r.Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}

	names := packages(t, result)
	want := []string{"host/x/c", "host/x/b", "host/x/a"}
	if len(names) != len(want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	for i, n := range want {
		if names[i] != n {
			t.Errorf("names = %v, want %v", names, want)
			break
		}
	}
}

func TestResolveDiamondDedup(t *testing.T) {
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): entry("host/x/a", "v1.0.0", dep("host/x/b", "v1.0.0"), dep("host/x/c", "v1.0.0")),
		coord("host/x/b", "v1.0.0"): entry("host/x/b", "v1.0.0", dep("host/x/d", "v1.0.0")),
		coord("host/x/c", "v1.0.0"): entry("host/x/c", "v1.0.0", dep("host/x/d", "v1.0.0")),
		coord("host/x/d", "v1.0.0"): entry("host/x/d", "v1.0.0"),
	}
	r := New(provider.NewMemoryProvider(entries))

	result, err := r.Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}

	names := packages(t, result)
	if len(names) != 4 {
		t.Fatalf("names = %v, want 4 unique packages (d appears once)", names)
	}

	dIdx, bIdx, cIdx, aIdx := indexOf(names, "host/x/d"), indexOf(names, "host/x/b"), indexOf(names, "host/x/c"), indexOf(names, "host/x/a")
	if dIdx > bIdx || dIdx > cIdx {
		t.Errorf("names = %v, want d before both b and c", names)
	}
	if bIdx > aIdx || cIdx > aIdx {
		t.Errorf("names = %v, want b and c before a", names)
	}
}

func TestResolveSelfLoopCycle(t *testing.T) {
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): entry("host/x/a", "v1.0.0", dep("host/x/a", "v1.0.0")),
	}
	r := New(provider.NewMemoryProvider(entries))

	_, err := r.Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err == nil {
		t.Fatal("Resolve() error = nil, want cycle error")
	}

	var cycleErr *CycleError
	if !errors.As(err, &cycleErr) {
		t.Fatalf("error = %v (%T), want *CycleError", err, err)
	}
	if !strings.Contains(cycleErr.Error(), "host/x/a") {
		t.Errorf("CycleError = %q, want it to mention host/x/a", cycleErr.Error())
	}
}

func TestResolveLongerCycle(t *testing.T) {
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): entry("host/x/a", "v1.0.0", dep("host/x/b", "v1.0.0")),
		coord("host/x/b", "v1.0.0"): entry("host/x/b", "v1.0.0", dep("host/x/c", "v1.0.0")),
		coord("host/x/c", "v1.0.0"): entry("host/x/c", "v1.0.0", dep("host/x/a", "v1.0.0")),
	}
	r := New(provider.NewMemoryProvider(entries))

	_, err := r.Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err == nil {
		t.Fatal("Resolve() error = nil, want cycle error")
	}
	var cycleErr *CycleError
	if !errors.As(err, &cycleErr) {
		t.Fatalf("error = %v (%T), want *CycleError", err, err)
	}
}

func TestResolveVersionConflict(t *testing.T) {
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): entry("host/x/a", "v1.0.0", dep("host/x/b", "v1.0.0"), dep("host/x/c", "v1.0.0")),
		coord("host/x/b", "v1.0.0"): entry("host/x/b", "v1.0.0", dep("host/x/d", "v1.0.0")),
		coord("host/x/c", "v1.0.0"): entry("host/x/c", "v1.0.0", dep("host/x/d", "v2.0.0")),
		coord("host/x/d", "v1.0.0"): entry("host/x/d", "v1.0.0"),
		coord("host/x/d", "v2.0.0"): entry("host/x/d", "v2.0.0"),
	}
	r := New(provider.NewMemoryProvider(entries))

	_, err := r.Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err == nil {
		t.Fatal("Resolve() error = nil, want conflict error")
	}

	var conflictErr *ConflictError
	if !errors.As(err, &conflictErr) {
		t.Fatalf("error = %v (%T), want *ConflictError", err, err)
	}
	if conflictErr.Package != "host/x/d" {
		t.Errorf("ConflictError.Package = %q, want %q", conflictErr.Package, "host/x/d")
	}
	if conflictErr.Version != "v1.0.0" || conflictErr.OtherVersion != "v2.0.0" {
		t.Errorf("ConflictError versions = %q/%q, want v1.0.0/v2.0.0", conflictErr.Version, conflictErr.OtherVersion)
	}

	msg := conflictErr.Error()
	for _, want := range []string{"host/x/d", "host/x/b", "v1.0.0", "host/x/c", "v2.0.0"} {
		if !strings.Contains(msg, want) {
			t.Errorf("ConflictError.Error() = %q, want it to mention %q", msg, want)
		}
	}
}

func TestResolveMultipleIndependentRoots(t *testing.T) {
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): entry("host/x/a", "v1.0.0"),
		coord("host/x/b", "v1.0.0"): entry("host/x/b", "v1.0.0"),
	}
	r := New(provider.NewMemoryProvider(entries))

	result, err := r.Resolve(context.Background(), []provider.Coordinates{
		coord("host/x/a", "v1.0.0"),
		coord("host/x/b", "v1.0.0"),
	})
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}

	names := packages(t, result)
	want := []string{"host/x/a", "host/x/b"}
	if len(names) != len(want) || names[0] != want[0] || names[1] != want[1] {
		t.Errorf("names = %v, want %v", names, want)
	}
}

func TestResolvePropagatesProviderError(t *testing.T) {
	entries := map[provider.Coordinates]provider.MemoryEntry{
		coord("host/x/a", "v1.0.0"): entry("host/x/a", "v1.0.0", dep("host/x/missing", "v1.0.0")),
	}
	r := New(provider.NewMemoryProvider(entries))

	_, err := r.Resolve(context.Background(), []provider.Coordinates{coord("host/x/a", "v1.0.0")})
	if err == nil {
		t.Fatal("Resolve() error = nil, want error for missing dependency")
	}
	if !strings.Contains(err.Error(), "host/x/missing") {
		t.Errorf("error = %q, want it to mention host/x/missing", err.Error())
	}

	var cycleErr *CycleError
	var conflictErr *ConflictError
	if errors.As(err, &cycleErr) || errors.As(err, &conflictErr) {
		t.Errorf("error = %v, want a plain provider error, not CycleError/ConflictError", err)
	}
}
