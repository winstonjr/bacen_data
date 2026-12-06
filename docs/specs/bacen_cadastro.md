# Spec: BACEN Cadastro (raw layer, registry enrichment)

> Status: approved 2026-12-06 · Idea: `docs/ideas/bacen_refined_layer.md` (§2.5, §4.1 item 2, decisions D3, D5)
> Depends on: nothing in other features. It reuses the shared `bcbhttp.Client` (rate limit) that `cmd/web` already injects.

## 1. Goal

Store BCB's open registry data raw and with history, so that `bacen_refined` can:
- confirm an institution's **type** (segment) instead of guessing it from the name;
- resolve a name in a document to a **CNPJ raiz**, including old names (institutions get renamed);
- know whether an institution was **operating**, in liquidation or inactive at a document's date;
- link institutions through **conglomerados**, S1–S5 and type of control, plus BaaS relations.

This is a raw layer. Rows are stored as BCB publishes them (trimmed), and every row keeps its source and period.
No classification happens here.

## 2. Research findings (probed 2026-12-06)

| # | Finding |
|---|---|
| C1 | **IF.data cadastro** (Olinda OData, host `olinda.bcb.gov.br`): `GET /olinda/servico/IFDATA/versao/v1/odata/IfDataCadastro(AnoMes=YYYYMM)?$format=json`. One response per quarter (03, 06, 09, 12), **from 2000-03 to 2026-06** (≈106 quarters). 202609 still returns an empty `value` today, so publication lags by roughly 5 months. Before 2000-03 it is empty. |
| C2 | IF.data rows have `CodInst` (= **CNPJ raiz**, 8 digits, e.g. TMB = `65815966`), `NomeInstituicao`, `DataInicioAtividade` (YYYYMM; `180001` = unknown), `Tcb` (B1, B2, B3S, B3C, B4, N1–N4), `Td` (I/C), `Tc` (1 público, 2 privado nacional, 3 controle estrangeiro), `SegmentoTb` (30 values: SCD, IP, SCFI, DTVM, Cooperativa de Crédito…; null for 4–5 rows), `Atividade`, `Uf`, `Municipio`, `Sr` (S1–S5, null for many), `CodConglomeradoFinanceiro`, `CodConglomeradoPrudencial`, `CnpjInstituicaoLider`, `Situacao`. |
| C3 | **IF.data is cumulative**: a quarter has about 5k rows (3,660 in 2000-03, 5,035 in 2026-06) and includes institutions that are no longer active. In 2026-06, `Situacao` is `A` 1,681, `I` 3,297, `F` 22, `LO` 19, `LE` 16. The docs only define A (em atividade) and I (inativa). F, LO and LE are undocumented but read as falência, liquidação ordinária and liquidação extrajudicial. |
| C4 | `Situacao` is not "operating today". TMB (approved in 2025, listed as operating in Unicad) is `I` in IF.data. IF.data and Unicad must be stored side by side and never merged in this layer. |
| C5 | **Unicad monthly files** ("Relação de Instituições em Funcionamento no País"). The file list comes from `GET https://www.bcb.gov.br/api/servico/sitebcb/Documentos/byListGuid?tronco=estabilidadefinanceira&guidLista=65fec4aa-6e59-417f-818d-03896b8f134b&ordem=DataDocumento%20desc&pasta=<pasta>` (the GUID comes from `.../conteudosite?identificador=relacao_instituicoes_funcionamento`). Each item has `Url`, `Nome`, `Tamanho`, `DataPublicacao` and `DataDocumento` (the month). |
| C6 | There are five folders (`pasta`): `Bancos_comerciais-multiplos-caixa` (230 files, 2007-09 → 2026-10), `Bancos-investimentos-desenvolvimento-sociedade-corretoras` (230, "SOCIEDADES": IP, SCD, SCFI, DTVM, CTVM, câmbio, SEP…), `Cooperativas-de-credito` (230), `Consorcios-adm` (230) and `Conglomerados` (185, 2011-06 → 2026-10; **2021 is missing from the list**). That makes ≈1,105 files, each ~50–160 KB zipped. |
| C7 | Each file is a ZIP holding **one spreadsheet** (two 2008 ZIPs also carry 12 stray nested ZIPs, which are ignored). A workbook can have **several sheets** (10 files), and every sheet with a header is parsed: `.xls` (BIFF) up to ~2019, `.xlsx` from ~2020. The layout is the same in both: ~9 title rows, a `Posição: dd.mm.yyyy` row, then a header row and data. Headers change slightly over the years (`CNPJ PARTIC` → `CNPJ PARTICIPANTE`, `DT. INICIO` → `DATA INÍCIO`; `MUNICIPIO IBGE` added later). Cells are padded with spaces. CNPJ appears either as text `00.066.670` or as a number that has lost its leading zeros (`5717134`). |
| C8 | Sedes columns: CNPJ, nome, segmento (not in the cooperativas file), endereço, complemento, bairro, CEP, cidade/município, UF, DDD, telefone, e-mail, site, município IBGE. Bancos also have `CARTEIRA COMERCIAL`. Cooperativas have `CLASSE` (Singular/Central/Confederação), `CRITÉRIO DE ASSOCIAÇÃO` (Livre Admissão…), `CATEG COOP SING` and `FILIAÇÃO` (the central they belong to). |
| C9 | Conglomerados columns: nome do conglomerado, classe (Privado Nacional…), CNPJ participante, nome participante, tipo participação (`LIDER`, `PARTICIPANTE`, `HOLDING NÃO IF`…), data início, UF. These are **financial** conglomerates until 2022-12 and **prudential** ones from 2023-01 (Res. 4.950/2021). |
| C10 | **Olinda `Instituicoes_em_funcionamento`** (current snapshot only, no history) has the same sedes data. It also has two sets that exist nowhere else: `TomadoresDeServicosBaas()` (3,717 rows: IF CNPJ raiz, tomador CNPJ raiz, start and end date, `"AINDA VIGENTE"` while active) and `DominiosVerificados` (1,875 rows: CNPJ, domain, domain type, conglomerado). |
| C11 | Unicad lists only institutions **operating** that month: about 1,720 now (SOCIEDADES 705, cooperativas 735, bancos 153, consórcios 130). IF.data covers inactive ones too. Together they give "operating in month M" (Unicad, from 2007-09) and "known since quarter Q" (IF.data, from 2000-03). |
| C12 | Change signal: each Unicad list item carries `DataPublicacao` and `Tamanho`, so a file is downloaded again only when one of them changes. IF.data has no change signal, so the last quarters are re-read and compared by hash. |
| C13 | Data volume: about 106 IF.data requests (~1.5 MB JSON each) and about 1,105 ZIPs (~110 MB). At 1 req/s per host, the first load takes ≈ 20–25 min. Olinda is a different host from `www.bcb.gov.br`, so it has its own rate-limit slot. |
| C14 | The files carry institutional contact data (phone, e-mail, address). This is public data and is stored as-is (decision D1 of the idea doc). **The repo is public, so in the fixtures every e-mail local part is masked with `x`** (they often carry staff names, e.g. `4260.NAME@BANK.COM.BR`). Domains, addresses and switchboard phones are institutional and are kept. |

