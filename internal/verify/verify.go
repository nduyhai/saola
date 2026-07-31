// Package verify classifies a manifest's installed state against a
// saola.lock, without ever fetching, downloading, or mutating any file.
// Each manifest artifact is classified as exactly one of "ok", "missing",
// "modified", or "lock-mismatch"; a lock entry with no corresponding
// manifest artifact is classified "unexpected". Structural problems that
// make classification meaningless — an invalid dependency graph, an
// unsupported lock schema version, or a stale manifest digest — are
// reported as a single top-level error instead of a per-artifact status.
package verify

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/nduyhai/saola/internal/graph"
	"github.com/nduyhai/saola/internal/install"
	"github.com/nduyhai/saola/internal/lock"
	"github.com/nduyhai/saola/internal/manifest"
	"github.com/nduyhai/saola/internal/treedigest"
)

// Status is one of the five classification terms this package produces.
type Status string

const (
	StatusOK           Status = "ok"
	StatusMissing      Status = "missing"
	StatusModified     Status = "modified"
	StatusUnexpected   Status = "unexpected"
	StatusLockMismatch Status = "lock-mismatch"
)

// ArtifactResult is the classification of one artifact — either a
// manifest-declared artifact (Status one of ok/missing/modified/
// lock-mismatch) or an extra lock entry with no manifest counterpart
// (Status unexpected).
type ArtifactResult struct {
	Name    string
	Package string
	Version string
	Status  Status
	// Detail explains a non-ok Status. Empty when Status is StatusOK.
	Detail string
}

// Result is the outcome of a full verification run.
type Result struct {
	Artifacts []ArtifactResult
}

// OK reports whether every artifact verified as StatusOK.
func (r *Result) OK() bool {
	for _, a := range r.Artifacts {
		if a.Status != StatusOK {
			return false
		}
	}
	return true
}

// Options configures Run.
type Options struct {
	// BaseDir is the directory installed artifacts live under. Empty means
	// install.TargetDir's own default.
	BaseDir string
}

var (
	commitRe = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
	digestRe = regexp.MustCompile(`^sha256:[0-9a-fA-F]{64}$`)
)

// Run verifies m's installed state against l. It never fetches, downloads,
// or writes any file — only reads the manifest, the lock, and installed
// artifact directories already on disk.
func Run(m *manifest.Manifest, l *lock.Lock, opts Options) (*Result, error) {
	if _, err := graph.Build(m); err != nil {
		return nil, fmt.Errorf("dependency graph: %w", err)
	}

	if l.Version != lock.FormatVersion {
		return nil, fmt.Errorf("unsupported lock version %d (expected %d)", l.Version, lock.FormatVersion)
	}

	wantDigest, err := lock.ManifestDigest(m)
	if err != nil {
		return nil, err
	}
	if l.ManifestDigest != wantDigest {
		return nil, fmt.Errorf("stale lock: manifest digest %s does not match lock's recorded digest %s (run saola lock)", wantDigest, l.ManifestDigest)
	}

	lockByName := make(map[string]lock.Entry, len(l.Artifacts))
	for _, e := range l.Artifacts {
		if _, dup := lockByName[e.Name]; dup {
			return nil, fmt.Errorf("lock schema: duplicate lock entry for artifact %q", e.Name)
		}
		lockByName[e.Name] = e
	}

	names := make([]string, 0, len(m.Artifacts))
	byName := make(map[string]manifest.Artifact, len(m.Artifacts))
	for _, a := range m.Artifacts {
		names = append(names, a.Name)
		byName[a.Name] = a
	}
	sort.Strings(names)

	seenLockNames := make(map[string]bool, len(lockByName))
	results := make([]ArtifactResult, 0, len(names))
	for _, name := range names {
		a := byName[name]
		results = append(results, classifyArtifact(a, lockByName, opts, seenLockNames))
	}

	extraNames := make([]string, 0)
	for name := range lockByName {
		if !seenLockNames[name] {
			extraNames = append(extraNames, name)
		}
	}
	sort.Strings(extraNames)
	for _, name := range extraNames {
		e := lockByName[name]
		results = append(results, ArtifactResult{
			Name: e.Name, Package: e.Package, Version: e.Version,
			Status: StatusUnexpected, Detail: "lock entry has no corresponding manifest artifact",
		})
	}

	return &Result{Artifacts: results}, nil
}

func classifyArtifact(a manifest.Artifact, lockByName map[string]lock.Entry, opts Options, seenLockNames map[string]bool) ArtifactResult {
	base := ArtifactResult{Name: a.Name, Package: a.Package, Version: a.Version}

	e, ok := lockByName[a.Name]
	if !ok {
		base.Status = StatusLockMismatch
		base.Detail = "no corresponding lock entry (run saola lock)"
		return base
	}
	seenLockNames[a.Name] = true

	if mismatch := entryMismatch(a, e); mismatch != "" {
		base.Status = StatusLockMismatch
		base.Detail = mismatch
		return base
	}
	if !commitRe.MatchString(e.Commit) {
		base.Status = StatusLockMismatch
		base.Detail = fmt.Sprintf("invalid commit SHA format %q", e.Commit)
		return base
	}
	if !digestRe.MatchString(e.ArchiveDigest) {
		base.Status = StatusLockMismatch
		base.Detail = fmt.Sprintf("invalid archive digest format %q", e.ArchiveDigest)
		return base
	}
	if !digestRe.MatchString(e.ContentDigest) {
		base.Status = StatusLockMismatch
		base.Detail = fmt.Sprintf("invalid content digest format %q", e.ContentDigest)
		return base
	}

	dir, err := install.TargetDir(opts.BaseDir, a)
	if err != nil {
		base.Status = StatusLockMismatch
		base.Detail = err.Error()
		return base
	}

	info, statErr := os.Stat(dir)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			base.Status = StatusMissing
			base.Detail = "installed directory not found"
			return base
		}
		base.Status = StatusModified
		base.Detail = statErr.Error()
		return base
	}
	if !info.IsDir() {
		base.Status = StatusModified
		base.Detail = "expected a directory"
		return base
	}

	gotDigest, err := treedigest.Hash(dir)
	if err != nil {
		base.Status = StatusModified
		base.Detail = err.Error()
		return base
	}
	if gotDigest != e.ContentDigest {
		base.Status = StatusModified
		base.Detail = "installed content digest does not match lock"
		return base
	}

	base.Status = StatusOK
	return base
}

// entryMismatch reports how e's package/type/version differ from a's, or
// "" if they match exactly.
func entryMismatch(a manifest.Artifact, e lock.Entry) string {
	var diffs []string
	if a.Package != e.Package {
		diffs = append(diffs, fmt.Sprintf("package: manifest=%q lock=%q", a.Package, e.Package))
	}
	if a.Type != e.Type {
		diffs = append(diffs, fmt.Sprintf("type: manifest=%q lock=%q", a.Type, e.Type))
	}
	if a.Version != e.Version {
		diffs = append(diffs, fmt.Sprintf("version: manifest=%q lock=%q", a.Version, e.Version))
	}
	if len(diffs) == 0 {
		return ""
	}
	return "lock entry does not match manifest declaration (" + strings.Join(diffs, "; ") + ")"
}
