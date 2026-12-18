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
  adapter/input/controller/ GET /bko/feeds, /bko/feeds/table, /bko/feeds/{slug}/runs/latest
  adapter/input/view/      status page templ views
```

### `bacen_fulltext`: full text of atos, comunicados and normativos

Spec: `docs/specs/bacen_fulltext.md`. Idea for the layers after it: `docs/ideas/bacen_refined_layer.md`.

```
features/bacen_fulltext/
  domain/                   endpoint by type, DocRef from a feed row, content hash, PDF choice,
                            queue tiers, retry backoff, change-feed walk, settings, run summary
  port/input/               FullText (Bootstrap, RunBatch, CheckChanges, Settings), Status (Snapshot)
  port/output/              repositories, Queue, ContentFetcher, PDFFetcher, ChangeFeed, Getter, Clock
  service/                  batch (fetch → id check → versioned save → PDF), change check, snapshot
  store/                    SQLite store + migrations; ft_<slug> and ft_<slug>_files per source
  sync/                     scheduler (tick from ft_settings; bootstrap until ready, change check, batch)
  adapter/output/content/   /api/conteudo/app/normativos/{exibeoutrasnormas|exibenormativo}
  adapter/output/pdf/       normativos.bcb.gov.br attachments
  adapter/output/changefeed/ search API sorted by LastModifiedTime
  adapter/output/testdata/  captured responses (scripts/capture_fulltext_fixtures.sh), no personal data
  adapter/input/controller/ GET /bko/fulltext, /bko/fulltext/table
  adapter/input/view/       status page templ views
```

Coupling with `bacen_rss` (no Go imports between the slices):
- It **reads** `rss_atosecomunicados` and `rss_normativos` through SQL only, via the read-only pool. The contract is 7 columns: `item_key`, `content_hash`, `raw_format`, `raw`, `link`, `published_at`, `version_status`. It is checked at bootstrap, and it never writes `rss_*`.
- It uses the **same `bcbhttp.Client` instance**, passed in by `cmd/web` as `output.Getter`, so the per-host rate limit is shared.
- The change feed duplicates `bacen_rss`'s two search refinement filters. `cmd/web/fulltext_test.go` asserts they stay identical.

### `bacen_cadastro`: registry of BCB-supervised institutions

Spec: `docs/specs/bacen_cadastro.md`. Plan and spike results: `docs/plans/bacen_cadastro.md`. The Crédito do Trabalhador
source (MTE, gov.br) is a source of this slice: `docs/specs/cadastro_credito_trabalhador.md`.

```
features/bacen_cadastro/
  domain/                   sources, settings, periods (quarters, Unicad month from the listing),
                            CNPJ raiz, header aliases, row decoding + canonical hash, what is due, backoff, run summary
  parse/                    pure: Unicad ZIP → sedes / conglomerados rows (.xls via sergrom/xls-reader,
                            .xlsx via excelize); Parser implements output.Parser; sweep test over a full download
  port/input/               Cadastro (Bootstrap, Settings, Tick, Check, RunBatch), Status (Snapshot, Lookup)
  port/output/              repositories, StatusReader, UnicadLister, Downloader, IFDataFetcher,
                            SnapshotFetcher, Parser, Getter, Clock
  service/                  check (due items into an in-memory queue), batch (fetch → parse → versioned save), status
  store/                    SQLite store; migrations 001_init (cad_* tables), 002_views (cad_instituicao, cad_nome_historico),
                            003_credito_trabalhador (cad_html_pages, cad_presence_log, cad_eventos, …)
  sync/                     scheduler (tick from cad_settings; bootstrap until ready, then one service tick)
  adapter/output/unicad/    www.bcb.gov.br folder listings (byListGuid) and ZIP downloads
  adapter/output/olinda/    IF.data IfDataCadastro quarters, BaaS and verified-domain snapshots
  adapter/output/govbr/     the Crédito do Trabalhador page on www.gov.br
  adapter/output/wayback/   Wayback Machine CDX listing and captures (one-off history seed)
  adapter/output/testdata/  captured responses (scripts/capture_cadastro_fixtures.sh)
  parse/testdata/           10 Unicad ZIPs and 3 Crédito do Trabalhador pages, e-mail local parts masked
  adapter/input/controller/ GET /bko/cadastro, /bko/cadastro/table, /bko/cadastro/lookup?cnpj=
  adapter/input/view/       page templ views