## 3. Scope

In:
- IF.data cadastro for every quarter from 2000-03 on, plus new quarters as they appear.
- Every Unicad monthly file in the five folders, from 2007-09 on (2011-06 for Conglomerados). Store the ZIP as-is and parse its rows.
- Olinda BaaS relations and verified domains, kept as a snapshot with first-seen and last-seen dates.
- Two SQL views that answer "who is CNPJ raiz X" and "which names did X have" (§5.4).
- A status page at `/bko/cadastro`.

Out:
- IF.data financial reports (`IfDataValores`), balancetes and agências.
- Institutions in the authorisation process, and PSAV lists (not published as open data yet).
- Any matching of names in documents. That belongs to `bacen_refined`.
- The Olinda sedes endpoints: they duplicate the latest monthly file.

## 4. Behaviour

### 4.1 Sources
Each source is one row in `cad_sources`:

| source | kind | unit (`period`) |
|---|---|---|
| `ifdata_cadastro` | olinda_quarter | `YYYYMM` quarter |
| `unicad_bancos`, `unicad_sociedades`, `unicad_cooperativas`, `unicad_consorcios`, `unicad_conglomerados` | unicad_file | `YYYYMM` month |
| `olinda_baas`, `olinda_dominios` | olinda_snapshot | `current` |

