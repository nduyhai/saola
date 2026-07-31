# TDD Evidence Report: Manifest Schema v2 (Package Coordinates, Exact Semver, Direct Dependencies)

**Source PRD**: [.claude/prds/saola-cli.prd.md](../../.claude/prds/saola-cli.prd.md) (milestone 4: "Manifest schema v2")
**Plan**: authored and approved inline via `/ecc:plan` (conversational mode — no `.claude/plans/` artifact was written, per that command's input-mode rules for free-form text input)

## User Journeys

1. As a developer, I want to identify an artifact by a Go-module-style package path
   (`host/owner/repo`, e.g. `github.com/saola-ai/skill-go`) instead of a bare `owner/repo`, so
   the provider is self-evident from the path the way Go import paths self-describe their host.
2. As a developer, I want `version` to be validated as an exact, real semantic version, so a
   typo'd or range-style version (`^1.2.3`, `latest`) is caught at validation time, not later.
3. As a developer, I want to declare an artifact's own direct dependencies inline in the
   manifest, so its immediate requirements are visible — without Saola fetching or walking them
   transitively in this milestone.

## Task Report

| Task | Summary | Validation command | Result |
|---|---|---|---|
| Schema types + validation | Renamed `Artifact.Repo`→`Package`; added `Dependency`/`Artifact.Dependencies`; bumped `supportedSchemaVersion` to 2; added `validatePackage` (host/owner/repo shape + host allow-list) and semver regex validation | `go test ./internal/manifest/... -v` | PASS (12 tests, 25 with subtests) |
| Update fixtures | `testdata/valid.yaml`/`invalid.yaml` moved to `package`/`version: 2`, with a `dependencies` example | covered by the above | PASS |
| Fix `internal/install` | `splitRepo`→`splitPackage`, parsing `host/owner/repo`; test literals and fixtures updated | `go test ./internal/install/... -v` | PASS (7/7) |
| Fix `main.go` + rebuild | `runManifest`'s summary line now prints `a.Package` | `go build ./...`, `go test . -v` | PASS (13/13) |
| README + PRD | Rewrote "Manifest format"; added PRD milestone 4; resolved the "what exact fields" open question | Manual read-through | Done |

## RED/GREEN Evidence

### `internal/manifest` (schema v2)
A genuine RED was captured by temporarily reverting the new `manifest.go` implementation (via `git stash`) back to the old, committed v1 schema, writing the new v2-shaped test file against it, confirming the compile failure, committing that as the RED checkpoint, then restoring the new implementation:
- RED (`go test ./internal/manifest/...` against the *old* schema): compile failure —
  ```
  unknown field Package in struct literal of type Artifact
  last.Dependencies undefined (type Artifact has no field or method Dependencies)
  ```
- GREEN (`go test ./internal/manifest/... -v`): 12 tests / 25 with subtests, all PASS — including
  `TestValidatePackageWrongShape` (too few/too many path segments, host without a dot,
  unsupported host) and `TestValidateVersionMustBeExactSemver` (valid exact semver and
  prerelease accepted; missing `v` prefix, `^`/`~` ranges, and non-semver strings rejected) and
  `TestValidateDependencies` (valid dependency; dependency missing version; dependency with an
  invalid package — both referencing `dependency[0]` in the error).

### `internal/install` (fallout from the `Repo`→`Package` rename)
This RED was the direct, expected fallout of the schema rename (not a separately-authored new
test) — visible immediately via:
```
go build ./...
# internal/install: internal\install\install.go:96:34: a.Repo undefined
```
and the same for `install_test.go`/`prune_test.go`'s `Repo:` literals. GREEN once
`splitPackage`/test literals/fixtures were updated: `go test ./internal/install/... -v` — 7/7 PASS.

### `main.go` (fallout from the rename)
Same pattern: `go build ./...` failed on `a.Repo undefined` in `runManifest`'s summary print
until updated to `a.Package`. GREEN: `go build ./...` succeeds, `go test . -v` — 13/13 PASS.

### Manual smoke test (real network, not part of automated tests)
```
$ go run . manifest validate <manifest with package: github.com/spf13/cobra, version: v1.8.0,
                               dependencies: [{package: github.com/spf13/pflag, version: v1.0.5}]>
manifest is valid (1 artifacts):
  - cobra (skill) github.com/spf13/cobra@v1.8.0
exit=0

$ go run . install <same manifest>
  - cobra ok
exit=0
# .claude/skills/cobra/ contained cobra's real repo files
```
Confirms the new package-path schema round-trips correctly through validation and through the
existing `install` pipeline (Milestones 2/3) unchanged in behavior. Smoke-test output deleted
afterward (gitignored, not committed).

## Test Specification

| # | What is guaranteed | Test | Type | Result |
|---|---|---|---|---|
| 1 | A valid v2 manifest parses, including a nested `dependencies` entry | `internal/manifest/manifest_test.go:TestParseValidManifest` | unit | PASS |
| 2 | A manifest with schema version ≠ 2 fails validation | `internal/manifest/manifest_test.go:TestValidateUnsupportedSchemaVersion` | unit | PASS |
| 3 | A missing `package` field is rejected | `internal/manifest/manifest_test.go:TestValidateMissingPackage` | unit | PASS |
| 4 | Package paths with the wrong segment count, a hostless-looking host, or an unsupported host are all rejected with a specific message | `internal/manifest/manifest_test.go:TestValidatePackageWrongShape` (4 subtests) | unit | PASS |
| 5 | Version must be exact `v`-prefixed semver; ranges and non-semver strings are rejected | `internal/manifest/manifest_test.go:TestValidateVersionMustBeExactSemver` (6 subtests) | unit | PASS |
| 6 | A dependency's package/version are validated with the same rules, and errors reference `dependency[N]` | `internal/manifest/manifest_test.go:TestValidateDependencies` (3 subtests) | unit | PASS |
| 7 | `install`'s `splitPackage` correctly extracts owner/repo from a `host/owner/repo` path for the existing fetch pipeline | `internal/install/install_test.go` (via `TestInstallAllSucceed` etc., updated to `Package` literals) | unit | PASS |
| 8 | `saola manifest validate`/`install`/`update` all still work end-to-end against the new schema | `main_test.go` (updated fixtures) + manual smoke test above | integration | PASS |

## Coverage and Known Gaps

```
go test -coverprofile=coverage.out ./...
ok  	github.com/saola-ai/saola                        0.820s	coverage: 87.1% of statements
ok  	github.com/saola-ai/saola/internal/archive        (cached)	coverage: 80.9% of statements
ok  	github.com/saola-ai/saola/internal/github         (cached)	coverage: 88.2% of statements
ok  	github.com/saola-ai/saola/internal/install        0.426s	coverage: 81.2% of statements
ok  	github.com/saola-ai/saola/internal/manifest       0.396s	coverage: 93.9% of statements

go tool cover -func=coverage.out
total: (statements) 86.2%
```

Every package exceeds the 80% target; `internal/manifest` rose to 93.9% (new validation logic is
heavily table-tested). Known gaps, consistent with prior milestones:
- `main()` (0%) — thin `os.Exit(run(...))` wrapper, not exercised directly.
- `splitPackage`'s unsupported-host branch (part of why it shows 66.7%) — only reachable with a
  package `Manifest.Validate()` would already reject; `installOne` doesn't assume its caller
  validated, but no test manifest reaching `installOne` has an invalid host.
- `label()`'s "unnamed" branch (66.7%, unchanged from prior milestones) — same known gap as
  before.
- `make lint` (`golangci-lint`) still not run — not installed in this environment; `gofmt -l .`
  and `go vet ./...` are clean across the whole module.

## Merge Evidence

Checkpoint commits on `main` (not squashed), in order:
1. `test: add reproducer for manifest schema v2 (package/semver/dependencies)` — RED (against the
   temporarily-reverted old schema)
2. `fix: implement manifest schema v2 (package/semver/dependencies)` — GREEN
3. `fix: update internal/install for manifest schema v2's Package field` — GREEN (rename fallout)
4. `fix: update main.go's manifest summary for schema v2's Package field` — GREEN (rename fallout)
5. `docs: document manifest schema v2, add milestone 4 to PRD`
