# Spec: BACEN Full Text (raw layer)

> Status: approved 2026-12-04 · Plan: `docs/plans/bacen_fulltext.md` · Idea: `docs/ideas/bacen_refined_layer.md` (§4.1 item 1, decisions D2, D5)
> Depends on: `bacen_rss` (reads its `rss_atosecomunicados` and `rss_normativos` tables)

## 1. Goal

Store the **full text** of every BCB ato, comunicado and normativo that `bacen_rss` has collected,
raw and versioned, so that `bacen_refined` can classify documents and extract entities from them.
Today only the one-line ementa is stored, and it rarely names institutions or people.

## 2. Research findings (probed 2026-12-04)

Probes: 51 documents covering every type in both feeds (oldest, middle and newest of each), plus a random
sample of 100 (70 normativos, 30 atos). Scripts and results are in the session scratchpad.

| # | Finding |
|---|---|
| F1 | Two JSON endpoints, `GET https://www.bcb.gov.br/api/conteudo/app/normativos/<ep>?p1=<Tipo>&p2=<Número>`. The response is `{"conteudo":[{…}]}` with `Titulo`, `Tipo`, `Numero`, `Id`, `Data`, `Assunto`, `Texto` (HTML), `Revogado`, `Cancelado`, and for normativos also `VersaoNormativo` and `Documentos`. |
| F2 | **The endpoint depends on the type**, not on the feed. `exibeoutrasnormas` serves Comunicado, Comunicado Conjunto, Ato do Presidente, Ato de Diretor, Ato Normativo Conjunto **and Decisão Conjunta** (which sits in the normativos feed). `exibenormativo` serves Resolução, Resolução CMN, Resolução BCB, Resolução Conjunta, Resolução Coremec, Resolução Coseg, Circular, Carta Circular, Instrução Normativa BCB, Instrução Normativa Conjunta, Portaria Conjunta. The wrong endpoint returns HTTP 200 with `"conteudo":[]`. |
| F3 | **`Id` equals our `item_key`** (the search API's `listItemId`) in 51/51 probes. This is the integrity check: a fetched document belongs to the row only if the ids match. |
| F4 | `p2` is the number without separators or decimals (`NumeroOWSNMBR` `"46335.0000000000"` → `46335`). The 23 Atom-only rows have no `NumeroOWSNMBR`; their `link` carries `?tipo=<Tipo>&numero=<n>`. |
| F5 | Text is present for 30/30 sampled atos and 53/70 normativos. **17/70 normativos have no text** (`Texto` empty or under 40 characters after stripping HTML), almost all Cartas Circulares from before 1990, plus some Resoluções. Estimated ~3–4k documents (2,048 pre-1990 Cartas Circulares alone). |
| F6 | Those documents list PDFs in `Documentos`: `"C_Circ_2038_v1_O.pdf;173#;C_Circ_2038_v2_L.pdf;174#;"`. The file is at `https://normativos.bcb.gov.br/Lists/Normativos/Attachments/<Id>/<file>` (a different host). Suffix: `vN` = version, `O` = original as published, `L` = clean consolidated text of version N, `P` = version N with markup. The PDFs have a text layer (no OCR needed). |
| F7 | `Documentos` also lists PDFs for documents that do have `Texto`. The PDFs therefore hold the **full amendment history** of a normativo (Resolução Conjunta 1 has v1–v10), while `Texto` holds only the current version. |
| F8 | `VersaoNormativo` is null, 0 or N≥1 depending on the era. It increases when a normativo is amended. The `Texto` then changes in place: the old consolidated text is gone from the JSON. |
| F9 | Two fetches of the same document returned byte-identical responses, so a content hash is stable. |
| F10 | Response time is ~0.4–1.2 s. Responses are 1 KB to 250 KB (Resolução Coseg). At 1 req/s, the first load of ~61k documents takes ~17–18 h. |
| F11 | Old texts (1990s) are ALL CAPS, accent-less, hyphenated at line breaks, and use CGC instead of CNPJ. That is a `bacen_refined` concern, and is stored as-is here. |
| F12 | **Change signal.** The search API (`buscanormativos`, already used by `bacen_rss`) honours `sortlist=LastModifiedTime:descending`, but it never returns the timestamp (`selectproperties` is ignored). Verified on 2026-12-04: the top 40 normativos by modification include every recently amended normativo, each next to the act that amended it. Examples: Resolução BCB 229 (now `VersaoNormativo` 13) next to Resolução BCB 609, which amended it on 25/11/2026; Res. BCB 265 next to 608; Res. CMN 5.095 next to 5.353; Res. 4.557 next to 5.349. A newly revoked Carta Circular (3.454) also appears. New documents appear there too. |

## 3. Scope

In:
- Fetch and store the full-text JSON for every current row of `rss_atosecomunicados` (46,249) and `rss_normativos` (14,930).
- For documents without usable text, fetch and store **one** PDF: the latest consolidated version.
- Version stored documents when BCB changes them (same append-only rule as `bacen_rss`).
- Pick up new rows as `bacen_rss` stores them. Re-fetch only when something changed: the feed row got a new version, or BCB's modification-ordered search lists the document (§4.5).
- A status page with progress.

Out (follow-ups or other features):
- PDF text extraction and any parsing of `Texto` (→ `bacen_refined`).
- Downloading every historical PDF version (decision Q1: follow-up).
- Full text for other feeds (notícias, notas, Copom…). The registry (§5.1) allows adding them later.

## 4. Behaviour

### 4.1 Work queue
- A document is **pending** when its feed row is `current` and one of these holds:
  - it has no `ft_state` row;
  - its `ft_state.source_content_hash` differs from the feed row's `content_hash` (the feed row got a new version);
  - its `ft_state.status` is `changed` (§4.5).
- The queue is derived from the data, so a restart resumes where it stopped and no cursor is needed.
- Order, by tier:
  0. documents already stored that changed (`changed`, or a new feed-row version);
  1. atos/comunicados from the priority departments (`ResponsavelOWSText` in `ft_settings.priority_departments`, default `DEORF,SECRE,DELIQ,DERAD,DEPAD`);
  2. normativos;
  3. the remaining atos/comunicados.

  Within a tier, newest `published_at` first. New items therefore jump ahead of the historical backlog within their tier.
- Each scheduler tick takes up to `batch_size` (default 50) pending documents and fetches them one by one. Only one batch runs at a time.

### 4.2 Fetching a document
1. Determine `Tipo` and `Número`: from `TipodoNormativoOWSCHCS` / `NumeroOWSNMBR` for JSON rows, or from the `link` query for Atom rows (F4).
2. Choose the endpoint from the type map (F2). If `conteudo` is empty, try the other endpoint once (protects against new types). An unknown type goes straight to both endpoints and logs a warning.
3. Check that `conteudo[0].Id` equals the `item_key`. On a mismatch, store nothing and set the status to `id_mismatch`.
4. If both endpoints return an empty `conteudo`, set the status to `not_found`.
5. Store the document (§4.3). If `Texto` has fewer than 40 characters after stripping HTML and `Documentos` lists PDFs, also fetch the PDF (§4.4); the status is then `pdf_only`, otherwise `done`.

### 4.3 Versioning
- `content_hash` = sha256 of `conteudo[0]` serialised as canonical JSON (keys sorted). F9 shows the response is stable.
- If the hash equals the current stored version, nothing is inserted; only `ft_state` is updated (`last_fetched_at`).
- If it differs, insert the new version and mark the previous one `deprecated` (`deprecated_at`, `superseded_by`), in one transaction, as `bacen_rss` does.

### 4.4 PDFs
- Selection: from `Documentos`, take the highest `vN`. Within that version prefer `L`, then `O`, then `P`.
- Download from `normativos.bcb.gov.br` (F6) and store the bytes in `ft_<slug>_files`, versioned by `sha256(bytes)`.
- Check that the response is a PDF (`%PDF-` prefix). Otherwise, for example an HTML error page with status 200, store nothing and set the status to `error`.

### 4.5 Refresh
Documents are re-fetched **only when BCB signals a change** (decision Q2), using the modification-ordered search (F12):
- Every `change_check_minutes` (default 60), for each source, request the search API with that source's refinement filter and
  `sortlist=LastModifiedTime:descending`, in pages of `change_page_size` (default 50).
- **Stop rule.** The response has no timestamps, so `ft_change_state` keeps the ordered `item_key`s seen at the head of the
  previous check (the first `change_page_size`). Since the last check, modified documents moved to the top and the others
  kept their relative order. So the walk stops at the first point where the next 3 keys are **the 3 highest-ranked
  previous-head keys not yet seen above that point**, in their previous order (fewer if fewer remain). Everything above
  that point changed since the last check.
  - A single matching key is not enough: the previous head document may itself have been modified again and moved up.
  - "Any 3 previous keys in order" is not enough either: modified documents can keep their previous relative order on
    top (B,C,D modified while A was not gives "B,C,D,A,…"). Requiring the highest-ranked unseen keys catches this.
    *(Corrected during implementation, B6.)*
  - Known limit: changes that leave the listing identical to an unmodified one cannot be seen by any ordering-based
    check. That happens only when the modified documents end up exactly in their previous order, ahead of every
    unmodified one. A randomised test (5,000 cases) checks that this is the only case missed, and that an unmodified
    document is never reported as changed.

  The walk also stops after `change_max_pages` (default 20) pages, with a warning in the run summary.
- **First check** (no previous head): store the head and re-fetch nothing. The initial load already fetched current versions.
- Each changed key that is stored in `ft_state` gets `next_attempt_at = now` and is marked `changed`. It is fetched
  ahead of the historical backlog, and versioning (§4.3) decides whether anything actually changed. Keys not yet in the
  feed table are ignored: `bacen_rss` brings them in, and the queue (§4.1) picks them up.
- The same mechanism runs for atos/comunicados, where it catches cancellations and revocations at the cost of one request per hour.
- No periodic blind refresh. A safety-net setting `refresh_days` exists, but defaults to `0` (off).
- `not_found` and `error` documents are retried with backoff: `next_attempt_at = now + min(2^attempts h, retry_max_hours)` (default 168 h). They never block the queue.

### 4.6 Politeness
- Uses the **same `bcbhttp.Client` instance** as `bacen_rss`, wired in `cmd/web`. The per-host limit (`settings.rate_limit_per_sec`) is therefore shared, and the two features together never exceed it on `www.bcb.gov.br`. `normativos.bcb.gov.br` gets its own limiter at the same rate.
- Retries for 5xx, 429 and network errors are handled by the client, as today.

## 5. Data model (in `raw_bc_rss.db`, migration namespace `bacen_fulltext`)

`bacen_fulltext` only **reads** the `rss_*` tables. It never writes to them. It does not import
`bacen_rss` code: the composition root wires the shared HTTP client, and the feed tables are read by SQL.
Their columns `item_key`, `content_hash`, `raw_format`, `raw`, `link`, `published_at` and `version_status` are the contract.

### 5.1 Control tables
```sql
ft_sources(                       -- which feeds get full text; seeded, editable
  feed_slug  TEXT PRIMARY KEY,    -- 'atosecomunicados', 'normativos'
  feed_table TEXT NOT NULL,       -- 'rss_atosecomunicados'
  doc_table  TEXT NOT NULL UNIQUE,-- 'ft_atosecomunicados'  (^ft_[a-z0-9_]+$)
  file_table TEXT NOT NULL UNIQUE,-- 'ft_atosecomunicados_files'
  tier_rule  TEXT NOT NULL,       -- 'departments' | 'fixed:<n>'
  refresh    INTEGER NOT NULL,    -- 1 = periodic refresh (normativos)
  active     INTEGER NOT NULL DEFAULT 1
)
ft_settings(key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TEXT NOT NULL)
  -- enabled=1, batch_size=50, tick_sec=30, min_text_chars=40,
  -- priority_departments='DEORF,SECRE,DELIQ,DERAD,DEPAD',
  -- change_check_minutes=60, change_page_size=50, change_max_pages=20,
  -- refresh_days=0 (safety-net blind refresh, off), retry_max_hours=168
ft_change_state(
  feed_slug TEXT PRIMARY KEY,
  head_keys TEXT NOT NULL,        -- JSON array: ordered item_keys at the head of the last check
  last_checked_at TEXT NOT NULL,
  last_changed_count INTEGER
)
ft_state(
  feed_slug TEXT NOT NULL, item_key TEXT NOT NULL,
  status TEXT NOT NULL,           -- done | pdf_only | changed | not_found | id_mismatch | error
  source_content_hash TEXT NOT NULL, -- feed row hash this fetch answered
  endpoint TEXT,                  -- exibeoutrasnormas | exibenormativo
  tipo TEXT, numero TEXT,
  attempts INTEGER NOT NULL DEFAULT 0,
  last_fetched_at TEXT, next_attempt_at TEXT,
  last_error TEXT, last_http_status INTEGER,
  PRIMARY KEY (feed_slug, item_key)
)
ft_runs(
  id TEXT PRIMARY KEY, kind TEXT NOT NULL,   -- batch | change_check | refresh
  started_at TEXT NOT NULL, finished_at TEXT,
  status TEXT NOT NULL,                      -- running | ok | partial | error
  docs_seen INTEGER, docs_inserted INTEGER, versions_inserted INTEGER, files_inserted INTEGER,
  summary TEXT                               -- JSON: counts per status + per-document errors
)
```

### 5.2 One document table and one file table per source (identical shape)
```sql
ft_normativos(
  item_key TEXT NOT NULL, content_hash TEXT NOT NULL,
  ft_run_id TEXT NOT NULL REFERENCES ft_runs(id),
  endpoint TEXT NOT NULL, tipo TEXT NOT NULL, numero TEXT NOT NULL,
  versao_normativo REAL, revogado INTEGER, cancelado INTEGER,
  has_text INTEGER NOT NULL,       -- Texto ≥ min_text_chars after stripping HTML
  raw TEXT NOT NULL,               -- conteudo[0] verbatim JSON
  fetched_at TEXT NOT NULL,
  version_status TEXT NOT NULL DEFAULT 'current',  -- current | deprecated
  deprecated_at TEXT, superseded_by TEXT,
  PRIMARY KEY (item_key, content_hash)
);  -- + partial unique index on item_key WHERE version_status='current'
ft_normativos_files(
  item_key TEXT NOT NULL, file_name TEXT NOT NULL, content_hash TEXT NOT NULL,
  doc_version INTEGER, variant TEXT,   -- from vN_X
  url TEXT NOT NULL, bytes BLOB NOT NULL, size INTEGER NOT NULL,
  ft_run_id TEXT NOT NULL, fetched_at TEXT NOT NULL,
  version_status TEXT NOT NULL DEFAULT 'current', deprecated_at TEXT, superseded_by TEXT,
  PRIMARY KEY (item_key, file_name, content_hash)
);
```
Estimated size: ~61k JSON documents averaging ~8 KB (≈0.5 GB) plus ~3–4k PDFs (≈0.3–0.5 GB).

## 6. Non-functional
- First load ≈ 18 h at 1 req/s (measured: 17.7 h of batch time, see §11). The app stays usable during it, and `bacen_rss` polls are not delayed by more than one request slot.
- A crash loses at most the document being fetched. Each document is committed on its own.
- Every write is one transaction per document (document version + state).

## 7. Decisions
- D2 (idea doc): normativos full text is fetched now.
- D5 (idea doc): this is the first of four features: `bacen_fulltext` → `bacen_cadastro` → `bacen_refined` → `bacen_search`.
- Q1: store only the latest consolidated PDF, and only for documents without text. Downloading every PDF version is a follow-up.
- Q2: re-fetch **only when BCB signals a change**, through the modification-ordered search (F12, §4.5). No blind periodic refresh (`refresh_days = 0`).
- Q3: a separate `/bko/fulltext` status page, linked from the nav.
- Q4: one table per stream: `ft_atosecomunicados`, `ft_normativos`, each with a `_files` table.

## 8. Open questions
None. Q1–Q4 were answered on 2026-12-04 and are recorded in §7.

## 9. Acceptance Tests

```gherkin
Feature: BACEN full text

  Background:
    Given the raw database contains the bacen_rss tables
    And the fake BCB server serves the captured full-text fixtures

  # --- setup ---
  Scenario: S01 Schema and seed on first start
    Given the bacen_fulltext migrations have never run
    When the app starts
    Then the tables ft_sources, ft_settings, ft_state and ft_runs exist
    And ft_sources contains "atosecomunicados" and "normativos"
    And the tables ft_atosecomunicados, ft_atosecomunicados_files, ft_normativos and ft_normativos_files exist

  Scenario: S02 Feature can be disabled
    Given ft_settings.enabled is "0"
    When the scheduler ticks
    Then no full-text request is made

  # --- queue ---
  Scenario: S03 New feed rows become pending
    Given rss_atosecomunicados has a current row with item_key "136740" and no ft_state row
    When the scheduler ticks
    Then the document "136740" is fetched

  Scenario: S04 Priority order
    Given pending documents from department "DEMAB" published today
    And pending documents from department "DEORF" published in 1999
    And pending normativos published yesterday
    When a batch is selected
    Then the "DEORF" documents come first, then the normativos, then the "DEMAB" documents

  Scenario: S05 Batch size
    Given 120 pending documents and ft_settings.batch_size is "50"
    When the scheduler ticks once
    Then exactly 50 documents are fetched

  Scenario: S06 Resume after restart
    Given 30 of 100 pending documents were stored before the process stopped
    When the app starts again
    Then only the remaining 70 documents are fetched

  # --- fetching ---
  Scenario Outline: S07 Endpoint chosen by type
    Given a pending document of type "<tipo>" number "<numero>"
    When it is fetched
    Then the request goes to "<endpoint>" with p1 "<tipo>" and p2 "<numero>"

    Examples:
      | tipo              | numero | endpoint          |
      | Comunicado        | 46335  | exibeoutrasnormas |
      | Ato do Presidente | 1394   | exibeoutrasnormas |
      | Decisão Conjunta  | 20     | exibeoutrasnormas |
      | Resolução BCB     | 609    | exibenormativo    |
      | Carta Circular    | 2038   | exibenormativo    |

  Scenario: S08 Number normalisation
    Given a JSON row with NumeroOWSNMBR "46335.0000000000"
    When it is fetched
    Then p2 is "46335"

  Scenario: S09 Atom-only rows
    Given an Atom row whose link is "https://www.bcb.gov.br//estabilidadefinanceira/exibenormativo?tipo=Resolu%C3%A7%C3%A3o%20BCB&numero=613"
    When it is fetched
    Then p1 is "Resolução BCB" and p2 is "613"

  Scenario: S10 Fallback to the other endpoint
    Given a document of an unknown type "Resolução Nova"
    And exibenormativo returns an empty conteudo
    And exibeoutrasnormas returns the document
    When it is fetched
    Then the document is stored with endpoint "exibeoutrasnormas"
    And the run summary has a warning "unknown_type:Resolução Nova"

  Scenario: S11 Id mismatch is rejected
    Given the endpoint returns a document whose Id is "99999" for item_key "136740"
    When it is fetched
    Then nothing is stored in ft_atosecomunicados
    And ft_state for "136740" has status "id_mismatch"

  Scenario: S12 Not found on both endpoints
    Given both endpoints return an empty conteudo for item_key "40000"
    When it is fetched
    Then ft_state for "40000" has status "not_found"
    And next_attempt_at is in the future

  # --- storage & versioning ---
  Scenario: S13 Store the document verbatim
    When Comunicado 46335 is fetched
    Then ft_atosecomunicados has one current row for item_key "136740"
    And raw equals conteudo[0] of the response
    And has_text is 1
    And ft_state status is "done" and source_content_hash equals the feed row's content_hash

  Scenario: S14 Unchanged re-fetch adds nothing
    Given Resolução BCB 2 is stored
    When it is fetched again with an identical response
    Then no new row is inserted
    And ft_state.last_fetched_at is updated

  Scenario: S15 Amended normativo creates a new version
    Given Resolução BCB 2 is stored with VersaoNormativo 4
    When it is re-fetched and the response has VersaoNormativo 5 and a different Texto
    Then a new current row is inserted with versao_normativo 5
    And the previous row is "deprecated" with superseded_by set to the new content_hash
    And both changes happen in one transaction

  Scenario: S16 Feed row version triggers a re-fetch
    Given item_key "51108" is stored and ft_state.source_content_hash is "h1"
    When bacen_rss stores a new version of the feed row with content_hash "h2"
    And the scheduler ticks
    Then the document "51108" is fetched again
    And ft_state.source_content_hash becomes "h2"

  # --- PDFs ---
  Scenario: S17 Document without text gets its latest consolidated PDF
    Given Carta Circular 2038 has Texto "" and Documentos "C_Circ_2038_v1_O.pdf;173#;C_Circ_2038_v2_L.pdf;174#;"
    When it is fetched
    Then "https://normativos.bcb.gov.br/Lists/Normativos/Attachments/39798/C_Circ_2038_v2_L.pdf" is downloaded
    And ft_normativos_files has a current row with doc_version 2 and variant "L"
    And ft_state status is "pdf_only"

  Scenario Outline: S18 PDF selection rule
    Given Documentos is "<documentos>"
    Then the selected file is "<file>"

    Examples:
      | documentos                                                    | file          |
      | X_v1_O.pdf;1#;X_v2_L.pdf;2#;                                   | X_v2_L.pdf    |
      | X_v1_O.pdf;1#;X_v2_L.pdf;2#;X_v2_P.pdf;3#;X_v3_P.pdf;4#;       | X_v3_P.pdf    |
      | X_v1_O.pdf;1#;                                                 | X_v1_O.pdf    |
      | X_v2_P.pdf;1#;X_v2_L.pdf;2#;X_v2_O.pdf;3#;                     | X_v2_L.pdf    |

  Scenario: S19 Documents with text do not download PDFs
    Given Resolução Conjunta 1 has Texto with 53,000 characters and 19 PDFs in Documentos
    When it is fetched
    Then no PDF is downloaded

  Scenario: S20 Non-PDF response is rejected
    Given the PDF URL returns status 200 with an HTML body
    When the PDF is fetched
    Then nothing is stored in ft_normativos_files
    And ft_state status is "error" with last_error "not_a_pdf"

  # --- refresh & retries ---
  Scenario: S21 A changed normativo is re-fetched
    Given the previous change check stored the head "53066,53065,53034,…" for "normativos"
    And BCB amended Resolução BCB 229 (item_key "51805"), so it is now listed above "53066"
    When the change check runs
    Then ft_state for "51805" has status "changed"
    And "51805" is fetched in the next batch, before the historical backlog
    And if its content differs, a new version is stored (S15)

  Scenario: S22 Unchanged documents are never re-fetched
    Given Comunicado 46335 and Resolução BCB 609 were stored 400 days ago
    And neither is listed above the previous head by any change check
    When the scheduler ticks with no pending documents
    Then neither is fetched

  Scenario: S22a Stop rule needs the 3 highest-ranked unseen previous keys
    Given the previous head was "A,B,C,D,E"
    And the current modification order is "X,A,Y,B,C,D,E"
    When the change check runs
    Then "X", "A" and "Y" are marked as changed
    And the walk stops at "B,C,D"
    And the new head stored is "X,A,Y,B,C,…"

  Scenario: S22a' Modified documents that keep their previous order are found
    Given the previous head was "A,B,C,D,E,F"
    And the current modification order is "B,C,D,A,E,F,G"
    When the change check runs
    Then "B", "C" and "D" are marked as changed
    And the walk stops at "A,E,F"

  Scenario: S22b First change check only records the head
    Given ft_change_state has no row for "atosecomunicados"
    When the change check runs
    Then the head is stored
    And no document is marked as changed

  Scenario: S22c Changed keys unknown to the feed table are ignored
    Given the change check lists item_key "53070" that is not yet in rss_normativos
    When the change check runs
    Then no ft_state row is created for "53070"
    And it is fetched later, once bacen_rss stores it (S03)

  Scenario: S22d Page limit
    Given change_max_pages is "20" and the stop point is not found in 20 pages
    When the change check runs
    Then the walk stops after 20 pages
    And every listed key is marked as changed
    And the ft_runs summary has the warning "change_check_page_limit"

  Scenario: S22e Change check cadence
    Given change_check_minutes is "60" and the last check ran 59 minutes ago
    When the scheduler ticks
    Then no change-check request is made

  Scenario: S23 Failed documents back off without blocking
    Given item_key "40000" failed 3 times
    And 10 other documents are pending
    When the scheduler ticks
    Then the 10 documents are fetched
    And "40000" is not fetched before its next_attempt_at

  # --- politeness ---
  Scenario: S24 Shared rate limit with bacen_rss
    Given rate_limit_per_sec is 1
    And bacen_rss is polling while a full-text batch runs
    Then requests to www.bcb.gov.br from both features never exceed 1 per second together

  Scenario: S25 PDF host has its own limiter
    Given a batch fetches JSON from www.bcb.gov.br and PDFs from normativos.bcb.gov.br
    Then each host is limited separately at rate_limit_per_sec

  # --- isolation & observability ---
  Scenario: S26 bacen_rss tables are never written
    When a full batch runs
    Then no row of any rss_* table is inserted, updated or deleted

  Scenario: S27 Run log
    When a batch of 50 documents finishes with 48 stored, 1 not_found and 1 pdf_only
    Then an ft_runs row exists with status "ok", docs_seen 50
    And its summary lists counts per status and the item_key of the not_found document

  Scenario: S28 Status page
    Given 10,000 of 61,179 documents are stored
    When I open /bko/fulltext
    Then I see per source: done, pdf_only, pending, not_found, error and an estimated time remaining
    And the table refreshes every 10 seconds
```

## 10. Plan outline (detailed in `docs/plans/` once this spec is signed off)
1. Fixtures: capture JSON for each type from both endpoints, plus 2 PDFs and an empty `conteudo`.
2. Domain: type→endpoint map, number normalisation, Atom link parsing, PDF selection, hash, tiering.
3. Store: migrations, per-source DDL, queue query, versioned insert.
4. Adapters: full-text fetcher (JSON) and PDF fetcher on the shared client.
5. Service + scheduler: batch, change check (stop rule), backoff.
6. Status page `/bko/fulltext`.
7. Wiring in `cmd/web`, integration test, live run.

## 11. Live load results (2026-12-04 → 2026-12-06)

| | Atos e comunicados | Normativos | Total |
|---|---:|---:|---:|
| Feed items | 46,251 | 14,930 | 61,181 |
| `done` (text stored) | 46,251 | 12,692 | 58,943 |
| `pdf_only` (PDF stored, no text) | 0 | 2,238 | 2,238 |
| `not_found` / `id_mismatch` / `error` | 0 | 0 | 0 |
| PDFs stored | 0 | 2,238 (550 MB, largest 14 MB) | 2,238 |

- **Runs:** 1,224 batches (1,222 `ok`, 2 `partial`) and 34 change checks, all `ok`. The 2 partial batches had 8 transient `HTTP 400` responses from `exibeoutrasnormas`. Every one succeeded on a later attempt, and no document ended up with `attempts > 1` in its final state.
- **Time:** 17.7 h of batch time for 61,189 fetches (≈ 0.96 docs/s). Wall clock was 33 h (first batch 2026-12-04 23:35 UTC, last 2026-12-06 08:56 UTC) because of idle time between scheduler ticks. That beats the 26 h estimate from the smoke runs, so no concurrent workers are needed.
- **No new versions** during the load. Every document has exactly one current row.
- **DB size:** 257 MB before → 1.22 GB after. About 550 MB of that is PDF bytes.