### 4.2 Check cycle (scheduler)
At the first tick of every process start, then every `check_minutes` (default 1440, once a day). The due items are kept in memory until the next check, so a restart runs a check again (about 10 requests) instead of leaving due work waiting a day:
1. **Unicad:** fetch the list for each folder (5 requests). An item is due when no file is stored for `(source, period)`, or when its `DataPublicacao` or `Tamanho` differs from the stored one.
2. **IF.data:** due quarters are every quarter from `ifdata_from` to the current one that is not `done`, plus the last `ifdata_recheck` (default 2) `done` quarters. An empty `value` marks the quarter `empty`; it is tried again on the next cycle and is not an error.
3. **Snapshots:** BaaS and domains are fetched once per cycle.
4. Work through due items in this order: snapshots, newest periods first, at most `batch_size` (default 200) items per tick. Remaining items wait for the next tick (`tick_seconds`, default 60) until none are due.

### 4.3 Storing a Unicad file
1. Download the ZIP. It must contain exactly one `.xls` or `.xlsx`; otherwise the result is `parse_error`.
2. `sha256(zip)` equal to the current file's hash → only update `published_at` and `size` in the state.
3. Otherwise, in **one transaction**: insert the file version (the previous one becomes `deprecated`), parse all rows, insert them linked to the new file version, and update the state.
4. Parsing:
   - The header row is the first row whose first non-empty cell, normalised, is `CNPJ` (sedes) or `NOME CONGLOMERADO` / `NOME DO CONGLOMERADO` (conglomerados).
   - Every sheet with a header row is parsed, and rows keep their `sheet` name.
   - Columns are mapped by normalised header (upper case, no accents, spaces removed) through an alias table (plan §6). `ENDEREÇO ELETRÔNICO` means e-mail next to `SÍTIO NA INTERNET` and website next to `EMAIL`. Unknown columns are kept in `extra_json`.
   - `Posição: dd.mm.yyyy` becomes `posicao`. Separators may be `.`, `/`, `-` or `,` (`202603CONGLOMERADO` has "31,03,2026"), and the day and month may have one digit ("03.9.2007"). `posicao` is a file property: a sheet without its own Posição row (the stray `SCM` sheet) takes the file's, and it is NULL when the file has none. It is stored as written: a few files carry BCB typos (e.g. `201710SOCIEDADES` says 2017-01-31), and the period always comes from the listing.
   - Values are trimmed and inner runs of whitespace collapse to one space (cells are padded to fixed widths); empty strings become NULL.
   - Both readers return raw cell values: numbers without `.0` and dates as Excel serials, in `.xls` and `.xlsx` alike.
   - CNPJ is reduced to digits and left-padded to 8. A CNPJ that is not 8 digits after that marks the row `cnpj_invalid` and stores it anyway. An empty CNPJ marks the row `no_cnpj` with `cnpj_raiz` NULL: prudential conglomerados list foreign participants (funds, offshore entities) that have no CNPJ (53 rows in `102026CONGLOMERADO`). Only `cnpj_invalid` produces a run warning.
   - CEP keeps digits only and gets back the leading zero numeric cells lose ("6029900" → "06029900").
   - Dates become `YYYY-MM-DD`: Excel serials, `dd/mm/yyyy`, `dd.mm.yyyy`, `yyyy-mm-dd`, and `dd/mm/yy` (eight conglomerados files of 2019–2020; years 00–30 are 20yy, 31–99 are 19yy). A date that cannot be read is stored as written and marks the row `date_invalid`.
   - Rows with neither a valid CNPJ nor a name are skipped (blank lines and the "FONTE: …" footer).
