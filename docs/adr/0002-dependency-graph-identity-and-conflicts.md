# ADR-0002: Dependency graph node identity, and rejecting (not resolving) conflicts

**Date**: 2026-07-31
**Status**: accepted
**Deciders**: ndhai

## Context

Milestone 4 (manifest schema v2) let an artifact declare its own direct `dependencies`, but they
were only parsed and validated in isolation — never assembled into a graph, never checked for
internal consistency. Two artifacts could silently declare the same package at different
versions; a dependency could point at a package the manifest never actually declares; nothing
caught a cycle. Before Saola can meaningfully answer "what does my project depend on" (`saola
graph`) or "why is this here" (`saola why`), the graph itself needs a precise, deterministic
definition of what counts as a valid one.

## Decision

A dependency graph node is identified by its **canonical coordinate** — `{package, version}` —
never by the manifest author's chosen artifact `name`. The graph is **closed**: every dependency
target must exactly match some other top-level artifact's coordinate declared in the same
manifest; there is no remote or downloaded-artifact-content discovery in this phase. Three
classes of inconsistency are **rejected outright, never silently resolved**:

- **Duplicate declaration** — two artifacts (different names) declaring the identical
  `{package, version}`.
- **Version conflict** — the same package referenced (as a root or as any dependency target) at
  more than one distinct version.
- **Unknown dependency** — a dependency target that matches no top-level artifact at all.

A cycle (of any length, including a self-cycle) is also rejected.

## Alternatives Considered

### Alternative 1: Normalize duplicate declarations into one node
- **Pros**: Two names for the same underlying package/version could just collapse into a single
  graph node, no error needed.
- **Cons**: Silently picking one artifact's metadata (which `name`, which `type`?) to represent
  the merged node hides an authoring mistake that's almost always accidental, not intentional.
- **Why not**: The task's own guidance was explicit — prefer rejection unless the existing
  architecture strongly favors normalization. Nothing here does; every other validation in this
  codebase (`manifest.Validate`, `resolver`) already prefers loud, explicit failure over silent
  best-effort resolution.

### Alternative 2: Auto-resolve version conflicts (e.g. pick the highest version)
- **Pros**: Matches how some package managers (npm) handle duplicate transitive requirements by
  picking a satisfying version.
- **Cons**: Saola's manifests declare **exact** versions, not ranges (ADR established this in
  milestone 4) — there is no "satisfies" relationship to resolve between `v1.0.0` and `v2.0.0`,
  only a genuine, irreconcilable conflict the manifest author needs to fix by hand.
- **Why not**: Silently picking a version the manifest didn't actually declare would install
  something the author never asked for. The PRD's own open question on this ("MVP may simply
  disallow this rather than resolve it") already anticipated rejection as the right default.

### Alternative 3: Allow dependencies to reference packages not declared as top-level artifacts (implying remote discovery)
- **Pros**: More closely matches a "real" package manager, where a dependency can pull in
  something the top-level project never explicitly listed.
- **Cons**: This would require fetching and inspecting the dependency's own declared manifest
  from its remote repository — exactly the transitive remote resolution this phase explicitly
  excludes.
- **Why not**: Out of scope for this phase, and deliberately so — this is the graph's most
  significant known limitation (see below), not silently worked around.

## Consequences

### Positive
- `saola graph`/`saola why` output is fully deterministic and reusable by future resolver/lock
  phases without redesign — coordinate-based identity is exactly what a real (remote-aware)
  resolver would need too.
- Authoring mistakes (duplicate declarations, version drift, typos in a dependency's package
  path) are caught immediately, locally, with no network call required.

### Negative
- A manifest cannot yet express "this artifact depends on something not otherwise installed
  directly" — every dependency must double as (or exactly match) a top-level artifact. This is
  more restrictive than a real package manager and will need to be revisited once remote
  dependency discovery is built.
- No version-range resolution exists or is planned for this phase; every conflict is a hard
  failure requiring manual edits to the manifest.

### Risks
- **Known limitation, stated explicitly**: dependencies are currently declared entirely in the
  project manifest. Saola does not yet discover dependencies from downloaded artifact content
  (e.g. a `saola-artifact.yaml` fetched from the dependency's own repository, as the
  `ArtifactProvider`/`FetchManifest` groundwork from an earlier milestone anticipates). Until
  that exists, "unknown dependency" will reject anything not also listed as a root artifact —
  by design, not oversight.
