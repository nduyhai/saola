// Package install fetches manifest-declared artifacts and places them
// under a project-local directory.
package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/saola-ai/saola/internal/archive"
	"github.com/saola-ai/saola/internal/manifest"
)

const defaultBaseDir = ".claude"

// typeDirs maps an artifact's Type to its install subdirectory name.
// "policy" is an irregular plural, so this can't be a naive Type+"s".
var typeDirs = map[string]string{
	"skill":  "skills",
	"policy": "policies",
	"rule":   "rules",
}

// Fetcher retrieves the tarball for a repository pinned to a tag.
type Fetcher interface {
	Fetch(ctx context.Context, owner, repo, ref string) (io.ReadCloser, error)
}

// Result is the outcome of installing a single artifact.
type Result struct {
	Name string
	Err  error
}

// Results is the outcome of installing every artifact in a manifest.
type Results []Result

// Err joins every non-nil per-artifact error, prefixed with the artifact
// name, or returns nil if every artifact succeeded.
func (rs Results) Err() error {
	var errs []error
	for _, r := range rs {
		if r.Err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.Name, r.Err))
		}
	}
	return errors.Join(errs...)
}

// Options configures Install.
type Options struct {
	// Fetcher retrieves artifact tarballs.
	Fetcher Fetcher
	// BaseDir is the directory artifacts are installed under. Defaults to
	// ".claude" if empty.
	BaseDir string
}

// TargetDir returns the directory an artifact is installed into, given a
// base directory (e.g. ".claude"). It rejects any Artifact.Name that would
// resolve outside the type subdirectory (e.g. "..", "../evil") — defense
// in depth alongside Manifest.Validate()'s own Name charset check, since
// Install does not assume its caller validated.
func TargetDir(baseDir string, a manifest.Artifact) (string, error) {
	if baseDir == "" {
		baseDir = defaultBaseDir
	}
	dir, ok := typeDirs[a.Type]
	if !ok {
		// Defensive fallback: Manifest.Validate() should already reject
		// unknown types, but Install does not assume its caller validated.
		dir = a.Type + "s"
	}
	typeDir := filepath.Join(baseDir, dir)
	return safeJoin(typeDir, a.Name)
}

// safeJoin joins destDir and name, returning an error if the resulting
// path would escape destDir. Mirrors internal/archive's safeJoin, which
// guards the tarball-extraction side of the same concern.
func safeJoin(destDir, name string) (string, error) {
	target := filepath.Join(destDir, name)
	cleanDest := filepath.Clean(destDir)
	if target != cleanDest && !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
		return "", fmt.Errorf("artifact name %q would install outside %s", name, destDir)
	}
	return target, nil
}

// Install fetches and extracts every artifact declared in m. A single
// artifact's failure does not stop the others from being installed; every
// per-artifact outcome is reported in the returned Results.
func Install(ctx context.Context, m *manifest.Manifest, opts Options) Results {
	baseDir := opts.BaseDir
	if baseDir == "" {
		baseDir = defaultBaseDir
	}

	results := make(Results, 0, len(m.Artifacts))
	for _, a := range m.Artifacts {
		err := installOne(ctx, opts.Fetcher, baseDir, a)
		results = append(results, Result{Name: a.Name, Err: err})
	}
	return results
}

func installOne(ctx context.Context, f Fetcher, baseDir string, a manifest.Artifact) error {
	owner, repo, err := splitPackage(a.Package)
	if err != nil {
		return err
	}

	body, err := f.Fetch(ctx, owner, repo, a.Version)
	if err != nil {
		return err
	}
	defer body.Close()

	dir, err := TargetDir(baseDir, a)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove existing install directory: %w", err)
	}

	if err := archive.ExtractTarGz(body, dir); err != nil {
		return fmt.Errorf("extract: %w", err)
	}
	return nil
}

// splitPackage parses a Go-module-style package path ("host/owner/repo")
// into the owner/repo pair the Fetcher needs. It defensively rejects
// unsupported hosts even though Manifest.Validate() should already have
// caught this — installOne does not assume its caller validated.
func splitPackage(pkg string) (owner, repo string, err error) {
	parts := strings.Split(pkg, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", fmt.Errorf("invalid package %q, want \"host/owner/repo\"", pkg)
	}
	if parts[0] != "github.com" {
		return "", "", fmt.Errorf("unsupported provider host %q in package %q", parts[0], pkg)
	}
	return parts[1], parts[2], nil
}
