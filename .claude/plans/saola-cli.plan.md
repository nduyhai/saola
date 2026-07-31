# Plan: Saola Manifest Format

**Source PRD**: .claude/prds/saola-cli.prd.md
**Selected Milestone**: 1 — Manifest format defined
**Complexity**: Small

## Summary
Define the `saola.yaml` manifest schema (list of artifacts — skill/policy/rule — each with a
name, type, GitHub repo, and version) as a Go package that can parse and validate a manifest
file, plus a minimal `saola manifest validate <path>` command to exercise it end-to-end. This is
purely format + parsing/validation — no fetching, installing, or GitHub network calls yet
(that's milestones 2/3).

## Patterns to Mirror
| Category | Source | Pattern |
|---|---|---|
| Naming | n/a | No existing code beyond `main.go` — nothing to mirror. Using standard Go layout: `internal/manifest/` for the schema package, keep the single binary's `main()` at repo root (matches current `Makefile`'s `MAIN_PACKAGE=.` and `BINARY_NAME`). |
| Error handling | n/a | No existing pattern. Use plain `error` returns wrapped with `fmt.Errorf("%w", ...)`; CLI prints the error to stderr and exits non-zero — idiomatic Go, no custom error framework. |
| Logging | n/a | No existing pattern; not needed for this milestone (validate is a synchronous, one-shot command that just prints result/errors). |
| Data access | n/a | No existing pattern; manifest is read via `os.Open` + `gopkg.in/yaml.v3` decode — first external dependency in the module. |
| Tests | n/a | No existing test files. Use Go's standard `testing` package with table-driven tests and `testdata/` fixtures, per Go convention. |

## Files to Change
| File | Action | Why |
|---|---|---|
| `go.mod` / `go.sum` | UPDATE | Add `gopkg.in/yaml.v3` — needed to parse the YAML manifest |
| `internal/manifest/manifest.go` | CREATE | Defines `Manifest`/`Artifact` structs, `Parse(io.Reader) (*Manifest, error)`, and `(*Manifest) Validate() error` |
| `internal/manifest/manifest_test.go` | CREATE | Table-driven tests covering valid manifest, missing required fields, invalid `type`, duplicate artifact names |
| `internal/manifest/testdata/valid.yaml` | CREATE | Fixture: a manifest with 2+ artifacts covering all three types (skill/policy/rule) |
| `internal/manifest/testdata/invalid.yaml` | CREATE | Fixture: missing version + invalid type, for validation-failure tests |
| `main.go` | UPDATE | Replace the placeholder `Hello World` with a `manifest validate <path>` subcommand that parses+validates a manifest and prints a human-readable summary or error |
| `README.md` | UPDATE | Replace template README content with a short section documenting the `saola.yaml` format and the `manifest validate` command |

## Tasks

### Task 1: Define the manifest schema
- **Action**: In `internal/manifest/manifest.go`, define:
  ```go
  type Manifest struct {
      Version   int        `yaml:"version"`
      Artifacts []Artifact `yaml:"artifacts"`
  }

  type Artifact struct {
      Name    string `yaml:"name"`
      Type    string `yaml:"type"`    // "skill" | "policy" | "rule"
      Repo    string `yaml:"repo"`    // "owner/repo"
      Version string `yaml:"version"` // git tag, e.g. "v2.1.0"
  }
  ```
- **Mirror**: No existing pattern — this establishes the convention for future packages (`internal/<domain>/`).
- **Validate**: `go build ./...` compiles.

### Task 2: Implement Parse and Validate
- **Action**: `Parse(r io.Reader) (*Manifest, error)` decodes YAML via `yaml.v3`. `(*Manifest) Validate() error` checks: `Version` is a supported schema version (`1`); each artifact has non-empty `Name`, `Repo` (matches `owner/repo` shape), `Version`; `Type` is one of `skill`/`policy`/`rule`; no duplicate `Name` values across artifacts. Collect all violations and return them joined (`errors.Join`), not just the first.
- **Mirror**: n/a (first package in the module).
- **Validate**: Unit tests in `manifest_test.go` pass.

### Task 3: Table-driven tests + fixtures
- **Action**: Add `testdata/valid.yaml` (parses and validates clean) and `testdata/invalid.yaml`
  (missing version + bad type, to exercise multiple validation failures at once). Write
  table-driven tests for `Parse` and `Validate` covering: valid manifest, malformed YAML, missing
  required fields, invalid `type`, duplicate names.
- **Mirror**: Standard Go `testing` table-driven style.
- **Validate**: `go test ./internal/manifest/...` — all cases pass.

### Task 4: Wire a minimal `manifest validate` command
- **Action**: In `main.go`, replace the `Hello World` placeholder with argument dispatch:
  `saola manifest validate <path>` opens the file, calls `manifest.Parse` then `.Validate()`,
  prints a one-line-per-artifact summary on success or the joined validation errors (exit code 1)
  on failure. Keep this minimal — no CLI framework dependency yet (stdlib `os.Args` is enough for
  one subcommand); revisit if milestone 2/3 need more subcommands than stdlib comfortably
  handles.
- **Mirror**: n/a.
- **Validate**: `go run . manifest validate internal/manifest/testdata/valid.yaml` exits 0 and
  prints the artifacts; running against `testdata/invalid.yaml` exits 1 and prints the errors.

### Task 5: Update README
- **Action**: Replace the current template-repo README content with: what Saola is (one line),
  the `saola.yaml` format (the example from Task 1), and how to run `manifest validate`.
- **Mirror**: n/a — current README is template boilerplate referencing `go-module`, not this
  project.
- **Validate**: Manual read-through; no build impact.

## Validation
```bash
go build ./...
go test -v ./...
go run . manifest validate internal/manifest/testdata/valid.yaml
go run . manifest validate internal/manifest/testdata/invalid.yaml   # expect exit 1
make lint
```

## Risks
| Risk | Likelihood | Mitigation |
|---|---|---|
| Adding `gopkg.in/yaml.v3` requires network access to run `go mod tidy`/`go mod download`; may be unavailable in this environment | Medium | Vendor or fetch the dependency at implementation time in an environment with network access; flag if `go mod tidy` fails |
| Manifest schema fields may need to change once milestone 2 (`install`) reveals what's actually needed (e.g. install path, auth) | Medium | Keep `Version: 1` schema versioning so a future breaking change is explicit, not silent |
| No CLI framework chosen yet — stdlib dispatch works for 1 subcommand but may need revisiting once `install`/`update` are added in milestones 2/3 | Low | Explicitly deferred; revisit only if stdlib dispatch becomes awkward |

## Acceptance
- [ ] All tasks complete
- [ ] Validation passes
- [ ] Patterns mirrored, not reinvented (none existed — this plan establishes the first ones)
