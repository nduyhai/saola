# TDD Evidence Report: Saola Install & Update (Milestones 2 & 3)

**Source plan**: `.claude/plans/saola-cli-install.plan.md` was not written to the repo (the plan was authored and approved inside a Plan Mode session and saved to `C:\Users\ndhai\.claude\plans\yes-humble-marble.md`, outside this repo). This report stands in as the durable record of what was verified.
**Source PRD**: [.claude/prds/saola-cli.prd.md](../../.claude/prds/saola-cli.prd.md) (milestone 2: "`saola install`", milestone 3: "`saola update`")

## User Journeys

1. As a developer, I want `saola install <manifest>` to fetch every declared artifact's GitHub
   tag and place it under `.claude/<type>s/<name>/`, so a fresh clone gets the exact declared
   setup with one command.
2. As a developer, I want one artifact's fetch failure to not block the others, and to see every
   per-artifact outcome, so a multi-artifact manifest failing on one entry doesn't hide problems
   with the rest.
3. As a developer, I want `saola update <manifest>` to do everything `install` does, and also
   remove any locally-installed artifact directory no longer declared in the manifest, so my
   local `.claude/` stays in sync with a teammate's manifest changes.

## Task Report

| Task | Summary | Validation command | Result |
|---|---|---|---|
| `go mod tidy` cleanup | Promoted `yaml.v3` from indirect to direct | `go build ./...` | PASS |
| `internal/github` (HTTPFetcher) | Fetches tarballs from `codeload.github.com/{owner}/{repo}/tar.gz/refs/tags/{ref}` via stdlib `net/http` | `go test ./internal/github/... -v` | PASS (3/3) |
| `internal/archive` (ExtractTarGz) | Extracts a tar.gz, stripping the wrapping top-level dir, rejecting path-traversal and symlink/hardlink entries | `go test ./internal/archive/... -v` | PASS (4/4) |
| `internal/install` (Install) | Fetches+extracts every artifact via an injectable `Fetcher`; continues past a single failure; always overwrites the target directory | `go test ./internal/install/... -v` | PASS (4/4 for Install) |
| `internal/install` (Prune) | Directory-scan based: removes locally-installed artifact directories no longer declared; missing type dirs are a no-op | `go test ./internal/install/... -v` | PASS (3/3 for Prune) |
| Wire `saola install`/`saola update` | `runInstall`/`runUpdate` in `main.go`, sharing a new `loadManifest` helper (also used by the refactored `runManifest`); `newFetcher`/`installBaseDir` seams let tests inject a fake fetcher and a temp install directory | `go test . -v` | PASS (13/13, covers both commands) |
| `.gitignore` + README | Added `.claude/skills/`, `.claude/policies/`, `.claude/rules/` to `.gitignore`; documented both commands, directory layout, overwrite/prune semantics, and the private-repo-auth gap | Manual read-through | Done |

## RED/GREEN Evidence

### `internal/github`
- RED (`go test ./internal/github/...`): compile failure — `undefined: HTTPFetcher`.
- GREEN: 3/3 pass — success against `httptest.Server`, 404 error mentions owner/repo/ref, unreachable-server error.

### `internal/archive`
- RED (`go test ./internal/archive/...`): compile failure — `undefined: ExtractTarGz`.
- GREEN: 4/4 pass — top-level dir stripped with nested dirs preserved, empty archive is a no-op, path-traversal entry rejected (and confirmed nothing was written outside `dest`), symlink entry rejected.

### `internal/install` (Install + Prune)
- RED (`go test ./internal/install/...`): compile failure — `undefined: Install`, `undefined: Options`, `undefined: TargetDir`, then (after Install was implemented) `undefined: Prune`.
- GREEN: 7/7 pass —
  ```
  --- PASS: TestInstallAllSucceed
  --- PASS: TestInstallContinuesPastFailure
  --- PASS: TestTargetDirPluralization
  --- PASS: TestInstallOverwritesStaleFiles
  --- PASS: TestPruneRemovesStaleKeepsDeclared
  --- PASS: TestPruneMissingTypeDirIsNoOp
  --- PASS: TestPruneAllDeclaredKeepsEverything
  ```

