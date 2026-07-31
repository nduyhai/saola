package graph

import (
	"errors"
	"testing"

	"github.com/saola-ai/saola/internal/manifest"
)

func dep(pkg, version string) manifest.Dependency {
	return manifest.Dependency{Package: pkg, Version: version}
}

func artifact(name, pkg, version string, deps ...manifest.Dependency) manifest.Artifact {
	return manifest.Artifact{Name: name, Type: "skill", Package: pkg, Version: version, Dependencies: deps}
}

func TestBuildNoDependencies(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("a", "github.com/x/a", "v1.0.0"),
		artifact("b", "github.com/x/b", "v1.0.0"),
	}}

	g, err := Build(m)
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}
	nodes := g.Nodes()
	if len(nodes) != 2 {
		t.Fatalf("len(Nodes()) = %d, want 2", len(nodes))
	}
	for _, n := range nodes {
		if len(n.Dependencies) != 0 {
			t.Errorf("node %s has dependencies %+v, want none", n.Package, n.Dependencies)
		}
	}
}

func TestBuildOneDependency(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("a", "github.com/x/a", "v1.0.0", dep("github.com/x/b", "v1.0.0")),
		artifact("b", "github.com/x/b", "v1.0.0"),
	}}

	g, err := Build(m)
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}

	var nodeA *Node
	for _, n := range g.Nodes() {
		if n.Package == "github.com/x/a" {
			nodeA = &n
		}
	}
	if nodeA == nil {
		t.Fatal("node for github.com/x/a not found")
	}
	if len(nodeA.Dependencies) != 1 || nodeA.Dependencies[0].Package != "github.com/x/b" {
		t.Errorf("a.Dependencies = %+v, want one dependency on github.com/x/b", nodeA.Dependencies)
	}
}

func TestBuildMultipleRootsSharingOneDependency(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("a", "github.com/x/a", "v1.0.0", dep("github.com/x/shared", "v1.0.0")),
		artifact("b", "github.com/x/b", "v1.0.0", dep("github.com/x/shared", "v1.0.0")),
		artifact("shared", "github.com/x/shared", "v1.0.0"),
	}}

	g, err := Build(m)
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}

	nodes := g.Nodes()
	if len(nodes) != 3 {
		t.Fatalf("len(Nodes()) = %d, want 3 (shared dependency not duplicated)", len(nodes))
	}
}

func TestBuildRejectsDuplicateDeclaration(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("go-review", "github.com/example/go-review", "v1.0.0"),
		artifact("go-review-copy", "github.com/example/go-review", "v1.0.0"),
	}}

	_, err := Build(m)
	if err == nil {
		t.Fatal("Build() error = nil, want DuplicateDeclarationError")
	}

	var dupErr *DuplicateDeclarationError
	if !errors.As(err, &dupErr) {
		t.Fatalf("error = %v (%T), want *DuplicateDeclarationError", err, err)
	}
	if dupErr.Package != "github.com/example/go-review" || dupErr.Version != "v1.0.0" {
		t.Errorf("dupErr coordinate = %s@%s, want github.com/example/go-review@v1.0.0", dupErr.Package, dupErr.Version)
	}
	if len(dupErr.Names) != 2 {
		t.Fatalf("dupErr.Names = %+v, want 2 names", dupErr.Names)
	}
}

func TestBuildRejectsVersionConflict(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("a", "github.com/x/a", "v1.0.0", dep("github.com/example/security-policy", "v1.0.0")),
		artifact("security-policy", "github.com/example/security-policy", "v1.0.0"),
		artifact("b", "github.com/x/b", "v1.0.0", dep("github.com/example/security-policy", "v2.0.0")),
	}}

	_, err := Build(m)
	if err == nil {
		t.Fatal("Build() error = nil, want VersionConflictError")
	}

	var conflictErr *VersionConflictError
	if !errors.As(err, &conflictErr) {
		t.Fatalf("error = %v (%T), want *VersionConflictError", err, err)
	}
	if conflictErr.Package != "github.com/example/security-policy" {
		t.Errorf("conflictErr.Package = %q, want %q", conflictErr.Package, "github.com/example/security-policy")
	}
	if len(conflictErr.Requests) < 2 {
		t.Fatalf("conflictErr.Requests = %+v, want at least 2 entries", conflictErr.Requests)
	}
	versions := map[string]bool{}
	for _, r := range conflictErr.Requests {
		versions[r.Version] = true
	}
	if !versions["v1.0.0"] || !versions["v2.0.0"] {
		t.Errorf("conflictErr.Requests versions = %+v, want both v1.0.0 and v2.0.0", conflictErr.Requests)
	}
}

