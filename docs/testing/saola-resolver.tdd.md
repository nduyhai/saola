# TDD Evidence Report: Deterministic Transitive Dependency Resolver

**Source**: authored and approved inline via `/ecc:plan` (conversational mode — no `.claude/plans/` artifact was written, per that command's input-mode rules for free-form text input)
**PRD status**: internal architecture/domain-layer work, not a business-outcome milestone — no PRD row added, same treatment as the `ArtifactProvider` task. This deliberately expands past the PRD's original MVP line ("no transitive dependency-of-dependency resolution"), which is an explicit, requested scope expansion now that `ArtifactProvider`/`ArtifactManifest.Dependencies` exist to make it meaningful — not an oversight of that earlier scope decision.

## User Journeys

1. As a caller with a set of root artifacts, I want their full transitive dependency graph
   resolved via `ArtifactProvider`, with duplicates collapsed, so I get exactly the set of
   distinct artifacts that need installing.
2. As a caller, I want a dependency cycle to be caught and reported clearly, rather than causing
   infinite recursion or a silent wrong answer.
3. As a caller, I want two conflicting version requirements for the same package to fail loudly
   and explicitly (naming both requirers and versions), rather than being silently resolved by
   picking one.
4. As a caller, I want the resolved order to always come out the same way for the same input
   graph, so a fresh resolve of an unchanged manifest doesn't spuriously reorder an install plan.

## Task Report

| Task | Summary | Validation command | Result |
|---|---|---|---|
| Core algorithm | DFS via `ArtifactProvider`, on-stack cycle detection, claims-map dedup/conflict detection, post-order (dependency-first) output | `go test ./internal/resolver/... -v` | PASS (7 table-driven tests) |
| Property-oriented tests | Seeded random-DAG generator + invariant checks across many seeds | `go test ./internal/resolver/... -run Property -v` | PASS (20 subtests across 3 properties) |
| Full-module check + evidence | Confirmed isolation; closed a coverage gap on `ConflictError.Error()` | `go build ./...`, `go test ./...`, coverage | PASS, 97.1% |

## RED/GREEN Evidence

- RED (`go test ./internal/resolver/...`): compile failure —
  ```
  undefined: ResolvedArtifact
  undefined: New
  undefined: CycleError
  undefined: ConflictError
  ```
- GREEN (`go test ./internal/resolver/... -v`, table-driven): 7/7 PASS —
  ```
  --- PASS: TestResolveLinearChain
  --- PASS: TestResolveDiamondDedup
  --- PASS: TestResolveSelfLoopCycle
  --- PASS: TestResolveLongerCycle
  --- PASS: TestResolveVersionConflict
  --- PASS: TestResolveMultipleIndependentRoots
  --- PASS: TestResolvePropagatesProviderError
  ```
- Property tests (added after the core algorithm was green, not a separate RED/GREEN cycle since
  they test already-working code): 20 subtests (10 + 5 + 5 seeds) across 3 properties, all PASS.

### A bug caught and fixed during property testing
The first version of `TestPropertyCycleAlwaysDetectedWhenBackEdgeAdded` injected a single forward
edge (`node0 -> lastNode`) and assumed this always creates a cycle "since every other edge points
backward." That assumption was **wrong**: a forward edge only creates a cycle if a path already
exists back from `lastNode` to `node0` — and since the random generator picks each node's
dependencies from a random subset of lower-indexed nodes, whether that path exists is itself
random. Running the test caught this immediately: seeds 3 and 4 (out of 5) failed with
`Resolve() error = nil` — the injected edge simply hadn't closed a loop for those particular
random graphs. Fixed by explicitly forcing **both** halves of a guaranteed 2-node cycle
(`last -> first` and `first -> last`) rather than relying on one edge plus a probabilistic
existing path. This is exactly the kind of bug property-based testing is meant to surface: an
example-based test with one fixed seed would very likely have picked a seed where the (flawed)
assumption happened to hold, and shipped with a silently unsound test.

### Refactor
None needed — `gofmt -l .` and `go vet ./...` were clean throughout.

## Test Specification

| # | What is guaranteed | Test | Type | Result |
|---|---|---|---|---|
| 1 | A linear chain resolves in dependency-first order (leaf first) | `resolver_test.go:TestResolveLinearChain` | unit | PASS |
| 2 | A diamond-shaped shared dependency is deduplicated (appears once), with valid ordering relative to both branches | `resolver_test.go:TestResolveDiamondDedup` | unit | PASS |
| 3 | A self-loop (artifact depending on itself) is reported as `*CycleError` | `resolver_test.go:TestResolveSelfLoopCycle` | unit | PASS |
| 4 | A longer cycle (A→B→C→A) is reported as `*CycleError` | `resolver_test.go:TestResolveLongerCycle` | unit | PASS |
| 5 | Two different requirers pinning the same package to different versions produce a `*ConflictError` naming both package/versions/requirers, with a human-readable message | `resolver_test.go:TestResolveVersionConflict` | unit | PASS |
| 6 | Multiple independent roots resolve in the given root order | `resolver_test.go:TestResolveMultipleIndependentRoots` | unit | PASS |
| 7 | A provider error for a missing dependency propagates (wrapped, naming the package) rather than being swallowed or mistaken for a cycle/conflict | `resolver_test.go:TestResolvePropagatesProviderError` | unit | PASS |
| 8 | For any acyclic random DAG (10 seeds, 15 nodes, up to 3 deps each): no duplicate packages in the result, and every dependency precedes its dependent | `property_test.go:TestPropertyNoDuplicatesAndValidTopologicalOrder` | property | PASS (10/10 seeds) |
| 9 | For any acyclic random DAG (5 seeds), resolving the same input twice produces byte-for-byte identical output order | `property_test.go:TestPropertyDeterministicAcrossRepeatedCalls` | property | PASS (5/5 seeds) |
| 10 | For any random DAG (5 seeds) with a deliberately injected guaranteed cycle, resolution always fails | `property_test.go:TestPropertyCycleAlwaysDetectedWhenBackEdgeAdded` | property | PASS (5/5 seeds, after the fix above) |

## Coverage and Known Gaps

```
go test -coverprofile=coverage.out ./internal/resolver/...
ok  	github.com/saola-ai/saola/internal/resolver	0.370s	coverage: 97.1% of statements
```

Only `visit` is below 100% (95.7%) — an unreachable-in-practice branch combination, not a real
gap. `make lint` (`golangci-lint`) was not run — still not installed in this environment; `gofmt
-l .` and `go vet ./...` are clean.

## Merge Evidence

Checkpoint commits on `main` (not squashed), in order:
1. `test: add reproducer for dependency resolver (chain/diamond/cycle/conflict)` — RED
2. `fix: implement transitive dependency resolver` — GREEN
3. `test: add property-oriented tests for the dependency resolver` — includes the caught-and-fixed
   test bug described above
4. `test: assert ConflictError.Error() message content, closing a coverage gap`

## Follow-up (not part of this task)

Wiring this resolver into the CLI (e.g. `saola install` resolving transitive dependencies before
fetching, using a real `ArtifactProvider` once one exists) is a natural next step, deliberately
not done here — this task is scoped to the resolver's own domain logic against the fake provider.
