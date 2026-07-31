# TDD Evidence Report: Reproducible Lock File and Verification (Milestone 6)

**Source**: authored inline via `/ecc:plan` (conversational mode, free-form task spec) and approved by the user with **"yes all."**
**Required reading performed before implementation**: `README.md`, `.claude/prds/saola-cli.prd.md`, `.claude/plans/saola-cli.plan.md`, `docs/adr/` (0001, 0002), `docs/testing/` (all prior evidence reports), `main.go`, `internal/manifest`, `internal/graph`, `internal/install`, `internal/github`, and — discovered mid-planning to be directly relevant — `internal/resolver`, `internal/lock`, `internal/cache`, `internal/installer`, `internal/provider`. This repo has no `AGENTS.md`.

**Key finding from reading before planning**: the `internal/resolver`/`internal/lock`/`internal/cache`/`internal/installer` stack from an earlier milestone existed but was never wired to any CLI command — `saola install`/`update` used a completely separate, simpler tag-based path (`internal/install` + `github.HTTPFetcher`). This milestone's design explicitly accounts for that split (see ADR-0003 and the architecture decisions below) rather than assuming a single existing pipeline.

## User Journeys

1. As a developer, I want `saola lock` to pin every declared artifact to an immutable commit and content digest, so a moved or force-replaced Git tag can never silently change what gets installed.
2. As a developer, I want `saola verify` to tell me — without touching the network or my filesystem — whether my installed artifacts still match what was locked, and exactly how each one differs if not.
3. As a developer, I want `saola install --frozen` to refuse to proceed unless a valid, matching lock exists, and to fail loudly if any digest doesn't match, rather than silently installing something different from what was locked.
4. As a developer, I want ordinary `saola install`/`saola update` to automatically benefit from a valid lock file when one exists, falling back to today's tag-based behavior (with a clear recommendation to run `saola lock`) when it doesn't — without ever silently rewriting the lock.
5. As a developer, I want a failed `saola update` to never remove artifacts that were already correctly installed.

## Architecture Decisions

Recorded in [ADR-0003](../adr/0003-lock-file-format-and-integrity-digests.md):
1. **Lock format redesign** — `version`, `manifestDigest` (canonical-JSON hash of the parsed manifest, whitespace/comment-invariant), and per-artifact `name`/`type`/`package`/`version`/`commit`/`archiveDigest`/`contentDigest`.
2. **`saola lock` bypasses `internal/resolver`** — validates via `internal/graph` (pure, local) instead of the network-driven transitive walk, since ADR-0002's closed-graph model already proves there's nothing transitively undiscovered.
3. **Immutability fix** — `github.Provider.DownloadBundle`'s codeload fallback was found (while planning) to build its URL from the mutable tag instead of the resolved commit SHA, undermining the exact guarantee this milestone needs. Fixed as a prerequisite.
4. **`saola lock` extracts each artifact into a scratch directory purely to compute `contentDigest`**, so `verify`/frozen-install always compare installed content against a value fixed *at lock time*, not a self-referential value the installer just produced.
5. **`internal/lockinstall` extracts to a scratch directory sibling of the real target directory** (same volume) and only replaces the target via `RemoveAll`+`Rename` after every check (archive digest, extraction, content digest) has already passed — so a failed artifact never leaves the target directory partially replaced.
6. **Normal (non-`--frozen`) `saola install`/`update` become lock-aware**: if a valid, matching lock exists, install uses the lock-driven path; otherwise it falls back to today's tag-based path with an actionable `saola lock` recommendation. `--frozen` requires the lock-driven path and fails outright if the lock is missing or stale.
7. **`saola update`'s fetch mechanism is intentionally left unchanged** (still tag-based) — only its prune-ordering bug is fixed. Making `update` lock-aware was out of scope for this milestone, per the plan's explicit scoping.

## Command Contracts

| Command | Reads network? | Writes files? | Exit 0 | Exit 1 | Exit 2 |
|---|---|---|---|---|---|
| `saola lock [path]` | Yes (resolve+download) | `<manifest-dir>/saola.lock` only, atomically | lock written | resolve/digest/graph/manifest failure; existing lock untouched | usage error, `--help` |
| `saola verify [path]` | No | None | every artifact `ok` | integrity/consistency failure | usage error |
| `saola install --frozen [path]` | Yes (download only, by resolved commit) | `.claude/<type>s/<name>/` only | all artifacts installed | missing/stale lock, digest mismatch, download failure | usage error |
| `saola install [path]` (no `--frozen`) | Yes | `.claude/<type>s/<name>/` only | all artifacts installed (lock-driven or tag-based) | install failure | usage error |
| `saola manifest validate [path]` | No | None | schema + graph valid | schema or graph invalid | usage error |