func TestBuildRejectsUnknownDependency(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("a", "github.com/x/a", "v1.0.0", dep("github.com/x/missing", "v1.0.0")),
	}}

	_, err := Build(m)
	if err == nil {
		t.Fatal("Build() error = nil, want UnknownDependencyError")
	}

	var unknownErr *UnknownDependencyError
	if !errors.As(err, &unknownErr) {
		t.Fatalf("error = %v (%T), want *UnknownDependencyError", err, err)
	}
	if unknownErr.Package != "github.com/x/missing" || unknownErr.Version != "v1.0.0" {
		t.Errorf("unknownErr coordinate = %s@%s, want github.com/x/missing@v1.0.0", unknownErr.Package, unknownErr.Version)
	}
}

func TestBuildRejectsSelfCycle(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("a", "github.com/x/a", "v1.0.0", dep("github.com/x/a", "v1.0.0")),
	}}

	_, err := Build(m)
	if err == nil {
		t.Fatal("Build() error = nil, want CycleError")
	}
	var cycleErr *CycleError
	if !errors.As(err, &cycleErr) {
		t.Fatalf("error = %v (%T), want *CycleError", err, err)
	}
}

func TestBuildRejectsTwoNodeCycle(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("a", "github.com/x/a", "v1.0.0", dep("github.com/x/b", "v1.0.0")),
		artifact("b", "github.com/x/b", "v1.0.0", dep("github.com/x/a", "v1.0.0")),
	}}

	_, err := Build(m)
	var cycleErr *CycleError
	if !errors.As(err, &cycleErr) {
		t.Fatalf("error = %v (%T), want *CycleError", err, err)
	}
}

func TestBuildRejectsThreeNodeCycle(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("a", "github.com/x/a", "v1.0.0", dep("github.com/x/b", "v1.0.0")),
		artifact("b", "github.com/x/b", "v1.0.0", dep("github.com/x/c", "v1.0.0")),
		artifact("c", "github.com/x/c", "v1.0.0", dep("github.com/x/a", "v1.0.0")),
	}}

	_, err := Build(m)
	var cycleErr *CycleError
	if !errors.As(err, &cycleErr) {
		t.Fatalf("error = %v (%T), want *CycleError", err, err)
	}
	if len(cycleErr.Path) < 3 {
		t.Errorf("cycleErr.Path = %+v, want at least 3 entries", cycleErr.Path)
	}
}

func TestErrorMessages(t *testing.T) {
	dupErr := &DuplicateDeclarationError{Package: "github.com/x/a", Version: "v1.0.0", Names: []string{"a", "a-copy"}}
	if !containsAll(dupErr.Error(), "github.com/x/a", "v1.0.0", "a", "a-copy") {
		t.Errorf("DuplicateDeclarationError.Error() = %q, missing expected content", dupErr.Error())
	}

	conflictErr := &VersionConflictError{Package: "github.com/x/a", Requests: []VersionRequest{{Version: "v1.0.0", RequestedBy: "root:a"}}}
	if !containsAll(conflictErr.Error(), "github.com/x/a", "v1.0.0", "root:a") {
		t.Errorf("VersionConflictError.Error() = %q, missing expected content", conflictErr.Error())
	}

	unknownDepErr := &UnknownDependencyError{Package: "github.com/x/missing", Version: "v1.0.0", RequestedBy: "dependency of a"}
	if !containsAll(unknownDepErr.Error(), "github.com/x/missing", "v1.0.0", "dependency of a") {
		t.Errorf("UnknownDependencyError.Error() = %q, missing expected content", unknownDepErr.Error())
	}

	cycleErr := &CycleError{Path: []string{"github.com/x/a", "github.com/x/b", "github.com/x/a"}}
	if !containsAll(cycleErr.Error(), "github.com/x/a -> github.com/x/b -> github.com/x/a") {
		t.Errorf("CycleError.Error() = %q, want it to show the arrow-joined path", cycleErr.Error())
	}

	unknownPkgErr := &UnknownPackageError{Package: "github.com/x/missing"}
	if !containsAll(unknownPkgErr.Error(), "github.com/x/missing") {
		t.Errorf("UnknownPackageError.Error() = %q, missing expected content", unknownPkgErr.Error())
	}
}

func containsAll(s string, substrs ...string) bool {
	for _, sub := range substrs {
		if !bytesContains(s, sub) {
			return false
		}
	}
	return true
}

func TestBuildNodesAreSortedByCoordinate(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("z-artifact", "github.com/x/zzz", "v1.0.0"),
		artifact("a-artifact", "github.com/x/aaa", "v1.0.0"),
		artifact("m-artifact", "github.com/x/mmm", "v1.0.0"),
	}}

	g, err := Build(m)
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}

	nodes := g.Nodes()
	want := []string{"github.com/x/aaa", "github.com/x/mmm", "github.com/x/zzz"}
	for i, w := range want {
		if nodes[i].Package != w {
			t.Errorf("nodes[%d].Package = %q, want %q", i, nodes[i].Package, w)
		}
	}
}
