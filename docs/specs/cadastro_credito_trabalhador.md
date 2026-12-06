# Spec: Crédito do Trabalhador — institutions enabled as consignatárias (source in `bacen_cadastro`)

Status: draft for approval (2026-12-06). Extends `docs/specs/bacen_cadastro.md`; IDs here use the prefix **T**.

## 1. Goal
Import the list of financial institutions enabled ("habilitadas") by the Ministério do Trabalho e Emprego (MTE)
to grant **Crédito do Trabalhador** (payroll-deductible credit for private-sector workers), keep its full history,
and turn the history into **events per institution** that sit next to the BCB events planned for `bacen_refined`
(M&A, aumento de capital, liquidação, ...).

The question this answers: *"Is institution X enabled for Crédito do Trabalhador, since when, and was it ever
dropped?"*, joined by CNPJ raiz to everything else we hold about X.

## 2. Research findings (probed 2026-12-06)

| # | Finding |
|---|---|
| F1 | Source: `https://www.gov.br/trabalho-e-emprego/pt-br/assuntos/credito-do-trabalhador/instituicoes-financeiras-habilitadas/instituicoes-habilitadas`. A static HTML page (Plone), no API, no CSV. 250 KB, HTTP 200, **no `ETag`/`Last-Modified`**. |
| F2 | One `<table class="tabela-instituicoes">` with exactly 5 headers: `CNPJ`, `Instituição solicitante`, `Data da habilitação`, `Canal de atendimento dos trabalhadores`, `Site da instituição`. **163 rows**, all with 5 cells. |
| F3 | CNPJ is the **full 14-digit CNPJ**, formatted; all 163 pass the check digits; 161 are matrizes (`/0001`), 2 are branches (`/0011`, `/0002`). No two rows share a CNPJ raiz. |
| F4 | `Data da habilitação` is always `dd/mm/yyyy`; range 20/03/2025 – 09/10/2026 (87 distinct dates; 18 rows on launch day 20/03/2025). |
| F5 | `Canal` is free text (phones, e-mails, opening hours; up to ~400 chars); empty in 30 rows. `Site` empty in 18 rows; with or without scheme. |
| F6 | The page shows "**Última atualização: 1 de dezembro de 2026**" above the table. |
| F7 | **163/163 CNPJ roots exist in `cad_instituicao`**; 161 are operating (2 cooperatives are flagged not operating in Unicad). Segments: 59 cooperativas, 38 bancos múltiplos, 33 SCD, 21 SCFI, 4 SEP, others. |
| F8 | There is **no list of removed/suspended institutions**. Removals are only visible by comparing snapshots. The sibling pages are "Passo a passo" and "Comunicados" (free-text notices; out of scope, §3). |
| F9 | Rows are **not append-only**: between the 25/11/2026 capture and today 7 rows were added, 5 of them with old habilitação dates (e.g. Banco Pine 21/03/2025), and **habilitação dates changed** for at least 5 rows (e.g. Minuano 27/03/2025 → 24/06/2025). First-seen date ≠ habilitação date. |
| F10 | Wayback Machine (CDX) has **2 distinct captures**: 2025-04-25 (old layout: a single-column table of **66 names, no CNPJ, no date**) and 2026-11-25 (current layout, 156 rows, "Última atualização: 12 de novembro de 2026"). The 2026-11 body is served gzip-encoded on `id_` URLs. |
| F11 | Resolving the 66 names of the 2025 capture against `cad_nome_historico` (exact match after normalisation: upper case, no accents, no punctuation, no `S.A.`/`LTDA`) gives **55 unique, 1 ambiguous, 10 unresolved** (typos such as "COOPERTIVA", "DIREITO"; abbreviations such as "Senff SA-Credito Financ e Inves"). 5 resolved names are **absent today**, among them Banco Master and Will Financeira. |

## 3. Scope
In:
- New cadastro source `mte_credito_trabalhador`, fetched on every cadastro check (daily).
- Versioned rows (per CNPJ) plus the raw HTML of each distinct page version.
- A one-off **Wayback backfill** of the 2 captures (F10), applied before the first live snapshot.
- An append-only **presence log per CNPJ raiz** and an event view on top of it.
- `/bko/cadastro`: one more source row, an "unresolved names" note, and in the CNPJ lookup a Crédito do Trabalhador
  block plus an events timeline.
- Event codes added to the `bacen_refined` taxonomy (idea doc §2.3).

Out:
- The "Comunicados" page (free text; a `bacen_refined` candidate).
- Fuzzy name matching (unresolved names stay unresolved; a manual mapping is a later task).
- Other gov.br lists (INSS consignado, FGTS) — same machinery would fit, separate request.

