// Package manifest defines the saola.yaml schema and validates it.
package manifest

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

// supportedSchemaVersion is the only Manifest.Version this package accepts.
const supportedSchemaVersion = 1

var validArtifactTypes = map[string]bool{
	"skill":  true,
	"policy": true,
	"rule":   true,
}

// Manifest is the parsed contents of a saola.yaml file.
type Manifest struct {
	Version   int        `yaml:"version"`
	Artifacts []Artifact `yaml:"artifacts"`
}

// Artifact is a single dependency declared in a Manifest.
type Artifact struct {
	Name    string `yaml:"name"`
	Type    string `yaml:"type"`
	Repo    string `yaml:"repo"`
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
	}
	if a.Repo == "" {
		errs = append(errs, fmt.Errorf("artifact[%d] (%s): repo is required", index, a.label()))
	} else if !strings.Contains(a.Repo, "/") {
		errs = append(errs, fmt.Errorf("artifact[%d] (%s): repo %q must be in \"owner/repo\" form", index, a.label(), a.Repo))
	}
	if a.Version == "" {
		errs = append(errs, fmt.Errorf("artifact[%d] (%s): version is required", index, a.label()))
	}
	if !validArtifactTypes[a.Type] {
		errs = append(errs, fmt.Errorf("artifact[%d] (%s): invalid type %q (want skill, policy, or rule)", index, a.label(), a.Type))
	}

	return errs
}

func (a Artifact) label() string {
	if a.Name == "" {
		return "unnamed"
	}
	return a.Name
}
