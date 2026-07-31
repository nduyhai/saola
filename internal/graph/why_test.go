package graph

import (
	"errors"
	"testing"

	"github.com/saola-ai/saola/internal/manifest"
)

func TestWhyRootWithNoIncomingPaths(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("a", "github.com/x/a", "v1.0.0"),
	}}
	g, err := Build(m)
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}

	result, err := g.Why("github.com/x/a")
	if err != nil {
		t.Fatalf("Why() error = %v, want nil", err)
	}
	if !result.DeclaredDirect {
		t.Error("DeclaredDirect = false, want true")
	}
	if result.Name != "a" {
		t.Errorf("Name = %q, want %q", result.Name, "a")
	}
	if len(result.Paths) != 0 {
		t.Errorf("Paths = %+v, want empty (nothing depends on it)", result.Paths)
	}
}

func TestWhyOnePath(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("a", "github.com/x/a", "v1.0.0", dep("github.com/x/b", "v1.0.0")),
		artifact("b", "github.com/x/b", "v1.0.0"),
	}}
	g, err := Build(m)
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}

	result, err := g.Why("github.com/x/b")
	if err != nil {
		t.Fatalf("Why() error = %v, want nil", err)
	}
	if !result.DeclaredDirect {
		t.Error("DeclaredDirect = false, want true")
	}
	if len(result.Paths) != 1 {
		t.Fatalf("Paths = %+v, want exactly 1 path", result.Paths)
	}
	path := result.Paths[0]
	if len(path) != 2 || path[0].Package != "github.com/x/a" || path[1].Package != "github.com/x/b" {
		t.Errorf("Paths[0] = %+v, want [a, b]", path)
	}
}

func TestWhyMultiplePaths(t *testing.T) {
	// Diamond: a -> b, a -> c, b -> d, c -> d.
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("a", "github.com/x/a", "v1.0.0", dep("github.com/x/b", "v1.0.0"), dep("github.com/x/c", "v1.0.0")),
		artifact("b", "github.com/x/b", "v1.0.0", dep("github.com/x/d", "v1.0.0")),
		artifact("c", "github.com/x/c", "v1.0.0", dep("github.com/x/d", "v1.0.0")),
		artifact("d", "github.com/x/d", "v1.0.0"),
	}}
	g, err := Build(m)
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}

	result, err := g.Why("github.com/x/d")
	if err != nil {
		t.Fatalf("Why() error = %v, want nil", err)
	}
	if !result.DeclaredDirect {
		t.Error("DeclaredDirect = false, want true")
	}
	if len(result.Paths) != 4 {
		t.Fatalf("len(Paths) = %d, want 4 (b->d, c->d, a->b->d, a->c->d)", len(result.Paths))
	}

	wantPackages := [][]string{
		{"github.com/x/b", "github.com/x/d"},
		{"github.com/x/c", "github.com/x/d"},
		{"github.com/x/a", "github.com/x/b", "github.com/x/d"},
		{"github.com/x/a", "github.com/x/c", "github.com/x/d"},
	}
	for i, want := range wantPackages {
		got := result.Paths[i]
		if len(got) != len(want) {
			t.Fatalf("Paths[%d] = %+v, want length %d", i, got, len(want))
		}
		for j, w := range want {
			if got[j].Package != w {
				t.Errorf("Paths[%d][%d].Package = %q, want %q", i, j, got[j].Package, w)
			}
		}
	}
}

func TestWhyUnknownPackage(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("a", "github.com/x/a", "v1.0.0"),
	}}
	g, err := Build(m)
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}

	_, err = g.Why("github.com/x/nonexistent")
	if err == nil {
		t.Fatal("Why() error = nil, want UnknownPackageError")
	}
	var unknownErr *UnknownPackageError
	if !errors.As(err, &unknownErr) {
		t.Fatalf("error = %v (%T), want *UnknownPackageError", err, err)
	}
}