`saola lock --help` / `saola verify --help` / `saola install --help` print usage and exit 0.

## Task Report

| Task | Summary | Validation | Result |
|---|---|---|---|
| `internal/treedigest` | Deterministic two-level file-hash content digest; symlink rejection; empty-dir invariance | `go test ./internal/treedigest/...` | PASS (9/9) |
| `internal/lock` redesign | New `Lock`/`Entry` shape, `ManifestDigest`, `ResolveGraph`, digest-computing `Generate` | `go test ./internal/lock/...` | PASS (17/17) |
| `github.Provider` immutability fix (×2) | Fixed to use `resolved.Digest`; **real-network smoke test then caught a second bug** — wrong codeload URL shape for a bare commit SHA — fixed and reverified | `go test ./internal/github/...` + real-network smoke test | PASS (24/24) |
| `saola lock` CLI | Graph validation before any network call; atomic write; doesn't clobber existing lock on failure | `go test . -run TestRunLock` | PASS (7/7) |
| `internal/verify` | Five-way classification (`ok`/`missing`/`modified`/`unexpected`/`lock-mismatch`); structural top-level errors | `go test ./internal/verify/...` | PASS (14/14) |
| `saola verify` CLI | Exit-code matrix; output terminology; no mutation | `go test . -run TestRunVerify` | PASS (7/7) |
| `internal/lockinstall` | Fetch by commit; archive/content digest verification; scratch-dir atomic replace; continue-past-failure | `go test ./internal/lockinstall/...` | PASS (6/6) |
| `saola install --frozen` + lock-aware normal install | Frozen requires valid lock; normal install uses lock when valid, else falls back with a note | `go test . -run TestRunInstall` | PASS (11/11) |
| Update prune-safety fix | Prune only runs after every install succeeds | `go test . -run TestRunUpdate` | PASS (3/3) |
| `manifest validate` graph integration | Now also runs `graph.Build`; default path; excess-arg rejection | `go test . -run TestRunManifestValidate` | PASS (6/6) |
| CLI polish | `--help` for lock/verify/install; excess positional args rejected on every command | `go test .` | PASS (all) |

## RED/GREEN Evidence

Every task followed RED (failing test, compile failure or behavioral "unknown command"/wrong exit code) → commit → GREEN (implementation) → commit, per this session's established convention. Full chronological commit log for this milestone:

```
5235b7e docs: add ADR-0003 for lock file format, integrity digests, and immutability fix
1eecfb2 test: add reproducer for internal/treedigest content-hash scheme          — RED
da025c9 fix: implement internal/treedigest deterministic content-hash scheme      — GREEN
d960965 fix: redesign saola.lock format with manifest/archive/content digests     — GREEN (test file rewritten in same commit; see note below)
852e252 fix: DownloadBundle codeload fallback fetches by resolved commit, not tag — GREEN
8f03ba1 test: add reproducer for saola lock CLI command                          — RED
2046fa3 fix: wire saola lock CLI command                                         — GREEN
20ea88c test: add reproducer for internal/verify classification engine           — RED
6884633 fix: implement internal/verify classification engine                     — GREEN
0fbe819 test: add reproducer for saola verify CLI command                        — RED
5f24127 fix: wire saola verify CLI command                                       — GREEN
5300433 test: add reproducer for internal/lockinstall lock-driven install        — RED
e2178b5 fix: implement internal/lockinstall lock-driven install pipeline         — GREEN
cd439d5 refactor: extract lock.Validate shared by verify and frozen install      — REFACTOR
6df7bbe test: add reproducer for saola install --frozen and lock-aware install   — RED
279ae16 fix: wire saola install --frozen and lock-aware normal install           — GREEN
4549976 test: add reproducer for update prune-safety bug                        — RED
55db252 fix: only prune after every install succeeds in saola update            — GREEN
804cf91 test: add reproducer for manifest validate graph integration            — RED
ddbb257 fix: integrate dependency-graph validation into manifest validate       — GREEN
0c09ccc test: add reproducer for --help and excess-positional-arg rejection     — RED
0af8560 fix: add saola install --help; reject excess positional args           — GREEN
82ca408 test: add direct unit tests for lock.Validate                          — coverage completion
89132c8 fix: use the correct codeload URL shape for a raw commit SHA           — GREEN (real-network smoke-test finding)
```

