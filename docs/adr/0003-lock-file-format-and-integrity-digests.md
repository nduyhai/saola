# ADR-0003: Lock file format, integrity digests, and immutable archive resolution

**Date**: 2026-07-31
**Status**: accepted
**Deciders**: ndhai

## Context

An earlier milestone built `internal/resolver`, `internal/lock`, `internal/installer`, and
`internal/cache` — a full resolve/download/checksum/cache pipeline behind the
`provider.ArtifactProvider` interface — but no CLI command ever called into it. Separately,
milestone 5 built `internal/graph`, a pure, local, no-network dependency-graph validator, and
established (ADR-0002) that the graph is **closed**: every `dependencies` entry must equal some
other top-level artifact already declared in the manifest.

Milestone 6 needs `saola lock`/`saola verify`/`saola install --frozen` to persist enough
information to detect whether a Git tag has moved or an artifact's content has changed since it
was locked. The existing `lock.Entry` (`Package`, `Version`, `Source`, `Digest`, `Checksum`,
`Dependencies`) has no manifest-level digest, no explicit commit-SHA field, and only one content
checksum (of the raw downloaded bundle, not of what actually ends up on disk after extraction).

Separately, while reading `internal/github/provider.go` to plan this milestone, `DownloadBundle`'s
codeload fallback (`resolveSourceURL`) was found to build its URL from `resolved.Version` (the
requested tag) rather than `resolved.Digest` (the commit SHA `ResolveVersion` already resolved).
A force-moved or replaced tag would silently change what a "resolved" artifact downloads, even
though `ResolvedVersion.Digest` is documented as the immutable reference. This directly
undermines what a frozen install is supposed to guarantee.

## Decision

1. Redesign `internal/lock`'s `Lock`/`Entry` types to: top-level `version` (int, lock schema
   version) and `manifestDigest` (`sha256:<hex>` of a canonical JSON encoding of the *parsed*
   `*manifest.Manifest` struct, not raw file bytes — struct field order is fixed, so this is
   automatically invariant to comment/whitespace changes while still changing whenever any
   artifact's identity, version, type, or dependency declarations change). Per artifact: `name`,
   `type`, `package`, `version`, `commit` (the resolved 40-character SHA), `archiveDigest`
   (`sha256:<hex>` of the raw downloaded bundle bytes), and `contentDigest` (`sha256:<hex>` of the
   artifact's *extracted* file tree, computed with a Go-module-style two-level file hash: for each
   regular file, sorted by normalized relative path, `hex(sha256(file bytes)) + "  " + relpath +
   "\n"`, then `sha256` of the concatenation of those lines). `saola lock` computes `contentDigest`
   by extracting each resolved artifact into a scratch temp directory purely to hash it — never
   installed there — so `verify`/frozen-install always compare installed content against a value
   fixed independently, at lock time, rather than against whatever the installer just produced
   about its own extraction.
2. `saola lock` validates via `internal/graph` (pure, local) instead of `internal/resolver`'s
   network-driven transitive walk, which is redundant once the graph is known closed per
   ADR-0002 — there is nothing transitive left to discover beyond what the manifest already
   declares. `internal/resolver`, the prior `internal/lock.Generate` shape, and
   `internal/cache`/`internal/installer` are left in place, fully tested, unused by any CLI
   command, for a future milestone that supports real transitive/remote-discovered dependencies.
3. Fix `github.Provider.DownloadBundle`'s codeload fallback to build its URL from
   `resolved.Digest` (the resolved commit SHA) instead of `resolved.Version` (the mutable tag).
   `codeload.github.com` accepts a full commit SHA in the exact same URL shape as a tag, so this
   closes the immutability gap without a new endpoint or interface change.

## Alternatives Considered

### Alternative 1: Keep the existing resolver-based `lock.Generate` signature, just add new fields
- **Pros**: Less code churn; `internal/installer` needs no changes.
- **Cons**: Still requires a network-driven transitive walk for a graph ADR-0002 already proved
  closed; the milestone's required fields (`commit`, `archiveDigest`, `contentDigest`,
  `manifestDigest`) don't map cleanly onto the old `digest`/`checksum` names, so a rename is
  needed regardless.
- **Why not**: No CLI command has ever written a real `saola.lock` file, so there is no
  backward-compatibility cost to redesigning the format outright instead of layering new fields
  onto a shape that was never exposed to a user.

### Alternative 2: Compute `contentDigest` only at install time, not at lock time
- **Pros**: `saola lock` would be cheaper — no scratch extraction per artifact.
- **Cons**: `verify`/frozen-install would have nothing external to compare an installed tree
  against except whatever the installer itself just computed — a self-referential check that
  can't catch a non-reproducible or tampered extraction.
- **Why not**: The milestone explicitly wants installed content validated against a value fixed
  independently of the install step that produced it.

### Alternative 3: Leave `DownloadBundle`'s tag-based codeload URL as-is; document as a known gap
- **Pros**: Avoids touching already-tested, already-shipped code.
- **Cons**: Frozen install's core promise — install exactly what was locked, immune to a moved
  tag — would be false for any repository without a matching GitHub Release asset.
- **Why not**: This is exactly what "frozen" is supposed to guarantee; shipping it broken defeats
  the milestone's stated goal.

## Consequences

### Positive
- `saola.lock` now records everything needed to detect a moved tag or a tampered archive/content,
  independently of any later install step.
- Frozen install's immutability guarantee is now actually true, not just labeled as such.

### Negative
- `saola lock` is materially more expensive than a plain resolve: it extracts every artifact once,
  into a scratch directory, purely to compute `contentDigest`.
- `internal/resolver`, `internal/cache`, and `internal/installer` remain unwired to any CLI
  command after this milestone — dormant, tested code, not dead code, but a real maintenance
  surface with no current caller.

### Risks
- **Known limitation, stated explicitly**: this milestone provides SHA-256 integrity based on
  trusted lock-file content, not publisher authenticity. Nothing here verifies *who* produced a
  commit or archive — only that installed content matches what a prior `saola lock` run recorded.
