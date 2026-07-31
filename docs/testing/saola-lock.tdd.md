# TDD Evidence Report: Deterministic saola.lock Generation

**Source**: authored and approved inline via `/ecc:plan` (conversational mode — no `.claude/plans/` artifact was written, per that command's input-mode rules for free-form text input)
**PRD status**: internal architecture/domain-layer work, not a business-outcome milestone — no PRD row added, same treatment as the `ArtifactProvider` and resolver tasks. No CLI wiring or actual file-write to a project directory was done; that's flagged as follow-up.

## User Journeys

1. As a developer, I want a `saola.lock` that records exactly what was resolved — coordinate,
   source, resolved commit/release identifier, bundle checksum, and each artifact's own direct
   dependencies — so an install can later be reproduced exactly, not just "whatever the tags
   currently point to."
2. As a developer, I want regenerating the lock from an unchanged dependency graph to produce
   byte-identical output, so lock-file diffs in version control only show real changes.

## Task Report

| Task | Summary | Validation command | Result |
|---|---|---|---|
| `resolver.Version` constant | Added `const Version = "1"` to `internal/resolver`, identifying the algorithm version that produced a graph | `go build ./...` | PASS |
| `Lock`/`Entry` types + `Generate` + `Marshal` | New `internal/lock` package; `Generate` downloads+SHA-256-hashes each bundle via `ArtifactProvider` for `Checksum`, pulls `Source` from `Provenance`, and `Digest`/`Dependencies` straight from the already-resolved graph (no extra provider calls needed for those two) | `go test ./internal/lock/... -v` | PASS (6/6) |
| Full-module check + evidence | Confirmed isolation; closed a coverage gap on `Generate`/`checksumBundle`'s error paths | `go build ./...`, `go test ./...`, coverage | PASS, 94.7% |

## RED/GREEN Evidence

- RED (`go test ./internal/lock/...`): compile failure —
  ```
  undefined: Generate
  undefined: FormatVersion
  ```
  (`Lock`/`Entry`/`Generate`/`Marshal` did not exist yet)
- GREEN (`go test ./internal/lock/... -v`): 4/4 PASS initially —
  ```
  --- PASS: TestGenerateRecordsAllFields
  --- PASS: TestMarshalByteIdenticalAcrossRepeatedGeneration
      --- PASS: TestMarshalByteIdenticalAcrossRepeatedGeneration/chain
      --- PASS: TestMarshalByteIdenticalAcrossRepeatedGeneration/diamond
      --- PASS: TestMarshalByteIdenticalAcrossRepeatedGeneration/multi-root
  ```
  Then 2 more added to close a coverage gap (see below), bringing the total to 6/6.

### Refactor
None needed — `gofmt -l .` and `go vet ./...` were clean throughout.

## Determinism Verification (the hard requirement)

`TestMarshalByteIdenticalAcrossRepeatedGeneration` runs the full pipeline — `resolver.Resolve` →
`lock.Generate` → `(*Lock).Marshal` — **twice, independently**, for three differently-shaped
graphs (linear chain, diamond with a shared dependency, multiple independent roots), and asserts
`bytes.Equal` on the two outputs. All three pass. This holds by construction rather than by a
custom serializer: `Lock`/`Entry` contain only scalars and ordered slices (no maps), so
`yaml.v3`'s struct-field-order marshaling is deterministic, and the resolver's output order was
already proven deterministic in the prior task.

A manually-rendered sample (not part of the automated suite, just a sanity check) confirmed the
actual YAML is readable and matches the intended shape:
```yaml
lockVersion: 1
resolverVersion: "1"
artifacts:
    - package: github.com/saola-ai/policy-security
      version: v1.0.0
      source: https://codeload.github.com/saola-ai/policy-security/tar.gz/refs/tags/v1.0.0
      digest: def456commit
      checksum: sha256:0d6d92badad108d55fe12a1d4d3490e7629ef3712fd114e7ee19fb88f0d876ff
    - package: github.com/saola-ai/skill-go
      version: v2.1.0
      source: https://codeload.github.com/saola-ai/skill-go/tar.gz/refs/tags/v2.1.0
      digest: abc123commit
      checksum: sha256:aff5fe5b595382d9ab617d4f22f78a04fc8c0bcb6ca473874f231cb2b8e2b12f
      dependencies:
        - package: github.com/saola-ai/policy-security
          version: v1.0.0
```
Dependency-first order (policy-security before skill-go, which depends on it) is preserved from
the resolver, exactly as intended.

## Test Specification

| # | What is guaranteed | Test | Type | Result |
|---|---|---|---|---|
| 1 | `Generate` records package/version/source/digest/checksum/dependencies correctly, and top-level `lockVersion`/`resolverVersion` | `lock_test.go:TestGenerateRecordsAllFields` | unit | PASS |
| 2 | Repeated end-to-end generation (resolve → generate → marshal) of the same graph produces byte-identical output, across 3 graph shapes | `lock_test.go:TestMarshalByteIdenticalAcrossRepeatedGeneration` | unit | PASS (3/3 shapes) |
| 3 | A `Provenance` failure propagates from `Generate`, naming the package | `lock_test.go:TestGeneratePropagatesProvenanceError` | unit | PASS |
| 4 | A `DownloadBundle` (checksum) failure propagates from `Generate`, naming the package, independently of the provenance path | `lock_test.go:TestGeneratePropagatesChecksumError` | unit | PASS |

## Coverage and Known Gaps

```
go test -coverprofile=coverage.out ./internal/lock/...
ok  	github.com/saola-ai/saola/internal/lock	0.388s	coverage: 94.7% of statements
```

`Generate` at 100%, `Marshal` at 100%, `checksumBundle` at 87.5% — the only gap is the
`io.Copy` failure branch inside `checksumBundle` (a mid-stream read error while hashing), which
would require a custom broken `io.Reader` to trigger and wasn't worth the added test complexity
for this milestone. `make lint` (`golangci-lint`) was not run — still not installed in this
environment; `gofmt -l .` and `go vet ./...` are clean.

## Merge Evidence

Checkpoint commits on `main` (not squashed), in order:
1. `feat: add resolver.Version constant for lock-file provenance`
2. `test: add reproducer for saola.lock generation` — RED
3. `fix: implement saola.lock generation` — GREEN
4. `test: cover Generate's provenance/checksum error paths`

## Follow-up (not part of this task)

Writing an actual `saola.lock` file to a project directory, a `Parse`/`Unmarshal` to read one
back, and CLI wiring (e.g. `saola install`/`update` generating or honoring a lock file) are all
natural next steps, deliberately not done here — this task was scoped to deterministic
generation from an already-resolved graph via the fake provider.