**Note on `d960965`**: redesigning `internal/lock`'s public shape (`Entry.Digest`→`Commit`, `Entry.Checksum`→`ArchiveDigest`, new `ContentDigest`, `Generate`'s signature) required rewriting `internal/lock/lock_test.go` and `internal/installer`'s test fixtures in the same commit rather than a separate RED step, since the old and new API shapes cannot coexist in one package. RED was confirmed via `go build ./...` failing on `internal/installer`'s stale call sites before the fix; GREEN confirmed both packages' full test suites passing after.

## Two real bugs caught only by real-network testing

Fake-provider unit tests can only catch what they're told to expect — both of the following slipped past a fully green unit-test suite until a real-network smoke test against `github.com/spf13/pflag@v1.0.5` was run:

1. **Immutability gap** (`852e252`): `DownloadBundle`'s codeload fallback used `resolved.Version` (the mutable tag) instead of `resolved.Digest` (the resolved commit SHA) — found while *reading* the code during planning, before any test ran.
2. **Wrong codeload URL shape** (`89132c8`): after fixing (1), a real `saola lock` run against `pflag` returned a 404. GitHub's codeload service addresses a bare commit SHA as `.../tar.gz/<sha>` — no `refs/tags/` prefix — but the fix reused the tag-shaped URL builder (`.../tar.gz/refs/tags/<sha>`), which only resolves for an actual tag name. The existing unit tests had "passed" because their mock HTTP routes were registered to match the same wrong assumption. Fixed by adding a distinct `codeloadCommitTarballURL` helper and correcting every affected mock route to the real shape.

After both fixes, a full real-network run of `lock` → `install` (lock-aware) → `verify` (clean) → `install --frozen` → tamper-and-`verify` (correctly reports `modified`) all passed end-to-end against the real repository (temp directory, cleaned up afterward — never committed).

## Test Specification

