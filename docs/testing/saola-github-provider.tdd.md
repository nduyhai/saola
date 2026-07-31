# TDD Evidence Report: GitHub as the First Real ArtifactProvider

**Source**: authored and approved inline via `/ecc:plan` (conversational mode — no `.claude/plans/` artifact was written, per that command's input-mode rules for free-form text input)
**PRD status**: internal architecture/domain-layer work, not a business-outcome milestone — no PRD row added, same treatment as the `ArtifactProvider`, resolver, and lock tasks. `internal/install` still uses the older, simpler `HTTPFetcher` — wiring this richer `Provider` in (and refactoring `install` to consume `ArtifactProvider` generally) is flagged as follow-up, not done here.

## User Journeys

1. As a resolver/lock consumer, I want a real `ArtifactProvider` backed by GitHub, so the domain
   logic already built against the fake (`MemoryProvider`) can eventually work against real
   public repositories without any change to `resolver`/`lock` themselves.
2. As a developer, I want tags resolved to their immutable commit SHA (handling both lightweight
   and annotated tags transparently), so a lock file's `digest` field is trustworthy even if a
   tag is later force-moved upstream.
3. As a developer whose repo publishes GitHub Releases with built archives, I want those assets
   preferred over an auto-generated source tarball.
4. As an operator, I want a distinguishable error when GitHub rate-limits requests, and an
   absolute guarantee that a configured token never leaks into a log or error message.

## Task Report

| Task | Summary | Validation command | Result |
|---|---|---|---|
| Groundwork | YAML tags on `provider.ArtifactManifest`; extracted `codeloadTarballURL` shared helper | `go build ./...` | PASS |
| `Provider` implementation | `ResolveVersion` (commits API), `FetchManifest` (Contents API, default-on-missing), `DownloadBundle`/`Provenance` (shared `resolveSourceURL`: release asset preferred, codeload fallback), `RateLimitError`, Bearer auth | `go test ./internal/github/... -v` | PASS (25/25) |
| Full-module check + real-network smoke test + evidence | Confirmed isolation; real request against `cli/cli` exercised every method end-to-end, including a genuine Release-asset download | `go build ./...`, `go test ./...`, manual smoke test | PASS |

## RED/GREEN Evidence

- RED (`go test ./internal/github/...`): compile failure —
  ```
  undefined: Provider
  undefined: RateLimitError
  undefined: commitResponse
  undefined: releaseResponse
  ```
- GREEN (`go test ./internal/github/... -v`): 17/17 PASS on the first implementation attempt —
  ```
  --- PASS: TestProviderImplementsArtifactProvider
  --- PASS: TestProviderResolveVersionSuccess
  --- PASS: TestProviderResolveVersionNotFound
  --- PASS: TestProviderResolveVersionRateLimited
  --- PASS: TestProviderFetchManifestSuccess
  --- PASS: TestProviderFetchManifestMissingFileReturnsDefault
  --- PASS: TestProviderDownloadBundlePrefersMatchingReleaseAsset
  --- PASS: TestProviderDownloadBundleFallsBackWhenReleaseHasNoMatchingAsset
  --- PASS: TestProviderDownloadBundleFallsBackWhenNoRelease
  --- PASS: TestProviderProvenanceMirrorsSourceResolution
  --- PASS: TestProviderSendsAuthorizationHeader
  --- PASS: TestProviderNeverLogsCredentials
  --- PASS: TestProviderRejectsUnsupportedHost
  ```
  (plus the 3 pre-existing `HTTPFetcher` tests and 1 new interface-assertion test, unaffected)
- 8 more tests added afterward to close a coverage gap (74.8% → 88.5%), covering: both
  `RateLimitError` branches' message text, `Provider`'s zero-value default fields
  (`apiBase`/`codeloadBase`/`client`), the secondary rate-limit (`Retry-After`) path, unsupported
  hosts on `DownloadBundle`/`Provenance`/`FetchManifest`, and unexpected-status (500) responses
  from the manifest, release-lookup, and download endpoints.

### Refactor
None needed — `gofmt -l .` and `go vet ./...` were clean throughout.

## Real-Network Smoke Test (not part of the automated suite)

Ran against `github.com/cli/cli@v2.40.0` (GitHub's own CLI — chosen specifically because its
releases publish real `.tar.gz` platform binaries, unlike most library repos):

```
ResolveVersion: digest=54d56cab3a0882b43ac794df59924dc3f93bb75c
FetchManifest: {Name: Type: Version:v2.40.0 Dependencies:[]}
Provenance: provider=github source=https://github.com/cli/cli/releases/download/v2.40.0/gh_2.40.0_linux_386.tar.gz digest=54d56cab3a0882b43ac794df59924dc3f93bb75c
DownloadBundle: streamed 9690608 bytes
```

This confirms, against real GitHub (not mocks):
- `ResolveVersion` returns a genuine commit SHA for the tag.
- `FetchManifest` correctly defaults to an empty manifest (no `saola-artifact.yaml` exists in
  `cli/cli` — expected, since virtually no repo has adopted this brand-new convention yet), with
  no error.
- **`Provenance`/`DownloadBundle` picked a real Release asset** (`gh_2.40.0_linux_386.tar.gz`)
  over the codeload fallback — the asset-preference logic works against a real release with
  real assets, not just the mocked scenario.
- The full ~9.6MB asset streamed successfully.

Scratch harness deleted afterward, not committed.

## Test Specification

| # | What is guaranteed | Test | Type | Result |
|---|---|---|---|---|
| 1 | `*Provider` satisfies `ArtifactProvider` | `provider_test.go:TestProviderImplementsArtifactProvider` | unit | PASS |
| 2 | `ResolveVersion` resolves a tag to its commit SHA | `TestProviderResolveVersionSuccess` | unit | PASS |
| 3 | A 404 on resolve is a plain error, not `*RateLimitError` | `TestProviderResolveVersionNotFound` | unit | PASS |
| 4 | Primary rate limit (403 + `X-RateLimit-Remaining: 0` + reset) yields `*RateLimitError` with the correct `ResetAt` | `TestProviderResolveVersionRateLimited` | unit | PASS |
| 5 | Secondary rate limit (429 + `Retry-After`) yields `*RateLimitError` with the correct `RetryAfter` | `TestProviderResolveVersionSecondaryRateLimit` | unit | PASS |
| 6 | `FetchManifest` parses a present manifest file's YAML, including nested dependencies | `TestProviderFetchManifestSuccess` | unit | PASS |
| 7 | `FetchManifest` returns a default (not an error) when the file is missing | `TestProviderFetchManifestMissingFileReturnsDefault` | unit | PASS |
| 8 | `DownloadBundle` prefers a `.tar.gz`/`.tgz` Release asset when one exists | `TestProviderDownloadBundlePrefersMatchingReleaseAsset` | unit | PASS |
| 9 | `DownloadBundle` falls back to codeload when a release exists but has no matching asset | `TestProviderDownloadBundleFallsBackWhenReleaseHasNoMatchingAsset` | unit | PASS |
| 10 | `DownloadBundle` falls back to codeload when no release exists at all | `TestProviderDownloadBundleFallsBackWhenNoRelease` | unit | PASS |
| 11 | `Provenance` reports the same source URL `DownloadBundle` would use | `TestProviderProvenanceMirrorsSourceResolution` | unit | PASS |
| 12 | A configured `Token` is sent as `Authorization: Bearer <token>` | `TestProviderSendsAuthorizationHeader` | unit | PASS |
| 13 | A configured `Token` never appears in a returned error's message, even on failure | `TestProviderNeverLogsCredentials` | unit | PASS |
| 14 | Every method rejects a non-`github.com` host | `TestProviderRejectsUnsupportedHost`, `TestProviderDownloadBundleAndProvenanceRejectUnsupportedHost` | unit | PASS |
| 15 | Both `RateLimitError` message branches (reset-at, retry-after, neither) produce sensible text | `TestRateLimitErrorMessages` | unit | PASS (3 subtests) |
| 16 | Zero-value `Provider` fields resolve to documented defaults; a configured `Client` is honored | `TestProviderDefaultsWhenFieldsEmpty` | unit | PASS |
| 17 | Unexpected (500) responses from the manifest, release-lookup, and fallback-download endpoints all propagate as errors | `TestProviderFetchManifestUnexpectedStatus`, `TestProviderGetReleaseUnexpectedStatus`, `TestProviderDownloadBundleUnexpectedStatus` | unit | PASS |

## Coverage and Known Gaps

```
go test -coverprofile=coverage.out ./internal/github/...
ok  	github.com/saola-ai/saola/internal/github	0.903s	coverage: 88.5% of statements
```

`resolveSourceURL`, `client`, `apiBase`, `codeloadBase`, `Error` (RateLimitError) all at 100%.
Remaining gaps (`doRequest` 84.6%, `splitPackage` 83.3%, `getRelease` 80%, `FetchManifest`/
`Provenance` mid-80s%) are narrow edge branches (e.g. malformed request construction, a
release-lookup succeeding with an unparseable JSON body) not worth further dedicated tests for
this milestone. `make lint` (`golangci-lint`) was not run — still not installed in this
environment; `gofmt -l .` and `go vet ./...` are clean across the whole module.

## Merge Evidence

Checkpoint commits on `main` (not squashed), in order:
1. `chore: groundwork for the GitHub ArtifactProvider adapter`
2. `test: add reproducer for GitHub ArtifactProvider adapter` — RED
3. `fix: implement the GitHub ArtifactProvider adapter` — GREEN
4. `test: close coverage gaps for GitHub provider error paths and defaults`

## Follow-up (not part of this task)

- Wiring `Provider` into `internal/install`/the CLI (replacing or complementing the simpler
  `HTTPFetcher`), so `saola install`/`update` can eventually resolve transitive dependencies and
  emit a real `saola.lock`.
- Private-repo support (the `Token` field exists and is wired through, but this task's scope was
  explicitly public repos only — no attempt was made to validate private-repo behavior).
- Per-instance caching of `resolveSourceURL`/`getRelease` results, since `DownloadBundle` and
  `Provenance` each independently look up the release when both are called for the same
  resolved artifact — a minor, deliberately-deferred inefficiency (interface methods are
  self-contained by design, no call-order assumption).
