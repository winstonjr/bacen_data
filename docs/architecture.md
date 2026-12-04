# Architecture

Go web application for capturing, organizing and segmenting publications from Banco Central do Brasil (BACEN) RSS feeds. It uses **Vertical Slice Architecture**, with **Hexagonal (Clean) Architecture** inside each slice.

> Status: first feature (`bacen_rss`) implemented. Update this file as features land.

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

## Features

### `bacen_rss`: raw ingestion of BCB feeds

Spec: `docs/specs/bacen_rss_sync.md`.

```
features/bacen_rss/
  domain/                  feeds, item keys, hashing, versioning, backfill/gap rules, settings
  port/input/              Sync, Status use cases
  port/output/             repositories, FeedFetcher, HistorySource, IndexFetcher, Clock
  service/                 Bootstrap, SyncRegistry, PollFeed, BackfillFeed, reconcile, DiscoverFeeds
  store/                   SQLite store + migrations; per-feed rss_<slug> tables
  sync/                    scheduler (30 s tick, ≤4 concurrent backfills, daily discovery)
  adapter/output/bcbhttp/  shared client: per-host rate limit, retries, User-Agent
  adapter/output/atom/     Atom parser (BOM, verbatim <entry>) + FeedFetcher
  adapter/output/discovery/ BCB RSS index page → feed list
  adapter/output/history/  normativos (search API), ptax + sml (Olinda), servico (site lists)
  adapter/output/testdata/ captured BCB responses (scripts/capture_fixtures.sh)
  adapter/input/controller/ GET /feeds, /feeds/table, /feeds/{slug}/runs/latest
  adapter/input/view/      status page templ views
```

`features/common` holds the base layout (`view/layout.templ`) and the embedded static assets served at `/static/` (Tailwind CSS from `docs/base_template`, Font Awesome, HTMX 2). `features/shared/sqlite` opens databases (WAL, single writer + read-only pool) and runs namespaced migrations.

## Composition Root

`cmd/web/main.go` is the only place where things are wired together:

1. Open the SQLite databases
2. Instantiate repositories (`store`) and services
3. Start background workers and schedulers
4. Call each feature's `RegisterRoutes()` on an `http.ServeMux`

## Databases

| File | Purpose |
|---|---|
| `raw_bc_rss.db` (path from `BACEN_RAW_DB`, default `./raw_bc_rss.db`) | Raw items from all BACEN feeds, stored before any transformation |

Tables in `raw_bc_rss.db`: `settings` (runtime knobs), `feeds` (registry, seeded once, then edited in SQL), `feed_state` (backfill status/cursor, last poll), `sync_runs` (one row per poll / backfill page / reconcile / discovery, with a JSON summary), `schema_migrations`, and one `rss_<slug>` table per feed (append-only versions: `version_status` `current`/`deprecated`).

## Background Jobs

- **BACEN RSS Sync** (`bacen_rss_sync`, `features/bacen_rss/sync`): every 30 s it reloads the registry and settings, starts backfills for feeds that are `pending`/`in_progress` (and `failed` ones once per start, from their cursor), polls feeds whose interval elapsed, and checks BCB's index page for new/removed feeds daily. History comes from per-feed strategies (`normativos_search`, `ptax_olinda`, `sml_olinda`, `servico_list`, `servico_ano`, or `none`).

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

## Dependencies

- `github.com/a-h/templ`: HTML templating
- `github.com/google/uuid`: UUID generation
- `github.com/stretchr/testify`: test assertions
- `modernc.org/sqlite`: pure-Go SQLite driver (no CGO)
- `golang.org/x/text`: Unicode normalisation, Latin-1 transcoding
- `golang.org/x/time/rate`: per-host rate limiting
- HTMX 2.0.4 (vendored in `features/common/static/js`)
