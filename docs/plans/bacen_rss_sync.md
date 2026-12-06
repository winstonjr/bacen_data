# Plan: BACEN RSS Sync (raw ingestion)

> Spec: `docs/specs/bacen_rss_sync.md` (approved 2026-12-04) · Checklist: `docs/tasks/bacen_rss_sync.md`
> Branch: `feat/bacen-rss-sync` from `uat` · Slice: `features/bacen_rss/`

## 0. Scenario index

Every task lists the scenarios it must make pass. The IDs follow the order of the spec's `## 8. Acceptance Tests`.

| ID | Scenario | ID | Scenario |
|---|---|---|---|
| S01 | First run seeds the registry and settings | S17 | Changed item creates a new version and deprecates the old one |
| S02 | Restart does not overwrite registry edits | S18 | Cross-source mismatch on an unconfirmed strategy does not create a version |
| S03 | A feed inserted into the registry is picked up without restart | S19 | Snapshot feed stores each day as a new item |
| S04 | Deactivated feed stops polling but keeps its data | S20 | Snapshot feed with shared entry ids keeps series apart |
| S05 | Registry row with an unsafe table name is rejected | S21 | Overwritten spreadsheet becomes a new version |
| S06 | Poll interval comes from settings with per-feed override | S22 | Gap detected on a feed with a history source |
| S07 | Fresh database triggers a full backfill, newest to oldest | S23 | Gap detected on a feed without a history source |
| S08 | Backfill has no date floor | S24 | Feed with a BOM or an unknown encoding label is parsed |
| S09 | Date-window backfill for PTAX walks back until exhausted | S25 | Required ano parameter is preserved |
| S10 | Interrupted backfill resumes from its cursor | S26 | Transient server error is retried |
| S11 | Failed backfill keeps its cursor | S27 | Persistent failure on one feed does not block others |
| S12 | Existing database with completed backfill does not backfill again | S28 | Malformed XML preserves the raw body |
| S13 | Polling runs while backfill is in progress | S29 | Requests respect the per-host rate limit |
| S14 | Feed without a history source | S30 | BCB publishes a feed not in the registry |
| S15 | Poll stores only new items and writes a summary | S31 | A registered feed disappears from the index page |
| S16 | Same item from RSS and backfill is not duplicated | S32 | Status page shows per-feed progress and latest additions |

## 1. Target layout

```
cmd/web/main.go                      # composition root: open DB, wire, start scheduler, routes
features/
  shared/sqlite/                     # Open(path) with WAL, busy_timeout, single writer; migration runner
  common/view/layout.templ           # base layout ported from docs/base_template
  bacen_rss/
    domain/
      feed.go                        # Feed, FeedKind (publication|snapshot), HistoryStrategy, table-name validation
      item.go                        # Item, ItemKey derivation rules (spec §5.3)
      hash.go                        # normalisation + ContentHash
      version.go                     # Decide(new, existing) -> Insert | NewVersion | Skip | CrossSourceMismatch
      backfill.go                    # BackfillStatus, Cursor, stop rules (empty page / 2 empty windows)
      gap.go                         # gap detection (publication feeds only)
      summary.go                     # RunSummary
      settings.go                    # Settings with defaults
    port/
      input/sync.go                  # PollFeed, BackfillFeed, Reconcile, DiscoverFeeds, SyncRegistry, Status
      output/                        # FeedFetcher, HistorySource (Paged/Windowed), IndexFetcher,
                                     # RegistryRepo, SettingsRepo, ItemRepo, StateRepo, RunLog, Clock
    service/                         # implements port/input; unit-tested with fakes
    store/                           # SQLite impls; migrations/*.sql; per-feed DDL
    adapter/
      output/
        bcbhttp/                     # shared client: per-host limiter, retry/backoff, UA, timeout
        atom/                        # Atom parser (pt-br CharsetReader, verbatim <entry>)
        history/normativos/          # normativos_search
        history/ptax/                # ptax_olinda
        history/sml/                 # sml_olinda
        history/servico/             # servico_list
        discovery/                   # index page JSON -> []FeedRef
        testdata/                    # fixtures captured from real responses
      input/
        controller/routes.go         # RegisterRoutes: GET /bko/feeds, GET /bko/feeds/table, GET /bko/feeds/{slug}/runs/latest
        view/                        # feeds.templ, feeds_table.templ, run_summary.templ
    sync/scheduler.go                # ticker, worker pool, graceful shutdown
```

