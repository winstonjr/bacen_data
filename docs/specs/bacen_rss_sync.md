# Spec: BACEN RSS Sync (raw ingestion)

> Status: **Approved 2026-12-04, implemented**: decisions D1–D8 confirmed; plan in `docs/plans/bacen_rss_sync.md`. Spike results and design adjustments made during implementation are in §11.
> Feature slice: `features/bacen_rss/` · Background job: `bacen_rss_sync` · Database: `raw_bc_rss.db`

## 1. Goal

Subscribe to every public feed that Banco Central do Brasil (BCB) lists at <https://www.bcb.gov.br/acessoinformacao/rss> and store each item **raw, untransformed**, in SQLite, with **one table per feed**. When a feed has never been backfilled, which includes the case where the database does not exist yet, load its **full history from newest to oldest, back to the very first record available**. After that, ingest only new or changed items, and record a summary of what each sync added.

This is the raw layer only. Entity recognition, segmentation and refined tables are later features that read from `raw_bc_rss.db`.

## 2. Research findings (probed 2026-12-04)

These findings shape the design, so the plan must not assume "RSS = full history".

| # | Finding | Consequence |
|---|---|---|
| F1 | The RSS page is an Angular SPA. The feed list comes from `GET /api/paginasite/sitebcb/acessoinformacao/rss` (JSON, `conteudo` = HTML table). | Feed discovery can be automated by parsing that JSON. |
| F2 | There are **29 feeds** in 4 categories (§9). All are **Atom 1.0** (`application/atom+xml`), despite the "RSS" name. | Use an Atom parser. Entries have `id`, `title`, `updated`, `link`, `content` (HTML). |
| F3 | Every feed returns a **fixed window: the latest 10 entries** (`indicadoresselecionados`: 100; `cambio`: 4; `sml`: 3; `relatoriopoupanca`: 1). | **RSS alone cannot provide history.** Backfill needs a different source per feed. |
| F4 | The `?ano=YYYY` parameter in the page's links (and `quantidade`, `top`) is **ignored**: same 10 items. Without `?ano=`, the two `/api/feed/app/...` normativos feeds return **HTTP 500**. | Keep `?ano=` exactly as published. It is required but meaningless. |
| F5 | Every feed starts with a **UTF-8 BOM** (`EF BB BF`) before `<?xml … encoding="utf-8"?>`. The `encoding="pt-br"` seen during the first probe belonged to BCB's **HTTP 500 HTML error page** (served when `?ano=` is missing), not to a feed. *(Corrected 2026-12-04.)* Item links contain `//` (`https://www.bcb.gov.br//detalhenoticia/...`). | The parser strips the BOM and tolerates unknown encoding labels as UTF-8. A non-Atom body (such as the HTML error page) is a parse error whose body goes to the run log (S28). Links are stored verbatim and normalised later. |
| F6 | Site history sources: **Normativos**: `GET /api/search/app/normativos/buscanormativos?querytext=...&rowlimit=N&startrow=K&sortlist=Data1OWSDATE:descending&refinementfilters=Data:range(datetime(..),datetime(..))`, paginated, back to at least 1990 (772 items in 1990 alone). **Notícias / Notas à imprensa**: `GET /api/servico/sitebcb/{noticias,notasimprensa}?quantidade=N` (JSON, capped at 100, paging parameter not found yet). **Resenha do Mercado Aberto**: `/api/servico/sitebcb/resenhamercadoaberto` returns 1,193 rows. | Backfill is a **per-feed strategy**. |
| F7 | For the other ~20 publication feeds (atas, relatórios, boletins, notas técnicas…), `/api/servico/sitebcb/<feed>` returns 400/500. Their history pages use site APIs that have not been located yet. | A time-boxed discovery spike per feed group. Feeds with no history found are `unavailable` (decision D1). |
| F8 | In **publication feeds**, entry ids look like `sitefeeds_21337` and `normativos_53066`. The numeric part matches the `Id` / `listItemId` in the JSON APIs. | Natural `item_key` for publication feeds, shared by RSS and backfill rows. |
| F9 | In **snapshot feeds**, entry ids are **not unique per item**. `cambio` reuses `sitefeeds_INDICADOR_CAMBIO_DOLAR_PTAX` (and the `_DOLAR`, `_EURO_PTAX`, `_EURO` variants) every day. All three `sml` entries share `sitefeeds_SML`, so the series is in the title (`SML BRL/ARS`, `BRL/UYU`, `BRL/PYG`). | For these feeds, `item_key` = `<series>@<observation timestamp UTC>` (§5.3). A new day is a **new item**, not a new version. |
| F10 | **PTAX** (Olinda OData, `https://olinda.bcb.gov.br/olinda/servico/PTAX/versao/v1/odata/`): `CotacaoDolarPeriodo` returns USD from **Dec 1984**. `CotacaoMoedaPeriodo(moeda='EUR')` returns EUR from **Jan 1999**, with all bulletins (`Abertura`, `Intermediário`, `Fechamento`). Both are date-range queries. | History strategy `ptax_olinda` for `cambio` (USD + EUR, the two currencies the feed carries). |
| F11 | **SML** (Olinda OData, `.../servico/SML/versao/v1/odata/`) exposes `CotacaoTaxaSMLBrasil{Argentina,Uruguai,Paraguai}`. | History strategy `sml_olinda` for `sml`. The spike confirms parameter names and the start date. |
| F12 | `indicadoresselecionados` entries are **spreadsheet files** (`IES-02.xlsx` … `IES-16.xlsx`, `IES-YYYYMMDD.xlsx`) with stable ids (`sitefeeds_1568`) that BCB **overwrites** in place. They are not SGS series. | SGS does not map 1:1 to this feed. See decision D2b. Each overwrite is a **new version** of the same item. |