5. A file that cannot be parsed keeps its ZIP stored, gets state `parse_error` with the message, and is retried only when the file changes or the parser version increases. The effective version is the higher of the code's parser version and the `parser_version` setting, so an operator can force a re-parse; re-parsing uses the stored ZIP and covers files the listing no longer shows.

### 4.4 Storing an IF.data quarter
One transaction per quarter. For each row, `content_hash = sha256(canonical JSON)`:
- same hash as the current row → skip;
- same hash as a deprecated row → restore it;
- otherwise → deprecate the current row and insert a new one.

A `CodInst` that was current in this quarter and is missing from the new response gets `removed_at` (not deleted).
This is the same append-only rule `bacen_rss` and `bacen_fulltext` use.

### 4.5 Snapshots
The rows of each snapshot are keyed as follows:
- BaaS: `cnpj_if + cnpj_tomador + data_inicio`;
- domains: `cnpj + dominio`. `dominio` is empty for "Sem domínio verificado" rows (~1,070 of 1,875), and CNPJ alone is unique among them.

Two rows with the same key, or a row missing a required key field, reject the whole response, so a format change can never collapse rows.

On each fetch:
- new key → insert with `first_seen_at`;
- same key, new hash → new version;
- seen → `last_seen_at = now`;
- key missing from the response → `removed_at = now`.

An empty or failed response never marks rows as removed.

### 4.6 Failures and politeness
- Every request goes through the shared `bcbhttp.Client` (per-host limiter, retries).
- Item failures are recorded in `cad_state` with `attempts` and `next_attempt_at = now + min(2^(attempts−1) h, 168 h)`. An item in `error` waits for its backoff even if the listing shows a new date or size (a file that never downloaded has no stored date, so it would otherwise look changed on every check). A parse error is not a fetch failure and has no backoff.
- Any failed item (fetch error, parse error, failed folder listing) makes the run `partial`. `error` is reserved for a run aborted by a persistence failure; its unprocessed items stay queued.
- A shutdown mid-item marks the run interrupted, not `error` (same rule as `bacen_fulltext`).

## 5. Data model (in `raw_bc_rss.db`, migration namespace `bacen_cadastro`, prefix `cad_`)

### 5.1 Control tables
```sql
cad_sources(source TEXT PRIMARY KEY, kind TEXT NOT NULL, pasta TEXT, active INTEGER NOT NULL DEFAULT 1)
cad_settings(key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TEXT NOT NULL)  -- missing keys are seeded at start; existing values are never overwritten
  -- enabled=1, check_minutes=1440, tick_seconds=60, batch_size=200,
  -- ifdata_from=200003, ifdata_recheck=2, parser_version=1
cad_state(source TEXT, period TEXT, status TEXT CHECK (status IN ('done','empty','parse_error','error')),
  published_at TEXT, size INTEGER, content_hash TEXT, rows INTEGER, parser_version INTEGER,
  attempts INTEGER NOT NULL DEFAULT 0, next_attempt_at TEXT, last_error TEXT, last_http_status INTEGER,
  fetched_at TEXT, PRIMARY KEY (source, period))
cad_runs(id TEXT PRIMARY KEY, kind TEXT CHECK (kind IN ('check','batch')), started_at, finished_at,
  status TEXT CHECK (status IN ('running','ok','partial','error')), items_seen, items_changed,
  rows_inserted, summary TEXT)
```

