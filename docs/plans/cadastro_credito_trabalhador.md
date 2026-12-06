# Plan: Crédito do Trabalhador source (in `bacen_cadastro`)

> Spec: `docs/specs/cadastro_credito_trabalhador.md` (approved 2026-12-06) · Checklist: `docs/tasks/cadastro_credito_trabalhador.md`
> Branch: `feat/cadastro-credito-trabalhador` from `uat` · Slice: `features/bacen_cadastro/` (no new slice, T-D1)

## 0. Scenario index

| ID | Scenario | ID | Scenario |
|---|---|---|---|
| T1 | Parse the live page | T9 | Contact changes are versioned without events |
| T2 | A changed layout stores nothing | T10 | A truncated page does not drop institutions |
| T3 | Bad cells are flagged, not dropped | T11 | Wayback backfill runs before the first live snapshot |
| T4 | First snapshot creates habilitação events | T12 | Names in the old layout are resolved by name history |
| T5 | Unchanged page | T13 | Removal between the two captures |
| T6 | An institution is dropped | T14 | The old layout is never accepted from the live page |
| T7 | An institution comes back with a new date | T15 | Backfill only once |
| T8 | Habilitação date corrected | T16 | Status page and lookup |

The existing cadastro scenarios (K01–K29) must keep passing; K01 (seed), K22/K23 (snapshots) and K29 (page) are the
ones most at risk.

## 1. Target layout (new or changed files only)

```
features/bacen_cadastro/
  domain/
    source.go          # + KindHTMLSnapshot, SourceCTrab, CTrabURL; SeedSources gains the 9th source
    settings.go        # + SettingCTWayback ("ct_wayback_backfill", default 1) → Settings.CTWayback
    ctrab.go           # CTrabRow, CTrabPage{Layout, PageUpdated, Rows}, flags, Hash, Key (cnpj | "nome:"+norm),
                       #   NormalizeName (F11 rule), ResolveNames(rows, index) → unresolved/ambiguous counts
    presence.go        # PresenceState per root, Diff(prev, page, observedAt, prevObservedAt) → []PresenceChange,
                       #   Guard(prevRoots, newRoots) error (<50 % → ErrTruncated)
    due.go             # + ReasonBackfill; CTrabQueue(states, captures, liveExists, settings, now) → items;
                       #   SortItems: backfill items last (after the Unicad files, whose names they resolve against), oldest capture first
  parse/
    ctrab.go           # golang.org/x/net/html: v2 table by exact headers, v1 one-column table (wayback only),
                       #   "Última atualização" with Portuguese months, cell cleaning, dd/mm/yyyy, duplicate CNPJ → error
    testdata/ctrab_live.html, ctrab_wb_v1.html, ctrab_wb_v2.html.gz   # trimmed + masked (§3)
  port/output/output.go # + PageFetcher, WaybackClient{Captures, Capture}, CTrabParser,
                        #   CTrabRepo{SaveCTrab, CTrabPresence, NameIndex, LiveExists}, Event; Institution gains CT fields
  port/input/input.go   # LookupResult gains CTrab *output.CTrabCurrent and Events []output.Event
  store/
    migrations/003_credito_trabalhador.sql  # cad_sources rebuild (kind CHECK), seed source + setting,
                                            #   cad_html_pages, cad_presence_log, views, cad_instituicao recreated
    ctrab.go           # SaveCTrab (page + rows + presence log + state in one tx), CTrabPresence, NameIndex, LiveExists
    status.go          # source row for html_snapshot (latest page_updated, unresolved names), lookup: CT block + events
  adapter/output/
    govbr/govbr.go     # GET the page through the shared Getter; only www.gov.br URLs; 16 MB cap
    wayback/wayback.go # CDX (exact URL, collapse=digest, statuscode:200) + id_ fetch; gzip by magic bytes
  service/
    check.go           # html_snapshot branch → domain.CTrabQueue
    ctrab.go           # process: fetch → parse → resolve names (v1) → guard → SaveCTrab; summary warnings
  adapter/input/view + controller   # T16
cmd/web/app.go          # wire govbr + wayback adapters (same *bcbhttp.Client)
scripts/capture_cadastro_fixtures.sh # + the 3 Crédito do Trabalhador fixtures, masked and trimmed
docs/ideas/bacen_refined_layer.md    # §2.3 new group "Habilitações" with the 4 codes (T-D2)
```

## 2. Key design choices (within the spec)

1. **Rows reuse `cad_snapshot_rows`** through a new store method rather than `SaveSnapshot`, because the page,
   the rows, the presence log and the state must commit together. The row rules (insert / version / restore /
   `removed_at`) are shared by extracting the body of `SaveSnapshot` into `saveSnapshotRows(tx, …)`, so BaaS and
   domínios keep exactly today's behaviour (K22, K23 stay green).