## 3. Scope

**In scope**
- A **feed registry stored in SQLite** (`feeds` table), seeded with the 29 feeds on first run. After that the table is the source of truth: feeds can be added, deactivated or re-tuned without a code change.
- Each registered feed is mapped to its own table, `rss_<slug>`.
- Periodic **incremental sync** of each active feed's Atom window.
- A **per-run summary** of what each sync added to each feed (counts plus the key and title of every new item or new version), stored with the run and shown on the status page.
- One-time, **resumable backfill** per feed, newest → oldest, back to the earliest record the source holds, using the feed's history strategy.
- Raw storage: the verbatim entry XML (Atom) or JSON (backfill), plus a few extracted columns for indexing.
- **Append-only versioning**: when an item changes, insert a new version and mark the previous one `deprecated`. Raw payloads are never modified or deleted.
- Runtime **settings in SQLite** (`settings` table): global poll interval, rate limit, discovery interval. Per-feed poll overrides live in `feeds`.
- Sync bookkeeping: per-feed state, run log, errors.
- Feed-list drift detection: warn when BCB adds or removes a feed on the index page.
- A minimal read-only status page (templ + HTMX) showing each feed's counts, backfill state, last sync and latest additions.

**Out of scope** (later features)
- Entity recognition, segmentation, refined tables.
- Following item links to download PDFs, documents or `.xlsx` files.
- AI or natural-language summaries (the "summary" here is structured: counts and titles).
- Alerting or notifications.
- Auth on the status page, and a UI for editing the registry or settings (v1 edits them in SQL).

## 4. Behaviour

### 4.1 Registry and settings
- On startup, open or create `raw_bc_rss.db` and apply migrations.
- **Seed only into an empty `feeds` table.** The built-in seed list (§9) is inserted once. Later restarts never re-insert, overwrite or resurrect rows, so manual changes stick.
- **Adding a feed** means inserting a row into `feeds`. **Removing a feed** means setting `active = 0`: polling stops, and its table, data and history are kept. Hard deletes are not supported.
- The scheduler **reloads the registry and settings on every tick**, so changes apply without a restart. For a newly seen active feed, the scheduler creates its table and `feed_state` row (`pending`) and starts its backfill.
- `settings` defaults: `poll_interval_sec = 900`, `rate_limit_per_sec = 1` (per host), `http_timeout_sec = 30`, `max_retries = 3`, `discovery_interval_sec = 86400`. A non-null `feeds.poll_interval_sec` overrides the global interval for that feed.

### 4.2 When does backfill run?
The requirement is "if the SQLite does not exist, bring all history". Implement this **per feed, based on state, not on whether the file exists**:
- Every active feed whose `backfill_status` is `pending` or `in_progress` gets backfilled.
- A missing file means every feed is `pending`, so a full backfill runs (the requirement as stated). Basing it on state also covers an interrupted backfill (resume from cursor) and a feed added later (only that feed backfills).
- Polling runs alongside backfill from the first tick, so new publications aren't missed while a long backfill is in progress.

### 4.3 Backfill order and resumability
- Walk **newest → oldest**: page 0 of a descending sort for paginated sources, or the most recent date window first for date-range sources (PTAX and SML use **one-year windows**).
- Commit after each page or window, and persist a `backfill_cursor` (strategy-specific JSON: `{"startrow":300}`, `{"window_start":"1998-01-01","currency":"EUR"}`, …).
- **No artificial floor**: keep going until the source is exhausted.
  - For paginated sources, that means an empty page.
  - For date-range sources, it means **two consecutive empty windows** after data has been seen.
  - Then mark the feed `done`.
- Feeds with `history_strategy = 'none'` are marked `unavailable`, and only the RSS window is stored.
- A backfill error after retries marks the feed `failed`, with `last_error` set. The cursor is kept, so `failed` feeds are retried from the cursor on the next start, or by resetting the status to `pending`.

### 4.4 Incremental sync
- For each active feed whose interval has elapsed, fetch the Atom feed. For each entry:
  - derive the `item_key` (§5.3) and the `content_hash`;
  - if `(item_key, content_hash)` is already stored, do nothing;
  - else if the `item_key` exists with a different hash, run the **new version** path (§4.5);
  - else insert it as a new item.
- **Gap detection:** applies to publication feeds only. When none of the window's items are already stored, more than a window's worth may have been published since the last poll.
  - If the feed has a history strategy, run a **reconcile**: page the history source until it reaches a known item.
  - Otherwise, record a `possible_gap` warning on the run.
  - Snapshot feeds skip this check, since every poll is expected to bring new observations.
- At the end of every run, write the **run summary** (§5.1 `sync_runs.summary`).