### 5.2 Unicad
```sql
cad_unicad_files(source, period, file_name, url, published_at, size, inner_name, sha256, bytes BLOB,
  run_id, fetched_at, version_status DEFAULT 'current', deprecated_at,
  PRIMARY KEY (source, period, sha256))                      -- one current per (source, period)

cad_unicad_sedes(source, period, file_sha256, sheet, row_no, posicao, cnpj_raiz, nome, segmento,
  endereco, complemento, bairro, cep, municipio, uf, ddd, telefone, email, site, municipio_ibge,
  carteira_comercial, cod_compensacao, tipo_cooperativa, classe, criterio_associacao, categoria_coop, filiacao,
  flags, extra_json, PRIMARY KEY (source, period, file_sha256, sheet, row_no))

cad_unicad_conglomerados(period, file_sha256, sheet, row_no, posicao, tipo_conglomerado /* financeiro|prudencial */,
  conglomerado, classe, cnpj_raiz, participante, tipo_participacao, data_inicio, uf,
  flags, extra_json, PRIMARY KEY (period, file_sha256, sheet, row_no))
```
The current rows are those whose `file_sha256` belongs to the current file of that `(source, period)`.
Indexes: `(cnpj_raiz, period)` on both row tables, and a covering index `(source, period, sha256, version_status)` on `cad_unicad_files`, so that joining rows to their current file never reads the rows that hold the ZIP bytes.
`cnpj_raiz` is NULL for `no_cnpj` rows. `flags` is comma-separated; `extra_json` is an object keyed by header text.
If BCB publishes an older file again (same sha256), that stored file is made current again; it is not inserted twice.

### 5.3 IF.data and snapshots
```sql
cad_ifdata_cadastro(period, cnpj_raiz, nome, data_inicio_atividade, tcb, td, tc, segmento, atividade,
  uf, municipio, sr, cod_conglomerado_financeiro, cod_conglomerado_prudencial, cnpj_lider, situacao,
  raw_json, content_hash, run_id, fetched_at, version_status DEFAULT 'current', deprecated_at, removed_at,
  PRIMARY KEY (period, cnpj_raiz, content_hash))            -- one current per (period, cnpj_raiz)

cad_snapshot_rows(source, row_key, content_hash, raw_json, cnpj_raiz, first_seen_at, last_seen_at,
  removed_at, version_status DEFAULT 'current', PRIMARY KEY (source, row_key, content_hash))
```

### 5.4 Views (read-only conveniences for `bacen_refined` and `bacen_search`)
Helper views: `cad_unicad_sedes_current`, `cad_unicad_conglomerados_current` (rows of current files) and `cad_ifdata_current` (current and not removed).
The two main views avoid window functions so that a filter on `cnpj_raiz` reaches the indexes. With the full Unicad history loaded (540,740 rows), a lookup takes ~1 ms and a full scan of `cad_instituicao` takes ~50 ms.
- `cad_instituicao` has one row per `cnpj_raiz` with:
  - latest name and segment (latest Unicad month if present there, otherwise latest IF.data quarter);
  - `em_funcionamento` (in the latest Unicad month of its folder), `situacao_ifdata`, `sr`, `tc`;
  - `primeiro_periodo` and `ultimo_periodo` seen in each source.
- `cad_nome_historico` has `(cnpj_raiz, nome, fonte, primeiro_periodo, ultimo_periodo)`, one row per distinct trimmed upper-case name.

## 6. Non-functional
- First load ≈ 20–25 min (measured: 29 min including the 60 s pauses between batches, §11). It never delays `bacen_rss` polls by more than one request slot per host.
- A crash loses at most the item being fetched. Each file or quarter is committed on its own.
- Parsing is a pure function from (bytes, parser_version) to rows, tested against fixtures from both eras.
- It adds ~110 MB of ZIPs plus ~1M rows to the DB.