```

It imports nothing from other slices, writes only `cad_*` tables and uses the same `bcbhttp.Client` instance as the other features.

### `bacen_dou`: BCB corporate decisions from the DOU Seção 3 (since 2020)

Spec: `docs/specs/bacen_dou.md`. Plan: `docs/plans/bacen_dou.md`. Spike: `docs/ideas/dou_secao3.md`.

```
features/bacen_dou/
  domain/                   settings, calendar (months, business days, year-split search ranges), decision parser
                            (DEORF block, headings/órgão, cut blocks + continuation), subject types and capital amounts,
                            month queue, run summary; sweep test over page texts (BACEN_DOU_TEXTS)
  port/input/               Dou (Bootstrap, Settings, Tick), Status (Snapshot, Lookup)
  port/output/              Portal, TextExtractor, repositories, ErrBlocked
  service/                  tick: re-parse → backfill (search next month, fetch due pages) → daily check
  store/                    migration 001_init (dou_* tables, views dou_decisoes_current, dou_eventos)
  sync/                     scheduler (bootstrap until ready, no overlap)
  adapter/output/portal/    pesquisa.in.gov.br: session, Seção 3 search + paging, page PDF, firewall detection
  adapter/output/pdftext/   PDF text with PDFium compiled to WASM (go-pdfium + wazero, pure Go; +11 MB binary)
  adapter/input/            GET /bko/dou, /bko/dou/table, /bko/dou/lookup?cnpj=
  testdata/                 2 page PDFs + their text, a cut page, portal pages (client IP replaced)
```

It imports nothing from other slices, writes only `dou_*` tables, reads the `cad_instituicao` view to flag unknown
CNPJs, and sends its requests through the shared `bcbhttp.Client` (`Do`, one request, no retries) with its own gap
between requests (`gap_seconds`, default 3 s).

### `bacen_refined`: rule-based events for atos and comunicados (first slice)

Spec: `docs/specs/bacen_refined.md`. Plan: `docs/plans/bacen_refined.md`. Idea: `docs/ideas/bacen_refined_layer.md`.

```
features/bacen_refined/
  domain/                   PlainText, Fold (folded text with offsets back to the plain text, de-hyphenation),
                            CNPJ/CGC and process finders, registry name matcher, lexicon (RulesVersion), Classifier
  port/input/               Classifier (Run), Status (Snapshot, Samples, Lookup)
  port/output/              Repo, StatusReader, Clock
  service/                  incremental run by content hash and rules version, status read model
  store/                    migration 001_init (ref_* tables, view ref_eventos)
  sync/                     scheduler (every 5 min; waits for the source views)
  adapter/input/            GET /bko/refined (?evento=, ?doc=)
```

It reads only `ft_documentos`, `cad_instituicao`, `cad_nome_historico` and `dou_eventos`, writes only `ref_*`
(`cmd/web/refined_test.go` checks it), and keeps its tables in `raw_bc_rss.db` (decision R-D1 in the spec: a separate file would need `ATTACH` on every connection).

### `bacen_app`: the end-user frontend at `/app`

Spec: `docs/specs/bacen_app.md`. Plan: `docs/plans/bacen_app.md`. Wireframes and decisions: `docs/ideas/app_frontend.md`.

```
features/bacen_app/
  domain/                   text folding and HTML → text, CNPJ finder, registry name matcher (≥ 3 tokens), search
                            query parser (CNPJ, "<tipo> <número>", FTS5), custom feed rules + validation + reasons,
                            feed items and day grouping (Brasília), DOU decisions (grouping, labels, R$), display names
  port/input/               Pages (Home, Feed, CustomFeed, Document, Normas, Institutions, Institution, Search),
                            FeedAdmin, Indexer; the read models the views render
  port/output/              IndexRepo, Reader, FeedRepo, Clock
  service/                  indexer (incremental by content hash, rebuild on IndexVersion), cached registry (5 min),
                            page read models, custom feed evaluation (shared by /app and the back-office preview)
  store/                    migration 001_init (app_docs, app_search FTS5, app_mentions, app_index_state,
                            app_custom_feeds + rules); reads over the raw views
  sync/                     indexer scheduler (every 5 min; waits for the raw views at first start)
  adapter/input/controller/ GET /app, /app/busca, /app/feed, /app/feed/{slug}, /app/documentos/{feed}/{id},
                            /app/normas, /app/instituicoes, /app/instituicoes/{raiz};
                            /bko/feeds-personalizados (list, novo, {slug}, salvar, previa, instituicoes, chip)
  adapter/input/view/       pages, components and back-office templ views; sign-in, alerts and accounts views
  adapter/output/mailer/    SMTP relay for alert e-mail (off without SMTP_HOST)