### 4.5 Versioning
In one transaction:
1. Insert the new row with `version_status = 'current'`.
2. Set the previous current row's `version_status = 'deprecated'`, `deprecated_at = now`, and `superseded_by = <new content_hash>`.

Only those three version-metadata columns are ever updated. `raw` and the other extracted columns stay immutable. A partial unique index guarantees **at most one `current` row per `item_key`**.

**Cross-source caveat:** the hash uses normalised fields (§5.2), so an unchanged item seen via Atom and via JSON should hash the same. The spike for each history strategy must confirm this. Until a strategy is confirmed, a hash mismatch between a `backfill` row and an `rss` row is recorded as a `cross_source_mismatch` warning instead of creating a version.

### 4.6 Politeness and robustness
- Shared HTTP client: per-host rate limit (bcb.gov.br and olinda.bcb.gov.br are limited separately), timeout, retry with exponential backoff on 5xx and timeouts, descriptive `User-Agent`. All values come from `settings`.
- Feeds are independent: one feed failing never blocks the others.
- On a parse failure, store the raw response body in the run log so nothing is lost.

## 5. Data model (`raw_bc_rss.db`)

### 5.1 Control tables
```sql
settings(
  key   TEXT PRIMARY KEY,         -- 'poll_interval_sec', 'rate_limit_per_sec', ...
  value TEXT NOT NULL,
  updated_at TEXT NOT NULL
)
feeds(
  slug TEXT PRIMARY KEY,           -- 'noticias', 'normativos', ...
  name TEXT NOT NULL,              -- 'Notícias'
  category TEXT NOT NULL,          -- 'Notícias e notas'
  kind TEXT NOT NULL,              -- 'publication' | 'snapshot'
  feed_url TEXT NOT NULL,          -- exactly as published, incl. ?ano=
  table_name TEXT NOT NULL UNIQUE, -- 'rss_noticias'; must match ^rss_[a-z0-9_]+$
  history_strategy TEXT NOT NULL,  -- 'normativos_search' | 'servico_list' | 'ptax_olinda' | 'sml_olinda' | 'none' | ...
  poll_interval_sec INTEGER,       -- NULL = use settings.poll_interval_sec
  active INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL
)
feed_state(
  slug TEXT PRIMARY KEY REFERENCES feeds(slug),
  backfill_status TEXT NOT NULL,   -- pending | in_progress | done | unavailable | failed
  backfill_cursor TEXT,            -- JSON, strategy-specific
  backfill_started_at TEXT, backfill_finished_at TEXT,
  last_polled_at TEXT, last_success_at TEXT,
  last_error TEXT
)
sync_runs(
  id TEXT PRIMARY KEY,             -- uuid
  slug TEXT,                       -- NULL for discovery runs
  kind TEXT NOT NULL,              -- poll | backfill | reconcile | discovery
  started_at TEXT NOT NULL, finished_at TEXT,
  status TEXT NOT NULL,            -- ok | partial | error
  http_status INTEGER,
  items_seen INTEGER, items_inserted INTEGER, versions_inserted INTEGER,
  summary TEXT,                    -- JSON: {"new":[{"item_key","title"}...], "new_versions":[...], "warnings":[...]}
  warning TEXT, error TEXT, raw_error_body BLOB
)
```

### 5.2 One table per feed (identical shape), e.g. `rss_noticias`
```sql
CREATE TABLE rss_<slug>(
  item_key       TEXT NOT NULL,    -- §5.3
  content_hash   TEXT NOT NULL,    -- sha256 of normalised (title, published_at UTC, body text, value fields)
  source         TEXT NOT NULL,    -- 'rss' | 'backfill' | 'reconcile'
  sync_run_id    TEXT NOT NULL REFERENCES sync_runs(id),
  entry_id       TEXT,             -- Atom <id> verbatim, e.g. 'sitefeeds_21337' (NULL for JSON rows)
  title          TEXT,
  link           TEXT,             -- verbatim
  published_at   TEXT,             -- UTC ISO-8601
  published_raw  TEXT,             -- original string, e.g. '2026-11-26T17:45:55-03:00'
  raw_format     TEXT NOT NULL,    -- 'atom_entry_xml' | 'json'
  raw            TEXT NOT NULL,    -- verbatim entry XML or JSON object; never modified
  fetched_at     TEXT NOT NULL,    -- UTC
  version_status TEXT NOT NULL DEFAULT 'current', -- 'current' | 'deprecated'
  deprecated_at  TEXT,
  superseded_by  TEXT,             -- content_hash of the version that replaced this one
  PRIMARY KEY (item_key, content_hash)
);
CREATE INDEX ix_rss_<slug>_published ON rss_<slug>(published_at DESC);
CREATE UNIQUE INDEX ux_rss_<slug>_current ON rss_<slug>(item_key) WHERE version_status = 'current';
```
- DDL is generated only from `feeds.table_name`, after validating it against `^rss_[a-z0-9_]+$`. Feeds with an invalid name are rejected and logged.
- SQLite settings: WAL mode, `busy_timeout`, a single writer connection.