2. **Previous state for the diff** (`CTrabPresence`), read inside the transaction:
   - present roots = roots of current, not removed rows of the source;
   - ever-seen roots = `DISTINCT cnpj_raiz FROM cad_presence_log`;
   - last known `data_habilitacao` per root = latest non-NULL over all versions of its rows;
   - `prev_observed_at` = `MAX(last_seen_at)` of the source's rows (the previous snapshot time; works for live and wayback).
3. **The diff is pure** (`domain.Diff`) and table-tested: appeared / disappeared / reappeared / date_changed (T4–T9, T13).
4. **Guard** before any write (T10): `len(newRoots) < len(presentRoots)/2` → `ErrTruncated` → item `error` with backoff.
   An empty table goes the same way.
5. **Queue rules** (`CTrabQueue`, T11, T15):
   - `CTWayback=1` and no live snapshot → one `ReasonBackfill` item per capture without a final state (`done`/`parse_error`),
     periods `wb:<ts>`; the live item is not queued while any capture item is pending (errors wait for backoff;
     a capture failing past `retry_max_hours` is given up with warning `wayback_given_up:<ts>`).
   - live snapshot exists and `CTWayback=1` → warn `wayback_skipped:live_exists`, queue live only.
   - live item (`current`): due every check unless in `error` within backoff (unlike BaaS, which ignores backoff).
   - The CDX listing happens in the check; a CDX failure is recorded and the live item waits for the next check.
6. **Wayback time travel**: a capture is saved with `now = capture time`, so `first_seen_at`, `last_seen_at`,
   `removed_at` and `observed_at` are historical. Captures are processed oldest first in one batch.
7. **Name resolution** (v1 only, T12): the store returns `(cnpj_raiz, nome)` from `cad_nome_historico` once per item
   (~25k rows); normalisation and matching happen in `domain` so they are unit-tested.
8. **Status page**: `LatestDone` for this source is the newest `page_updated`, not `MAX(period)` (which would be a
   `wb:` period).

## 3. Fixtures
`scripts/capture_cadastro_fixtures.sh` fetches the live page and both Wayback captures (1 req/s), keeps the page
skeleton and **10 rows** (including one branch CNPJ, one empty `canal`, one empty `site`), masks e-mail local parts
in `canal` (`sac@…` → `xxx@…`), and stores the v2 capture gzipped as served. Bad-cell and changed-header cases are
built in the tests from the live fixture (string replace), not stored as files.

## 4. Phases

**A. Foundations** (S): fixtures + capture script; `golang.org/x/net/html` as a direct dependency.

**B. Domain** (M): B1 source/kind/setting (K01, T15); B2 `ctrab.go` rows, keys, hash, name normaliser/resolver
(T1, T3, T12); B3 `presence.go` diff + guard (T4–T10, T13); B4 queue rules + sort (T11, T15).

**C. Parser** (M): v2, v1, `page_updated`, strictness (T1, T2, T3, T14).

**D. Store** (L): D1 migration 003 + seed (K01 still green, rebuild keeps rows); D2 `saveSnapshotRows` extraction
(K22, K23 unchanged); D3 `SaveCTrab`/`CTrabPresence`/`NameIndex`/`LiveExists` (T2, T4–T10, T12, T13);
D4 views `cad_credito_trabalhador_current`, `cad_eventos`, `cad_instituicao` columns, status + lookup reads (T6, T7, T13, T16).

**E. Adapters** (S): govbr page, wayback CDX + capture with gzip (T11).

**F. Service** (M): check branch, item processing, summaries (`page_updated:`, `unresolved_names:`,
`wayback_skipped:`, `wayback_given_up:`) (T2, T10, T11, T14, T15).

**G. Page** (S): source row, unresolved names, lookup block and events timeline (T16).

**H. Ship** (M): H1 end-to-end test in `cmd/web` (backfill → live → drop → come back, through fakes);
H2 docs (architecture, CLAUDE.md, idea doc taxonomy, spec §11); H3 live load: backfill + first live snapshot, check the
Banco Master window (T13) and counts; H4 PR to `uat`.

## 5. Risks

| Risk | Mitigation |
|---|---|
| gov.br page redesign | exact header match → `parse_error`, page kept, re-parse with a new parser version |
| Partial/blank render (CDN, maintenance page) | 50 % guard (T10); no `empty` state for this source |
| Rebuilding `cad_sources` breaks K01 or loses `active` flags | copy all columns in one transaction; test on a copy of the live DB before the live load |
| Wayback slow or down | its own host bucket; backoff; given up after `retry_max_hours`, live proceeds |
| Name resolution false positives | exact normalised match only; ambiguous → NULL (T12) |

## 6. Done when
- All T1–T16 and K01–K29 pass; `make build` and `go test ./...` green.
- Live DB: 2 Wayback captures + 1 live snapshot stored; `cad_eventos` has ~163 habilitação events and the
  Banco Master descredenciamento window 2025-04-25 → 2026-11-25; lookup shows the CT block.