```

Phase 4 (`docs/specs/bacen_app_alertas.md`) adds accounts, sessions and alerts to the same slice: accounts are
created at `/bko/contas` with a one-time link; `/app/entrar`, `/app/sair`, `/app/definir-senha` and `/app/alertas…`
need a session (cookie `bacen_sessao`, CSRF token on every signed POST); public pages stay public. Alerts reuse the
custom-feed rules and evaluation; the alert job runs after every index run.

Teams (`docs/specs/bacen_app_equipes.md`, delivered in four PRs): a team is created at `/bko/equipes` with members
(one team per account, roles `admin` | `membro`); members see it at `/app/equipe`, where admins remove members and change
roles and anyone can leave (the last admin can't). `/app` actions go to `app_team_audit`. Read and e-mail state of a
notification lives per account in `app_alert_deliveries`, so team alerts share hits but not read state.

Team alerts (PR 2): an alert with `team_id` set belongs to the team, and `account_id` is its creator. Every alert read
in the store takes an `output.Scope` (account, active team, joined at) and goes through two SQL fragments in
`store/alerts.go`: `visibleAlert` (personal alerts, plus the team's while the team is active) and `visibleHit` (a team
alert's hits from when the member joined, all of them for the creator). Any member edits a team alert; only its creator
or a team admin deletes it (403 otherwise, 404 outside the team). E-mail for a team alert is a per-member opt-in in
`app_alert_email_optin`. The job evaluates each team alert once, from `max(created_at, team active_since) − 1 day`, and
queues one message per opted-in member; digests run per recipient with that recipient's scope. Leaving a team deletes
the account's opt-ins and delivery rows for the team's alerts.

Team feeds (PR 3): every `output.FeedRepo` call takes a team id, and 0 means the global feeds only, so global pages,
the `/bko` editor and suggestions never see a team's feeds. Members edit their team's feeds at `/app/equipe/feeds`
(an `/app` page sharing the rule fields with the alert editor; any member saves a version, only the current
version's creator or an admin hides one) and read them at `/app/feed/equipe/<slug>` (404 for non-members, sign-in for
visitors). The Feed menu lists them under "Equipe <nome>"; "Seguir" on one makes a team alert. The `/app` editors'
institution picker routes are under `/app/alertas/`, never `/bko`.

Tags (PR 4): an alert has up to 5 tags in `app_alert_tags` (`tag` as typed, `tag_key` its Unicode lower case from
`domain.TagKey`, since `COLLATE NOCASE` only folds ASCII). Anyone who can edit an alert edits its tags, so a team
alert's tags are shared. `/app/alertas?tag=` filters the alert lists and the notifications through the same visibility
fragments; the chip row and the editor's `<datalist>` suggestions come from `TagsInUse`, scoped the same way. Tags never
go into e-mails or audit rows.

`/bko` access (`docs/specs/bko_acesso.md`): operators are `/app` accounts with `app_accounts.bko = 1` (migration 003,
plus the audit table `app_bko_audit`). The session cookie has `Path=/`, so one sign-in covers `/app` and `/bko`.

It imports nothing from other slices. It reads only the views listed in its spec §3 (`ft_documentos`,
`rss_publicacoes`, `cad_*` views including `cad_baas_current`, `dou_eventos`, `ref_eventos`) and writes only `app_*` tables;
`cmd/web/app_frontend_test.go` (A24) greps the slice's SQL to keep it that way. Each raw feature owns its view:
`bacen_rss` rebuilds `rss_publicacoes` at migrate and registry sync, `bacen_fulltext` rebuilds `ft_documentos` at
bootstrap, `bacen_cadastro` (migration 004) and `bacen_dou` (migration 002) define theirs in migrations.

`features/common` holds the base layout (`view/layout.templ`), the `/app` shell (`view/applayout.templ`, styles in
`static/css/app.css`) and the shared sidebar (`view/nav.go`, `Nav(section)`) and the embedded static assets served at `/static/` (Tailwind CSS from `docs/base_template`, Font Awesome, HTMX 2). `features/shared/sqlite` opens databases (WAL, single writer + read-only pool) and runs namespaced migrations.

### `bko_painel`: the back-office dashboard at `/bko`

Spec: `docs/specs/bko_painel.md`. Plan: `docs/plans/bko_painel.md`.

```
features/bko_painel/
  domain/                   Report (facts per card), states in check order (indisponivel, pausado, erro, atrasado,
                            em_carga, em_dia), worst line, summary line
  port/input/               Dashboard
  port/output/              Source (one per card), Clock
  service/                  reads every source in parallel with a 3 s timeout each; a failing source is indisponivel
  adapter/input/            GET /bko, /bko/ (page), /bko/painel (cards fragment, polled every 30 s; "Atualizar"
                            button locks for 2 min in the page)
