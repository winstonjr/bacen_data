# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Status

First feature implemented: `features/bacen_rss` (raw ingestion of all BCB feeds into `raw_bc_rss.db`, status page at `/feeds`). Spec, plan and task list are under `docs/`. Keep `docs/architecture.md` and this file current as features land.

## Architecture

Go + templ + HTMX + SQLite web app that ingests BACEN RSS feeds. It uses vertical slices under `features/<name>/` with hexagonal layers inside each slice, and `cmd/web/main.go` as the composition root. **Read `docs/architecture.md` before creating or restructuring any feature.**

## Branching

The default branch is `uat`, not `main`. **Never commit directly to `uat`.** Branch from it and merge back via PR:

```bash
git checkout uat && git pull origin uat
git checkout -b feat/<description>   # or bug/<description>
# implement, commit, push
gh pr create --base uat
```

## Commands

```bash
air                    # hot reload (or ~/go/bin/air); runs templ generate on change; server on :8080
make build             # templ generate + go build → tmp/web_app
templ generate         # regenerate *_templ.go from .templ files
go test ./...                                    # all tests
go test ./features/<feature>/...                 # one feature
go test ./features/<feature>/... -run TestName   # one test
./scripts/capture_fixtures.sh                    # refresh BCB fixtures in features/bacen_rss/adapter/output/testdata
```

Runtime env: `ADDR` (default `:8080`), `BACEN_RAW_DB` (default `./raw_bc_rss.db`). Runtime knobs (poll interval, rate limit, retries) live in the `settings` table; feeds live in the `feeds` table.

Every `makefile` build target must run `templ generate` first. Air should watch `.go`, `.templ`, `.css`, `.js`.

## Documentation

Planning artefacts go under `docs/`, never in the project root or `tasks/`:

| Directory | Contents |
|---|---|
| `docs/ideas/` | Idea one-pagers (`/agent-skills:idea-refine`) |
| `docs/specs/` | Feature specs (`/agent-skills:spec`); they must include Gherkin acceptance tests |
| `docs/plans/` | Implementation plans (`/agent-skills:plan`) |
| `docs/tasks/` | Task checklists |
| `docs/base_template/` | Visual reference for all UI |
