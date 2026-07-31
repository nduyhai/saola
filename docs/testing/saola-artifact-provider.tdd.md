# TDD Evidence Report: ArtifactProvider Domain Interface + MemoryProvider

**Source**: authored and approved inline via `/ecc:plan` (conversational mode — no `.claude/plans/` artifact was written, per that command's input-mode rules for free-form text input)
**PRD status**: this is internal architecture groundwork, not a business-outcome milestone — no PRD row was added. It lays groundwork for a future "pluggable provider" milestone (a real GitHub-backed `ArtifactProvider`, and eventually `internal/install` consuming it instead of the narrower `github.Fetcher`), which is explicitly **not** implemented here per the request ("Do not implement GitHub integration until the domain tests pass").

## User Journeys

1. As a future provider implementer (starting with GitHub, later others), I want a single
   `ArtifactProvider` interface to implement — resolve a version, fetch the artifact's own
   manifest, download its bundle, and report provenance — so behavior is consistent regardless
   of backend.
2. As a developer testing code that depends on `ArtifactProvider`, I want an in-memory fake with
   canned data, so I never need real network access to test that dependency.

## Task Report

| Task | Summary | Validation command | Result |
|---|---|---|---|
| Interface + types + fake | `Coordinates`, `ResolvedVersion`, `ArtifactManifest` (reusing `manifest.Dependency`), `Provenance`, `ArtifactProvider` interface, `MemoryProvider` | `go test ./internal/provider/... -v` | PASS (9/9) |
| Full-module check | Confirmed the new package is fully isolated — nothing else changed | `go build ./...`, `go test ./...` | PASS across all 6 packages |
| Evidence + housekeeping | This report; no PRD milestone added (see above) | `gofmt -l .`, `go vet ./...`, coverage | Clean, 100% |

## RED/GREEN Evidence

- RED (`go test ./internal/provider/...`): compile failure —
  ```
  undefined: Coordinates
  undefined: MemoryEntry
  undefined: ArtifactProvider
  undefined: NewMemoryProvider
  ```
  (interface, types, and fake did not exist yet)
- GREEN (`go test ./internal/provider/... -v`): 9/9 PASS —
  ```
  --- PASS: TestMemoryProviderImplementsArtifactProvider
  --- PASS: TestMemoryProviderResolveVersion
  --- PASS: TestMemoryProviderResolveVersionNotFound
  --- PASS: TestMemoryProviderFetchManifest
  --- PASS: TestMemoryProviderFetchManifestNotFound
  --- PASS: TestMemoryProviderDownloadBundle
  --- PASS: TestMemoryProviderDownloadBundleNotFound
  --- PASS: TestMemoryProviderProvenance
  --- PASS: TestMemoryProviderProvenanceNotFound
  ```

### Refactor
None needed — `gofmt -l .` and `go vet ./...` were clean immediately after the GREEN implementation.

## Test Specification

| # | What is guaranteed | Test | Type | Result |
|---|---|---|---|---|
| 1 | `*MemoryProvider` satisfies `ArtifactProvider` (compile-time check) | `provider_test.go:TestMemoryProviderImplementsArtifactProvider` | unit | PASS |
| 2 | `ResolveVersion` returns the canned `ResolvedVersion` (with `Digest`) for known coordinates | `provider_test.go:TestMemoryProviderResolveVersion` | unit | PASS |
| 3 | `ResolveVersion` errors for unknown coordinates | `provider_test.go:TestMemoryProviderResolveVersionNotFound` | unit | PASS |
| 4 | `FetchManifest` returns the artifact's own name/type/version/dependencies, keyed off the resolved version | `provider_test.go:TestMemoryProviderFetchManifest` | unit | PASS |
| 5 | `FetchManifest` errors for an unresolved/unknown resolved version | `provider_test.go:TestMemoryProviderFetchManifestNotFound` | unit | PASS |
| 6 | `DownloadBundle` streams the exact canned bundle bytes | `provider_test.go:TestMemoryProviderDownloadBundle` | unit | PASS |
| 7 | `DownloadBundle` errors for an unknown resolved version | `provider_test.go:TestMemoryProviderDownloadBundleNotFound` | unit | PASS |
| 8 | `Provenance` returns provider/source/digest/fetched-at for a known resolved version | `provider_test.go:TestMemoryProviderProvenance` | unit | PASS |
| 9 | `Provenance` errors for an unknown resolved version | `provider_test.go:TestMemoryProviderProvenanceNotFound` | unit | PASS |

## Coverage and Known Gaps

```
go test -coverprofile=coverage.out ./internal/provider/...
ok  	github.com/saola-ai/saola/internal/provider	0.385s	coverage: 100.0% of statements
```

100% coverage — every method and branch (found/not-found) of `MemoryProvider` is exercised.
No known gaps in this package. `make lint` (`golangci-lint`) was not run — still not installed
in this environment, same limitation as every prior milestone; `gofmt -l .` and `go vet ./...`
are clean.

## Merge Evidence

Checkpoint commits on `main` (not squashed), in order:
1. `test: add reproducer for ArtifactProvider domain interface` — RED
2. `fix: implement ArtifactProvider interface and MemoryProvider` — GREEN

## Follow-up (not part of this task)

A real GitHub-backed `ArtifactProvider` implementation, and refactoring `internal/install` to
consume `ArtifactProvider` instead of its narrower `Fetcher` interface, are natural next steps —
deliberately deferred per the request that GitHub integration wait until these domain tests pass.