## 7. Decisions (already settled)
| # | Decision |
|---|---|
| K1 | Both IF.data and Unicad, stored side by side; they disagree (C4) and that is fine in a raw layer. |
| K2 | Same DB, same append-only versioning and same shared HTTP client as the other raw features. |
| K3 | Contact data is stored unmasked (public data, idea doc D1); fixtures are sanitised (public repo). |
| K4 | The key is always the CNPJ raiz (8 digits). Neither source publishes the full 14-digit CNPJ. |

## 8. Open questions
None. The answers from 2026-12-06 are now decisions K5–K8:

| # | Decision |
|---|---|
| K5 | Old `.xls` files: tested first. **`github.com/sergrom/xls-reader` parsed 655/655** (`extrame/xls` panics; `shakinm/xlsReader` corrupts long strings), so they are parsed. Details in plan §6. Files a future reader cannot read stay `parse_error`. |
| K6 | **Keep the ZIP bytes** in `cad_unicad_files`. |
| K7 | **Create the views** `cad_instituicao` and `cad_nome_historico` in this feature. |
| K8 | **Separate `/bko/cadastro` page** with a CNPJ-raiz lookup. |

## 9. Acceptance Tests

```gherkin
Feature: BACEN cadastro

  Background:
    Given the raw database exists
    And the fake BCB server serves the captured cadastro fixtures

  # --- setup ---
  Scenario: K01 Schema and seed on first start
    Given the bacen_cadastro migrations have never run
    When the app starts
    Then the tables cad_sources, cad_settings, cad_state, cad_runs, cad_unicad_files, cad_unicad_sedes, cad_unicad_conglomerados, cad_ifdata_cadastro and cad_snapshot_rows exist
    And cad_sources contains the 8 sources of §4.1
    And the views cad_instituicao and cad_nome_historico exist

  Scenario: K02 Disabled
    Given cad_settings.enabled is "0"
    When the scheduler ticks
    Then no cadastro request is made

  # --- Unicad listing and change detection ---
  Scenario: K03 Unknown files are due
    Given the Conglomerados list has 3 files and none is stored
    When a check runs
    Then the 3 files are downloaded, newest first

  Scenario: K04 Unchanged file is not downloaded again
    Given "202610SOCIEDADES.zip" is stored with the DataPublicacao and Tamanho the list shows
    When a check runs
    Then the file is not downloaded

  Scenario: K05 Republished file with new content
    Given "202610SOCIEDADES.zip" is stored
    And the list now shows a later DataPublicacao and the server returns different bytes
    When a check runs
    Then a new file version is current and the old one is deprecated
    And the current sedes rows for ("unicad_sociedades", "202610") come from the new file
    And the old rows are still in cad_unicad_sedes

  Scenario: K06 Republished file with identical bytes
    Given the list shows a later DataPublicacao but the server returns the same bytes
    When a check runs
    Then no new file version or rows are inserted
    And cad_state.published_at is updated

  Scenario: K07 Batch limit
    Given 500 files are due and batch_size is 200
    When the scheduler ticks
    Then 200 items are processed
    And the next tick processes the next 200

  # --- parsing ---
  Scenario: K08 Parse a modern xlsx sedes file
    When the fixture "202610SOCIEDADES.zip" is parsed
    Then the row for CNPJ raiz "65815966" has nome "TMB SOCIEDADE DE CRÉDITO DIRETO S.A." and segmento "Sociedade de Crédito Direto"
    And posicao is "2026-10-30"
    And no value has leading or trailing spaces

  Scenario: K09 Parse an old xls sedes file
    When the fixture "200709SOCIEDADES.zip" is parsed
    Then it returns rows with cnpj_raiz, nome and segmento
    And posicao is a date in September 2007

  Scenario: K10 Header aliases across years
    Given the 2022 conglomerados header "CNPJ PARTIC" / "DT. INICIO"
    And the 2026 header "CNPJ PARTICIPANTE" / "DATA INÍCIO"
    When both are parsed
    Then both fill cnpj_raiz and data_inicio

  Scenario: K11 Numeric CNPJ is padded
    Given a conglomerados row whose CNPJ cell is the number 5717134
    When it is parsed
    Then cnpj_raiz is "05717134"

  Scenario: K12 Cooperativa-specific columns
    When the fixture "202610COOPERATIVAS.zip" is parsed
    Then rows have classe, criterio_associacao, categoria_coop and filiacao

  Scenario: K13 Conglomerado type by period
    When conglomerados files for "202212" and "202301" are parsed
    Then tipo_conglomerado is "financeiro" for 202212 and "prudencial" for 202301

  Scenario: K14 Unknown column is kept
    Given a sedes file with an extra column "NOVA COLUNA"
    When it is parsed
    Then each row's extra_json contains "NOVA COLUNA"

  Scenario: K15 Unparseable file
    Given a ZIP that contains no spreadsheet
    When it is processed
    Then the ZIP is stored
    And cad_state.status is "parse_error" with the reason
    And the run is "partial"

  Scenario: K16 Parser upgrade reprocesses parse errors
    Given a file in "parse_error" stored with parser_version 1
    When parser_version becomes 2 and a check runs
    Then the stored ZIP is parsed again without downloading it

  # --- IF.data ---
  Scenario: K17 Backfill quarters
    Given ifdata_from is "202503" and today is 2026-12-06
    When a check runs
    Then quarters 202503 through 202612 are requested

  Scenario: K18 Unpublished quarter is empty, not an error
    Given IF.data returns an empty value for 202609
    When it is processed
    Then cad_state.status for 202609 is "empty"
    And it is requested again on the next check
    And the run is "ok"

  Scenario: K19 Recheck the last quarters
    Given quarters up to 202606 are done and ifdata_recheck is 2
    When a check runs
    Then 202603 and 202606 are requested again
    And older done quarters are not

  Scenario: K20 IF.data row changed in place
    Given 202606 is stored and the server now returns TMB with Situacao "A"
    When 202606 is processed
    Then a new current row for ("202606", "65815966") has situacao "A"
    And the previous row is deprecated
    And unchanged rows are not duplicated

  Scenario: K21 IF.data row disappears
    Given CNPJ raiz "11111111" is current in 202606 and missing from the new response
    When 202606 is processed
    Then that row gets removed_at and is not deleted

  # --- snapshots ---
  Scenario: K22 BaaS snapshot lifecycle
    Given the BaaS snapshot stored a relation A→B yesterday
    When today's response no longer contains A→B and adds C→D
    Then A→B gets removed_at
    And C→D is inserted with first_seen_at today

  Scenario: K23 Failed snapshot does not remove rows
    Given the BaaS endpoint returns HTTP 500
    When a check runs
    Then no snapshot row gets removed_at
    And the run is "partial"

  # --- failures ---
  Scenario: K24 Backoff on download failure
    Given a file download fails for the 3rd time
    Then next_attempt_at is 4 hours later
    And the file is not retried before that

  Scenario: K25 Shutdown mid-item
    Given a batch is running
    When the app is stopped during a download
    Then the run is not "error"
    And it has the warning "interrupted"
    And nothing is half-written

  # --- views ---
  Scenario: K26 Institution view
    Given TMB is in unicad_sociedades for 202610 and in IF.data for 202606
    When cad_instituicao is queried for "65815966"
    Then nome is "TMB SOCIEDADE DE CRÉDITO DIRETO S.A."
    And segmento is "Sociedade de Crédito Direto"
    And em_funcionamento is true
    And situacao_ifdata is "I"
    And sr is "S5"

  Scenario: K27 Name history
    Given CNPJ raiz "X" appears as "ALFA DTVM LTDA" in 2010 files and as "BETA DTVM S.A." from 2015
    When cad_nome_historico is queried for "X"
    Then it returns both names with their first and last periods

  # --- shared client and page ---
  Scenario: K28 Shared rate limit
    Given bacen_rss, bacen_fulltext and bacen_cadastro run at the same time
    Then requests to www.bcb.gov.br from all three never exceed the configured rate

  Scenario: K29 Status page
    When I open /bko/cadastro
    Then I see each source with periods done, empty, parse_error and error, and its latest period
    And the latest runs
    And the sidebar links /bko/feeds, /bko/fulltext and /bko/cadastro
    And searching "65815966" shows TMB's row from cad_instituicao
```