### CLI (`saola install` / `saola update`)
- RED (`go test .`): compile failure — `undefined: newFetcher`, `undefined: installBaseDir` (main_test.go referenced the not-yet-added seams).
- GREEN: 13/13 pass (6 pre-existing `manifest validate` tests + 7 new install/update tests):
  ```
  --- PASS: TestRunManifestValidateValidManifest
  --- PASS: TestRunManifestValidateInvalidManifest
  --- PASS: TestRunManifestValidateMissingFile
  --- PASS: TestRunManifestValidateMissingPathArg
  --- PASS: TestRunUnknownCommand
  --- PASS: TestRunNoArgs
  --- PASS: TestRunInstallSuccess
  --- PASS: TestRunInstallPartialFailure
  --- PASS: TestRunInstallInvalidManifest
  --- PASS: TestRunInstallMissingFile
  --- PASS: TestRunInstallDefaultsToSaolaYaml
  --- PASS: TestRunUpdateInstallsAndPrunes
  --- PASS: TestRunUpdateInvalidManifest
  ```

### Manual smoke test (real network, not part of automated tests)
Per the plan's verification section, ran against a real public GitHub repo/tag (not a fake fetcher):
```
$ go run . install <manifest declaring spf13/cobra@v1.8.0>
  - cobra ok
exit=0
# .claude/skills/cobra/ contained cobra's real repo files (CONDUCT.md, LICENSE.txt, etc.)

$ go run . update <manifest declaring spf13/pflag@v1.0.5 instead>
  - other ok
  - cobra removed
exit=0
# .claude/skills/ then contained only "other" (pflag) — cobra was pruned
```
Confirms the `HTTPFetcher` → `ExtractTarGz` → `Install`/`Prune` pipeline works end-to-end against real GitHub, not just fakes. Smoke-test output was deleted afterward (gitignored, not committed).

### Refactor
`runManifest` was refactored to use the new shared `loadManifest` helper as part of the GREEN step for `runInstall`/`runUpdate` (not a separate pass) — `gofmt -l .` and `go vet ./...` were clean throughout, so no additional refactor commit was needed.

## Test Specification

| # | What is guaranteed | Test | Type | Result |
|---|---|---|---|---|
| 1 | `HTTPFetcher.Fetch` requests `{base}/{owner}/{repo}/tar.gz/refs/tags/{ref}` and returns the response body | `internal/github/fetch_test.go:TestHTTPFetcherFetchSuccess` | unit | PASS |
| 2 | A non-200 response produces an error naming owner/repo/ref | `internal/github/fetch_test.go:TestHTTPFetcherFetchNotFound` | unit | PASS |
| 3 | An unreachable server produces an error | `internal/github/fetch_test.go:TestHTTPFetcherFetchNetworkError` | unit | PASS |
| 4 | Extraction strips the tarball's wrapping top-level directory, preserving nested structure | `internal/archive/tarball_test.go:TestExtractTarGzStripsTopLevelDirAndNests` | unit | PASS |
| 5 | An archive containing only the wrapping directory extracts to an empty directory | `internal/archive/tarball_test.go:TestExtractTarGzEmptyArchive` | unit | PASS |
| 6 | A path-traversal entry is rejected and nothing is written outside `dest` | `internal/archive/tarball_test.go:TestExtractTarGzRejectsPathTraversal` | unit | PASS |
| 7 | A symlink entry is rejected | `internal/archive/tarball_test.go:TestExtractTarGzRejectsSymlink` | unit | PASS |
| 8 | All artifacts install successfully via an injected Fetcher | `internal/install/install_test.go:TestInstallAllSucceed` | unit | PASS |
| 9 | One artifact's fetch failure doesn't block the others from installing | `internal/install/install_test.go:TestInstallContinuesPastFailure` | unit | PASS |
| 10 | `TargetDir` pluralizes skill/policy/rule correctly (including irregular "policy"→"policies") | `internal/install/install_test.go:TestTargetDirPluralization` | unit | PASS |
| 11 | Re-installing overwrites stale files from a prior install | `internal/install/install_test.go:TestInstallOverwritesStaleFiles` | unit | PASS |
| 12 | `Prune` removes undeclared artifact directories and keeps declared ones | `internal/install/prune_test.go:TestPruneRemovesStaleKeepsDeclared` | unit | PASS |
| 13 | `Prune` treats a missing type directory as zero removals, not an error | `internal/install/prune_test.go:TestPruneMissingTypeDirIsNoOp` | unit | PASS |
| 14 | `Prune` removes nothing when every installed artifact is still declared | `internal/install/prune_test.go:TestPruneAllDeclaredKeepsEverything` | unit | PASS |
| 15 | `saola install <manifest>` exits 0 and reports each artifact on success | `main_test.go:TestRunInstallSuccess` | integration | PASS |
| 16 | `saola install <manifest>` exits 1 and names the failing artifact when one fails | `main_test.go:TestRunInstallPartialFailure` | integration | PASS |
| 17 | `saola install` on an invalid manifest exits 1 without attempting any fetch | `main_test.go:TestRunInstallInvalidManifest` | integration | PASS |
| 18 | `saola install` on a missing manifest file exits 1 | `main_test.go:TestRunInstallMissingFile` | integration | PASS |
| 19 | `saola install` with no path argument defaults to `./saola.yaml` | `main_test.go:TestRunInstallDefaultsToSaolaYaml` | integration | PASS |
| 20 | `saola update` installs declared artifacts and prunes undeclared ones in one run | `main_test.go:TestRunUpdateInstallsAndPrunes` | integration | PASS |
| 21 | `saola update` on an invalid manifest exits 1 | `main_test.go:TestRunUpdateInvalidManifest` | integration | PASS |

