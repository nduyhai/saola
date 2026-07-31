# saola

[![Go](https://img.shields.io/badge/go-1.26+-blue)](https://go.dev/)
[![License](https://img.shields.io/github/license/saola-ai/saola)](LICENSE)

Saola is a manifest-driven CLI, in the spirit of Maven or Go modules, for declaring and
installing the Claude Code skills, policies, and rules a project depends on — so a fresh clone
or a new project doesn't have to reassemble that setup by hand. See
[`.claude/prds/saola-cli.prd.md`](.claude/prds/saola-cli.prd.md) for the full problem statement
and [`docs/adr/`](docs/adr/) for the architectural decisions behind it.

## Manifest format (`saola.yaml`)

Artifacts (skills, policies, or rules) are identified by a Go-module-style **package path** —
`<host>/<owner>/<repo>` — the same way a Go import path self-describes its VCS host, so there's
no separate `provider:` field. GitHub itself is the registry (see
[ADR-0001](docs/adr/0001-github-as-registry.md)); `github.com` is the only recognized host today.

```yaml
version: 2
artifacts:
  - name: skill-go
    type: skill
    package: github.com/saola-ai/skill-go
    version: v2.1.0
  - name: policy-security
    type: policy
    package: github.com/saola-ai/policy-security
    version: v1.0.0
  - name: workflow-review
    type: rule
    package: github.com/saola-ai/workflow-review
    version: v3.2.0
    dependencies:
      - package: github.com/saola-ai/policy-security
        version: v1.0.0
```

- `version` — manifest schema version (currently `2`)
- `artifacts[].name` — unique identifier for the artifact within this manifest
- `artifacts[].type` — one of `skill`, `policy`, `rule`
- `artifacts[].package` — `host/owner/repo`, e.g. `github.com/saola-ai/skill-go`; the host must
  be a recognized provider (currently only `github.com`)
- `artifacts[].version` — an **exact** `v`-prefixed semantic version (e.g. `v2.1.0`), validated
  as real semver — version ranges (`^1.2.3`, `~1.2.3`) are rejected
- `artifacts[].dependencies` — *optional*, the artifact's own **direct** dependencies, each a
  `{package, version}` pair validated with the same rules as a top-level artifact. These are
  parsed and validated for correctness only — Saola does not fetch or resolve them, and does not
  walk transitive dependencies-of-dependencies (a dependency entry has no `dependencies` field of
  its own)

## Installation

```shell
go install github.com/saola-ai/saola@latest
```

This builds the `saola` binary into `$(go env GOPATH)/bin` (make sure that directory is on your
`PATH`). From a local clone, `go install .` does the same thing. Once installed, every command
below is just `saola <command>` — no need to `go run .` or be inside this repository.

If you'd rather not install anything globally, `go run . <command>` from within a clone works
identically for any command in this doc; it's what this repo's own tests and CI use.

## Usage

```shell
saola manifest validate <path-to-saola.yaml>
saola install [--frozen] [path-to-saola.yaml]   # defaults to ./saola.yaml
saola update  [path-to-saola.yaml]                # defaults to ./saola.yaml
saola lock    [path-to-saola.yaml]                # defaults to ./saola.yaml
saola verify  [path-to-saola.yaml]                 # defaults to ./saola.yaml
```

- `manifest validate` — parses and validates a manifest's schema **and** its dependency-graph
  integrity (the same checks `saola graph` performs), printing each declared artifact on success
  (exit `0`), or the full list of validation errors on failure (exit `1`).
- `install` — if a valid, matching `saola.lock` exists, installs by resolving each artifact to
  its locked immutable commit and verifying archive/content digests; otherwise falls back to
  fetching by tag (today's original behavior) and prints a recommendation to run `saola lock`.
  Either way, artifacts land in `.claude/<type>s/<name>/` (e.g. `.claude/skills/skill-go/`). One
  artifact failing to fetch doesn't stop the others; the command exits `1` if any artifact
  failed. `--frozen` requires a valid, matching `saola.lock` and fails outright — no fallback —
  if one is missing or stale.
- `update` — does everything `install` does (tag-based only; not yet lock-aware), and — only if
  every artifact installed successfully — additionally removes any locally-installed artifact
  directory that is no longer declared in the manifest. A failed install never triggers pruning.
- `lock` — resolves every artifact to an immutable commit SHA, downloads and digests its bundle,
  and writes a deterministic `saola.lock` next to the manifest. See
  [Reproducible installs](#reproducible-installs-saola-lock-saola-verify) below.
- `verify` — checks the manifest, its dependency graph, and `saola.lock` are internally
  consistent, and that installed content matches what was locked — without ever fetching,
  downloading, or modifying anything.

**Overwrite semantics**: `.claude/skills/`, `.claude/policies/`, and `.claude/rules/` are
saola-managed directories, the same mental model as `node_modules/` or `vendor/`. Re-running
`install`/`update` always replaces an artifact's directory contents with a fresh extraction of
the pinned tag — any manual edits made inside one of these directories will be lost. They are
also listed in `.gitignore`, since they're reproducible outputs of the manifest, not authored
content.

**Limitations**: only public GitHub repositories are supported — there is no authentication for
private repos yet. Fetching uses `codeload.github.com` directly (no `git`/`gh` shell-out, no
extra dependency beyond `gopkg.in/yaml.v3`).

## Dependency graph (`saola graph`, `saola why`)

```shell
saola graph [--format text|json] [path-to-saola.yaml]   # defaults to ./saola.yaml
saola why <package> [path-to-saola.yaml]                 # defaults to ./saola.yaml
```

Both commands build a **canonical dependency graph** purely from what's already declared in the
manifest — no network access, no fetching, no installing. A graph node is identified by its
`{package, version}` coordinate, not by the artifact's `name`. The graph is **closed**: every
`dependencies` entry must exactly match some other top-level artifact's coordinate in the same
manifest (see [ADR-0002](docs/adr/0002-dependency-graph-identity-and-conflicts.md) for the
rationale). Building the graph rejects, with a specific error for each:

- **Duplicate declaration** — two artifacts declaring the identical `package`+`version`.
- **Version conflict** — the same `package` referenced at more than one distinct `version`
  (whether as a root artifact or as a dependency target). Conflicts fail validation outright —
  Saola never silently picks a version for you.
- **Unknown dependency** — a `dependencies` entry whose `package`+`version` matches no top-level
  artifact in the manifest.
- **Cycle** — any length, including an artifact depending on itself.

`graph` prints every node (sorted by `package`, then `version`) with its own sorted dependencies,
or `--format json` for a documented, equally deterministic JSON shape:

```json
{
  "nodes": [
    {
      "package": "host/owner/repo",
      "version": "vX.Y.Z",
      "name": "artifact name",
      "dependencies": [{"package": "...", "version": "..."}]
    }
  ]
}
```

`dependencies` is always an array (never `null`), even for a node with none. Output is identical
regardless of the order artifacts are declared in the manifest.

`why <package>` explains every reason a package appears in the graph: whether it's declared
directly as a top-level artifact, and every distinct dependency path from another root artifact
that reaches it.

**Limitation, stated explicitly**: dependencies are declared entirely in the project manifest —
Saola does not yet discover dependencies from a downloaded artifact's own content. A dependency
that isn't also a top-level artifact in the manifest fails validation rather than being resolved
remotely; see ADR-0002.

## Reproducible installs (`saola lock`, `saola verify`)

```shell
saola lock   [path-to-saola.yaml]   # defaults to ./saola.yaml
saola verify [path-to-saola.yaml]   # defaults to ./saola.yaml
```

A Git tag is a mutable pointer — its owner can move or force-replace it at any time. `saola lock`
closes that gap by pinning every declared artifact to an **immutable commit SHA**, and recording
two independent cryptographic digests:

| Term | What it is |
|---|---|
| **Tag** | A mutable, human-chosen ref (e.g. `v2.1.0`) — what the manifest declares |
| **Commit SHA** | The immutable 40-character identifier the tag resolved to at lock time |
| **Archive digest** | SHA-256 of the raw downloaded bundle bytes, before extraction |
| **Content digest** | SHA-256 of the bundle's *extracted* file tree, computed once at lock time |

`saola.lock` (written next to the manifest, `<manifest-dir>/saola.lock`) looks like:

```yaml
version: 1
manifestDigest: sha256:<hex>
artifacts:
  - name: skill-go
    type: skill
    package: github.com/saola-ai/skill-go
    version: v2.1.0
    commit: <40-character commit SHA>
    archiveDigest: sha256:<hex>
    contentDigest: sha256:<hex>
```

`manifestDigest` is a hash of the manifest's *semantic* content (artifact identity, type,
version, dependencies) — reformatting the YAML, reordering comments, or fixing whitespace never
invalidates the lock; changing what any artifact actually declares always does.

`saola lock` validates the dependency graph first (no network call happens if the manifest itself
is invalid), never overwrites an existing `saola.lock` if any artifact fails to resolve or
digest, and writes atomically (temp file + rename in the lock's own directory).

`saola verify` re-derives everything from disk — the manifest, the lock, and whatever is
currently installed — without ever fetching, downloading, or writing anything. Each declared
artifact is classified as exactly one of:

| Status | Meaning |
|---|---|
| `ok` | Installed content matches the lock exactly |
| `missing` | No installed directory found for this artifact |
| `modified` | Installed content's digest no longer matches the lock |
| `unexpected` | A lock entry has no corresponding manifest artifact |
| `lock-mismatch` | No lock entry for this artifact, or its package/type/version don't match, or a commit/digest field is malformed |

Exit codes: `0` everything verified, `1` an integrity/consistency failure was found, `2` invalid
usage.

`saola install --frozen` requires a valid, matching `saola.lock` — it refuses outright (no
fallback) if one is missing or stale — fetches every artifact by its resolved **commit**, not the
tag, verifies both digests, and never modifies the lock file itself. Plain `saola install`
(no `--frozen`) uses the same lock-driven path automatically whenever a valid lock exists,
falling back to the original tag-based fetch — with a printed recommendation to run
`saola lock` — only when it doesn't.

**What this provides, and what it doesn't**: SHA-256 digests give you **cryptographic
integrity** — proof that installed bytes match what a prior `saola lock` run recorded. They do
**not** provide **publisher authenticity** — nothing here verifies *who* produced a given commit
or archive. There is no signature verification of any kind in this milestone.

**Known limitations, stated explicitly**: no local cache (each install fetches directly into
`.claude/`); no private-repo authentication; no version-range resolution; no protection against
archive bombs or unbounded extraction (a pre-existing gap, not introduced here); `saola update`'s
fetch mechanism is not yet lock-aware (only `install` is).

## Development

```shell
make build   # build the binary
make test    # run tests
make lint    # run golangci-lint
```

