# Plan: BACEN Full Text (raw layer)

> Spec: `docs/specs/bacen_fulltext.md` (questions answered 2026-12-04) · Checklist: `docs/tasks/bacen_fulltext.md`
> Branch: `feat/bacen-fulltext` from `uat` · Slice: `features/bacen_fulltext/`

## 0. Scenario index

Every task lists the scenarios it must make pass. IDs follow `## 9. Acceptance Tests` of the spec.

| ID | Scenario | ID | Scenario |
|---|---|---|---|
| S01 | Schema and seed on first start | S18 | PDF selection rule |
| S02 | Feature can be disabled | S19 | Documents with text do not download PDFs |
| S03 | New feed rows become pending | S20 | Non-PDF response is rejected |
| S04 | Priority order | S21 | A changed normativo is re-fetched |
| S05 | Batch size | S22 | Unchanged documents are never re-fetched |
| S06 | Resume after restart | S22a | Stop rule needs the 3 highest-ranked unseen previous keys (+ S22a') |
| S07 | Endpoint chosen by type | S22b | First change check only records the head |
| S08 | Number normalisation | S22c | Changed keys unknown to the feed table are ignored |
| S09 | Atom-only rows | S22d | Page limit |
| S10 | Fallback to the other endpoint | S22e | Change check cadence |
| S11 | Id mismatch is rejected | S23 | Failed documents back off without blocking |
| S12 | Not found on both endpoints | S24 | Shared rate limit with bacen_rss |
| S13 | Store the document verbatim | S25 | PDF host has its own limiter |
| S14 | Unchanged re-fetch adds nothing | S26 | bacen_rss tables are never written |
| S15 | Amended normativo creates a new version | S27 | Run log |
| S16 | Feed row version triggers a re-fetch | S28 | Status page |
| S17 | Document without text gets its latest consolidated PDF | | |

## 1. Target layout

```
features/
  common/view/nav.go                  # NEW: app-wide nav list (moved out of bacen_rss), Nav(active)
  bacen_fulltext/
    domain/
      source.go                       # Source (ft_sources row), ValidateTableName (^ft_[a-z0-9_]+$)
      doc.go                          # DocRef{Feed, ItemKey, Tipo, Numero, Dept, PublishedAt}, Status
      endpoint.go                     # type → endpoint map, Other(endpoint)
      numero.go                       # NumeroOWSNMBR → p2; Atom link → (tipo, numero)
      content.go                      # Content (conteudo[0]), canonical JSON hash, HasText(min chars)
      pdf.go                          # ParseDocumentos, SelectPDF (highest vN; L > O > P), IsPDF
      tier.go                         # Tier(doc, settings): 0 changed, 1 priority dept, 2 normativos, 3 rest
      changefeed.go                   # Walk(prevHead, pageKeys…) → changed keys, stop/continue, new head
      backoff.go                      # NextAttempt(attempts, now, retryMaxHours)
      settings.go                     # Settings defaults + parse (ft_settings)
      summary.go                      # RunSummary (counts per status, errors, warnings)
    port/input/input.go               # FullText: RunBatch, CheckChanges; Status: Progress
    port/output/output.go             # Getter, Clock, SourceRepo, SettingsRepo, Queue, DocRepo,
                                      #   FileRepo, ChangeStateRepo, RunLog, ProgressReader,
                                      #   ContentFetcher, PDFFetcher, ChangeFeed
    store/
      migrations/001_init.sql         # ft_sources (seeded), ft_settings, ft_state, ft_runs, ft_change_state
      tables.go                       # per-source DDL: ft_<slug>, ft_<slug>_files (+ partial unique index)
      queue.go                        # pending query (LEFT JOIN rss_* ↔ ft_state), tiering, limit
      docs.go                         # versioned insert of document (+ state) in one tx
      files.go                        # versioned insert of PDF bytes
      state.go, runs.go, change.go, progress.go, settings.go, sources.go
    adapter/output/
      content/content.go              # exibeoutrasnormas / exibenormativo client → Content
      pdf/pdf.go                      # normativos.bcb.gov.br attachment fetcher
      changefeed/changefeed.go        # buscanormativos sorted by LastModifiedTime desc, per-source filter
      testdata/                       # captured JSON (each type, both endpoints, empty), 2 PDFs, change-feed page
    service/
      service.go                      # deps, finish(run)
      batch.go                        # RunBatch: select → fetch → store → state
      fetch.go                        # one document: endpoint + fallback, id check, PDF branch
      changes.go                      # CheckChanges: walk, mark changed, store head
      status.go                       # Progress (counts per source/status, ETA)
    sync/scheduler.go                 # tick: enabled? → change check if due → one batch
    adapter/input/
      controller/routes.go            # GET /bko/fulltext, GET /bko/fulltext/table
      view/fulltext.templ, model.go   # progress table (hx-get every 10 s), latest runs
cmd/web/app.go                        # wire: same *bcbhttp.Client, fulltext store/service/scheduler, routes
scripts/capture_fulltext_fixtures.sh  # re-runnable fixture capture (1 req/s)
```

Boundary rules (from `docs/architecture.md`):
- `bacen_fulltext` imports nothing from `bacen_rss`. The HTTP client is passed in `cmd/web` as the `output.Getter`
  interface (`Get(ctx, url, accept) ([]byte, int, error)`), the same instance `bacen_rss` uses (S24).
- The `rss_*` tables are read through SQL only. Their columns are the contract listed in spec §5. The fulltext store
  runs on the **reader pool** for those queries, and its writer only touches `ft_*` tables (S26).
- The change-feed adapter has its own copy of the two refinement filters (`atosecomunicados`, `normativos`). This
  duplicates one line of `bacen_rss`, deliberately, to keep the slices independent. A test asserts both copies
  produce the same filter strings.

## 2. Phases and tasks

Sizes: S ≤ ½ day, M ≈ 1 day.

### Phase A: Foundations

**A1. Branch & fixtures** (S)
- `git checkout uat && git checkout -b feat/bacen-fulltext`. If `feat/bacen-rss-sync` is not merged into `uat` yet,
  branch from it instead and note that in the PR.
- `scripts/capture_fulltext_fixtures.sh` captures:
  - one document per type from its endpoint (11 normativo types, 5 ato types, Decisão Conjunta);
  - the empty `conteudo` returned by the wrong endpoint;
  - one Atom-only row's document;
  - Carta Circular 2038 (no text) with its `v2_L` PDF;
  - one 2-page change-feed response per source.
- *Verify:* fixtures load in a smoke test, and every type in spec F2 is covered.

**A2. Shared nav** (S) → `features/common/view/nav.go`
- Move the nav list out of `bacen_rss/adapter/input/view/feeds.templ` into `common.Nav(active string) []NavItem`,
  with entries Feeds (`/bko/feeds`) and Full text (`/bko/fulltext`). Update `bacen_rss` to call it.
- *Verify:* the existing `bacen_rss` controller tests still pass; `/bko/feeds` renders both nav entries.

> **Checkpoint A:** fixtures in place, nav shared, `go test ./...` green.

### Phase B: Domain (pure, table-driven tests)

**B1. Sources & settings** (S): `Source`, `ValidateTableName`, `Settings` defaults (enabled 1, batch 50, tick 30 s,
min_text_chars 40, priority depts, change_check_minutes 60, change_page_size 50, change_max_pages 20,
refresh_days 0, retry_max_hours 168), parsing with fallback to defaults. → S01, S02, S05, S22e
**B2. Endpoint & number** (S): type → endpoint map (spec F2), `Other()`, `IsKnownType`; `NumeroFromOWS("46335.0000000000")`
→ `"46335"`; `FromAtomLink(url)` → (`"Resolução BCB"`, `"613"`), including URL-encoded and `//` paths. → S07, S08, S09, S10
**B3. Content & hash** (S): decode `conteudo`, `Content.ID()`, `HasText(min)` (strip HTML, unescape, trim),
`Hash()` = sha256 of canonical JSON (sorted keys, no whitespace), with fixture tests for stability. → S11, S13, S14, S15
**B4. PDF rules** (S): `ParseDocumentos` (`name;id#;…`), `SelectPDF` (highest vN, then L > O > P), `IsPDF(bytes)`
(`%PDF-` prefix). → S17, S18, S19, S20
**B5. Tiering & backoff** (S): `Tier()` per spec §4.1 (0 changed/new feed version, 1 priority dept, 2 normativos,
3 rest); `NextAttempt(attempts)` = `min(2^attempts h, retry_max_hours)`. → S04, S16, S23
**B6. Change-feed walk** (M): a pure state machine. Input: the previous head plus pages of keys, fed one page at a time.
Output: changed keys, a `Stop | NeedMore` decision, and the new head. Rules: the 3 highest-ranked unseen keys of the
previous head, an empty previous head (first check: no changes), the page limit, and keys repeated across pages.
Property test (5,000 random cases, k keys moved to the top): the walk never reports an unmodified key, and it misses
modified keys only when the listing is indistinguishable from an unmodified one. → S21, S22a, S22a', S22b, S22d
**B7. Run summary** (S): counts per status, per-document errors, warnings (`unknown_type:<t>`,
`change_check_page_limit`), JSON. → S10, S22d, S27

> **Checkpoint B:** domain at ≥ 90 % coverage, no I/O.

### Phase C: Store

**C1. Migrations & seed** (S): `001_init.sql` in namespace `bacen_fulltext`; seed `ft_sources` (2 rows) and
`ft_settings` only if empty; create the per-source tables from `ft_sources` with name validation. → S01
**C2. Queue query** (M): pending = current feed rows ⟕ `ft_state` where there is no state, a hash differs, or the
status is `changed`, excluding rows whose `next_attempt_at` is in the future. Extract `dept`, `tipo`, `numero` with
`json_extract` for JSON rows; Atom rows are parsed in Go (B2). Order by tier, then `published_at DESC`; `LIMIT batch_size`.
Add an index on `ft_state(feed_slug, status, next_attempt_at)`. Test on a seeded DB with 1k rows: correct set and order,
query < 200 ms on a copy of the real DB (61k rows). → S03, S04, S05, S06, S16, S23
**C3. Document & file repos** (M): `SaveDocument(src, ref, content, run)` in one tx: compare with the current hash,
then Skip / Insert / NewVersion (deprecate old, `superseded_by`); upsert `ft_state`
(`source_content_hash`, `status`, `endpoint`, `last_fetched_at`, reset `attempts`). `SaveFile` does the same for
PDFs. `MarkFailed(ref, status, err, http, next)` increments `attempts`. → S11, S12, S13, S14, S15, S17, S20, S23
**C4. Change state, runs, progress** (S): `ft_change_state` get/put; `MarkChanged(slug, keys)` only for keys present in
`ft_state` (returns ignored keys); `ft_runs` start/finish; progress counts per source × status plus the pending count.
→ S22b, S22c, S27, S28
**C5. Isolation test** (S): run C2–C4 against a DB with `rss_*` fixtures, snapshot `rss_*` row checksums before and
after, and assert they are identical. Also assert that the writer never prepares a statement touching `rss_`. → S26

### Phase D: Outbound adapters (`httptest` server serving the A1 fixtures)

**D1. Content fetcher** (S): builds `?p1=&p2=` (URL-encoded), Accept JSON, decodes `conteudo` (0 or 1 element);
HTTP errors become `FetchError{URL, Status, Body}`. → S07, S08, S10, S12
**D2. PDF fetcher** (S): `https://normativos.bcb.gov.br/Lists/Normativos/Attachments/<Id>/<file>`, returns
bytes + status; the base URL is injectable for tests. → S17, S20, S25
**D3. Change feed** (S): `buscanormativos?querytext=ContentType:normativo&sortlist=LastModifiedTime:descending&rowlimit=<n>&startrow=<k>&refinementfilters=<source filter>`
→ ordered `listItemId`s. → S21, S22a, S22d

### Phase E: Services (fakes for all ports, one test per scenario)

**E1. Fetch one document** (M): resolve the ref (B2) → endpoint → fallback on empty → id check → save →
PDF branch (select, fetch, `IsPDF`, save) → state. Unknown type: try both endpoints and add a warning.
→ S07–S15, S17–S20
**E2. RunBatch** (S): enabled check → queue → for each document: E1, with errors recorded per document and the loop
continuing → finish the run with its summary. Context cancellation stops between documents. → S02, S03, S05, S06, S23, S27
**E3. CheckChanges** (M): per active source: cadence check (`last_checked_at`) → page loop through D3 + B6
→ `MarkChanged` → store the new head → run summary (changed count, ignored keys, page-limit warning).
→ S16, S21, S22, S22a–S22e
**E4. Progress** (S): per source: done, pdf_only, pending, changed, not_found, id_mismatch, error; ETA = pending ×
seconds per request (from `rate_limit_per_sec`, passed in by the composition root). → S28

### Phase F: Scheduler, wiring, UI

**F1. Scheduler** (S): every `tick_sec`: reload settings → if disabled stop → `CheckChanges` if due → one `RunBatch`.
Never overlaps itself. `Run`, `Tick` and `Wait` are exported, as in `bacen_rss`. → S02, S05, S22e
**F2. Composition root** (S): open the same `raw_bc_rss.db`, run the `bacen_fulltext` migrations after `bacen_rss`, and
pass the **same** `*bcbhttp.Client` as `Getter`. Start the fulltext scheduler after the rss bootstrap. Mount routes.
→ S24, S25
**F3. Status page** (M): `/bko/fulltext` uses `common.Layout` and `common.Nav("fulltext")`. A per-source table (counts per
status, % done, ETA) refreshes via `hx-get /bko/fulltext/table` every 10 s, and the latest runs are listed with
their summary. → S28
**F4. Integration test** (M): the `cmd/web` `build()` with a redirecting transport to a fake BCB serving the fixtures,
covering first ticks, documents stored, PDF stored, an amendment via the change feed creating a version, and `rss_*`
untouched. A rate-limit test counts the requests per second across both schedulers with a fake clock / limiter probe.
→ S01, S13, S15, S17, S21, S24, S26

### Phase G: Hardening & docs

**G1. Live smoke** (S): run against live BCB on a copy of the DB with `batch_size=20` for 10 minutes; inspect stored
documents for every type, one PDF, and the change-check head.
**G2. Full live load** (~18 h wall clock, unattended): leave the app running and record counts, the `pdf_only` total,
`not_found` / `id_mismatch` cases and the DB size in spec §11 (implementation notes).
**G3. Docs** (S): update `docs/architecture.md` (slice, tables, contract with `bacen_rss` tables, shared client) and
`CLAUDE.md` (the fixture script, the `/bko/fulltext` page).
**G4. PR to `uat`** (S): `gh pr create --base uat` on `winstonjr/bacen_data`.

## 3. Order & parallelism

```
A1 ─┬─ A2 ─────────────────────────────────────────┐
    ├─ B1..B7 ─┬─ C1 → C2 → C3 → C4 → C5 ─┐        │
    │          └─ D1, D2, D3 ─────────────┼─ E1 → E2 → E3 → E4 → F1 → F2 → F3 → F4 → G1 → G2 → G3 → G4
```
B6 (change-feed walk) is the only subtle algorithm, so it gets property tests before E3 depends on it.
G2 runs unattended. G3 can be written while G2 is loading.

## 4. Risks

| Risk | Mitigation |
|---|---|
| `LastModifiedTime` sort stops working or changes meaning | The change check returns no changes and logs a warning (it does not mark everything changed). `refresh_days` exists as a safety-net switch (default off). |
| A burst of modifications pushes the previous head beyond 20 pages | Page limit + warning (S22d). Every listed key is still marked, so nothing listed is lost. |
| BCB re-indexes and touches many documents at once | Same page limit. Re-fetches are cheap and versioning skips unchanged content (S14). |
| A new document type appears | Fallback to the other endpoint plus an `unknown_type` warning (S10). |
| The 18 h first load starves `bacen_rss` polls | One shared limiter; a batch fetches documents one at a time, so a poll waits at most one slot (S24). |
| Large documents (Coseg ~250 KB) bloat the DB | Accepted. Estimated total ~1 GB. `VACUUM` is not needed for append-only data. |
| SQLite write contention between the two schedulers | Single writer connection, one short tx per document. |
| Reading `rss_*` couples the two slices | The contract is limited to 7 columns, documented in spec §5 and `docs/architecture.md`, with a store test that fails if a column disappears. |

## 5. Definition of done
- All 33 scenarios are covered by tests (service-level with fakes, plus the F4 integration test), and `go test ./...`
  and `go test -race ./...` pass.
- `make build` passes, and `/bko/fulltext` shows live progress with the shared nav on both pages.
- The full live load has completed once, with counts recorded in spec §11.
- `docs/architecture.md` and `CLAUDE.md` are updated.
