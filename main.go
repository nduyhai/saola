package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/nduyhai/saola/internal/github"
	"github.com/nduyhai/saola/internal/graph"
	"github.com/nduyhai/saola/internal/install"
	"github.com/nduyhai/saola/internal/manifest"
)

const usage = "usage: saola manifest validate <path>\n" +
	"       saola install [path-to-saola.yaml]\n" +
	"       saola update [path-to-saola.yaml]\n" +
	"       saola graph [--format text|json] [path-to-saola.yaml]\n" +
	"       saola why <package> [path-to-saola.yaml]"

// newFetcher constructs the install.Fetcher used by install/update. Tests
// override this to inject a fake fetcher instead of making real HTTP calls.
var newFetcher = func() install.Fetcher { return &github.HTTPFetcher{} }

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

func runManifest(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "validate" {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	args = args[1:]
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}

	m, err := loadManifest(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "manifest is valid (%d artifacts):\n", len(m.Artifacts))
	for _, a := range m.Artifacts {
		fmt.Fprintf(stdout, "  - %s (%s) %s@%s\n", a.Name, a.Type, a.Package, a.Version)
	}
	return 0
}

func runInstall(args []string, stdout, stderr io.Writer) int {
	m, err := loadManifest(manifestPath(args))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	results := install.Install(context.Background(), m, install.Options{Fetcher: newFetcher(), BaseDir: installBaseDir})
	printInstallResults(stdout, results)

	if err := results.Err(); err != nil {
		fmt.Fprintf(stderr, "install failed:\n%v\n", err)
		return 1
	}
	return 0
}

func runUpdate(args []string, stdout, stderr io.Writer) int {
	m, err := loadManifest(manifestPath(args))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	results := install.Install(context.Background(), m, install.Options{Fetcher: newFetcher(), BaseDir: installBaseDir})
	printInstallResults(stdout, results)

	removed, pruneErr := install.Prune(installBaseDir, m)
	for _, name := range removed {
		fmt.Fprintf(stdout, "  - %s removed\n", name)
	}

	if err := results.Err(); err != nil {
		fmt.Fprintf(stderr, "update failed:\n%v\n", err)
		return 1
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

	m, err := loadManifest(manifestPath(args[1:]))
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
