package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/saola-ai/saola/internal/github"
	"github.com/saola-ai/saola/internal/graph"
	"github.com/saola-ai/saola/internal/install"
	"github.com/saola-ai/saola/internal/lock"
	"github.com/saola-ai/saola/internal/lockinstall"
	"github.com/saola-ai/saola/internal/manifest"
	"github.com/saola-ai/saola/internal/provider"
	"github.com/saola-ai/saola/internal/verify"
)

const usage = "usage: saola manifest validate <path>\n" +
	"       saola install [--frozen] [path-to-saola.yaml]\n" +
	"       saola update [path-to-saola.yaml]\n" +
	"       saola graph [--format text|json] [path-to-saola.yaml]\n" +
	"       saola why <package> [path-to-saola.yaml]\n" +
	"       saola lock [path-to-saola.yaml]\n" +
	"       saola verify [path-to-saola.yaml]"

const verifyUsage = "usage: saola verify [path-to-saola.yaml]\n" +
	"\n" +
	"Verifies the manifest, its dependency graph, and saola.lock are\n" +
	"internally consistent, and that each declared artifact's installed\n" +
	"content matches its locked content digest. Never fetches, downloads,\n" +
	"or modifies any file. Classifies each artifact as ok, missing,\n" +
	"modified, unexpected, or lock-mismatch."

const installUsage = "usage: saola install [--frozen] [path-to-saola.yaml]\n" +
	"\n" +
	"Installs every artifact declared in the manifest into\n" +
	".claude/<type>s/<name>/. If a valid, matching saola.lock exists,\n" +
	"install uses it: fetching by the resolved immutable commit and\n" +
	"verifying archive and content digests. Otherwise it falls back to\n" +
	"fetching by tag and recommends running 'saola lock'. --frozen requires\n" +
	"a valid, matching saola.lock and fails outright if one is missing or\n" +
	"stale — it never falls back."

const lockUsage = "usage: saola lock [path-to-saola.yaml]\n" +
	"\n" +
	"Resolves every artifact declared in the manifest to an immutable commit\n" +
	"SHA, downloads and digests its bundle, and writes a deterministic\n" +
	"saola.lock next to the manifest (<manifest-dir>/saola.lock). Never\n" +
	"installs or modifies any local artifact directory. On any failure, an\n" +
	"existing saola.lock is left completely untouched."

// newFetcher constructs the install.Fetcher used by install/update. Tests
// override this to inject a fake fetcher instead of making real HTTP calls.
var newFetcher = func() install.Fetcher { return &github.HTTPFetcher{} }

// newProvider constructs the provider.ArtifactProvider used by lock. Tests
// override this to inject a fake provider instead of making real HTTP
// calls.
var newProvider = func() provider.ArtifactProvider { return &github.Provider{} }

// installBaseDir overrides install.Options.BaseDir (empty means the
// install package's ".claude" default). Tests override this to install
// into a temp directory instead of the real working directory.
var installBaseDir string

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}

	switch args[0] {
	case "manifest":
		return runManifest(args[1:], stdout, stderr)
	case "install":
		return runInstall(args[1:], stdout, stderr)
	case "update":
		return runUpdate(args[1:], stdout, stderr)
	case "graph":
		return runGraph(args[1:], stdout, stderr)
	case "why":
		return runWhy(args[1:], stdout, stderr)
	case "lock":
		return runLock(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n%s\n", args[0], usage)
		return 2
	}
}