### 5.3 `item_key` rules
| Feed kind | Rule | Example |
|---|---|---|
| publication | numeric suffix of the Atom `<id>`, or `Id` / `listItemId` from JSON | `21337` |
| snapshot: `cambio` | `<series>@<observation ts UTC>`. Series comes from the Atom id suffix (`DOLAR_PTAX`, `DOLAR`, `EURO_PTAX`, `EURO`) or from the PTAX currency + bulletin type | `DOLAR_PTAX@2026-12-03T19:07:19Z` |
| snapshot: `sml` | `<pair from title>@<date>` | `BRL/ARS@2026-12-03` |
| `indicadoresselecionados` | numeric suffix of the Atom `<id>` (file slot). Each overwrite of the file becomes a new version | `1568` |

How Atom series names map to PTAX bulletins is confirmed in the PTAX spike, and recorded here.

## 6. Non-functional
- Pure Go, no CGO (`modernc.org/sqlite`).
- A full backfill must be restartable at any point with no duplicates.
- Every stored row links to the `sync_runs` row that wrote it (`sync_run_id`).
- Full-depth backfill can take hours (normativos alone likely tens of thousands of rows at 1 req/s). The status page must show progress.

## 7. Decisions

| # | Question | Decision |
|---|---|---|
| D1 | Feeds without a site history source | **Accepted.** v1 backfills Normativos (both), Notícias, Notas à imprensa and Resenha. A time-boxed spike (½ day per feed group) looks for the rest. Feeds with nothing found are `unavailable` and collect from now on. |
| D2a | `cambio`, `sml` history | **Backfill from Olinda**: PTAX (USD from 1984, EUR from 1999) and the SML service. |
| D2b | `indicadoresselecionados` history | **RSS-only from now on**, with each file overwrite stored as a new version. The feed is `.xlsx` files, not SGS series (F12). Backfilling the underlying SGS series is a separate future feature, once the list of series is defined. |
| D3 | Normativos depth | **From the beginning**: no floor, run until the source is exhausted. |
| D4 | Item versions | **Append-only.** Older versions are marked `deprecated` (with `deprecated_at` and `superseded_by`); raw is never touched. |
| D5 | Registry location | **SQLite `feeds` table**, seeded once, editable afterwards. Removal = `active = 0`. |
| D6 | "Summary of added information" | **Structured per-run summary**: counts plus key and title of new items and versions, in `sync_runs.summary`, shown on the status page. Not an AI-written summary. |
| D7 | Poll configuration | **In SQLite**: global value in `settings`, per-feed override in `feeds.poll_interval_sec`. |
| D8 | Feeds discovered on the index page but not in the registry | **Warn only.** A person adds the row to `feeds`, and it is picked up on the next tick. No auto-registration, because the history strategy and kind can't be inferred. |

## 8. Acceptance Tests

