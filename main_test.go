package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nduyhai/saola/internal/install"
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

// fakeFetcher serves canned tar.gz bodies (or errors) keyed by
// "owner/repo@ref", so CLI tests never touch the network.
type fakeFetcher struct {
	bodies map[string][]byte
	errs   map[string]error
}

func (f *fakeFetcher) Fetch(_ context.Context, owner, repo, ref string) (io.ReadCloser, error) {
	key := owner + "/" + repo + "@" + ref
	if err, ok := f.errs[key]; ok {
		return nil, err
	}
	body, ok := f.bodies[key]
	if !ok {
		return nil, fmt.Errorf("fakeFetcher: no body configured for %s", key)
	}
	return io.NopCloser(bytes.NewReader(body)), nil
}

func buildTarGz(t *testing.T, topDir string, files map[string]string) []byte {
	t.Helper()

	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)

	if err := tw.WriteHeader(&tar.Header{Name: topDir + "/", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
		t.Fatalf("WriteHeader(topDir): %v", err)
	}
	for name, body := range files {
		hdr := &tar.Header{Name: topDir + "/" + name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("WriteHeader(%q): %v", name, err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatalf("Write(%q): %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar Close: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip Close: %v", err)
	}
	return buf.Bytes()
}

// withFetcher overrides newFetcher/installBaseDir for the duration of a
// test and restores them afterward.
func withFetcher(t *testing.T, f install.Fetcher, baseDir string) {
	t.Helper()
	origFetcher, origBaseDir := newFetcher, installBaseDir
	newFetcher = func() install.Fetcher { return f }
	installBaseDir = baseDir
	t.Cleanup(func() {
		newFetcher = origFetcher
		installBaseDir = origBaseDir
	})
}

func TestRunInstallSuccess(t *testing.T) {
	fetcher := &fakeFetcher{bodies: map[string][]byte{
		"saola-ai/skill-go@v2.1.0": buildTarGz(t, "skill-go-2.1.0", map[string]string{"SKILL.md": "hello"}),
	}}
	withFetcher(t, fetcher, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "internal/install/testdata/install.yaml"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "skill-go") {
		t.Errorf("stdout = %q, want it to mention skill-go", stdout.String())
	}
}

func TestRunInstallPartialFailure(t *testing.T) {
	fetcher := &fakeFetcher{
		bodies: map[string][]byte{
			"saola-ai/skill-go@v2.1.0": buildTarGz(t, "skill-go-2.1.0", map[string]string{"SKILL.md": "hello"}),
		},
		errs: map[string]error{
			"saola-ai/skill-broken@v1.0.0": errors.New("tag not found"),
		},
	}
	withFetcher(t, fetcher, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "internal/install/testdata/install_two.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1; stdout = %s stderr = %s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "skill-broken") {
		t.Errorf("stderr = %q, want it to mention skill-broken", stderr.String())
	}
	if !strings.Contains(stdout.String(), "skill-go") {
		t.Errorf("stdout = %q, want it to still report skill-go", stdout.String())
	}
}

func TestRunInstallInvalidManifest(t *testing.T) {
	fetcher := &fakeFetcher{}
	withFetcher(t, fetcher, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "internal/manifest/testdata/invalid.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunInstallMissingFile(t *testing.T) {
	fetcher := &fakeFetcher{}
	withFetcher(t, fetcher, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "does/not/exist.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunInstallDefaultsToSaolaYaml(t *testing.T) {
	fetcher := &fakeFetcher{}
	withFetcher(t, fetcher, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"install"}, &stdout, &stderr)

	// No ./saola.yaml exists in the test working directory, so this should
	// hit the file-not-found path (exit 1), proving the default kicked in
	// instead of a usage error (exit 2).
	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunUpdateInstallsAndPrunes(t *testing.T) {
	baseDir := t.TempDir()
	staleDir := filepath.Join(baseDir, "skills", "skill-dead")
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	fetcher := &fakeFetcher{bodies: map[string][]byte{
		"saola-ai/skill-go@v2.1.0": buildTarGz(t, "skill-go-2.1.0", map[string]string{"SKILL.md": "hello"}),
	}}
	withFetcher(t, fetcher, baseDir)

	var stdout, stderr bytes.Buffer
	code := run([]string{"update", "internal/install/testdata/install.yaml"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(baseDir, "skills", "skill-go")); err != nil {
		t.Errorf("skill-go should be installed: %v", err)
	}
	if _, err := os.Stat(staleDir); !os.IsNotExist(err) {
		t.Errorf("skill-dead should have been pruned, stat err = %v", err)
	}
}

func TestRunUpdateInvalidManifest(t *testing.T) {
	fetcher := &fakeFetcher{}
	withFetcher(t, fetcher, t.TempDir())

	var stdout, stderr bytes.Buffer
	code := run([]string{"update", "internal/manifest/testdata/invalid.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

const graphManifestYAML = `version: 2
artifacts:
  - name: skill-a
    type: skill
    package: github.com/x/a
    version: v1.0.0
    dependencies:
      - package: github.com/x/b
        version: v1.0.0
  - name: skill-b
    type: skill
    package: github.com/x/b
    version: v1.0.0
`

const graphConflictManifestYAML = `version: 2
artifacts:
  - name: skill-a
    type: skill
    package: github.com/x/a
    version: v1.0.0
    dependencies:
      - package: github.com/x/b
        version: v1.0.0
  - name: skill-b
    type: skill
    package: github.com/x/b
    version: v1.0.0
  - name: skill-b-copy
    type: skill
    package: github.com/x/b
    version: v1.0.0
`

func writeTempManifest(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "saola.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestRunGraphExplicitPathText(t *testing.T) {
	path := writeTempManifest(t, graphManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"graph", path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "github.com/x/a@v1.0.0") {
		t.Errorf("stdout = %q, want it to mention github.com/x/a@v1.0.0", stdout.String())
	}
	if !strings.Contains(stdout.String(), "-> github.com/x/b@v1.0.0") {
		t.Errorf("stdout = %q, want it to show a's dependency on b", stdout.String())
	}
}

func TestRunGraphJSONFormat(t *testing.T) {
	path := writeTempManifest(t, graphManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"graph", "--format", "json", path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"nodes"`) {
		t.Errorf("stdout = %q, want valid JSON containing \"nodes\"", stdout.String())
	}
}

func TestRunGraphUnknownFormat(t *testing.T) {
	path := writeTempManifest(t, graphManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"graph", "--format", "xml", path}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func TestRunGraphMissingManifestDefaultsToSaolaYaml(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"graph"}, &stdout, &stderr)

	// No ./saola.yaml exists in the test working directory, so this should
	// hit the file-not-found path (exit 1), proving the default kicked in.
	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunGraphMalformedManifest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"graph", "internal/manifest/testdata/invalid.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunGraphValidationError(t *testing.T) {
	path := writeTempManifest(t, graphConflictManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"graph", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "duplicate declaration") {
		t.Errorf("stderr = %q, want it to mention duplicate declaration", stderr.String())
	}
}

func TestRunWhyFound(t *testing.T) {
	path := writeTempManifest(t, graphManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"why", "github.com/x/b", path}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("run() = %d, want 0; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "declared directly") {
		t.Errorf("stdout = %q, want it to mention declared directly", stdout.String())
	}
	if !strings.Contains(stdout.String(), "github.com/x/a@v1.0.0 -> github.com/x/b@v1.0.0") {
		t.Errorf("stdout = %q, want it to show the path from a to b", stdout.String())
	}
}

func TestRunWhyUnknownPackage(t *testing.T) {
	path := writeTempManifest(t, graphManifestYAML)

	var stdout, stderr bytes.Buffer
	code := run([]string{"why", "github.com/x/missing", path}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunWhyMissingPackageArg(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"why"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("run() = %d, want 2", code)
	}
}

func TestRunWhyMalformedManifest(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"why", "github.com/x/a", "internal/manifest/testdata/invalid.yaml"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}

func TestRunWhyMissingManifestDefaultsToSaolaYaml(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"why", "github.com/x/a"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("run() = %d, want 1", code)
	}
}