// loadManifest opens, parses, and validates the manifest at path.
func loadManifest(path string) (*manifest.Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	m, err := manifest.Parse(f)
	if err != nil {
		return nil, err
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return m, nil
}

// manifestPath returns args[0] if present, otherwise the default
// "saola.yaml" in the current directory.
func manifestPath(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return "saola.yaml"
}

// runManifest implements `saola manifest validate [path]`. It validates
// both the manifest schema and its dependency-graph integrity (duplicate
// declarations, version conflicts, unknown dependencies, cycles) — the
// same checks `saola graph`/`saola why` perform. The manifest path
// defaults to ./saola.yaml when omitted.
func runManifest(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "validate" {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	rest := args[1:]
	if len(rest) > 1 {
		fmt.Fprintln(stderr, usage)
		return 2
	}

	path := manifestPath(rest)
	m, err := loadManifest(path)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if _, err := graph.Build(m); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "manifest is valid (%d artifacts):\n", len(m.Artifacts))
	for _, a := range m.Artifacts {
		fmt.Fprintf(stdout, "  - %s (%s) %s@%s\n", a.Name, a.Type, a.Package, a.Version)
	}
	return 0
}

// extractFrozenFlag scans args for "--frozen" and returns whether it was
// present, plus the remaining positional args.
func extractFrozenFlag(args []string) (frozen bool, rest []string) {
	for _, a := range args {
		if a == "--frozen" {
			frozen = true
			continue
		}
		rest = append(rest, a)
	}
	return frozen, rest
}

// readLock opens and parses the saola.lock at path.
func readLock(path string) (*lock.Lock, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return lock.Parse(f)
}

func printLockInstallResults(stdout io.Writer, results lockinstall.Results) {
	for _, r := range results {
		if r.Err != nil {
			fmt.Fprintf(stdout, "  - %s FAILED: %v\n", r.Name, r.Err)
			continue
		}
		fmt.Fprintf(stdout, "  - %s ok\n", r.Name)
	}
}

// runInstall implements `saola install [--frozen] [path]`.
//
// --frozen requires an existing saola.lock whose manifest digest matches
// the current manifest; it fetches every artifact by its resolved
// immutable commit SHA, verifies archive and content digests, and never
// modifies the lock file. It fails outright if the lock is missing or
// stale.
//
// Without --frozen: if a valid, matching saola.lock exists, install uses
// it (the same lock-driven, digest-verified path as --frozen). If the
// lock is missing or stale, install falls back to today's tag-based
// fetch, printing an actionable recommendation to run `saola lock` — it
// never silently rewrites the lock itself.
func runInstall(args []string, stdout, stderr io.Writer) int {
	for _, a := range args {
		if a == "--help" {
			fmt.Fprintln(stdout, installUsage)
			return 0
		}
	}
	frozen, rest := extractFrozenFlag(args)
	if len(rest) > 1 {
		fmt.Fprintln(stderr, usage)
		return 2
	}

	path := manifestPath(rest)
	m, err := loadManifest(path)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	lockPath := defaultLockPath(path)
	l, lockErr := readLock(lockPath)

	if frozen {
		if lockErr != nil {
			fmt.Fprintf(stderr, "error: --frozen requires an existing saola.lock at %s: %v\n", lockPath, lockErr)
			return 1
		}
		if err := lock.Validate(m, l); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		results := lockinstall.Install(context.Background(), m, l, lockinstall.Options{Provider: newProvider(), BaseDir: installBaseDir})
		printLockInstallResults(stdout, results)
		if err := results.Err(); err != nil {
			fmt.Fprintf(stderr, "install failed:\n%v\n", err)
			return 1
		}
		return 0
	}

	if lockErr == nil {
		if err := lock.Validate(m, l); err == nil {
			results := lockinstall.Install(context.Background(), m, l, lockinstall.Options{Provider: newProvider(), BaseDir: installBaseDir})
			printLockInstallResults(stdout, results)
			if err := results.Err(); err != nil {
				fmt.Fprintf(stderr, "install failed:\n%v\n", err)
				return 1
			}
			return 0
		}
	}

	fmt.Fprintln(stdout, "note: no valid saola.lock found; installing by tag. Run 'saola lock' to pin exact, verifiable content.")
	results := install.Install(context.Background(), m, install.Options{Fetcher: newFetcher(), BaseDir: installBaseDir})
	printInstallResults(stdout, results)

	if err := results.Err(); err != nil {
		fmt.Fprintf(stderr, "install failed:\n%v\n", err)
		return 1
	}
	return 0
}

func runUpdate(args []string, stdout, stderr io.Writer) int {
	if len(args) > 1 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	m, err := loadManifest(manifestPath(args))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	results := install.Install(context.Background(), m, install.Options{Fetcher: newFetcher(), BaseDir: installBaseDir})
	printInstallResults(stdout, results)

	if err := results.Err(); err != nil {
		fmt.Fprintf(stderr, "update failed:\n%v\n", err)
		return 1
	}

	// Prune only runs once every install has succeeded — pruning after a
	// partial failure could remove an artifact whose replacement never
	// actually landed, leaving the project with neither the old nor the
	// new version.
	removed, pruneErr := install.Prune(installBaseDir, m)
	for _, name := range removed {
		fmt.Fprintf(stdout, "  - %s removed\n", name)
	}
	if pruneErr != nil {
		fmt.Fprintf(stderr, "update failed:\n%v\n", pruneErr)
		return 1
	}
	return 0
}

func printInstallResults(stdout io.Writer, results install.Results) {
	for _, r := range results {
		if r.Err != nil {
			fmt.Fprintf(stdout, "  - %s FAILED: %v\n", r.Name, r.Err)
			continue
		}
		fmt.Fprintf(stdout, "  - %s ok\n", r.Name)
	}
}

// runGraph implements `saola graph [--format text|json] [path]`. It only
// reads and validates the manifest — it never fetches or installs
// artifacts. --format may appear anywhere among args.
func runGraph(args []string, stdout, stderr io.Writer) int {
	format, rest, err := extractFormatFlag(args)
	if err != nil {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if len(rest) > 1 {
		fmt.Fprintln(stderr, usage)
		return 2
	}

	m, err := loadManifest(manifestPath(rest))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	g, err := graph.Build(m)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	switch format {
	case "text":
		fmt.Fprint(stdout, graph.FormatText(g))
	case "json":
		data, err := graph.MarshalJSON(g)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, string(data))
	default:
		fmt.Fprintf(stderr, "unknown format %q (want \"text\" or \"json\")\n", format)
		return 2
	}
	return 0
}

// extractFormatFlag scans args for "--format <value>" and returns the
// format (defaulting to "text") plus the remaining positional args. An
// error is returned only if "--format" appears with no following value.
func extractFormatFlag(args []string) (format string, rest []string, err error) {
	format = "text"
	for i := 0; i < len(args); i++ {
		if args[i] != "--format" {
			rest = append(rest, args[i])
			continue
		}
		if i+1 >= len(args) {
			return "", nil, fmt.Errorf("--format requires a value")
		}
		format = args[i+1]
		i++
	}
	return format, rest, nil
}

// runWhy implements `saola why <package> [path]`. It only reads and
// validates the manifest — it never fetches or installs artifacts.
func runWhy(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	pkg := args[0]
	rest := args[1:]
	if len(rest) > 1 {
		fmt.Fprintln(stderr, usage)
		return 2
	}

	m, err := loadManifest(manifestPath(rest))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	g, err := graph.Build(m)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	result, err := g.Why(pkg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	fmt.Fprint(stdout, graph.FormatWhy(result))
	return 0
}

// runLock implements `saola lock [path]`. It parses and validates the
// manifest, builds and validates the canonical dependency graph, resolves
// every artifact to an immutable commit SHA, downloads and digests each
// bundle, and writes a deterministic saola.lock next to the manifest. It
// never fetches or installs artifact content beyond what's needed to
// compute digests, and never modifies an existing saola.lock unless the
// entire run succeeds.
func runLock(args []string, stdout, stderr io.Writer) int {
	for _, a := range args {
		if a == "--help" {
			fmt.Fprintln(stdout, lockUsage)
			return 0
		}
	}
	if len(args) > 1 {
		fmt.Fprintln(stderr, usage)
		return 2
	}

	path := manifestPath(args)
	m, err := loadManifest(path)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	g, err := graph.Build(m)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	p := newProvider()
	ctx := context.Background()
	resolved, err := lock.ResolveGraph(ctx, m, g, p)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	l, err := lock.Generate(ctx, m, resolved, p)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	data, err := l.Marshal()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	lockPath := defaultLockPath(path)
	if err := writeLockAtomic(lockPath, data); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "wrote %s (%d artifacts)\n", lockPath, len(l.Artifacts))
	return 0
}

// defaultLockPath returns the saola.lock path for a given manifest path:
// always <manifest-dir>/saola.lock, regardless of the manifest's own
// filename.
func defaultLockPath(manifestPath string) string {
	return filepath.Join(filepath.Dir(manifestPath), "saola.lock")
}

// writeLockAtomic writes data to path via a temp file in the same
// directory, renamed into place only on success — so a failure anywhere
// before this point (resolution, digesting, marshaling) never touches an
// existing lock file at path, and a failure during the write itself never
// leaves a partial file at path.
func writeLockAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "saola-lock-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp lock file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) // no-op once the rename below succeeds

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp lock file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write temp lock file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("place lock file: %w", err)
	}
	return nil
}

// runVerify implements `saola verify [path]`. It never fetches, downloads,
// or modifies any file — it only reads the manifest, saola.lock, and
// already-installed artifact directories.
func runVerify(args []string, stdout, stderr io.Writer) int {
	for _, a := range args {
		if a == "--help" {
			fmt.Fprintln(stdout, verifyUsage)
			return 0
		}
	}
	if len(args) > 1 {
		fmt.Fprintln(stderr, usage)
		return 2
	}

	path := manifestPath(args)
	m, err := loadManifest(path)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	lockPath := defaultLockPath(path)
	f, err := os.Open(lockPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	defer f.Close()

	l, err := lock.Parse(f)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	result, err := verify.Run(m, l, verify.Options{BaseDir: installBaseDir})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	for _, a := range result.Artifacts {
		if a.Detail == "" {
			fmt.Fprintf(stdout, "  - %s (%s@%s): %s\n", a.Name, a.Package, a.Version, a.Status)
		} else {
			fmt.Fprintf(stdout, "  - %s (%s@%s): %s — %s\n", a.Name, a.Package, a.Version, a.Status, a.Detail)
		}
	}

	if !result.OK() {
		return 1
	}
	return 0
}