```gherkin
Feature: BACEN RSS raw ingestion

  # ---------- Registry & settings ----------

  Scenario: First run seeds the registry and settings
    Given "raw_bc_rss.db" does not exist
    When the application starts
    Then the "feeds" table contains the 29 seed feeds, all active
    And the "settings" table contains the default values
    And a table "rss_<slug>" exists for every feed
    And every feed has backfill_status "pending"

  Scenario: Restart does not overwrite registry edits
    Given the feed "focus" was set to active 0
    And the feed "noticias" has poll_interval_sec 300
    When the application restarts
    Then "focus" is still inactive
    And "noticias" still has poll_interval_sec 300
    And no seed feed is re-inserted

  Scenario: A feed inserted into the registry is picked up without restart
    Given every existing feed has backfill_status "done"
    When a row for "novofeed" with table_name "rss_novofeed" is inserted into "feeds"
    And the next scheduler tick runs
    Then the table "rss_novofeed" is created
    And "novofeed" gets backfill_status "pending" and only "novofeed" is backfilled

  Scenario: Deactivated feed stops polling but keeps its data
    Given "rss_relatoriopoupanca" contains 5 rows
    When "relatoriopoupanca" is set to active 0
    And the next scheduler tick runs
    Then "relatoriopoupanca" is not requested
    And "rss_relatoriopoupanca" still contains 5 rows

  Scenario: Registry row with an unsafe table name is rejected
    When a row with table_name "rss_x; DROP TABLE feeds" is inserted into "feeds"
    And the next scheduler tick runs
    Then no table is created for it
    And a sync_runs row records the error "invalid_table_name"

  Scenario: Poll interval comes from settings with per-feed override
    Given settings.poll_interval_sec is 900
    And "noticias" has poll_interval_sec 300 and "focus" has none
    When 600 seconds pass after both were last polled
    Then "noticias" is polled and "focus" is not

  # ---------- Backfill ----------

  Scenario: Fresh database triggers a full backfill, newest to oldest
    Given "raw_bc_rss.db" does not exist
    When the application starts
    Then the backfill for "normativos" requests pages sorted by date descending, starting at startrow 0
    And each page is committed before the next is requested
    And when the source returns an empty page the feed's backfill_status becomes "done"

  Scenario: Backfill has no date floor
    Given the normativos search source holds items back to 1965
    When the "normativos" backfill completes
    Then the oldest stored item in "rss_normativos" is from 1965

  Scenario: Date-window backfill for PTAX walks back until exhausted
    Given the "cambio" feed has history_strategy "ptax_olinda"
    When the "cambio" backfill runs
    Then USD and EUR are requested in one-year windows from the current year backwards
    And rows are stored with source "backfill" and raw_format "json"
    And the USD backfill stops after two consecutive empty windows following 1984
    And the EUR backfill stops after two consecutive empty windows following 1999

  Scenario: Interrupted backfill resumes from its cursor
    Given the backfill for "normativos" stopped after committing the page at startrow 300
    When the application restarts
    Then the backfill for "normativos" resumes at startrow 300
    And no item already stored is inserted again

  Scenario: Failed backfill keeps its cursor
    Given the "noticias" backfill fails after retries at cursor {"page":4}
    Then "noticias" has backfill_status "failed" and last_error set
    And when the application restarts the backfill resumes at {"page":4}

  Scenario: Existing database with completed backfill does not backfill again
    Given every feed has backfill_status "done" or "unavailable"
    When the application starts
    Then no backfill requests are made
    And only incremental polling runs

  Scenario: Polling runs while backfill is in progress
    Given the "normativos" backfill is in progress
    When the poll interval for "normativos" elapses
    Then the "normativos" Atom feed is polled and new items are stored

  Scenario: Feed without a history source
    Given the feed "atascomef" has history_strategy "none"
    When the backfill phase runs
    Then "atascomef" is marked backfill_status "unavailable"
    And its current RSS window is stored with source "rss"

  # ---------- Incremental sync ----------

  Scenario: Poll stores only new items and writes a summary
    Given "rss_noticias" contains items 21330 to 21336
    And the "noticias" feed window contains items 21328 to 21337
    When the "noticias" feed is polled
    Then exactly one row is inserted, for item_key "21337", with source "rss" and version_status "current"
    And the row's raw column holds the verbatim <entry> XML
    And the sync_runs row records items_seen 10 and items_inserted 1
    And its summary lists item_key "21337" with title "Fórum Pix projeta avanços para 2027"

  Scenario: Same item from RSS and backfill is not duplicated
    Given backfill stored item_key "21337" from the JSON API
    When the Atom entry "sitefeeds_21337" is polled with an identical normalised payload
    Then no new row is inserted

  Scenario: Changed item creates a new version and deprecates the old one
    Given "rss_noticias" contains item_key "21337" with content hash "A" and version_status "current"
    When the polled entry for "21337" has different content (hash "B")
    Then a row (item_key "21337", content_hash "B") is inserted with version_status "current"
    And row "A" has version_status "deprecated", deprecated_at set and superseded_by "B"
    And row "A" raw and extracted columns are unchanged
    And exactly one row for "21337" is "current"
    And the run summary lists "21337" under new_versions

  Scenario: Cross-source mismatch on an unconfirmed strategy does not create a version
    Given the history strategy for "notasimprensa" is not yet confirmed hash-compatible
    And "rss_notasimprensa" has item_key "21343" stored with source "backfill"
    When the Atom entry for "21343" is polled with a different hash
    Then no version is created
    And the sync_runs row has warning "cross_source_mismatch: 21343"

  Scenario: Snapshot feed stores each day as a new item
    Given "rss_cambio" contains item_key "DOLAR_PTAX@2026-12-02T19:07:00Z"
    When the "cambio" feed is polled with entry "sitefeeds_INDICADOR_CAMBIO_DOLAR_PTAX" dated 2026-12-03 16:07:19 -03:00
    Then a new row with item_key "DOLAR_PTAX@2026-12-03T19:07:19Z" is inserted
    And the 2026-12-02 row stays "current"

  Scenario: Snapshot feed with shared entry ids keeps series apart
    When the "sml" feed is polled with three entries all identified "sitefeeds_SML"
    Then three rows are inserted with item_keys "BRL/ARS@2026-12-03", "BRL/UYU@2026-12-03" and "BRL/PYG@2026-12-03"

  Scenario: Overwritten spreadsheet becomes a new version
    Given "rss_indicadoresselecionados" has item_key "1568" dated 2026-11-25
    When the polled entry "sitefeeds_1568" is dated 2026-12-02
    Then a new version of "1568" is inserted and the 2026-11-25 version is deprecated

  Scenario: Gap detected on a feed with a history source
    Given the newest stored "normativos" item is 53050
    And the polled window contains items 53057 to 53066, none of them stored
    When the "normativos" feed is polled
    Then a reconcile run pages the history source until it reaches item 53050
    And items 53051 to 53056 are stored with source "reconcile"

  Scenario: Gap detected on a feed without a history source
    Given the polled "atascopom" window has no overlap with stored items
    When the "atascopom" feed is polled
    Then the 10 items are stored
    And the sync_runs row has warning "possible_gap"

  # ---------- Parsing quirks ----------

  Scenario: Feed with a BOM or an unknown encoding label is parsed
    Given a feed body that starts with a UTF-8 BOM, or declares encoding="pt-br"
    When the feed is parsed
    Then all entries are parsed as UTF-8 without error

  Scenario: Required ano parameter is preserved
    Given the registry URL for "normativos" is "/api/feed/app/normativos/normativos?ano=2021"
    When the feed is polled
    Then the request URL includes "ano=2021"

  # ---------- Failures ----------

  Scenario: Transient server error is retried
    Given the "focus" feed returns HTTP 500 twice and then 200
    When the "focus" feed is polled
    Then the client retries with backoff
    And the items are stored
    And the sync_runs status is "ok"

  Scenario: Persistent failure on one feed does not block others
    Given the "focus" feed returns HTTP 500 on every attempt
    When a sync tick runs
    Then "focus" sync_runs status is "error" and feed_state.last_error is set
    And all other feeds are polled normally

  Scenario: Malformed XML preserves the raw body
    Given the "ref" feed returns a body that is not valid XML
    When the "ref" feed is polled
    Then no items are inserted
    And the sync_runs row has status "error" and raw_error_body holds the response body

  Scenario: Requests respect the per-host rate limit
    Given settings.rate_limit_per_sec is 1
    When a backfill and a poll tick run concurrently
    Then no two outbound requests to the same host start less than 1 second apart

  # ---------- Discovery ----------

  Scenario: BCB publishes a feed not in the registry
    Given the index page lists a feed "/api/feed/sitebcb/sitefeeds/novorelatorio"
    And the registry does not contain it
    When the discovery check runs
    Then a sync_runs row of kind "discovery" has warning "unregistered_feed: novorelatorio"
    And no registry row or table is created automatically

  Scenario: A registered feed disappears from the index page
    Given the index page no longer lists "relatoriopoupanca"
    When the discovery check runs
    Then a warning "feed_missing_from_index: relatoriopoupanca" is recorded
    And the feed stays active and its stored data is untouched

  # ---------- Status page ----------

  Scenario: Status page shows per-feed progress and latest additions
    Given some feeds are backfilling and some are done
    When I open "/bko/feeds"
    Then I see each feed's name, category, active flag, current-row count, backfill status, last success time and last error
    And for each feed I can expand the summary of its latest run
    And the table refreshes every 10 seconds via HTMX without a full page reload
```