## 10. Plan outline (detailed in `docs/plans/` once this spec is approved)
1. **Spike:** download all `.xls` files into the scratchpad, then parse them with the chosen library and with `excelize` (for `.xlsx`). Report failures. Capture sanitised fixtures (`scripts/capture_cadastro_fixtures.sh`).
2. **Domain:** periods and quarters, header normalisation and alias table, CNPJ normalisation, row hashing, due-item selection.
3. **Parsers:** sedes and conglomerados over `xls` and `xlsx` (pure, fixture-tested).
4. **Store:** migrations, versioned inserts, file versions, snapshots, views.
5. **Adapters:** Unicad list and download, IF.data quarter, Olinda snapshots, all through the shared client.
6. **Service and scheduler:** check, batch, backoff, interruption.
7. **Status page** `/bko/cadastro` with lookup. Wire it in `cmd/web`, add an end-to-end test, do a live load and record the results in §11.

## 11. Live load results (2026-12-06)

The first load ran in the live app on :8080, next to `bacen_rss` and `bacen_fulltext`, sharing the client and its rate limit.

**Smoke test (H1).** The first check rejected all 5 Unicad folder listings with "period 201810 listed twice". BCB dates the 201811 files `2018-11-01T02:00:00Z` although Brazil was still on UTC−3 that day (its DST began on 4 November 2018), so a fixed UTC−3 zone, or even `America/Sao_Paulo`, reads them as October. `DataDocumento` is now rounded to the nearest UTC day; all 1,105 live items get unique months that match their `Titulo`. The restart for that fix also showed that a shutdown landing inside a save was recorded as `error`. It is now `interrupted` (K25). That run stays in the history as `error`; nothing was half-written.