Dependency rule (from `.claude/rules/domain.md`): `domain` imports nothing from the project, and `service` depends only on `domain` + `port`. The only place that constructs concrete types is `cmd/web/main.go`.

## 2. Phases and tasks

Sizes: S ≈ ≤½ day, M ≈ 1 day, L ≈ 2 days. Spikes are **time-boxed**; when the box runs out, record what was found and move on.

### Phase A: Foundations

**A1. Repo & scaffold** (S)
- `git init -b uat`, first commit of the existing docs, then `git checkout -b feat/bacen-rss-sync`.
- `go mod init`. Add deps: `a-h/templ`, `google/uuid`, `stretchr/testify`, `modernc.org/sqlite`, `golang.org/x/time/rate`.
- `makefile` (`generate` → `build` → `test`, where every build target runs `templ generate` first) and `.air.toml` (watching `.go .templ .css .js`). Add `.gitignore` entries for `tmp/` and `*.db*`.
- Minimal `cmd/web/main.go` serving `:8080` with graceful shutdown.
- *Verify:* `make build && go test ./...` pass on an empty project.

**A2. Fixture capture** (S)
- A script under `scripts/capture_fixtures.sh` downloads every feed plus one page of each history source into `features/bacen_rss/adapter/output/testdata/`. It is re-runnable when BCB changes formats.
- *Verify:* fixtures exist for all 29 feeds, including the `pt-br`-encoded normativos ones.

**A3. SQLite helper** (S) → `features/shared/sqlite`
- `Open(path)` applies WAL, `busy_timeout`, `foreign_keys`, and returns separate writer (max 1 conn) and reader pools. A migration runner runs embedded `*.sql` files in order, tracked in a `schema_migrations` table.
- *Verify:* unit test that opening a missing path creates the file and applies migrations once.

> **Checkpoint A:** project builds, the DB opens, fixtures are in place.

### Phase B: Domain (pure, fully unit-tested)