## 4. Behaviour

### 4.1 Source
| source | kind | URL | cadence |
|---|---|---|---|
| `mte_credito_trabalhador` | `html_snapshot` (new kind) | F1 | every cadastro check (`check_minutes`) |

Fetched through the shared `bcbhttp.Client` (per-host limiter; `www.gov.br` and `web.archive.org` get their own
buckets). `active=0` in `cad_sources` disables it like any other source.

### 4.2 Parsing (parser version 1)
- **Live layout (v2)**: find the table whose header cells are exactly the 5 names of F2 (whitespace collapsed,
  case-sensitive). Any other header set → `parse_error: unexpected header`, nothing stored (strict, like the Unicad
  listing).
- Per row: `cnpj` = 14 digits (formatting stripped); `cnpj_raiz` = first 8; `nome`, `canal`, `site` cleaned
  (whitespace collapsed; `site` keeps the text as published); `data_habilitacao` parsed `dd/mm/yyyy` → `yyyy-mm-dd`.
- Row flags (row is kept): `cnpj_invalid` (bad check digits or not 14 digits → `cnpj_raiz` NULL),
  `date_invalid` (date not parseable → NULL).
- **Duplicate CNPJ** in one page → reject the page (`parse_error`).
- `page_updated` = date in "Última atualização: <d> de <mês> de <yyyy>" (Portuguese month names), NULL if absent.
- **Old layout (v1)**, accepted **only for Wayback captures**: a table with no `<th>` and one `<td>` per row; each
  cell is a name. `cnpj` and `data_habilitacao` are NULL; `cnpj_raiz` comes from name resolution (§4.4).

### 4.3 Storing a snapshot
- The raw page is stored once per distinct SHA-256 in `cad_html_pages` (K6 applies: keep the bytes, so a new parser
  version can re-parse).
- Rows go to the existing `cad_snapshot_rows` (same rules as BaaS/domínios, spec §4.5) with:
  - `row_key` = `cnpj` (v2) or `nome:<normalised name>` (v1);
  - `raw_json` = the parsed fields plus `layout` and `origin` (`live` | `wayback`);
  - `content_hash` over the parsed fields (so a change in `canal` or `site` is a new version).
- **Guard against a broken page**: a live page whose set of CNPJ roots is **less than 50 % of the current set**
  is rejected as `error` (backoff, retried); nothing is marked removed. An empty table is treated the same way
  (never `empty` for this source).
- The run summary records `page_updated:<date>` and, for v1, `unresolved_names:<n>`.

### 4.4 Name resolution (v1 only)
Normalise as in F11 and look the name up in `cad_nome_historico`. Exactly one root → `cnpj_raiz`; zero or several →
NULL with flag `name_unresolved` / `name_ambiguous`. Rows without a root produce no events and are listed on the page.

### 4.5 Presence log and events
`cad_snapshot_rows.removed_at` is overwritten when a row comes back, and v1/v2 rows have different keys, so events
are **not** derived from it. Instead, every stored snapshot of this source compares the set of **CNPJ roots** before
and after, in the same transaction, and appends to `cad_presence_log`:

| change | when | event code (view `cad_eventos`) | dates |
|---|---|---|---|
| `appeared` | root never present before | `credito_trabalhador.habilitacao` | `event_date` = earliest known `data_habilitacao` for the root (`date_kind=habilitacao`); NULL until a v2 row gives it |
| `disappeared` | root present in the previous snapshot, absent now | `credito_trabalhador.descredenciamento` | window `date_from` = last snapshot where present, `date_to` = this snapshot (`date_kind=observado`) |
| `reappeared` | root absent in the previous snapshot, present now, seen before | `credito_trabalhador.rehabilitacao` | `data_habilitacao` if it changed, else observed date |
| `date_changed` | same root, `data_habilitacao` differs from the previous non-NULL value | `credito_trabalhador.data_alterada` | `detail` = old and new dates |

Changes to `nome`, `canal` and `site` are versioned rows, not events. Every log row carries `observed_at` (the
snapshot time: the capture timestamp for Wayback), `prev_observed_at`, `origin`, the snapshot page SHA and the run id.

Event polarity for the refined layer: `habilitacao`, `rehabilitacao` → `expansao`; `descredenciamento` → `neutro`
(the page gives no reason: voluntary, sanction or liquidation are indistinguishable); `data_alterada` → `neutro`.

### 4.6 Wayback backfill
- Runs only while the source has **no live snapshot yet**, and only once (settings `ct_wayback_backfill`, default
  `1`; set to `0` after it completes or to skip it).