**Load (H2).** After the fix: one check (1,183 items due) and 6 batches, from 14:40 to 15:09 UTC.

| | |
|---|---|
| Wall clock | 28 min 47 s (23 min 30 s in batches; the rest is the 60 s tick pause after each batch) |
| Batch pace | ~200 items in 3.5–4.3 min (~0.85 items/s at 1 req/s per host) |
| Errors | 0 fetch errors, 0 parse errors |

| Source | Periods done | Rows |
|---|---|---|
| `unicad_bancos` | 230 | 36,490 |
| `unicad_sociedades` | 230 | 110,098 |
| `unicad_cooperativas` | 230 | 252,326 |
| `unicad_consorcios` | 230 | 45,103 |
| `unicad_conglomerados` | 185 | 96,723 |
| `ifdata_cadastro` | 106 quarters (200003–202606); 202609 and 202612 `empty` | 463,673 |
| `olinda_baas` | snapshot | 3,717 |
| `olinda_dominios` | snapshot | 1,875 |

- Unicad: 1,105 files (83.5 MB of ZIPs stored) and 540,740 rows, the same totals as the local sweep. Warnings: only `zip_extra_entries` for 200803 and 200805 SOCIEDADES (12 nested ZIPs each, ignored as planned).
- `cad_instituicao`: 5,565 institutions, 1,739 operating in the latest month of their folder (C11 expected ~1,720). `cad_nome_historico`: 24,955 rows.
- Database: 1.22 GB → 1.99 GB (+0.78 GB).
- Queries on the live database: lookup page ~2 ms end to end; full scan of `cad_instituicao` 56 ms, of `cad_nome_historico` 0.9 s.
