# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project state

This repository was bootstrapped from the `go-module` Go template repo. The module is
`github.com/saola-ai/saola` (Go 1.26), and currently contains only a placeholder `main.go`
("Hello World"). There is no application code, package structure, or tests yet — when adding
functionality, establish layout conventions as needed rather than assuming any exist.

## Common commands

Run via `make <target>` (see `Makefile`):

- `make run` — run the app (`go run .`)
- `make build` — build binary to `build/go-module`
- `make test` — run all tests (`go test -v ./...`)
- `make test-coverage` — run tests with coverage, emits `coverage.html`
- `make lint` — run `golangci-lint run`
- `make fmt` — `go fmt ./...`
- `make goimports` — install (if needed) and run `goimports -w ./`
- `make deps` — `go mod download && go mod tidy`
- `make verify` — `go mod verify`
- `make all` — test, goimports, fmt, build (default pre-commit-style sequence)

To run a single test: `go test -v ./path/to/package -run TestName`

Docker: `make docker-build`, `make docker-buildx` (multi-arch linux/amd64+arm64), `make docker-run`,
`make docker-clean`. The Dockerfile takes an `APP_NAME` build arg (defaults to `go-module`) and
builds a `CGO_ENABLED=0` static binary copied into an `alpine` runtime image exposing port 8080.

## Linting

`golangci-lint` config is in `.golangci.yml`. Notable settings:
- `fix: true` — auto-fixes simple issues (gofmt/goimports) on run.
- Enabled linters include the defaults plus `gosec`, `dupl`, `gocognit`, `bodyclose`, `prealloc`,
  `nakedret`, `unparam`, `unconvert`, `revive`, `stylecheck`, `misspell`.
- `govet` has all checks disabled except `shadow`.
- `revive` rules are limited to: indent-error-flow, error-return, var-naming, if-return,
  blank-imports, range-val-in-closure (min-confidence 0.8).
- `gosec` is excluded for `_test.go` files.

## CI

`.github/workflows/ci.yml` runs on push/PR to `main`/`master` against Go 1.26.x: `make deps`,
`make test`, `make test-coverage`. Dependabot (`.github/dependabot.yaml`) checks `gomod` daily.

## Naming note

The Makefile's `BINARY_NAME`/`DOCKER_IMAGE_NAME` and the README still reference the template's
original name (`go-module`) rather than `saola`. Keep this in mind if asked to rename/rebrand —
these values, not just the module path, need updating too.