- The check lists captures with the CDX API (`collapse=digest`, status 200, exact URL) older than now, queues one
  item per capture (period `wb:<yyyymmddhhmmss>`) **before** the live item, oldest first, and the live item is only
  queued once every capture item is `done` or `parse_error`. Capture items go **last in the queue**, after the Unicad
  files, so on a fresh database the name history they resolve against (§4.4) is already stored. A capture `error` retries with backoff like any item;
  after `retry_max_hours` of failures it is given up with a warning and the live item proceeds.
- Captures are fetched from `https://web.archive.org/web/<ts>id_/<url>`; a gzip body is detected by magic bytes and
  decompressed (cap 16 MB).
- Each capture is stored like a snapshot with `now = capture timestamp`, `origin = wayback`.

### 4.7 Failures
As in spec §4.6: fetch failures → `error` with backoff; parse failures → `parse_error` (page kept), retried when
`parser_version` rises; persistence failures abort the run; a cancel is `interrupted`.

## 5. Data model (migration `003_credito_trabalhador.sql`, namespace `bacen_cadastro`)

- `cad_sources.kind` CHECK gains `'html_snapshot'` (SQLite: rebuild the table — create, copy, drop, rename, in one
  transaction). Seed row `mte_credito_trabalhador`.
- `cad_settings` gains `ct_wayback_backfill = 1` (seeded only if missing, as today).

```sql
CREATE TABLE cad_html_pages(
  source       TEXT NOT NULL,
  sha256       TEXT NOT NULL,
  origin       TEXT NOT NULL CHECK (origin IN ('live','wayback')),
  url          TEXT NOT NULL,
  captured_at  TEXT NOT NULL,          -- fetch time, or the Wayback capture time
  page_updated TEXT,                   -- "Última atualização", yyyy-mm-dd
  layout       TEXT,                   -- 'v1' | 'v2' | NULL on parse_error
  parser_version INTEGER NOT NULL,
  parse_error  TEXT,
  html         BLOB NOT NULL,
  run_id       TEXT,
  PRIMARY KEY (source, sha256)
);

CREATE TABLE cad_presence_log(
  id               INTEGER PRIMARY KEY,
  source           TEXT NOT NULL,
  cnpj_raiz        TEXT NOT NULL,
  change           TEXT NOT NULL CHECK (change IN ('appeared','disappeared','reappeared','date_changed')),
  observed_at      TEXT NOT NULL,
  prev_observed_at TEXT,
  origin           TEXT NOT NULL CHECK (origin IN ('live','wayback')),
  page_sha256      TEXT NOT NULL,
  detail_json      TEXT,               -- e.g. {"cnpj":"…","old":"2025-03-27","new":"2025-06-24"}
  run_id           TEXT
);
CREATE INDEX ix_cad_presence_root ON cad_presence_log(cnpj_raiz, observed_at);
```

Views (`004` or in `003`):
- `cad_credito_trabalhador_current`: current, not removed rows of the source with `json_extract`ed columns
  (`cnpj`, `cnpj_raiz`, `nome`, `data_habilitacao`, `canal`, `site`, `first_seen_at`, `last_seen_at`).
- `cad_eventos(cnpj_raiz, fonte, evento, event_date, date_kind, date_from, date_to, observed_at, origin, detail_json)`:
  the mapping of §4.5. Generic name on purpose: `bacen_refined` reads it as structured events (confidence 1).
- `cad_instituicao` gains `credito_trabalhador` (0/1, currently enabled) and `credito_trabalhador_desde`
  (earliest `data_habilitacao`).

## 6. Non-functional
- One request per day to `www.gov.br` (+2 to `web.archive.org`, once). Check + parse + store < 1 s.
- Lookup stays ≈ 2 ms (indexes on `cnpj_raiz`).
- Fixtures (public repo): the live page, one v1 and one v2 Wayback capture, trimmed to ~10 rows, **e-mail local
  parts masked** in `canal` (same rule as the cadastro fixtures, K3).

## 7. Decisions (settled 2026-12-06)
| # | Decision |
|---|---|
| T-D1 | A **source inside `bacen_cadastro`**, not a new slice: reuses settings, runs, scheduler, page and lookup. |
| T-D2 | **Events now**: a presence log + view `cad_eventos`, and the codes join the refined taxonomy (idea doc §2.3, new group "Habilitações"). |
| T-D3 | **Seed from Wayback** (both captures), accepting that v1 has names only (F10, F11) and that dates of removals before 2026-11-25 are a window, not a day. |
| T-D4 | Key the rows by full CNPJ, the events by CNPJ raiz. |
| T-D5 | Contact text is stored unmasked (public, K3); fixtures masked. |