**B1. Feed & registry rules** (S): `Feed`, `FeedKind`, `HistoryStrategy`, `ValidateTableName` (`^rss_[a-z0-9_]+$`), the seed list (§9 of the spec) as Go data. → S05
**B2. ItemKey derivation** (S): publication (numeric suffix of the id), cambio (`<series>@<ts UTC>`), sml (`<pair>@<date>` from the title), indicadoresselecionados (numeric suffix). → S19, S20, S21
**B3. Normalisation & hash** (M): strip HTML to text, collapse whitespace, Unicode NFC, timestamps to UTC, and hash `(title, published_at, body, value fields)`. Table-driven tests check that the Atom and JSON forms of the same fixture item give the same hash wherever the spike has confirmed it. → S16
**B4. Version decision** (S): `Decide(candidate, current)` → `Skip | Insert | NewVersion | CrossSourceMismatch` (the last applies when sources differ and the strategy isn't marked `hash_compatible`). → S16, S17, S18, S21
**B5. Backfill & gap rules** (S): cursor types, stop rules (empty page; 2 consecutive empty windows after data was seen), gap = publication feed with zero overlap. → S07, S08, S09, S22, S23
**B6. Settings & summary** (S): defaults (900 s poll, 1 req/s, 30 s timeout, 3 retries, 86400 s discovery), effective interval = feed override ?? global, `RunSummary` JSON. → S06, S15

### Phase C: Store

**C1. Migrations** (S): `settings`, `feeds`, `feed_state`, `sync_runs` exactly as in spec §5.1. → S01
**C2. Registry & settings repos** (S): `SeedIfEmpty` (inserts only when `feeds` is empty), `ListActive`, `Get`, settings get/defaults. → S01, S02
**C3. Per-feed DDL** (S): `EnsureFeedTable(feed)` validates the name and then runs the `CREATE TABLE IF NOT EXISTS` + 2 indexes from §5.2. → S01, S03, S05
**C4. Item repo** (M): `Exists(key, hash)`, `Current(key)`, `Insert`, `InsertVersion` (one tx: insert new as current + deprecate old; the partial unique index enforces it), `KnownKeys(keys)`, `NewestKey`, counts. → S15, S16, S17, S21
**C5. State & run log** (S): state transitions + cursor persistence; `sync_runs` start/finish with summary, warning and raw body. → S10, S11, S28
- *Verify:* store tests on a temp-file DB; versioning test asserts exactly one `current` row and that `raw` is byte-identical after deprecation.

> **Checkpoint C:** DB layer complete; `go test ./features/bacen_rss/domain/... ./features/bacen_rss/store/...` green.

### Phase D: Outbound adapters

**D1. HTTP client** (M) → `bcbhttp`: per-host `rate.Limiter` driven by settings, exponential backoff with jitter on 5xx/timeouts, `max_retries`, UA, returns the raw body even on error. Tested with `httptest`. → S26, S27, S29
**D2. Atom parser** (M) → `atom`: `CharsetReader` that maps `pt-br` (and other unknown labels) to UTF-8, keeps each `<entry>` verbatim (via token offsets), extracts id, title, updated, link, content. Run it against all 29 fixtures. → S24, S25 (the URL is passed through untouched), S28
**D3. Discovery adapter** (S): fetch `/api/paginasite/sitebcb/acessoinformacao/rss` and parse the table into `{category, name, path}`. → S30, S31

### Phase E: History strategies (spikes first, each time-boxed)

| Task | Strategy | Spike box | Build | Scenarios |
|---|---|---|---|---|
| E1 | `normativos_search` for `normativos` | ½ d: confirm the querytext separating "Resoluções e INs", whether `listItemId` = Atom id suffix, the oldest date, the max `rowlimit` | M | S07, S08, S10, S22 |
| E2 | `normativos_search` for `atosecomunicados` | ¼ d: querytext for Comunicados/Atos | S | S07 |
| E3 | `ptax_olinda` for `cambio` | ¼ d: map Atom series (`DOLAR_PTAX`, `DOLAR`, `EURO_PTAX`, `EURO`) to PTAX bulletins; confirm USD from 1984-11/12 and EUR from 1999-01 | M | S09, S19 |
| E4 | `sml_olinda` for `sml` | ¼ d: parameter names and start dates for the 3 pairs | S | S09, S20 |
| E5 | `servico_list` for `noticias`, `notasimprensa`, `resenhamercadoaberto` | ½ d: find the paging parameter past 100, check hash compatibility | M | S07, S16, S18 |
| E6 | Remaining publication feeds (~20) | **2 d total**, grouped: Copom/Comef/Copas atas · relatórios · boletins/NEF · blog/notas técnicas/diário | per hit | S14 |

- Each strategy implements `HistorySource` as **Paged** (`Page(cursor) → items, next`) or **Windowed** (`Window(from,to) → items`) and is tested against captured fixtures.
- After each spike, update the spec's §9 and the seed `history_strategy`, and mark the strategy `hash_compatible` when B3's cross-source test passes.

### Phase F: Services (unit tests with fakes, one test per scenario)

**F1. SyncRegistry** (S): reload registry + settings; for each active feed, `EnsureFeedTable` + create `feed_state(pending)` if missing; skip inactive feeds; record invalid names. → S01, S02, S03, S04, S05
**F2. BackfillFeed** (M): status → `in_progress`; loop page/window, commit per page, persist cursor; stop rules → `done`; `none` → `unavailable` + one poll; errors → `failed` keeping the cursor. → S07–S12, S14
**F3. PollFeed** (M): fetch, parse, key, hash, decide, write, summary; gap check → Reconcile or `possible_gap`; errors keep the raw body. → S13, S15–S23, S25, S27, S28
**F4. Reconcile** (S): page the history source until a known key, insert with source `reconcile`. → S22
**F5. DiscoverFeeds** (S): diff the index against the registry, emit `unregistered_feed:` / `feed_missing_from_index:` warnings, never write the registry. → S30, S31
**F6. Status query** (S): per feed: name, category, active, current-row count, backfill status/cursor, last success/error, latest summary. → S32

> **Checkpoint F:** every scenario except S29 and S32 has a passing service-level test.

### Phase G: Scheduler & wiring

**G1. Scheduler** (M) → `sync/scheduler.go`: 30 s tick → `SyncRegistry` → launch backfills for `pending|in_progress|failed`-on-start (one goroutine per feed, bounded pool) → poll feeds whose effective interval has elapsed → discovery every `discovery_interval_sec`. Context cancellation for graceful shutdown; per-feed mutex so a feed never runs two polls at once. → S06, S12, S13, S27, S29
**G2. Composition root** (S): `main.go` opens `raw_bc_rss.db` (path from the `BACEN_RAW_DB` env var, default `./raw_bc_rss.db`), builds client → adapters → stores → services → scheduler → routes.
- *Verify (integration):* an `httptest` server serving the fixtures plus a temp DB runs end to end: fresh start → backfill done → second poll inserts nothing → mutated fixture creates a version.

### Phase H: Status page

**H1. Layout** (S): port the base layout from `docs/base_template` into `features/common/view`, and serve HTMX 2 from static assets.
**H2. /bko/feeds** (M): full page + `feeds_table` fragment (`hx-get="/bko/feeds/table" hx-trigger="every 10s" hx-swap="outerHTML"`), plus an expandable run summary (`hx-get="/bko/feeds/{slug}/runs/latest"`). → S32
- *Verify:* controller tests check that the fragment contains no layout markup; manual check under `air`.

### Phase I: Hardening & docs

**I1. Real-world smoke run** (S): run for one poll cycle against live BCB with a short backfill depth override (dev-only flag) and inspect the rows.
**I2. Full backfill run** (M, mostly waiting): run the real full backfill once, and record its duration and row counts per feed in the spec.
**I3. Docs** (S): update `docs/architecture.md` (slice layout, tables, `settings`, history strategies) and `CLAUDE.md` (status no longer greenfield; real commands).
**I4. PR** to `uat`.

## 3. Order & parallelism

```
A1 → A2 → A3 ─┬─ B1..B6 ─┬─ C1..C5 ─┐
              │          └─ D1 → D2 ─┼─ F1..F6 → G1 → G2 → H1 → H2 → I1 → I2 → I3 → I4
              └─ E-spikes (E1..E6) ──┘
```
The spikes (E) can run in parallel with B–D, because they only feed fixtures and seed values into F. E6 never blocks release: unresolved feeds ship as `none`.

## 4. Risks

| Risk | Mitigation |
|---|---|
| BCB site APIs are undocumented and may change | Fixtures + capture script; parse failures keep raw bodies (S28); discovery warns about index changes |
| Atom and JSON hashes don't align, causing fake versions | `hash_compatible` flag per strategy; mismatch logged as a warning (S18) until proven |
| Full-depth backfill is slow (hours) and might be throttled | Per-host limiter, resumable cursors, progress on `/bko/feeds`; polling continues alongside (S13) |
| Bursts of more than 10 normativos between polls | Gap detection + reconcile (S22); 15-min default interval, tunable per feed |
| PTAX/SML series mapping differs from the Atom items | E3/E4 spikes define the mapping before building; recorded in spec §5.3 |
| SQLite write contention between backfill and poll | Single writer connection, WAL, short per-page transactions |

## 5. Definition of done
- All 32 scenarios covered by tests (service-level with fakes, plus the G2 integration test), and `go test ./...` passes.
- `make build` passes; `air` runs the app and `/bko/feeds` shows live progress.
- A full backfill has completed against live BCB once, with counts recorded.
- Spec §9 reflects the final history strategy per feed; `docs/architecture.md` and `CLAUDE.md` are updated.