## 9. Feed registry (seed)

`kind`: P = publication, S = snapshot. Final v1 strategies after the spikes (§11): **20 of 29 feeds backfill**; 9 collect from now on.

| Category | Name | slug | kind | URL (path on `https://www.bcb.gov.br`) | History strategy (v1) |
|---|---|---|---|---|---|
| Cotações e indicadores | Câmbio | cambio | S | `/api/feed/sitebcb/sitefeeds/cambio` | ptax_olinda |
| Cotações e indicadores | Indicadores selecionados | indicadoresselecionados | S | `/api/feed/sitebcb/sitefeeds/indicadoresselecionados` | none (D2b) |
| Cotações e indicadores | Taxa SML | sml | S | `/api/feed/sitebcb/sitefeeds/sml` | sml_olinda |
| Normativos | Comunicados do Banco Central | atosecomunicados | P | `/api/feed/app/demaisnormativos/atosecomunicados?ano=2021` | normativos_search (type filter: Atos/Comunicados) |
| Normativos | Resoluções e Instruções Normativas | normativos | P | `/api/feed/app/normativos/normativos?ano=2021` | normativos_search (type filter: all other types) |
| Notícias e notas | Comunicados Copom | comunicadoscopom | P | `/api/feed/sitebcb/sitefeeds/comunicadoscopom` | servico_ano (list ends May 2024) |
| Notícias e notas | Nota à imprensa | notasimprensa | P | `/api/feed/sitebcb/sitefeeds/notasImprensa?ano=2021` | servico_list (latest 100 only) |
| Notícias e notas | Notas técnicas | notastecnicas | P | `/api/feed/sitebcb/sitefeeds/notastecnicas` | servico_ano |
| Notícias e notas | Notícias | noticias | P | `/api/feed/sitebcb/sitefeeds/noticias?ano=2024` | servico_list (latest 100 only) |
| Publicações | Atas do Comef | atascomef | P | `/api/feed/sitebcb/sitefeeds/atascomef` | servico_ano |
| Publicações | Atas do Copom | atascopom | P | `/api/feed/sitebcb/sitefeeds/atascopom` | servico_ano |
| Publicações | Atas e pautas do Copas | atascopat | P | `/api/feed/sitebcb/sitefeeds/atascopat` | servico_ano |
| Publicações | Blog do BC | blogdobc | P | `/api/feed/sitebcb/sitefeeds/blogdobc` | none |
| Publicações | Boletim Derop | boletimderop | P | `/api/feed/sitebcb/sitefeeds/boletimderop` | servico_ano |
| Publicações | Boletim regional | boletimregional | P | `/api/feed/sitebcb/sitefeeds/boletimregional` | servico_ano |
| Publicações | Diário eletrônico do PAS | diarioeletronico | P | `/api/feed/sitebcb/sitefeeds/diarioeletronico` | none |
| Publicações | Relatório de estabilidade financeira | ref | P | `/api/feed/sitebcb/sitefeeds/ref` | servico_ano |
| Publicações | NEF: Setor externo | historicosetorexterno | P | `/api/feed/sitebcb/sitefeeds/historicosetorexterno` | none |
| Publicações | NEF: Monetárias e crédito | historicomonetariascredito | P | `/api/feed/sitebcb/sitefeeds/historicomonetariascredito` | none |
| Publicações | NEF: Fiscais | historicofiscais | P | `/api/feed/sitebcb/sitefeeds/historicofiscais` | none |
| Publicações | NEF: Mercado aberto | historicomercadoaberto | P | `/api/feed/sitebcb/sitefeeds/historicomercadoaberto` | none |
| Publicações | Relatório de auditoria interna (RAINT) | raint | P | `/api/feed/sitebcb/sitefeeds/raint` | servico_ano |
| Publicações | Relatório de economia bancária | relatorioeconomiabancaria | P | `/api/feed/sitebcb/sitefeeds/relatorioeconomiabancaria` | servico_ano |
| Publicações | Relatório de investimento direto | relatorioid | P | `/api/feed/sitebcb/sitefeeds/relatorioid` | none |
| Publicações | Relatório de Política Monetária | ri | P | `/api/feed/sitebcb/sitefeeds/ri` | servico_ano |
| Publicações | Relatório Focus | focus | P | `/api/feed/sitebcb/sitefeeds/focus` | servico_ano |
| Publicações | Relatório de pesquisa em economia e finanças | relatorioeconofinancas | P | `/api/feed/sitebcb/sitefeeds/relatorioeconofinancas` | servico_ano |
| Publicações | Relatório de poupança | relatoriopoupanca | P | `/api/feed/sitebcb/sitefeeds/relatoriopoupanca` | none |
| Publicações | Resenha do Mercado Aberto | resenhamercadoaberto | P | `/api/feed/sitebcb/sitefeeds/resenhamercadoaberto` | servico_list (full, since 2003) |

