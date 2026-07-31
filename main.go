package main

import (
	"fmt"
	"io"
	"os"

	"github.com/nduyhai/saola/internal/manifest"
)

const usage = "usage: saola manifest validate <path>"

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
	default:
		fmt.Fprintf(stderr, "unknown command %q\n%s\n", args[0], usage)
		return 2
	}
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

	path := args[0]
	f, err := os.Open(path)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	defer f.Close()

	m, err := manifest.Parse(f)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if err := m.Validate(); err != nil {
		fmt.Fprintf(stderr, "manifest is invalid:\n%v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "manifest is valid (%d artifacts):\n", len(m.Artifacts))
	for _, a := range m.Artifacts {
		fmt.Fprintf(stdout, "  - %s (%s) %s@%s\n", a.Name, a.Type, a.Repo, a.Version)
	}
	return 0
}
