# ADR-0001: Use GitHub as the artifact registry (no custom registry or OCI in v1)

**Date**: 2026-07-31
**Status**: accepted
**Deciders**: ndhai

## Context

Saola needs to distribute versioned AI artifacts (skills, policies, rules) to developers.
Building a custom registry (like npm's) requires hosting, auth, storage, and search
infrastructure before any user value is proven. Go modules showed that a package manager can
resolve directly against existing VCS hosting instead of a bespoke registry server.

## Decision

For v1, Saola resolves and fetches artifacts directly from GitHub. Each artifact is an
independent GitHub repository, versioned via Git tags/Releases, referenced in the manifest as
`owner/repo` + version tag. No registry service is built — GitHub's own tagging/release
mechanism *is* the registry.

## Alternatives Considered

### Alternative 1: Custom registry server (npm-style)
- **Pros**: full control over metadata, search, discovery
- **Cons**: requires hosting, auth, storage, uptime commitment
- **Why not**: too much infrastructure investment before validating the core
  manifest/install/update workflow

### Alternative 2: OCI registry (reuse Docker/OCI artifact spec, e.g. ghcr.io + ORAS)
- **Pros**: industry-standard artifact format, existing tooling
- **Cons**: adds a packaging/push step beyond just tagging a repo
- **Why not**: higher barrier to entry for v1 artifact authors who just want to publish a skill
  by tagging an existing repo

## Consequences

### Positive
- Zero registry infrastructure to build, host, or maintain for v1
- Familiar mental model (Go-modules-style VCS resolution)
- Artifact authors publish by tagging a repo — no new tooling required

### Negative
- Coupled to GitHub availability and API rate limits
- No first-class cross-artifact discovery/search — you must already know the repo name
- Private-repo auth strategy is unresolved (open question in the PRD)

### Risks
- GitHub API rate limits could slow `install`/`update` at scale — mitigated by local caching
  and authenticated requests
- Future migration to OCI/custom registry must not break existing manifests — the PRD already
  reserves a migration path so this stays a manifest-compatible change later
