// Package manifest defines the saola.yaml schema and validates it.
package manifest

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// supportedSchemaVersion is the only Manifest.Version this package accepts.
const supportedSchemaVersion = 2

var validArtifactTypes = map[string]bool{
	"skill":  true,
	"policy": true,
	"rule":   true,
}

// supportedHosts is the allow-list of package-path hosts this version of
// Saola knows how to resolve. Adding a provider later is a one-line change
// here — the same way Go recognizes well-known VCS hosts by prefix.
var supportedHosts = map[string]bool{
	"github.com": true,
}

// semverRe matches an exact, "v"-prefixed semantic version (semver.org
// grammar), e.g. "v2.1.0", "v1.0.0-beta.1", "v1.0.0+build.5".
var semverRe = regexp.MustCompile(
	`^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
		`(-(0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(\.(0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*)?` +
		`(\+[0-9a-zA-Z-]+(\.[0-9a-zA-Z-]+)*)?$`,
)

// nameRe restricts Artifact.Name to a safe charset. Name is later used as
// a filesystem path segment (internal/install.TargetDir), so this
// whitelist — no path separators, no leading dot/dash — is what prevents
// a value like ".." or "../evil" from ever reaching a path.Join call.
var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Manifest is the parsed contents of a saola.yaml file.
type Manifest struct {
	Version   int        `yaml:"version"`
	Artifacts []Artifact `yaml:"artifacts"`
}

// Artifact is a single dependency declared in a Manifest.
type Artifact struct {
	Name         string       `yaml:"name"`
	Type         string       `yaml:"type"`
	Package      string       `yaml:"package"`
	Version      string       `yaml:"version"`
	Dependencies []Dependency `yaml:"dependencies,omitempty"`
}

// Dependency is a direct dependency declared by an Artifact. It is parsed
// and validated only — Saola does not fetch or walk dependencies
// transitively, and a Dependency deliberately has no Dependencies field of
// its own so the schema can't model a full graph.
type Dependency struct {
	Package string `yaml:"package"`
	Version string `yaml:"version"`
}

// Parse decodes a saola.yaml manifest from r.
func Parse(r io.Reader) (*Manifest, error) {
	var m Manifest
	if err := yaml.NewDecoder(r).Decode(&m); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	return &m, nil
}

// Validate reports every violation found in m, joined into a single error.
// It returns nil if m is valid.
func (m *Manifest) Validate() error {
	var errs []error

	if m.Version != supportedSchemaVersion {
		errs = append(errs, fmt.Errorf("unsupported manifest version %d (expected %d)", m.Version, supportedSchemaVersion))
	}

	seen := make(map[string]bool, len(m.Artifacts))
	for i, a := range m.Artifacts {
		errs = append(errs, a.validate(i)...)

		if a.Name == "" {
			continue
		}
		if seen[a.Name] {
			errs = append(errs, fmt.Errorf("artifact[%d]: duplicate artifact name %q", i, a.Name))
		}
		seen[a.Name] = true
	}

	return errors.Join(errs...)
}

func (a Artifact) validate(index int) []error {
	var errs []error

	if a.Name == "" {
		errs = append(errs, fmt.Errorf("artifact[%d]: name is required", index))
	} else if !nameRe.MatchString(a.Name) {
		errs = append(errs, fmt.Errorf("artifact[%d]: name %q must start with a letter or digit and contain only letters, digits, \".\", \"_\", or \"-\" (no path separators)", index, a.Name))
	}
	if !validArtifactTypes[a.Type] {
		errs = append(errs, fmt.Errorf("artifact[%d] (%s): invalid type %q (want skill, policy, or rule)", index, a.label(), a.Type))
	}

	prefix := fmt.Sprintf("artifact[%d] (%s)", index, a.label())
	errs = append(errs, validateCoordinates(prefix, a.Package, a.Version)...)

	for j, d := range a.Dependencies {
		depPrefix := fmt.Sprintf("%s: dependency[%d]", prefix, j)
		errs = append(errs, validateCoordinates(depPrefix, d.Package, d.Version)...)
	}

	return errs
}

// validateCoordinates validates a package path + exact version pair, shared
// by both top-level artifacts and their direct dependencies.
func validateCoordinates(prefix, pkg, version string) []error {
	var errs []error

	if pkg == "" {
		errs = append(errs, fmt.Errorf("%s: package is required", prefix))
	} else if err := validatePackage(pkg); err != nil {
		errs = append(errs, fmt.Errorf("%s: package %q: %w", prefix, pkg, err))
	}

	if version == "" {
		errs = append(errs, fmt.Errorf("%s: version is required", prefix))
	} else if !semverRe.MatchString(version) {
		errs = append(errs, fmt.Errorf("%s: version %q is not a valid exact semantic version (want e.g. \"v1.2.3\")", prefix, version))
	}

	return errs
}

// validatePackage checks that pkg has the Go-module-style shape
// "<host>/<owner>/<repo>", and that its host is a recognized provider.
func validatePackage(pkg string) error {
	parts := strings.Split(pkg, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return fmt.Errorf("must be in \"host/owner/repo\" form")
	}

	host := parts[0]
	if !strings.Contains(host, ".") {
		return fmt.Errorf("host %q does not look like a domain", host)
	}
	if !supportedHosts[host] {
		return fmt.Errorf("unsupported provider host %q", host)
	}

	return nil
}

func (a Artifact) label() string {
	if a.Name == "" {
		return "unnamed"
	}
	return a.Name
}
