# Architecture

Go web application for capturing, organizing and segmenting publications from Banco Central do Brasil (BACEN) RSS feeds. It uses **Vertical Slice Architecture**, with **Hexagonal (Clean) Architecture** inside each slice.

> Status: target design for a greenfield project. Update this file as features land.

## Feature Layout

All application code lives under `features/`. Each feature is a self-contained vertical slice that owns its full stack:

```
features/
  <feature-name>/
    domain/          # Pure business logic — no external dependencies
    port/
      input/         # Use case interfaces (driven ports)
      output/        # Output port interfaces (driving ports)
    service/         # Use case orchestration; implements port/input, depends on port/output
    store/           # SQLite repository implementations of port/output
    sync/            # Background schedulers / importers
    worker/          # Queue workers
    adapter/
      input/
        controller/  # HTTP handlers; routes.go exposes RegisterRoutes()
        view/        # .templ files + generated _templ.go
      output/        # External adapters (HTTP clients, e.g. BACEN RSS fetcher)
```

Dependency direction: `adapter` / `store` / `sync` / `worker` → `service` → `port` → `domain`. `domain` imports nothing from the project.

Shared code:
- `features/common`: base layout template imported by every view package
- `features/shared`: cross-feature DB helpers

Features must not import each other's internals. Anything shared goes through `common`/`shared` or is wired in the composition root.

## Composition Root

`cmd/web/main.go` is the only place where things are wired together:

1. Open the SQLite databases
2. Instantiate repositories (`store`) and services
3. Start background workers and schedulers
4. Call each feature's `RegisterRoutes()` on an `http.ServeMux`

## Databases

| File | Purpose |
|---|---|
| `raw_bc_rss.db` | Raw items from all BACEN RSS feeds, stored before any transformation |

## Background Jobs

- **BACEN RSS Sync** (`bacen_rss_sync`): on an empty database, backfills the full RSS history. Afterwards, it syncs only items newer than the last stored point in time.

## Data Flow

```
BACEN RSS feeds
   → adapter/output (fetch + parse)
   → sync (scheduler: backfill or incremental)
   → store → raw_bc_rss.db
   → (future) transformation / segmentation features
   → controller + templ views (HTMX) → user
```

## UI

- Server-rendered `.templ` components, with interactivity from HTMX 2 (served from static assets).
- `docs/base_template/` is a third-party static admin template ("Tailwind Admin": Tailwind CSS 1.x, webpack 3, jQuery, Font Awesome). Use it as the **visual reference** only. Port its markup and classes into `.templ` components; do not wire its webpack build or jQuery into the app.

## Dependencies (planned)

- `github.com/a-h/templ`: HTML templating
- `github.com/google/uuid`: UUID generation
- `github.com/stretchr/testify`: test assertions
- `modernc.org/sqlite`: pure-Go SQLite driver (no CGO)
- HTMX 2
