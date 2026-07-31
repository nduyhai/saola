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
```

Parses and validates a manifest, printing each declared artifact on success (exit `0`), or the
full list of validation errors on failure (exit `1`). Fetching/installing artifacts
(`saola install` / `saola update`) is not implemented yet — see the PRD's delivery milestones.

## Development

```shell
make build   # build the binary
make test    # run tests
make lint    # run golangci-lint
```