## 8. Open questions
None blocking. Later: a manual name→root mapping for the 10 unresolved 2025 names; the "Comunicados" page.

## 9. Acceptance Tests

```gherkin
Feature: Crédito do Trabalhador source in bacen_cadastro

  Background:
    Given bacen_cadastro is enabled
    And the source "mte_credito_trabalhador" is active

  @T1
  Scenario: Parse the live page
    Given the live fixture page with 10 rows and "Última atualização: 1 de dezembro de 2026"
    When the page is parsed
    Then I get 10 rows with cnpj (14 digits), cnpj_raiz, nome, data_habilitacao (yyyy-mm-dd), canal and site
    And page_updated is "2026-12-01"
    And a branch CNPJ "33.264.668/0002-86" keeps cnpj "33264668000286" and cnpj_raiz "33264668"

  @T2
  Scenario: A changed layout stores nothing
    Given a live page whose table headers are not the 5 expected headers
    When the item is processed
    Then the state is "parse_error" with "unexpected header"
    And the page HTML is kept in cad_html_pages
    And no snapshot row is inserted, changed or marked removed

  @T3
  Scenario: Bad cells are flagged, not dropped
    Given a row with an invalid CNPJ check digit and a row with date "31/02/2025"
    When the page is parsed
    Then the first row has flag "cnpj_invalid" and cnpj_raiz NULL
    And the second row has flag "date_invalid" and data_habilitacao NULL
    And duplicate CNPJs in one page reject the whole page as "parse_error"

  @T4
  Scenario: First snapshot creates habilitação events
    Given no snapshot of the source exists and ct_wayback_backfill is 0
    When the live page with 3 institutions is stored
    Then cad_presence_log has 3 "appeared" rows with origin "live"
    And cad_eventos lists 3 "credito_trabalhador.habilitacao" events dated by data_habilitacao with date_kind "habilitacao"

  @T5
  Scenario: Unchanged page
    Given the same page was stored yesterday
    When it is fetched again
    Then no row version and no presence log row is added
    And last_seen_at of every current row is updated

  @T6
  Scenario: An institution is dropped
    Given yesterday's snapshot contained roots A, B and C
    When today's page contains only A and B
    Then cad_presence_log gets "disappeared" for C with prev_observed_at = yesterday and observed_at = today
    And cad_eventos shows "credito_trabalhador.descredenciamento" for C with date_from yesterday and date_to today
    And cad_instituicao shows credito_trabalhador = 0 for C

  @T7
  Scenario: An institution comes back with a new date
    Given C was dropped last week
    When today's page contains C with data_habilitacao "2026-12-05"
    Then cad_presence_log gets "reappeared" for C
    And cad_eventos shows "credito_trabalhador.rehabilitacao" dated 2026-12-05
    And the earlier "descredenciamento" event is still listed

  @T8
  Scenario: Habilitação date corrected
    Given root M was stored with data_habilitacao "2025-03-27"
    When today's page has M with "2025-06-24"
    Then a new row version is stored
    And cad_presence_log gets "date_changed" with old "2025-03-27" and new "2025-06-24"

  @T9
  Scenario: Contact changes are versioned without events
    Given root A is stored
    When today's page changes only A's canal and site
    Then a new row version is stored and no presence log row is added

  @T10
  Scenario: A truncated page does not drop institutions
    Given the current snapshot has 163 roots
    When the live page returns a table with 40 rows
    Then the item is "error" with backoff
    And nothing is marked removed and no "disappeared" row is logged

  @T11
  Scenario: Wayback backfill runs before the first live snapshot
    Given no snapshot exists, ct_wayback_backfill is 1
    And the CDX API lists captures 20250425201308 (v1 layout) and 20261125041728 (v2 layout, gzip body)
    When a check runs
    Then the queue holds "wb:20250425201308", then "wb:20261125041728", and no live item
    When the batch runs
    Then both captures are stored with origin "wayback" and observed_at equal to their capture time
    And the next check queues the live item

  @T12
  Scenario: Names in the old layout are resolved by name history
    Given cad_nome_historico has "BANCO MASTER S.A." for root 33923798 and two roots named "COOP X"
    When the v1 capture with "BANCO MASTER S.A", "COOP X" and "COOPERTIVA Y" is stored
    Then the first row has cnpj_raiz 33923798
    And "COOP X" has flag "name_ambiguous", "COOPERTIVA Y" has flag "name_unresolved", both with cnpj_raiz NULL
    And only 33923798 gets an "appeared" log row
    And the run summary has "unresolved_names:2"

  @T13
  Scenario: Removal between the two captures
    Given the 2025-04-25 capture resolved Banco Master (33923798)
    And the 2026-11-25 capture does not list it
    Then cad_eventos shows "credito_trabalhador.descredenciamento" for 33923798
      with date_from "2025-04-25" and date_to "2026-11-25" and origin "wayback"

  @T14
  Scenario: The old layout is never accepted from the live page
    Given the live page has a one-column table of names
    When it is processed
    Then the state is "parse_error"

  @T15
  Scenario: Backfill only once
    Given a live snapshot of the source exists
    When a check runs with ct_wayback_backfill = 1
    Then no Wayback item is queued and the run summary warns "wayback_skipped:live_exists"

  @T16
  Scenario: Status page and lookup
    When I open /bko/cadastro
    Then the sources table has a row "Crédito do Trabalhador (MTE)" with rows, latest page date and last fetch
    And the page shows the number of unresolved names
    When I look up CNPJ "54.647.259/0001-58"
    Then I see "Crédito do Trabalhador: habilitada desde 20/03/2025" with canal and site
    And an "Eventos" list with the habilitação event
```