| # | What is guaranteed | Test | Result |
|---|---|---|---|
| 1 | Empty manifest locks to zero artifacts | `TestRunLockWritesLockFile` variants / `lock.Generate` with empty resolved set | PASS |
| 2 | One artifact locks with all required fields | `lock_test.go:TestGenerateRecordsAllFields` | PASS |
| 3 | Shuffled declaration order produces byte-identical lock output | `TestMarshalByteIdenticalAcrossRepeatedGeneration` (chain/diamond/multi-root) | PASS |
| 4 | Repeated generation is stable | same as above | PASS |
| 5 | Whitespace/comment-only manifest changes preserve `manifestDigest` | `TestManifestDigestInvariantToWhitespaceButSensitiveToContent` | PASS |
| 6 | Semantic manifest changes (version, dependency) invalidate the digest | `TestManifestDigestInvariantToWhitespaceButSensitiveToContent`, `TestManifestDigestSensitiveToDependencyChanges` | PASS |
| 7 | Tag resolves to a commit SHA | `github/provider_test.go:TestProviderResolveVersionSuccess` | PASS |
| 8 | Archive checksum generation | `TestGenerateRecordsAllFields` | PASS |
| 9 | Content digest reflects extracted files, not raw bytes | `TestGenerateContentDigestReflectsExtractedFiles` | PASS |
| 10 | Failed resolution does not overwrite an existing lock | `main_test.go:TestRunLockDoesNotOverwriteExistingLockOnFailure` | PASS |
| 11 | Atomic write (temp + rename in the same directory) | `writeLockAtomic` implementation + #10's proof of no partial state | PASS |
| 12 | Unsupported lock version rejected | `lock_test.go:TestValidateRejectsUnsupportedVersion`, `verify_test.go:TestVerifyUnsupportedLockVersionIsError` | PASS |
| 13 | Missing lock / stale manifest digest detected | `TestValidateRejectsStaleManifestDigest`, `TestVerifyStaleManifestDigestIsError` | PASS |
| 14 | Missing lock entry classified `lock-mismatch` | `TestVerifyLockMismatchNoCorrespondingEntry` | PASS |
| 15 | Extra lock entry classified `unexpected` | `TestVerifyUnexpectedLockEntry` | PASS |
| 16 | Mismatched package/type/version classified `lock-mismatch` | `TestVerifyLockMismatchFieldMismatch` | PASS |
| 17 | Duplicate lock entry is a top-level error | `TestVerifyDuplicateLockEntryIsError` | PASS |
| 18 | Malformed commit/digest format classified `lock-mismatch` | `TestVerifyLockMismatchMalformedCommit`, `TestVerifyLockMismatchMalformedDigest` | PASS |
| 19 | Valid installed artifact classified `ok` | `TestVerifyOK` | PASS |
| 20 | Missing artifact directory classified `missing` | `TestVerifyMissing` | PASS |
| 21 | Modified/added/removed file all classified `modified` | `TestVerifyModifiedFile`, `TestVerifyAddedFile`, `TestVerifyRemovedFile` | PASS |
| 22 | Symlink rejected by content digest | `treedigest_test.go:TestHashRejectsSymlink` | PASS |
| 23 | Path-escape guarded (via existing archive extraction) | `archive/tarball_test.go:TestExtractTarGzRejectsPathTraversal` (pre-existing, reused) | PASS |
| 24 | Valid frozen install | `lockinstall_test.go:TestInstallValidLockInstall`, `main_test.go:TestRunInstallFrozenSuccess` | PASS |
| 25 | Frozen install requires a lock; rejects a stale one | `TestRunInstallFrozenRequiresLock`, `TestRunInstallFrozenRejectsStaleLock` | PASS |
| 26 | Archive/content digest mismatch rejected | `TestInstallArchiveDigestMismatch`, `TestInstallContentDigestMismatch` | PASS |
| 27 | Fetch uses the immutable commit, not the tag | `TestInstallValidLockInstall` (asserts `downloadDigests`), `github/provider_test.go:TestProviderDownloadBundleUsesResolvedCommitNotTag` | PASS |
| 28 | No lock mutation during install/frozen-install | by construction — `lockinstall` never touches `saola.lock` | PASS (design-level) |
| 29 | No partial destination replacement on failure | `TestInstallDoesNotReplaceExistingDirectoryOnFailure` | PASS |
| 30 | Normal install remains supported; falls back with a note when lock is missing | `TestRunInstallFallsBackWithNoteWhenLockMissing`, all pre-existing `TestRunInstall*` | PASS |
| 31 | Update remains supported; failed update does not prune | `TestRunUpdateInstallsAndPrunes`, `TestRunUpdateFailedInstallDoesNotPrune` | PASS |
| 32 | Graph and why remain deterministic (regression) | all pre-existing `TestRunGraph*`/`TestRunWhy*` | PASS |
| 33 | `manifest validate` catches graph conflicts | `TestRunManifestValidateCatchesGraphConflict` | PASS |
| 34 | No test performs real network requests | every test uses `provider.MemoryProvider` or a local fake; the one real-network run was a manual smoke test, not part of `go test ./...` | confirmed |

## Failure / Exit-Code Matrix (`saola verify`)

| Scenario | Classification / exit code |
|---|---|
| Everything matches | every artifact `ok`, exit 0 |
| Installed directory absent | `missing`, exit 1 |
| Installed content changed | `modified`, exit 1 |
| Lock entry with no manifest artifact | `unexpected`, exit 1 |
| Manifest artifact with no lock entry, or field mismatch, or malformed commit/digest | `lock-mismatch`, exit 1 |
| Lock file missing, unsupported version, stale manifest digest, or duplicate entry | top-level error, exit 1 |
| Malformed manifest | top-level error, exit 1 |
| Too many positional args | exit 2 |

## Security Review

Checked against the milestone's required list:

| Concern | Finding |
|---|---|
| Zip Slip / path traversal | Covered by `internal/archive.ExtractTarGz`'s existing `safeJoin` guard, reused unchanged by `lockinstall` and lock's own `digestBundle` |
| Symlink extraction | `archive.ExtractTarGz` rejects symlink/hardlink tar entries (pre-existing); `treedigest.Hash` independently rejects any symlink encountered while hashing |
| Archive bombs / unbounded extraction | **Known limitation, not addressed this phase** — no size/entry-count limit exists in `internal/archive.ExtractTarGz` today; this predates this milestone and applies equally to the existing `saola install` path. Flagged here rather than silently left undocumented |
| Checksum comparison mistakes | Plain string equality on hex-encoded digests — appropriate for integrity checks (not a secret-comparison/timing-attack context) |
| Temporary-file permissions | `os.CreateTemp` defaults to `0600`; no world-readable temp files created |
| Partial writes | `saola lock` uses temp-file+rename in the lock's own directory; `lockinstall` extracts to a scratch directory beside the target and only `RemoveAll`+`Rename`s in after every check passes |
| TOCTOU risks | A brief window exists between `RemoveAll(targetDir)` and `Rename(scratchDir, targetDir)` in `lockinstall` where the target doesn't exist — accepted, matches (and is safer than) the existing `internal/install` path's equivalent window; not attacker-facing in a single-process local CLI |
| Unsafe replacement of existing installed directories | Improved over the pre-existing `install` package: `lockinstall` only ever replaces a target directory after archive digest, extraction, and content digest have all already succeeded |
| Context cancellation / HTTP timeout | `github.Provider` retains its existing 60s default `http.Client` timeout and threads `ctx` through every request via `http.NewRequestWithContext` |

**Explicitly not claimed**: this milestone provides SHA-256 **integrity** based on trusted lock-file content — not **publisher authenticity**. Nothing here verifies who produced a commit or archive.

## Coverage

```
internal/treedigest    90.3% (Hash), 75.0% (hashFile) — 87.2% package total
internal/lock           87.5% (Validate), 90.0% (Generate), 93.8% (ResolveGraph) — 83.8% package total
internal/verify        100% (Run, OK), 71.2% (classifyArtifact), 80.0% (entryMismatch) — 82.1% package total
internal/lockinstall   100% (Install, Err), 71.7% (installOne) — 79.0% package total
internal/github         88.5% package total (post-fix)
```

All above or near the 80% bar established in prior milestones; `classifyArtifact`/`installOne`'s sub-80% figures reflect defensive branches (e.g. a `TargetDir` error from an already-manifest-validated artifact) that are structurally hard to reach without duplicating `internal/manifest`'s own validation tests.

## Full Verification

```bash
gofmt -l .              # clean
go build ./...           # exit 0
go test ./...             # all 14 packages PASS
go vet ./...               # clean, no output
go test -race ./...       # UNAVAILABLE: "go: -race requires cgo; enable cgo by setting
                            # CGO_ENABLED=1" — no C compiler in this environment (same
                            # finding as every prior milestone this session)
make test / lint / build  # UNAVAILABLE: "make: command not found" — confirmed absent
                            # (same finding as every prior milestone). go build/test/vet/
                            # gofmt above are the direct equivalents.
golangci-lint             # UNAVAILABLE: not installed (same as every prior milestone)
```

Additionally, per this milestone's explicit request to "review the final diff from a fresh
context" and its own security-requirements list: a real-network smoke test (`saola lock` →
`install` → `verify` → `install --frozen` → tamper → `verify`) was run end-to-end against
`github.com/spf13/pflag@v1.0.5` in a temp directory, caught the codeload URL-shape bug described
above, and passed completely after the fix. Not part of the automated `go test ./...` suite —
manual, one-time, cleaned up.

## Known Limitations

- No cache integration — `lockinstall` extracts directly to the target directory; `internal/cache`/`internal/installer` remain unwired to any CLI command, as decided in ADR-0003.
- No private-repo authentication (pre-existing limitation, unchanged).
- No version-range resolution.
- No archive-bomb/unbounded-extraction protection (pre-existing gap, not introduced or fixed this phase).
- `saola update` was intentionally NOT made lock-aware this phase — only its prune-ordering bug was fixed, per explicit scoping.
- This milestone provides content integrity, not publisher authenticity — no signature verification of any kind.

## Digest Glossary (documented per the milestone's explicit request)

| Term | Meaning |
|---|---|
| **Tag** | A mutable, human-chosen Git ref (e.g. `v1.0.5`) that can be moved or replaced by the repository owner |
| **Commit SHA** | The immutable 40-character identifier a tag resolves to at a point in time; what `saola lock` actually pins |
| **Archive digest** | SHA-256 of the raw downloaded bundle bytes, before extraction |
| **Content digest** | SHA-256 of the bundle's *extracted* file tree (path+content), computed once at lock time |
| **Cryptographic integrity** | What this milestone provides: proof that installed bytes match what a prior `saola lock` recorded |
| **Publisher authenticity** | What this milestone does **not** provide: proof of *who* produced a commit or archive (would require signature verification) |
