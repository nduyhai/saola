# TDD Evidence Report: Saola Manifest Format (Milestone 1)

**Source plan**: [.claude/plans/saola-cli.plan.md](../../.claude/plans/saola-cli.plan.md)
**Source PRD**: [.claude/prds/saola-cli.prd.md](../../.claude/prds/saola-cli.prd.md) (milestone 1: "Manifest format defined")

## User Journeys

Derived from the plan/PRD (no gaps requiring new journeys):

1. As a developer, I want to write a `saola.yaml` manifest declaring artifacts (skill/policy/rule)
   with name/type/repo/version, so that the required project setup is declared in one file.
2. As a developer, I want to validate my manifest via `saola manifest validate <path>`, so that I
   know it's well-formed and complete before relying on it.

## Task Report

| Task (from plan) | Summary | Validation command | Result |
|---|---|---|---|
| Task 1: Define the manifest schema | Added `Manifest`/`Artifact` structs in `internal/manifest/manifest.go` | `go build ./...` | PASS |
| Task 2: Implement Parse and Validate | `Parse` decodes YAML via `yaml.v3`; `Validate` checks schema version, required fields, artifact type, duplicate names, joining all violations | `go test ./internal/manifest/... -v` | PASS (7/7) |
| Task 3: Table-driven tests + fixtures | `testdata/valid.yaml`, `testdata/invalid.yaml`, table-driven tests in `manifest_test.go` | `go test ./internal/manifest/... -v` | PASS (7/7) |
| Task 4: Wire `manifest validate` command | `run()`/`runManifest()` dispatcher in `main.go`, tested via injected stdout/stderr instead of process spawning | `go test . -v` | PASS (6/6) |
| Task 5: Update README | Replaced template README with manifest format + usage docs | Manual read-through | Done |

## RED/GREEN Evidence

### Manifest package
- RED (`go test ./internal/manifest/...`): compile failure — `undefined: Parse`, `undefined: Artifact`, `undefined: Manifest` (implementation did not exist yet).
- GREEN (`go test ./internal/manifest/... -v`):
  ```
  --- PASS: TestParseValidManifest (0.00s)
  --- PASS: TestParseMalformedYAML (0.00s)
  --- PASS: TestValidateValidManifest (0.00s)
  --- PASS: TestValidateInvalidManifest (0.00s)
  --- PASS: TestValidateDuplicateNames (0.00s)
  --- PASS: TestValidateUnsupportedSchemaVersion (0.00s)
  --- PASS: TestValidateMissingRepo (0.00s)
  PASS
  ok  	github.com/saola-ai/saola/internal/manifest	0.331s
  ```

### CLI dispatcher
- RED (`go test .`): compile failure — `undefined: run` (dispatcher did not exist yet).
- GREEN (`go test . -v`):
  ```
  --- PASS: TestRunManifestValidateValidManifest (0.00s)
  --- PASS: TestRunManifestValidateInvalidManifest (0.00s)
  --- PASS: TestRunManifestValidateMissingFile (0.00s)
  --- PASS: TestRunManifestValidateMissingPathArg (0.00s)
  --- PASS: TestRunUnknownCommand (0.00s)
  --- PASS: TestRunNoArgs (0.00s)
  PASS
  ok  	github.com/saola-ai/saola	0.337s
  ```
- Manual sanity check (`go run . manifest validate ...`) against both fixtures confirmed exit codes 0 (valid) and 1 (invalid) with human-readable output, matching the automated tests.

### Refactor
No refactor commit was needed — `gofmt -l .` and `go vet ./...` were clean immediately after the GREEN implementation for both the manifest package and the CLI dispatcher.

## Test Specification

| # | What is guaranteed | Test | Type | Result |
|---|---|---|---|---|
| 1 | A well-formed manifest parses into `Manifest`/`Artifact` with correct field values | `internal/manifest/manifest_test.go:TestParseValidManifest` | unit | PASS |
| 2 | Malformed YAML returns a parse error instead of a zero-value manifest | `internal/manifest/manifest_test.go:TestParseMalformedYAML` | unit | PASS |
| 3 | A valid manifest passes `Validate()` with no error | `internal/manifest/manifest_test.go:TestValidateValidManifest` | unit | PASS |
| 4 | An invalid manifest (missing version, bad type) reports all violations, not just the first | `internal/manifest/manifest_test.go:TestValidateInvalidManifest` | unit | PASS |
| 5 | Duplicate artifact names are rejected | `internal/manifest/manifest_test.go:TestValidateDuplicateNames` | unit | PASS |
| 6 | An unsupported manifest schema version is rejected | `internal/manifest/manifest_test.go:TestValidateUnsupportedSchemaVersion` | unit | PASS |
| 7 | A missing `repo` field is rejected | `internal/manifest/manifest_test.go:TestValidateMissingRepo` | unit | PASS |
| 8 | `saola manifest validate <valid-file>` exits 0 and prints each artifact | `main_test.go:TestRunManifestValidateValidManifest` | integration | PASS |
| 9 | `saola manifest validate <invalid-file>` exits 1 and prints the validation errors | `main_test.go:TestRunManifestValidateInvalidManifest` | integration | PASS |
| 10 | A missing manifest file exits 1 with an open error | `main_test.go:TestRunManifestValidateMissingFile` | integration | PASS |
| 11 | Missing the path argument exits 2 with usage | `main_test.go:TestRunManifestValidateMissingPathArg` | integration | PASS |
| 12 | An unknown top-level command exits 2 with usage | `main_test.go:TestRunUnknownCommand` | integration | PASS |
| 13 | No arguments at all exits 2 with usage | `main_test.go:TestRunNoArgs` | integration | PASS |

## Coverage and Known Gaps

```
go test -coverprofile=coverage.out ./...
ok  	github.com/saola-ai/saola	0.364s	coverage: 84.4% of statements
ok  	github.com/saola-ai/saola/internal/manifest	0.363s	coverage: 87.1% of statements

go tool cover -func=coverage.out
...
total:								(statements)	85.7%
```

Both packages exceed the 80% target. Known gaps:
- `main()` itself (0% covered) — it is a thin `os.Exit(run(...))` wrapper around the tested `run()` function; not exercised directly since doing so would require spawning a subprocess for a one-line function.
- `Artifact.label()` (66.7%) — the "unnamed" branch is only reachable when `Name` is already empty, a case that's covered indirectly through other validation failures but not asserted on `label()`'s output directly.
- `make lint` (`golangci-lint`) was not run — the tool isn't installed in this environment. `gofmt -l .` and `go vet ./...` were run instead and are clean.

## Merge Evidence

Checkpoint commits on `main` (not squashed):
1. `test: add reproducer for manifest parse/validate` — RED
2. `fix: implement manifest parse/validate` — GREEN
3. `test: add reproducer for manifest validate CLI dispatcher` — RED
4. `fix: wire manifest validate CLI dispatcher` — GREEN
5. `docs: document saola.yaml manifest format and manifest validate usage`