## 10. Plan outline (detailed in `docs/plans/` once this spec is signed off)

1. **Scaffold**: `git init` (default branch `uat`), `go mod init`, `makefile` (templ generate → build), `.air.toml`, `cmd/web/main.go`, `features/common` layout, `features/shared` SQLite helper (WAL, migrations).
2. **Domain + ports**: `Feed`, `FeedKind`, `Item`, `ItemKey` rules (§5.3), `ContentHash` normalisation, `Version`, `BackfillState`, `RunSummary`. Output ports: `FeedFetcher`, `HistorySource` (paginated and date-window variants), `ItemRepository`, `RegistryRepository`, `SettingsRepository`, `StateRepository`, `RunLog`, `Clock`.
3. **Atom adapter**: HTTP client (per-host rate limiter, retry, UA), Atom parser with a `CharsetReader` for `pt-br`, verbatim `<entry>` capture. Tests run against fixtures saved from the real feeds.
4. **Store**: migrations, seed-if-empty, per-feed DDL from the registry with name validation, idempotent insert, transactional versioning with deprecation, state, run log and summaries.
5. **Service**: `PollFeed` (gap detection, summary), `BackfillFeed` (cursor loop), `Reconcile`, `DiscoverFeeds`, `SyncRegistry` (per-tick reload). Unit tests use fakes and mirror the Gherkin.
6. **History strategies**, in value order: `normativos_search`, `ptax_olinda`, `sml_olinda`, `servico_list`. Then the time-boxed spike for the remaining feeds, with results recorded in §9 and the registry.
7. **Sync**: scheduler (backfill workers + poll ticker + daily discovery) and graceful shutdown.
8. **Status page**: `/bko/feeds` templ view, an HTMX polling fragment, and an expandable run summary.
9. **Docs**: update `docs/architecture.md` and `CLAUDE.md`.

## 11. Implementation notes (2026-12-04)

### 11.1 Spike results
| # | Finding | Effect |
|---|---|---|
| F13 | The normativos search index (`ContentType:normativo`, 61,176 rows) holds **both** normativos feeds. The exact refinement filter `TipodoNormativoOWSCHCS:or("Comunicado","Comunicado Conjunto","Ato do Presidente","Ato de Diretor","Ato Normativo Conjunto")` returns 46,246 rows (`atosecomunicados`), and `not(or(...))` returns 14,930 (`normativos`): together all 61,176. `listItemId` = Atom id suffix. Oldest rows are from the 1960s. | One `normativos_search` source, filter per feed, 500 rows/page. |
| F14 | Atom `<updated>` is a **last-modified time**, not the document date the history APIs return. | Publication hashes use (title, body) only; snapshot hashes also include the timestamp (§11.2). |
| F15 | `cambio`: `*_PTAX` entries = PTAX **Fechamento** bulletin (same values, timestamp to the second). `DOLAR`/`EURO` = latest intraday bulletin, timestamp truncated to the hour. PTAX all-bulletin history: USD from Dec 1984, EUR from Dec 1998. | Fechamento keys = Atom keys (`DOLAR_PTAX@…`). Other bulletins: own keys `DOLAR_ABERTURA@<full ts>`, `DOLAR_INTERMEDIARIO@<full ts>`. One-year windows, USD then EUR. |
| F16 | SML entity sets page newest first with `$orderby=Data desc&$top&$skip`; `$count` is forbidden. Some days have `null` rates (partner-country holidays). | `sml_olinda`; null rate → row stored with empty body. |
| F17 | `/api/servico/sitebcb/<slug>/Anos` lists years; `<slug>?ano=YYYY` returns that year's items with `Id` = Atom id suffix. Works for 13 feeds. Titles differ from the Atom titles. `comunicadoscopom` lists stop in May 2024. | New strategy `servico_ano` (not hash-compatible). |
| F18 | Notícias and Notas à imprensa: the site itself only exposes the latest 100 (`?ano=` ignored). Resenha: full list (1,193 weekly PDFs since 2003) in one call, no `Id`. | `servico_list`. Older notícias/notas would need the site-wide search API (follow-up). Resenha key = PDF name (`W20261123-20261127`). |

