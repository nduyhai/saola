package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunManifestValidateValidManifest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"manifest", "validate", "internal/manifest/testdata/valid.yaml"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "skill-go") {
		t.Errorf("stdout = %q, want it to mention skill-go", stdout.String())
	}
}

func TestRunManifestValidateInvalidManifest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"manifest", "validate", "internal/manifest/testdata/invalid.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "version") {
		t.Errorf("stderr = %q, want it to mention missing version", stderr.String())
	}
}

func TestRunManifestValidateMissingFile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"manifest", "validate", "does/not/exist.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunManifestValidateMissingPathArg(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"manifest", "validate"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func TestRunUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"bogus"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func TestRunNoArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(nil, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}