```

It imports no other slice and has no tables. `cmd/web/painel.go` builds one `Source` per card from each feature's
status port (`bacen_rss` `ListStatus`, `bacen_fulltext`/`bacen_cadastro`/`bacen_dou` `Snapshot`, `bacen_refined`
`Health`, `bacen_app` `IndexHealth`) and holds the tolerances of spec §3.2. `/` redirects to `/app` (`cmd/web/routes.go`).

## Composition Root

`cmd/web/main.go` is the only place where things are wired together:

1. Open the SQLite databases
2. Instantiate repositories (`store`) and services
3. Start background workers and schedulers
4. Call each feature's `RegisterRoutes()` on an `http.ServeMux`
5. Put the mux behind the `/bko` guard (`cmd/web/bko.go`, `docs/specs/bko_acesso.md`): every path under `/bko` needs
   a signed-in operator, and every `/bko` POST needs the session's CSRF token (form field `csrf` or header
   `X-CSRF-Token`). Successful POSTs are written to the audit log. The guard puts the operator in the request context
   (`common/view.OperatorFrom`), which the `/bko` layout uses for the top bar, `hx-headers` and `CSRFField()`.
   Features don't import `bacen_app` for this. `app.handler` is what the server serves; `app.mux` is the bare routes,
   used by feature tests. Every new `/bko` form must include `@common.CSRFField()`.

`main` also has a subcommand, `web_app bko-operador --email … --name …`, that creates or promotes an account
to operator and prints a one-time password link. It is how the first operator is made.

## Databases

| File | Purpose |
|---|---|
| `raw_bc_rss.db` (path from `BACEN_RAW_DB`, default `./raw_bc_rss.db`) | Raw items from all BACEN feeds, the raw full text of atos/comunicados/normativos and the institution registry, stored before any transformation |

Tables in `raw_bc_rss.db`: `settings` (runtime knobs), `feeds` (registry, seeded once, then edited in SQL), `feed_state` (backfill status/cursor, last poll), `sync_runs` (one row per poll / backfill page / reconcile / discovery, with a JSON summary), `schema_migrations`, and one `rss_<slug>` table per feed (append-only versions: `version_status` `current`/`deprecated`).

`bacen_fulltext` adds (migration namespace `bacen_fulltext`):
- `ft_sources`: feeds that get full text.
- `ft_settings`: batch size, tick, priority departments, change-check cadence, retry cap.
- `ft_state`: work state per document: `done`, `pdf_only`, `changed`, `not_found`, `id_mismatch` or `error`, plus the retry schedule.
- `ft_runs`: one row per batch or change check, with a JSON summary.
- `ft_change_state`: the head of the last modification-ordered listing.
- Per source, `ft_<slug>`: the `conteudo[0]` JSON, append-only versions.
- Per source, `ft_<slug>_files`: the latest consolidated PDF for documents without text.

`bacen_cadastro` adds (migration namespace `bacen_cadastro`):
- `cad_sources`, `cad_settings`, `cad_state` (per source and period: `done`, `empty`, `parse_error`, `error`, retry schedule), `cad_runs`.
- `cad_unicad_files`: every Unicad ZIP, with its bytes, append-only versions.
- `cad_unicad_sedes` and `cad_unicad_conglomerados`: the parsed rows of each stored file.
- `cad_ifdata_cadastro`: IF.data cadastro rows per quarter, append-only versions, with `removed_at`.
- `cad_snapshot_rows`: BaaS, verified-domain and Crédito do Trabalhador rows with first/last seen and `removed_at`.
- `cad_html_pages`: each distinct Crédito do Trabalhador page (live or Wayback capture), kept for re-parsing.
- `cad_presence_log`: append-only appeared / disappeared / reappeared / date_changed per CNPJ raiz.
- Views `cad_instituicao` (one row per CNPJ raiz, with `credito_trabalhador` and `credito_trabalhador_desde`),
  `cad_nome_historico` (names over time), `cad_eventos` (structured events for `bacen_refined`),
  `cad_credito_trabalhador_current`, plus `*_current` helpers.

`bacen_dou` adds (migration namespace `bacen_dou`):
- `dou_settings`, `dou_runs`, `dou_months` (per month: pending/partial/done, backoff), `dou_candidates` (pages found by
  the searches, with retry state).
- `dou_pages`: every fetched Seção 3 page (PDF bytes and text), append-only versions, `relevant` when it holds a BCB
  decision block.
- `dou_decisoes` and `dou_decisao_tipos`: the parsed decisions of each page version and their subject types (capital
  amounts in cents).
- Views `dou_decisoes_current` and `dou_eventos` (one row per decision and type, with `page_id`/`ordem` and the
  portal page link): the contract read by `bacen_app` and `bacen_refined`.

`bacen_refined` adds (migration namespace `bacen_refined`):
- `ref_state`, `ref_documents` (one row per classified ato/comunicado, tema, rules version), `ref_labels` (evento,
  stage, polarity, confidence, source, span), `ref_mentions` (CNPJ raiz, how, source), `ref_processos`,
  `ref_review_queue`.
- View `ref_eventos`: one row per document × evento × institution, plus the DOU decisions mapped to the same codes.

`bacen_app` adds (migration namespace `bacen_app`):
- `app_docs`: one row per indexed document or RSS item (kind, type, number, plain ementa, date, Brasília day, links).
- `app_search`: FTS5 over título, ementa and full text (`unicode61 remove_diacritics 2`), rowid shared with `app_docs`.
- `app_mentions`: document → CNPJ raiz, found by CNPJ or by name.
- `app_index_state`: index version, last run, counts.
- `app_custom_feeds` and `app_custom_feed_rules`: custom feeds, append-only versions, one current per slug.
- Migration 002: `app_accounts`, `app_account_tokens` (one-time links, SHA-256), `app_sessions`, `app_alerts`
  (rules as JSON), `app_alert_hits` (notifications, unique per alert and item), `app_email_outbox`.
- Migration 005: `app_teams` (with `active_since`, set on creation and reactivation), `app_team_members` (primary key
  on the account), `app_team_audit`, and `app_alert_deliveries` (per-account `read_at`/`emailed_at`, moved out of
  `app_alert_hits`; no row = unread).
- Migration 006: `app_alerts.team_id` (null = personal) and `app_alert_email_optin (alert_id, account_id)`.
- Migration 007: rebuilds `app_custom_feeds` and `app_custom_feed_rules` (SQLite can't drop the table-level
  `UNIQUE (slug, version)`) with `team_id` and `created_by`; versions and the current version are unique per
  `(COALESCE(team_id, 0), slug)`.
- Migration 008: `app_alert_tags (alert_id, tag, tag_key)`, unique on `(alert_id, tag_key)`.

Read-only views the raw features expose for it: `rss_publicacoes` (`bacen_rss`), `ft_documentos` (`bacen_fulltext`,
with `pdf_url`), `cad_baas_current` (`bacen_cadastro`).

## Background Jobs

- **BACEN RSS Sync** (`bacen_rss_sync`, `features/bacen_rss/sync`): every 30 s it reloads the registry and settings, starts backfills for feeds that are `pending`/`in_progress` (and `failed` ones once per start, from their cursor), polls feeds whose interval elapsed, and checks BCB's index page for new/removed feeds daily. History comes from per-feed strategies (`normativos_search`, `ptax_olinda`, `sml_olinda`, `servico_list`, `servico_ano`, or `none`).

- **BACEN Full Text** (`features/bacen_fulltext/sync`), every `tick_sec` (default 30 s):
  - Bootstrap, retried until the `rss_*` tables exist.
  - The change check, hourly per source: it walks the search API sorted by modification down to the previous head and flags stored documents as `changed`.
  - One batch of up to `batch_size` documents, in this order: changed, priority departments, normativos, the rest; newest first within each.

- **BACEN Cadastro** (`features/bacen_cadastro/sync`), every `tick_seconds` (default 60 s):
  - Bootstrap (seed sources and settings, close runs a previous process left running).
  - A check at the first tick of every process start, then every `check_minutes` (default once a day): list the 5 Unicad folders, work out the due IF.data quarters, queue both snapshots. The queue lives in memory.
  - One batch of up to `batch_size` (default 200) queued items: snapshots first, then newest period first.

- **BACEN DOU** (`features/bacen_dou/sync`), every `tick_seconds` (default 60 s):
  - Bootstrap (seed settings, close runs a previous process left running).
  - Re-parse stored pages when `parser_version` rises (no network).
  - Backfill from `from_month` (default 2020-01), oldest month first: two searches per month (strict and loose terms),
    then up to `batch_pages` (default 100) page downloads per tick; a cut block brings the next page.
  - Once every month is done: a daily check of the last `check_days` business days every `check_hours` (default 12).
  - A firewall answer from the portal stops the tick; failed searches and pages back off up to `retry_max_hours`.

- **BACEN App indexer** (`features/bacen_app/sync`), every 5 min: indexes new or changed documents (content hash) in
  batches of 500, drops documents no longer current, rebuilds both indexes when `IndexVersion` rises. The first build
  of the live DB (65k documents) takes ~30 s. After each run it runs the alert job: new matches of every active alert
  become notifications, immediate e-mails and due daily/weekly digests go to the outbox, and pending messages are sent
  when an SMTP relay is configured (three attempts).

- **BACEN Refined** (`features/bacen_refined/sync`), every 5 min: classifies new or changed atos/comunicados, and
  everything again when `RulesVersion` rises (~18 s for the live corpus).

## Data Flow

```
BACEN RSS feeds
   → adapter/output (fetch + parse)
   → sync (scheduler: backfill or incremental)
   → store → raw_bc_rss.db (rss_*)
   → bacen_fulltext (full text by type + PDFs, change feed) → raw_bc_rss.db (ft_*)
   → bacen_cadastro (Unicad files, IF.data quarters, Olinda snapshots, MTE Crédito do Trabalhador page) → raw_bc_rss.db (cad_*)
   → bacen_dou (DOU Seção 3 search portal → page PDFs → BCB decisions) → raw_bc_rss.db (dou_*)
   → bacen_app (search and mention indexes, custom feeds) → raw_bc_rss.db (app_*) → /app pages
   → bacen_refined (rule-based events and institutions) → raw_bc_rss.db (ref_*)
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
- `github.com/sergrom/xls-reader`: legacy `.xls` (BIFF8) reader for the 2007–2019 Unicad files (chosen by a spike over 655 files)
- `github.com/xuri/excelize/v2`: `.xlsx` reader for the 2020+ Unicad files
- `github.com/klippa-app/go-pdfium` (WebAssembly mode, `github.com/tetratelabs/wazero`): PDF text of DOU pages, pure Go
- `golang.org/x/net/html`: HTML parsing (Crédito do Trabalhador page)
- HTMX 2.0.4 (vendored in `features/common/static/js`)
