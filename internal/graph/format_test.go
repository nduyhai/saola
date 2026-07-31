package graph

import (
	"bytes"
	"testing"

	"github.com/saola-ai/saola/internal/manifest"
)

func buildOrdered(order []int) *manifest.Manifest {
	all := []manifest.Artifact{
		artifact("a", "github.com/x/a", "v1.0.0", dep("github.com/x/b", "v1.0.0"), dep("github.com/x/c", "v1.0.0")),
		artifact("b", "github.com/x/b", "v1.0.0", dep("github.com/x/c", "v1.0.0")),
		artifact("c", "github.com/x/c", "v1.0.0"),
	}
	artifacts := make([]manifest.Artifact, len(order))
	for i, idx := range order {
		artifacts[i] = all[idx]
	}
	return &manifest.Manifest{Version: 2, Artifacts: artifacts}
}

func TestFormatTextIsDeterministicRegardlessOfDeclarationOrder(t *testing.T) {
	g1, err := Build(buildOrdered([]int{0, 1, 2}))
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}
	g2, err := Build(buildOrdered([]int{2, 1, 0}))
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}

	text1 := FormatText(g1)
	text2 := FormatText(g2)
	if text1 != text2 {
		t.Errorf("FormatText differs by declaration order:\n--- order 1 ---\n%s\n--- order 2 ---\n%s", text1, text2)
	}
	if text1 == "" {
		t.Error("FormatText() = \"\", want non-empty output")
	}
}

func TestFormatTextShowsDependenciesAndLeaves(t *testing.T) {
	g, err := Build(buildOrdered([]int{0, 1, 2}))
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}
	text := FormatText(g)

	if !bytesContains(text, "github.com/x/a@v1.0.0") {
		t.Errorf("FormatText() = %q, want it to mention github.com/x/a@v1.0.0", text)
	}
	if !bytesContains(text, "-> github.com/x/b@v1.0.0") {
		t.Errorf("FormatText() = %q, want it to show a's dependency on b", text)
	}
	if !bytesContains(text, "(no dependencies)") {
		t.Errorf("FormatText() = %q, want it to mark c as having no dependencies", text)
	}
}

func bytesContains(s, substr string) bool {
	return bytes.Contains([]byte(s), []byte(substr))
}

func TestMarshalJSONIsDeterministicRegardlessOfDeclarationOrder(t *testing.T) {
	g1, err := Build(buildOrdered([]int{0, 1, 2}))
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}
	g2, err := Build(buildOrdered([]int{2, 0, 1}))
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}

	data1, err := MarshalJSON(g1)
	if err != nil {
		t.Fatalf("MarshalJSON() error = %v, want nil", err)
	}
	data2, err := MarshalJSON(g2)
	if err != nil {
		t.Fatalf("MarshalJSON() error = %v, want nil", err)
	}

	if !bytes.Equal(data1, data2) {
		t.Errorf("MarshalJSON differs by declaration order:\n--- order 1 ---\n%s\n--- order 2 ---\n%s", data1, data2)
	}
}

func TestFormatWhy(t *testing.T) {
	g, err := Build(buildOrdered([]int{0, 1, 2}))
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}
	result, err := g.Why("github.com/x/c")
	if err != nil {
		t.Fatalf("Why() error = %v, want nil", err)
	}

	text := FormatWhy(result)
	if !bytesContains(text, "is declared directly") {
		t.Errorf("FormatWhy() = %q, want it to mention declared directly", text)
	}
	if !bytesContains(text, "dependency path") {
		t.Errorf("FormatWhy() = %q, want it to mention dependency path(s)", text)
	}
}

func TestFormatWhyNoIncomingPaths(t *testing.T) {
	m := &manifest.Manifest{Version: 2, Artifacts: []manifest.Artifact{
		artifact("solo", "github.com/x/solo", "v1.0.0"),
	}}
	g, err := Build(m)
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}
	result, err := g.Why("github.com/x/solo")
	if err != nil {
		t.Fatalf("Why() error = %v, want nil", err)
	}

	text := FormatWhy(result)
	if !bytesContains(text, "No other artifact depends on it") {
		t.Errorf("FormatWhy() = %q, want it to say nothing depends on it", text)
	}
}

func TestMarshalJSONNeverUsesNullForEmptyDependencies(t *testing.T) {
	g, err := Build(buildOrdered([]int{0, 1, 2}))
	if err != nil {
		t.Fatalf("Build() error = %v, want nil", err)
	}
	data, err := MarshalJSON(g)
	if err != nil {
		t.Fatalf("MarshalJSON() error = %v, want nil", err)
	}
	if bytesContains(string(data), `"dependencies":null`) {
		t.Errorf("MarshalJSON() = %s, want an empty array not null for a node with no dependencies", data)
	}
}
