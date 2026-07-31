# TDD Evidence Report: Content-Addressed Cache + Installation Pipeline

**Source**: authored and approved inline via `/ecc:plan` (conversational mode — no `.claude/plans/` artifact was written, per that command's input-mode rules for free-form text input)
**PRD status**: internal architecture work — no PRD row added. This is the first task that *integrates* every package built earlier this session (`manifest`, `provider`, `resolver`, `lock`, `github.Provider`) into one working pipeline, but it still doesn't touch the CLI (`main.go`/`saola install`) — that remains the natural next milestone.

## User Journeys

1. As a developer, I want `saola.yaml` read, a `saola.lock` either read as-is or freshly resolved
   and written, and every declared artifact's bundle fetched, verified, and cached — one pipeline,
   not several manual steps.
2. As a developer, I want identical content stored once regardless of how many artifacts or
   projects reference it, and I never want a fetch repeated for something already cached.
3. As a developer, I want a corrupted or tampered download to be rejected outright, never silently
   placed where a trusted cache entry is expected to be.
4. As a security-conscious user, I want a guarantee that installing artifacts never executes or
   interprets their content — only raw bytes ever move through the pipeline.

## Task Report

| Task | Summary | Validation command | Result |
|---|---|---|---|
| `lock.Parse` | Fills the gap flagged as follow-up in the lock task; mirrors `manifest.Parse` | `go test ./internal/lock/... -v` | PASS (8/8) |
| `internal/cache` | Content-addressed store; `Put` verifies while writing, renaming into place only on a match | `go test ./internal/cache/... -v` | PASS (8/8) |
| `internal/installer` | `Run` ties manifest+provider+resolver+lock+cache into the full 6-step flow | `go test ./internal/installer/... -v` | PASS (8/8) |
| Full-module check + real-network smoke test + evidence | Confirmed isolation; a real two-run pipeline against `spf13/pflag` proved fresh-resolve → fetch → cache-hit end to end | `go build ./...`, `go test ./...`, manual smoke test | PASS |

## RED/GREEN Evidence

### `lock.Parse`
- RED: `undefined: Parse`. GREEN: 8/8 PASS, including a `Marshal`→`Parse` round-trip.

### `internal/cache`
- RED: `undefined: Cache`. GREEN: 8/8 PASS —
  ```
  --- PASS: TestCachePutAndOpen
  --- PASS: TestCachePutChecksumMismatchRejected
  --- PASS: TestCacheHasMissingChecksum
  --- PASS: TestCacheOpenMissingChecksum
  --- PASS: TestCacheRejectsUnsupportedAlgorithm
  --- PASS: TestCacheHasInvalidChecksumFormat
  --- PASS: TestCacheOpenInvalidChecksumFormat
  --- PASS: TestCacheDefaultRoot
  ```
  `TestCachePutChecksumMismatchRejected` is the key atomicity proof: after a rejected mismatch,
  `Has` still reports false, and no `tmp-*` file is left behind in the cache directory.

### `internal/installer`
- RED: `undefined: Run`, `RunOptions`, `ArtifactReport`. GREEN: 8/8 PASS (4 initial + 4 added to
  close a coverage gap) —
  ```
  --- PASS: TestRunFreshResolveAndWritesLock
  --- PASS: TestRunReadsExistingLockWithoutResolving
  --- PASS: TestRunSkipsCachedArtifacts
  --- PASS: TestRunContinuesPastFailureAndReportsError
  --- PASS: TestRunMissingManifestFile
  --- PASS: TestRunInvalidManifest
  --- PASS: TestRunMalformedExistingLock
  --- PASS: TestRunResolveFailurePropagates
  ```

### A test-design bug caught and fixed
`TestRunSkipsCachedArtifacts` originally pre-populated the cache but used a **fresh** resolve (no
existing lock), expecting zero `DownloadBundle` calls. It failed immediately:
`downloadCalls = 1, want 0`. The reason: `lock.Generate` itself must download each bundle once to
compute its checksum — that happens *before* the cache is ever consulted, and is unrelated to the
per-artifact fetch step's own cache check. The cache-skip guarantee only holds when reading an
**existing** lock (no `Generate` call at all). Fixed by giving the test a pre-existing lock,
matching what it actually claims to prove — the same category of caught test-assumption bug as
the resolver's property-test fix earlier in this session, just found via a plain unit test this
time instead of a randomized one.

### Refactor
None needed — `gofmt -l .` and `go vet ./...` were clean throughout.

## Real-Network Smoke Test (not part of the automated suite)

Ran the full pipeline twice against `github.com/spf13/pflag@v1.0.5` using the real
`github.Provider`, in a fresh temp directory (no pre-existing lock or cache):

```
--- First run ---
LockSource: resolved
  github.com/spf13/pflag@v1.0.5 source=fetched checksum=sha256:9a2cae1f8e8ab0d2cc8ebe468e871af28d9ac0962cf0520999e3ba85f0c7b808

--- saola.lock (written by the first run) ---
lockVersion: 1
resolverVersion: "1"
artifacts:
    - package: github.com/spf13/pflag
      version: v1.0.5
      source: https://codeload.github.com/spf13/pflag/tar.gz/refs/tags/v1.0.5
      digest: 2e9d26c8c37aae03e3f9d4e90b7116f5accb7cab
      checksum: sha256:9a2cae1f8e8ab0d2cc8ebe468e871af28d9ac0962cf0520999e3ba85f0c7b808

--- Second run (same lock/cache dir) ---
Second run LockSource: existing
  github.com/spf13/pflag@v1.0.5 source=cache
```

This confirms, against real GitHub and a real filesystem:
- First run resolves fresh, fetches the real bundle, writes a real, readable `saola.lock`.
- Second run reads that lock as-is (`LockSource: existing`) and serves the artifact entirely from
  the cache (`source=cache`) — no second download.

Scratch harness and temp directories deleted afterward, not committed.

## Test Specification

| # | What is guaranteed | Test | Type | Result |
|---|---|---|---|---|
| 1 | `Parse`/`Marshal` round-trip correctly | `lock/lock_test.go:TestParseRoundTripsWithMarshal` | unit | PASS |
| 2 | `Cache.Put`+`Open` round-trip exact bytes | `cache/cache_test.go:TestCachePutAndOpen` | unit | PASS |
| 3 | A checksum mismatch is rejected and leaves no trace (`Has` stays false, no leftover temp file) | `TestCachePutChecksumMismatchRejected` | unit | PASS |
| 4 | Unsupported/malformed checksum formats are rejected by `Has`/`Open`/`Put` | `TestCacheRejectsUnsupportedAlgorithm`, `TestCacheHasInvalidChecksumFormat`, `TestCacheOpenInvalidChecksumFormat` | unit | PASS |
| 5 | A fresh install (no lock) resolves, fetches, caches, and writes a lock file | `installer/installer_test.go:TestRunFreshResolveAndWritesLock` | integration | PASS |
| 6 | An existing lock is read as-is — resolution (`ResolveVersion`/`FetchManifest`) is never triggered | `TestRunReadsExistingLockWithoutResolving` | integration | PASS |
| 7 | A cached artifact (with an existing lock) is never re-downloaded | `TestRunSkipsCachedArtifacts` | integration | PASS |
| 8 | One artifact's fetch failure doesn't block others; `Report.Err()` aggregates | `TestRunContinuesPastFailureAndReportsError` | integration | PASS |
| 9 | A missing manifest, an invalid manifest, a malformed existing lock, and a resolution failure all propagate as fatal `Run` errors (not per-artifact report entries) | `TestRunMissingManifestFile`, `TestRunInvalidManifest`, `TestRunMalformedExistingLock`, `TestRunResolveFailurePropagates` | integration | PASS |

## Coverage and Known Gaps

```
go test -coverprofile=coverage.out ./internal/cache/... ./internal/installer/... ./internal/lock/...
ok  	github.com/saola-ai/saola/internal/cache        coverage: 84.2% of statements
ok  	github.com/saola-ai/saola/internal/installer    coverage: 86.8% of statements
ok  	github.com/saola-ai/saola/internal/lock         coverage: 95.7% of statements
```

All three exceed the 80% target. Remaining gaps are narrow, hard-to-trigger branches (e.g.
`cache.Put`'s mid-write I/O failure, `installer.installArtifact`'s `Cache.Has` I/O-error branch)
not worth further dedicated tests for this milestone. `make lint` (`golangci-lint`) was not run —
still not installed in this environment; `gofmt -l .` and `go vet ./...` are clean across the
whole module.

## Merge Evidence

Checkpoint commits on `main` (not squashed), in order:
1. `test: add reproducer for lock.Parse` — RED
2. `fix: implement lock.Parse` — GREEN
3. `test: add reproducer for internal/cache content-addressed store` — RED
4. `fix: implement internal/cache content-addressed store` — GREEN
5. `test: add reproducer for the installer orchestration pipeline` — RED
6. `fix: implement the installer orchestration pipeline` — GREEN (includes the caught-and-fixed
   test-assumption bug described above)
7. `test: close coverage gaps for installer manifest/lock error paths`

## Follow-up (not part of this task)

- CLI wiring: `main.go`/`saola install` still uses the older, simpler `internal/install` +
  `github.HTTPFetcher` path, unrelated to this new cache-aware pipeline. Wiring `installer.Run`
  into the CLI (and deciding what happens to `internal/install` — replace, or extend it to
  extract from the cache into `.claude/<type>s/<name>/`) is the natural next milestone.
- Staleness detection: an existing lock is trusted unconditionally, even if the manifest's
  declared artifacts have since changed. Deliberately out of scope, per the plan.
- Cache eviction/garbage collection: none implemented — the content-addressed store only grows.