## 10. Plan outline (detailed in `docs/plans/` once this spec is approved)
1. **Migration + domain**: kind `html_snapshot`, source seed, setting, `cad_html_pages`, `cad_presence_log`, views; presence diff and event mapping in `domain/` (pure, table-tested).
2. **Parser** (`parse/ctrab.go`): v2 and v1 layouts with `golang.org/x/net/html`, `page_updated`, flags; name normaliser shared with the resolver. Fixtures + capture script (masked).
3. **Adapters**: `adapter/output/govbr` (page fetch) and `adapter/output/wayback` (CDX + `id_` fetch, gzip).
4. **Store**: `SaveHTMLSnapshot` (page + rows + presence log in one transaction), name resolution query, guard (§4.3).
5. **Service**: queue rules (§4.6), item processing, summaries.
6. **Page**: source row, unresolved names, lookup block and events timeline.
7. **E2E + docs + live load** (backfill then live; record results in §11), then PR to `uat` from `feat/cadastro-credito-trabalhador`.

## 11. Live load results (2026-12-06)

Run against the live `raw_bc_rss.db` (backup taken first; migration 003 rehearsed on a copy: the 8 existing
`cad_sources` rows kept kind and `active`).

| Step | Result |
|---|---|
| Wayback backfill (first check + batch, 40 s after start) | 2 captures `done`: 2025-04-25 (v1, 66 names, **55 resolved, 11 unresolved**, as F11 predicted) and 2026-11-25 (v2, 156 rows, page date 12/11/2026) |
| Live page (next check, after a restart) | `done`, 163 rows, page date 01/12/2026; all 163 roots flagged `credito_trabalhador = 1` in `cad_instituicao` |
| Presence log | wayback: 162 appeared, 6 disappeared · live: 6 appeared, 1 reappeared, 90 date_changed |
| Events (`cad_eventos`) | 168 habilitação (5 without a date: removed before any v2 row), 6 descredenciamento, 1 rehabilitação, 90 data alterada |
| Storage | 3 pages, 0.68 MB of HTML; DB +0.7 MB |
| Lookup | 2–3 ms (`/bko/cadastro/lookup`) |

Findings:
- **Removals between the captures** (window 25/04/2025 – 25/11/2026): Banco Master (33923798), Will Financeira
  (23862762), Crefaz (18188384), Dufrio (35479592), Qista (36583700) and Banco Pine (62144175). **Banco Pine is back**
  on today's page with its original date (21/03/2025), so it has a `rehabilitacao` event.
- **The MTE revised most published dates**: 91 of the 156 rows common to the 12/11 and 01/12 versions changed their
  `Data da habilitação`, 90 of them to a later date (e.g. Minuano 27/03/2025 → 24/06/2025). The pipeline logged 90;
  the 91st had `00:00:00` as its date in the capture (`date_invalid`), so there was no old date to compare. The
  `habilitacao` event keeps the first published date and each revision is a `data_alterada` event.
- The page's `<time datetime>` swaps day and month on the 2026-11 capture (`2026-12-11` for 12 de novembro); the
  parser reads the text.
- Found while testing end to end: on a fresh database the Wayback items must run **after** the Unicad files (their
  names resolve against the Unicad history), so they now go last in the queue (§4.6).
- Operational note: the live item is queued by the check *after* the backfill finished, so on a first install the
  live page arrives at the next check (daily) or after a restart.
