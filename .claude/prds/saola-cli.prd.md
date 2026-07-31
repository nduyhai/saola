# Saola CLI — Manifest-Driven Skill/Policy Package Manager

## Problem
When a developer clones an existing repository or starts a new one, the project's required
Claude Code skills, policies, and rules don't come with it. Setup today means manually
discovering and copying artifacts into a global (`~/.claude`) or project-local (`.claude/`)
directory, with no single declared source of truth, no versioning, and no way to propagate a
teammate's update to everyone else. The cost of leaving this unsolved is drift: every clone of
the same project can end up with a different, incomplete set of skills/policies, and keeping a
team in sync requires manual re-copying every time something changes.

## Evidence
- Assumption — needs validation via real usage. The closest concrete signal so far is the
  session that motivated this PRD: setting up a plugin marketplace and installing a plugin for
  this repo required multiple manual steps (`marketplace add`, `plugin install`,
  `reload-plugins`) with no manifest describing what the project needs, and no way for another
  developer cloning the repo to reproduce that state automatically.

## Users
- **Primary**: A developer working on a shared repository with Claude Code (or similar
  AI-agent tooling), who needs the project's full set of required skills/policies/rules present
  locally after cloning, and needs to pick up teammates' updates to that set without manual
  re-setup.
- **Not for**: End users of AI agents/products (this is a developer/tooling-setup tool, not an
  end-user-facing feature). Not for teams wanting a hosted/custom artifact registry — MVP relies
  entirely on GitHub as the registry.

## Hypothesis
We believe **a single manifest file plus a `saola` CLI (`install`/`update`)** will
**eliminate manual, incomplete, and inconsistent skill/policy/rule setup when a developer clones
or starts a project, and let any change to that setup propagate to the whole team by re-running
one command** for **developers working on a shared repository with Claude Code**.
We'll know we're right when **a developer can clone a repo, run `saola install`, and have every
artifact declared in the manifest present locally — and a teammate who changes the manifest can
propagate that change to everyone else via `saola update`**.

## Success Metrics
| Metric | Target | How measured |
|---|---|---|
| Post-install completeness | 100% of manifest-declared artifacts present locally after `saola install` | Compare installed `.claude/` contents against manifest after a fresh clone |
| Update propagation | A manifest change is reflected for another developer via a single `saola update` run | Manual verification: change manifest, run `saola update` on a second checkout, confirm match |
| Time-to-ready-repo | TBD — needs validation via real usage | Time from clone to all skills/policies present, compared to current manual process |

## Scope
**MVP** —
- One manifest file at the project root (e.g. `saola.yaml`) listing artifacts (skill / policy /
  rule) with a GitHub source and version tag
- `saola install` — reads the manifest, fetches each artifact from its GitHub release/tag, and
  places it into project-local `.claude/` (or equivalent)
- `saola update` — re-reads the manifest and syncs local artifacts to match it: adds new
  entries, updates changed versions, removes entries no longer declared
- Simple version pinning by exact tag/semver — no transitive dependency-of-dependency
  resolution
- GitHub itself is the registry (artifacts are fetched directly from GitHub repos/releases, no
  separate registry server), the same model Go modules use for VCS-hosted packages

**Out of scope**
- Capability-based resolution (declaring a needed capability and letting a resolver pick the
  best matching artifact) — deferred until manifest/CLI basics are proven
- Policy engine execution/enforcement (policies are just another versioned artifact type in
  MVP, not yet an enforced runtime gate)
- Custom registry / OCI registry support — deferred, GitHub is sufficient for MVP
- Global (`~/.saola`) scope and any global-vs-local scope selection — MVP installs
  project-local only
- Multi-language/platform artifact variants — MVP artifacts are single-format

## Delivery Milestones
<!-- Business outcomes, not engineering tasks. /plan turns each into a plan. -->
<!-- Status: pending | in-progress | complete -->

| # | Milestone | Outcome | Status | Plan |
|---|---|---|---|---|
| 1 | Manifest format defined | A developer can write a `saola.yaml` declaring artifacts with GitHub source + version | complete | [.claude/plans/saola-cli.plan.md](../plans/saola-cli.plan.md) |
| 2 | `saola install` | A developer can run one command on a fresh clone and get every declared artifact locally | complete | [docs/testing/saola-cli-install-update.tdd.md](../../docs/testing/saola-cli-install-update.tdd.md) |
| 3 | `saola update` | A developer can re-run one command to sync local artifacts to a changed manifest | complete | [docs/testing/saola-cli-install-update.tdd.md](../../docs/testing/saola-cli-install-update.tdd.md) |
| 4 | Manifest schema v2 (package coordinates, exact semver, direct dependencies) | A developer can declare an artifact's own direct dependencies in the manifest, with stricter validation on package identity and version format | complete | [docs/testing/saola-manifest-v2.tdd.md](../../docs/testing/saola-manifest-v2.tdd.md) |
| 5 | Dependency graph validation + `saola graph`/`saola why` | A developer can inspect the full dependency structure and trace why a package is present, with duplicate/conflict/cycle/unknown-dependency authoring mistakes caught locally before any install | complete | [docs/testing/saola-dependency-graph.tdd.md](../../docs/testing/saola-dependency-graph.tdd.md) |
| 6 | Reproducible lock file + `saola lock`/`saola verify`/`saola install --frozen` | A developer can pin every artifact to an immutable commit and content digest, detect drift between what was locked and what's installed without any network call, and install exactly what was locked regardless of whether a Git tag has since moved | complete | [docs/testing/saola-lock-verify.tdd.md](../../docs/testing/saola-lock-verify.tdd.md) |

## Open Questions
- [x] What exact fields does the manifest need (artifact name, GitHub repo, version, artifact
      type, target install path)? — Resolved in milestone 4: `name`, `type`, `package`
      (Go-module-style `host/owner/repo`), `version` (exact semver), optional `dependencies`
      (direct-only, `{package, version}` pairs). No per-artifact target install path override —
      the type-based `.claude/<type>s/<name>/` convention from milestone 2 covers it.
- [x] How are version conflicts handled if two entries reference the same underlying artifact
      at different versions? (MVP may simply disallow this rather than resolve it) — Resolved:
      disallowed. `saola graph`/`saola why`'s dependency-graph validation rejects a version
      conflict outright (naming the package, every requested version, and who requested each),
      the same way it rejects duplicate declarations and unknown dependencies. See
      [ADR-0002](../../docs/adr/0002-dependency-graph-identity-and-conflicts.md).
- [ ] How does `saola` authenticate against private GitHub repos, if at all, for MVP?
- [ ] Does the manifest live only at the project root, or does it need to support
      monorepos/multiple manifests?
- [ ] What counts as "removed" for `saola update` — do local edits to an installed artifact
      block overwrite, or does update always win?

## Risks
| Risk | Likelihood | Impact | Mitigation |
|---|---|---|---|
| GitHub API rate limits slow or block install/update for larger manifests | Medium | Medium | Cache resolved artifacts locally; support authenticated requests to raise rate limits |
| No real usage evidence yet — problem may be smaller or differently shaped than assumed | Medium | High | Validate with a real team/repo before investing beyond MVP |
| Manifest format designed before any real multi-artifact project exists to test it against | Medium | Medium | Keep MVP manifest minimal and versionable so it can change without breaking early adopters |

---
*Status: DRAFT — requirements only. Implementation planning pending via /plan.*