## Coverage and Known Gaps

```
go test -coverprofile=coverage.out ./...
ok  	github.com/saola-ai/saola                        0.829s	coverage: 87.1% of statements
ok  	github.com/saola-ai/saola/internal/archive        0.404s	coverage: 80.9% of statements
ok  	github.com/saola-ai/saola/internal/github         0.907s	coverage: 88.2% of statements
ok  	github.com/saola-ai/saola/internal/install        0.450s	coverage: 82.3% of statements
ok  	github.com/saola-ai/saola/internal/manifest       (cached)	coverage: 87.1% of statements

go tool cover -func=coverage.out
total: (statements) 85.0%
```

Every package exceeds the 80% target, matching Milestone 1's bar. Known gaps:
- `main()` (0% covered) — thin `os.Exit(run(...))` wrapper, same as Milestone 1; not exercised directly.
- `TargetDir`'s unknown-type fallback branch (part of why `install.go`'s `TargetDir`/`installOne` show <100%) — only reachable with an artifact type `Manifest.Validate()` would already reject; `Install` doesn't assume its caller validated, but no test manifest with an invalid type reaches this path.
- `runUpdate`'s `pruneErr` branch — not exercised; would require making `Prune` fail (e.g. an unremovable directory), which wasn't worth the added test complexity for this milestone.
- `extractFile`'s non-default-mode branch and `splitRepo`'s malformed-repo branch are exercised only indirectly (via the manual smoke test's real archives and existing validated manifests, respectively) — not by a dedicated unit test.
- `make lint` (`golangci-lint`) was not run — the tool isn't installed in this environment, same limitation as Milestone 1. `gofmt -l .` and `go vet ./...` were run instead and are clean across the whole module.

## Merge Evidence

Checkpoint commits on `main` (not squashed), in order:
1. `docs: add ADR-0001 (GitHub as the artifact registry)` — housekeeping, previously-missed commit
2. `chore: promote yaml.v3 to a direct dependency (go mod tidy)`
3. `test: add reproducer for internal/github HTTPFetcher` — RED
4. `fix: implement internal/github HTTPFetcher` — GREEN
5. `test: add reproducer for internal/archive ExtractTarGz` — RED
6. `fix: implement internal/archive ExtractTarGz` — GREEN
7. `test: add reproducer for internal/install Install/TargetDir` — RED
8. `fix: implement internal/install Install/TargetDir` — GREEN
9. `test: add reproducer for internal/install Prune` — RED
10. `fix: implement internal/install Prune` — GREEN
11. `test: add reproducer for saola install/update CLI commands` — RED (covers both commands)
12. `fix: wire saola install and saola update CLI commands` — GREEN (covers both commands)
13. `docs: document saola install/update, update .gitignore for fetched artifact dirs`