### 11.2 Design adjustments
- **`feeds.key_rule`** column added (`numeric_suffix` | `series_timestamp` | `title_pair_date`), so a feed added via SQL declares how its items are keyed instead of the code dispatching on slugs.
- **Hash** (§5.2): publication = sha256(title, body); snapshot = sha256(title, published_at, body). See F14.
- **`HistorySource.HashCompatible(feed)`** is per feed. Compatible (verified against fixtures): `normativos_search`, `ptax_olinda`, `sml_olinda`, `servico_list` for noticias/resenha. Not compatible: `servico_ano`, `servico_list` for notasimprensa. For those, an item first stored by backfill and later seen in RSS with different content raises `cross_source_mismatch` on each poll it appears in (S18).
- **Restore**: if an item flips back to an earlier, deprecated content, that row becomes `current` again (the primary key forbids a duplicate). Only version columns change.
- **Gap detection** (S22/S23) runs only when the feed's backfill is `done`/`unavailable` and its table is non-empty; reconcile stops at the first item already stored before the poll and never touches the current Atom window.
- **Backfill runs**: one `sync_runs` row per committed page (bounded summaries, visible progress). Failed backfills retry once per process start, from their cursor.
- **Concurrency**: at most 4 backfills run at once; requests are rate-limited per host (`www.bcb.gov.br` and `olinda.bcb.gov.br` separately).
- `sync_runs.kind` adds `registry` (invalid registry rows, reported once per process); `sync_runs.status` adds `running`.

### 11.3 Follow-ups
- Older Notícias / Notas à imprensa via the site search API (`/api/search/sitebcb/buscaconteudo`).
- History for the 9 `none` feeds if BCB exposes a source.
- `comunicadoscopom` items between May 2024 and the start of RSS collection.
- Decide whether to silence repeated `cross_source_mismatch` warnings for non-compatible strategies.

### 11.4 First live run (2026-12-04)
Fresh database, 1 req/s per host, 4 concurrent backfills. All backfills settled in **~7.5 minutes**; the database is **243 MB** (~222k current rows). `sml` failed once on a null rate (2019-04-18, fixed: stored with empty body) and, after a restart, **resumed from its saved cursor** (`$skip=1000`) and finished (S11 confirmed live). Discovery reported no drift; no gaps detected.

| Feed | Strategy | Status | Items | from RSS | from backfill | Oldest |
|---|---|---|---:|---:|---:|---|
| cambio | ptax_olinda | done | 148,261 | 3 | 148,258 | 1984-11-29 |
| atosecomunicados | normativos_search | done | 46,246 | 10 | 46,236 | 1990-01-15 |
| normativos | normativos_search | done | 14,930 | 10 | 14,920 | 1965-04-09 |
| sml | sml_olinda | done | 9,163 | 2 | 9,161 | 2008-09-30 |
| focus | servico_ano | done | 1,352 | 10 | 1,342 | 2001-01-05 |
| resenhamercadoaberto | servico_list | done | 1,198 | 5 | 1,193 | 2003-01-24 |
| atascopom | servico_ano | done | 262 | 10 | 252 | 1998-05-22 |
| comunicadoscopom | servico_ano | done | 227 | 10 | 217 | 2000-04-19 |
| atascopat | servico_ano | done | 132 | 10 | 122 | 2018-01-30 |
| ri | servico_ano | done | 110 | 10 | 100 | 1999-06-30 |
| notasimprensa | servico_list | done | 100 | 10 | 90 | 2026-07-22 |
| noticias | servico_list | done | 100 | 10 | 90 | 2025-06-25 |
| indicadoresselecionados | none | unavailable | 100 | 100 | 0 | 2025-04-30 |
| boletimderop | servico_ano | done | 95 | 10 | 85 | 2017-10-30 |
| boletimregional | servico_ano | done | 65 | 10 | 55 | 2007-10-29 |
| notastecnicas | servico_ano | done | 60 | 10 | 50 | 2018-11-04 |
| atascomef | servico_ano | done | 57 | 10 | 47 | 2019-09-16 |
| ref | servico_ano | done | 49 | 10 | 39 | 2003-06-08 |
| relatorioeconomiabancaria | servico_ano | done | 24 | 10 | 14 | 1999-10-01 |
| relatorioeconofinancas | servico_ano | done | 14 | 10 | 4 | 2013-09-27 |
| raint | servico_ano | done | 11 | 10 | 1 | 2016-03-04 |
| blogdobc, diarioeletronico, 4× NEF, relatorioid, relatoriopoupanca | none | unavailable | 1–10 each | all | 0 | — |

For the non-hash-compatible strategies the RSS window was stored first, so backfill skipped those items with a `cross_source_mismatch` warning (56 page runs, once each); counts confirm there are no duplicates.
