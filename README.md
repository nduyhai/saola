# saola

[![Go](https://img.shields.io/badge/go-1.26+-blue)](https://go.dev/)
[![License](https://img.shields.io/github/license/nduyhai/saola)](LICENSE)

Saola is a manifest-driven CLI, in the spirit of Maven or Go modules, for declaring and
installing the Claude Code skills, policies, and rules a project depends on — so a fresh clone
or a new project doesn't have to reassemble that setup by hand. See
[`.claude/prds/saola-cli.prd.md`](.claude/prds/saola-cli.prd.md) for the full problem statement
and [`docs/adr/`](docs/adr/) for the architectural decisions behind it.

## Manifest format (`saola.yaml`)

Artifacts (skills, policies, or rules) are declared as GitHub repositories pinned to a version
tag — GitHub itself is the registry (see [ADR-0001](docs/adr/0001-github-as-registry.md)):

```yaml
version: 1
artifacts:
  - name: skill-go
    type: skill
    repo: saola-ai/skill-go
    version: v2.1.0
  - name: policy-security
    type: policy
    repo: saola-ai/policy-security
    version: v1.0.0
```

- `version` — manifest schema version (currently `1`)
- `artifacts[].name` — unique identifier for the artifact within this manifest
- `artifacts[].type` — one of `skill`, `policy`, `rule`
- `artifacts[].repo` — GitHub repository in `owner/repo` form
- `artifacts[].version` — the Git tag/release to resolve

## Usage

```shell
go run . manifest validate <path-to-saola.yaml>
go run . install [path-to-saola.yaml]   # defaults to ./saola.yaml
go run . update  [path-to-saola.yaml]   # defaults to ./saola.yaml
```

- `manifest validate` — parses and validates a manifest, printing each declared artifact on
  success (exit `0`), or the full list of validation errors on failure (exit `1`).
- `install` — fetches every declared artifact's GitHub tag and extracts it into
  `.claude/<type>s/<name>/` (e.g. `.claude/skills/skill-go/`). One artifact failing to fetch
  doesn't stop the others; the command exits `1` if any artifact failed, printing every
  per-artifact outcome.
- `update` — does everything `install` does, and additionally removes any locally-installed
  artifact directory that is no longer declared in the manifest.

**Overwrite semantics**: `.claude/skills/`, `.claude/policies/`, and `.claude/rules/` are
saola-managed directories, the same mental model as `node_modules/` or `vendor/`. Re-running
`install`/`update` always replaces an artifact's directory contents with a fresh extraction of
the pinned tag — any manual edits made inside one of these directories will be lost. They are
also listed in `.gitignore`, since they're reproducible outputs of the manifest, not authored
content.

**Limitations**: only public GitHub repositories are supported — there is no authentication for
private repos yet. Fetching uses `codeload.github.com` directly (no `git`/`gh` shell-out, no
extra dependency beyond `gopkg.in/yaml.v3`).

## Development

```shell
make build   # build the binary
make test    # run tests
make lint    # run golangci-lint
```

