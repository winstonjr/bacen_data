# Plan: BACEN Cadastro (raw layer, registry enrichment)

> Spec: `docs/specs/bacen_cadastro.md` (approved 2026-12-06) · Checklist: `docs/tasks/bacen_cadastro.md`
> Branch: `feat/bacen-cadastro` from `uat` · Slice: `features/bacen_cadastro/`

## 0. Scenario index

Every task lists the scenarios it must make pass. IDs follow `## 9. Acceptance Tests` of the spec.

| ID | Scenario | ID | Scenario |
|---|---|---|---|
| K01 | Schema and seed on first start | K16 | Parser upgrade reprocesses parse errors |
| K02 | Disabled | K17 | Backfill quarters |
| K03 | Unknown files are due | K18 | Unpublished quarter is empty, not an error |
| K04 | Unchanged file is not downloaded again | K19 | Recheck the last quarters |
| K05 | Republished file with new content | K20 | IF.data row changed in place |
| K06 | Republished file with identical bytes | K21 | IF.data row disappears |
| K07 | Batch limit | K22 | BaaS snapshot lifecycle |
| K08 | Parse a modern xlsx sedes file | K23 | Failed snapshot does not remove rows |
| K09 | Parse an old xls sedes file | K24 | Backoff on download failure |
| K10 | Header aliases across years | K25 | Shutdown mid-item |
| K11 | Numeric CNPJ is padded | K26 | Institution view |
| K12 | Cooperativa-specific columns | K27 | Name history |
| K13 | Conglomerado type by period | K28 | Shared rate limit |
| K14 | Unknown column is kept | K29 | Status page |
| K15 | Unparseable file | | |

## 1. Target layout

```
features/
  common/view/nav.go                    # + SectionCadastro ("/bko/cadastro")
  bacen_cadastro/
    domain/
      source.go                         # Source, Kind (olinda_quarter|unicad_file|olinda_snapshot), SeedSources, pasta per source
      settings.go                       # defaults + ParseSettings (cad_settings)
      period.go                         # Quarter math, QuartersBetween(from, now), Month from DataDocumento
      cnpj.go                           # NormalizeRaiz(cell) → 8 digits / invalid flag
      header.go                         # Normalize(header), alias table → canonical column, Kind detection
      rows.go                           # Sede, Conglomerado, IFDataRow, SnapshotRow (+ key), canonical hash
      due.go                            # Due(listItem, state, parserVersion), IFData due quarters, ordering, backoff
      summary.go                        # RunSummary (counts, errors, warnings incl. interrupted)
    parse/                              # pure: (zip bytes, parserVersion) → File{inner, posicao, rows}
      zip.go                            # exactly one .xls/.xlsx
      sheet.go                          # Sheet interface: rows of strings (xls and xlsx readers behind it)
      xlsx.go                           # excelize
      xls.go                            # github.com/sergrom/xls-reader (chosen by the spike, §6)
      sedes.go, conglomerados.go        # header row, Posição, mapping, trimming, footers, extra_json
      testdata/                         # sanitised fixtures: modern + old sedes, cooperativas, conglomerados 2022/2026
    port/input/input.go                 # Cadastro (Bootstrap, Check, RunBatch), Status (Snapshot, Lookup)
    port/output/output.go               # Getter, SettingsRepo, StateRepo, FileRepo, IFDataRepo, SnapshotRepo,
                                        #   RunLog, StatusReader, UnicadLister, Downloader, IFDataFetcher, SnapshotFetcher
    store/
      migrations/001_init.sql           # cad_sources (seeded), cad_settings, cad_state, cad_runs,
                                        #   cad_unicad_files, cad_unicad_sedes, cad_unicad_conglomerados,
                                        #   cad_ifdata_cadastro, cad_snapshot_rows, indexes
      migrations/002_views.sql          # cad_instituicao, cad_nome_historico
      state.go, files.go, ifdata.go, snapshots.go, runs.go, status.go
    adapter/output/
      unicad/unicad.go                  # list (byListGuid) + download
      olinda/ifdata.go                  # IfDataCadastro(AnoMes)
      olinda/snapshot.go                # TomadoresDeServicosBaas(), DominiosVerificados
      testdata/                         # list JSON per folder, IF.data quarter (trimmed), snapshots (trimmed)
    service/
      service.go, check.go (due items), batch.go (process items), unicad.go, ifdata.go, snapshot.go, status.go
    sync/scheduler.go                   # tick: enabled? → check if due → one batch; no overlap
    adapter/input/
      controller/routes.go              # GET /bko/cadastro, /bko/cadastro/table, /bko/cadastro/lookup?cnpj=
      view/cadastro.templ, model.go
cmd/web/app.go                          # wire: same *bcbhttp.Client, cadastro store/service/scheduler, routes
scripts/capture_cadastro_fixtures.sh    # re-runnable capture (1 req/s) + sanitising
scripts/sanitize_cadastro_fixtures/     # masks e-mail local parts in place, verifies cell by cell
```

Boundary rules (from `docs/architecture.md`):
- `bacen_cadastro` imports nothing from other slices. The HTTP client is injected by `cmd/web` as `output.Getter`,
  the same instance `bacen_rss` and `bacen_fulltext` use (K28).
- Its writer only touches `cad_*` tables. Nothing it reads lives outside `cad_*`.
- `parse/` holds no I/O and no DB code, so later parser versions can re-run over stored ZIPs (K16).

## 2. Phases and tasks

Sizes: S ≤ ½ day, M ≈ 1 day.

### Phase A: Foundations

**A1. Branch & fixtures** (S)
- The branch `feat/bacen-cadastro` already holds the spec.
- `scripts/capture_cadastro_fixtures.sh` captures:
  - the 5 folder lists, trimmed to ~3 items each;
  - ZIPs: `202610SOCIEDADES`, `200709SOCIEDADES` (xls), `202610COOPERATIVAS`, `202212CONGLOMERADOS`, `102026CONGLOMERADO`, `202610BANCOS`;
  - IF.data 202606, trimmed to ~20 rows including TMB and one row each with `Situacao` I, LE and F;
  - an empty IF.data quarter;
  - BaaS and domains, trimmed.
- `scripts/sanitize_cadastro_fixtures` masks every e-mail local part with `x`, in place and with the same length:
  - `.xlsx`: in the XML.
  - `.xls`: it reads the cells, then finds each local part in the BIFF bytes. A match may be 8-bit or UTF-16 and may cross a `CONTINUE` boundary, and it counts only when a real `@` follows. A shared-string length byte 0x40 reads as `@` and must not count.
  - It then re-reads both versions and requires **every cell to equal the original with only its local parts masked**. Otherwise it fails.
  - `201111COOPERATIVAS` is avoided because one e-mail there spans non-contiguous OLE sectors. `201212` has the same stray `SCM` sheet.
- *Verify:* `parse/fixtures_test.go` reads all 10 ZIPs and 10 JSON files and fails on any unmasked local part (and on any e-mail in the JSON).

**A2. xls library spike** (S, done before this plan; result below)
- Run every pre-2021 `.xls` through the candidate readers (`extrame/xls`, `shakinm/xlsReader`, `sergrom/xls-reader`). Check that the header, `Posição` and data rows are found.
- *Result:* see §6.

**A3. Nav** (S): add `SectionCadastro` to `common.Nav`. → K29

> **Checkpoint A:** fixtures sanitised, library chosen, `go test ./...` green.

### Phase B: Domain (pure, table-driven tests)

**B1. Sources & settings** (S): 8 seed sources (spec §4.1), settings defaults (enabled 1, check_minutes 1440,
tick_seconds 60, batch_size 200, ifdata_from 200003, ifdata_recheck 2, parser_version 1, retry_max_hours 168). → K01, K02, K07
**B2. Periods** (S): `QuartersBetween(200003, now)`, which ends at the current quarter; `MonthFromDataDocumento("2026-10-01T03:00:00Z")` → `202610`;
`ConglomeradoType(period)`, which is `financeiro` before 202301. → K13, K17
**B3. CNPJ & headers** (S): `NormalizeRaiz` (`"00.066.670"`, `5717134`, `"5717134.0"`, `"24313102   "`, invalid);
`NormalizeHeader` (upper case, accents removed, spaces collapsed); alias table for sedes and conglomerados
(`CNPJ PARTIC`/`CNPJ PARTICIPANTE`, `DT. INICIO`/`DATA INICIO`, `CIDADE`/`MUNICIPIO`, `FONE`/`TELEFONE`…). → K10, K11, K14
**B4. Rows & hashing** (S): row structs, canonical JSON hash, IF.data JSON → row (`180001` kept raw), snapshot keys. → K20, K22
**B5. Due & backoff** (S): `Due(item, state, parserVersion)` covers new, changed `published_at`/`size`, a `parse_error` with a lower parser version,
and backoff not elapsed. Also: due IF.data quarters (missing, not done, last N done), ordering (snapshots, then newest first), and
`NextAttempt` = min(2^(n−1) h, 168 h). → K03, K04, K06, K16, K17, K18, K19, K24
**B6. Run summary** (S): counts, errors per item, warnings (`interrupted`, `cnpj_invalid:<n>`). → K15, K25

### Phase C: Parsers (pure, over fixtures)

**C1. Zip + sheet readers** (S): exactly one `.xls`/`.xlsx` entry in the ZIP (other entries are ignored, with a warning); `Sheet` over excelize (xlsx) and the chosen BIFF reader (xls);
cells as strings, with numbers written without `.0`. → K08, K09, K15
**C2. Sedes parser** (M): every sheet that has a header (the row's sheet name is stored), header detection, `Posição` (optional), mapping through aliases (matched with spaces removed, and context-aware for `ENDEREÇO ELETRÔNICO`), trimming, footer skipping, `extra_json`,
the cooperativa columns and `carteira_comercial`. → K08, K09, K12, K14
**C3. Conglomerados parser** (S): same structure, plus `tipo_conglomerado` by period, header `NOME CONGLOMERADO` or `NOME DO CONGLOMERADO`, and the `data_inicio` date (an Excel serial in `.xls`, a date in `.xlsx`, or text). → K10, K11, K13
**C4. Sweep test** (S, gated by `BACEN_CAD_SWEEP=<dir>`): parse every ZIP in a directory and report parse_error files.
It runs locally over the full download and is not part of CI.

> **Checkpoint C:** parsers green on fixtures, and the sweep over all ~1,100 files lists only the expected failures.

### Phase D: Store

**D1. Migrations & seed** (S): namespace `bacen_cadastro`; seed sources and settings only if empty; partial unique
indexes for "one current" on files and IF.data. → K01
**D2. Unicad file repo** (M):
- `SaveFile(source, period, item, zip, parsed, run)` runs in one tx: same sha → only update state; otherwise deprecate the old file, insert file + rows, update state.
- `MarkParseError` stores the ZIP anyway.
- `ReparseCandidates(parserVersion)` returns the stored ZIPs to parse again.
→ K05, K06, K15, K16
**D3. IF.data repo** (M): `SaveQuarter(period, rows, run)` in one tx: skip / restore / new version; `removed_at` for missing
keys; `MarkEmpty`. → K18, K20, K21
**D4. Snapshot repo** (S): `SaveSnapshot(source, rows, now)`: insert, new version, `last_seen_at`, `removed_at`; never called on
failure. → K22, K23
**D5. State, runs, status, views** (M):
- state CRUD + `MarkFailed`;
- runs start and finish;
- status counts per source × status, plus the latest period;
- `002_views.sql` and a `Lookup(cnpj)` over `cad_instituicao` and `cad_nome_historico`.
- *Verify:* a seeded test for the precedence rules (Unicad name over IF.data, `em_funcionamento`, name history). A real-DB perf check with `BACEN_PERF_DB`: lookup < 50 ms.
→ K24, K26, K27, K29

### Phase E: Outbound adapters (`httptest` server over A1 fixtures)

**E1. Unicad** (S): list each folder → items (Url, Nome, Tamanho, DataPublicacao, DataDocumento); download bytes;
the base URL is injectable. → K03–K06
**E2. Olinda IF.data** (S): `IfDataCadastro(AnoMes=…)?$format=json` → rows; an empty `value` is valid. → K17, K18
**E3. Olinda snapshots** (S): BaaS and domains → rows. → K22, K23

### Phase F: Services (fakes for every port, one test per scenario)

**F1. Check** (S): list folders and compute due items (B5); a failed list adds an error but other sources go on. → K03, K04, K06, K07, K16
**F2. Process item** (M):
- Unicad: download → parse → save, or `parse_error`.
- Re-parse of stored ZIPs on a parser upgrade.
- IF.data quarter, and snapshots.
- Errors go through `MarkFailed` with backoff.
→ K05, K08–K24
**F3. RunBatch** (S): at most `batch_size` items; cancellation counts as interrupted, not an error (same rule as `bacen_fulltext`). → K07, K25
**F4. Status & lookup** (S). → K26, K27, K29

### Phase G: Scheduler, wiring, UI

**G1. Scheduler** (S): every `tick_seconds`: reload settings → stop if disabled → check if due (or if no check ever finished) → one batch
while items are due. Never overlaps itself. `Run`, `Tick` and `Wait` are exported. → K02, K07
**G2. Composition root** (S): run the migrations after the other features and pass the **same** `*bcbhttp.Client`. Start the scheduler and mount
the routes. → K28
**G3. Status page** (M): `/bko/cadastro` with a per-source table (done, empty, parse_error, error, latest period),
latest runs, and the CNPJ-raiz lookup (`hx-get /bko/cadastro/lookup?cnpj=`, returning name, segment, operating, IF.data status,
S-segment and name history). It refreshes every 10 s, but the lookup is not refreshed. → K29
**G4. Integration test** (M): `build()` against a fake BCB serving the fixtures. First ticks store every file, quarter and
snapshot. A republished file creates a version, and the lookup returns TMB. The rate-limit test covers 3 features. → K01, K05, K26, K28

### Phase H: Hardening & docs

**H1. Live smoke** on a copy of the DB: one full check and a few batches; inspect parsed rows from both eras and
the lookup for TMB.
**H2. Live load** (≈ 25 min): record counts per source, parse errors, rows and the DB growth in spec §11.
**H3. Docs:** `docs/architecture.md` (slice, tables, views), `CLAUDE.md` (fixture script, `/bko/cadastro`, settings).
**H4. PR to `uat`.**

## 3. Order & parallelism

```
A1, A2 ─┬─ A3 ───────────────────────────────────────────────┐
        ├─ B1..B6 ─┬─ C1 → C2 → C3 → C4 ─┐                     │
        │          ├─ D1 → D2 → D3 → D4 → D5 ┼─ F1 → F2 → F3 → F4 → G1 → G2 → G3 → G4 → H1 → H2 → H3 → H4
        │          └─ E1, E2, E3 ────────┘
```

## 4. Risks

| Risk | Mitigation |
|---|---|
| The BIFF reader misreads some old files | The sweep test (C4) lists them. They stay `parse_error` with the ZIP kept (K15), and a later `parser_version` re-parses them without downloading (K16). |
| BCB changes the list API or GUID | The lister resolves the GUID through `conteudosite?identificador=…` on every check. A failed list gives a run error, and nothing is marked removed. |
| Header wording changes again | Alias table plus `extra_json` (K14). A missing required column (CNPJ or name) becomes `parse_error`, never silent garbage. |
| IF.data revises old quarters silently | Only the last 2 quarters are rechecked. Accepted: older revisions are rare, and `ifdata_recheck` can be raised. |
| Contact data in a public repo | Fixtures are sanitised by the capture script and checked by a test (A1). |
| DB growth (~110 MB ZIPs) | Accepted (K6). |

## 5. Definition of done
- All 29 scenarios are covered by tests, and `go test ./...` and `go test -race ./...` pass.
- `make build` passes, and `/bko/cadastro` shows sources, runs and a working lookup, with nav on all three pages.
- The live load has completed, with counts in spec §11.
- `docs/architecture.md` and `CLAUDE.md` are updated.

## 6. Spike result (A2, 2026-12-06)

All 755 pre-2021 ZIPs were downloaded (58 MB; 655 `.xls` and 100 `.xlsx`). The `.xls` files were read with three pure-Go readers:

| Reader | Result on 655 `.xls` |
|---|---|
| `github.com/extrame/xls` | Panics on every file. Rejected. |
| `github.com/shakinm/xlsReader` | Opens every file, but **28 files have corrupted strings**: long text split across BIFF `CONTINUE` records comes back with mojibake, NUL bytes and junk padding (e.g. "SICOOB EXTR䵅⁏啓⁌†††"). Its 8-bit strings also need manual Windows-1252 decoding. Rejected. |
| **`github.com/sergrom/xls-reader` v1.0.1** | **655/655 parsed, 0 invalid strings.** It matches `shakinm` cell for cell on the other files, and decodes accents and long strings correctly. Standard library only, MIT. **Chosen.** |

(`github.com/mhshajib/retroxl` was also suggested, but it only *writes* `.xls` and cannot read.)

Layout facts the parsers must handle (all now covered in C1–C3):
- **Several sheets in one workbook (10 files).** For example, the 2011–2012 cooperativas files start with a stray `SCM` sheet listing microcredit societies, and the real list is on sheet 2. Parse every sheet that has a header and keep the sheet name.
- **Odd `Posição` rows.** `202603CONGLOMERADO` writes "31,03,2026" (commas) and the 2007 files "03.9.2007"; both are read. The stray sheets have none and take the file's. A few files carry BCB typos (`201710SOCIEDADES` says 2017-01-31); the period always comes from the listing.
- **Two-digit years.** Eight conglomerados files (2019-09 to 2020-11) write `data_inicio` as `dd/mm/yy` (1,148 rows).
- **Foreign participants without CNPJ.** Prudential conglomerados list funds and offshore entities with an empty CNPJ (2,118 rows across 2023–2026). They are stored with flag `no_cnpj`.
- **ZIPs with extra entries (2 files, `200803`/`200805SOCIEDADES`).** Each holds the right `.xls` plus 12 nested 2012 ZIPs. Use the single spreadsheet entry and ignore the rest with a warning.
- **Old conglomerados header (95 files, 2011–2019).** `NOME CONGLOMERADO | CLASSE | CNPJ | NOME INSTITUIÇÃO PARTICIPANTE | TIPO PARTICIPAÇÃO | DATA INÍCIO | ESTADO/UF`, with dates as Excel serials (32295 = 1988-06-01).
- **Header spellings vary:**
  - `NOME`, `NOME DA INSTITUIÇÃO`, `NOMEINSTITUIÇÃO`; `SEGMENTO`, `SEGMENTOS`; `MUNICIPIO`, `MUNICÍPIO`; `SÍTIONAINTERNET`; `CART COMERCIAL`; `COD COMPENSAÇÃO`, `CÓD COMPE BCO`; `TIPO COOPERATIVA`; `CLASSE COOPER`, `CLASSE COOPERATIVA`, `CLASSE`.
  - Matching ignores spaces and accents.
  - **`ENDEREÇO ELETRÔNICO` is the e-mail when the header also has `SÍTIO NA INTERNET`, and the website when it also has `EMAIL`.** The alias resolution is context-aware.
- **Old cooperativas columns.** `TIPO COOPERATIVA` (Crédito Rural / Crédito Mútuo) has no modern equivalent and goes into its own column `tipo_cooperativa`. Bancos files up to ~2012 carry `COD COMPENSAÇÃO`, which goes into column `cod_compensacao`.

Spike code: session scratchpad `xlsspike/` (throwaway, not committed).

**Sweep (C4, 2026-12-06), all 1,105 files:**

| Pasta | Files | Rows | cnpj_invalid | no_cnpj | date_invalid | Several sheets | Extra ZIP entries | Failed |
|---|---|---|---|---|---|---|---|---|
| Bancos-investimentos-…-sociedade-corretoras | 230 | 110,098 | 0 | 0 | 0 | 2 | 2 | 0 |
| Bancos_comerciais-multiplos-caixa | 230 | 36,490 | 0 | 0 | 0 | 1 | 0 | 0 |
| Conglomerados | 185 | 96,723 | 0 | 2,118 | 0 | 0 | 0 | 0 |
| Consorcios-adm | 230 | 45,103 | 0 | 0 | 0 | 1 | 0 | 0 |
| Cooperativas-de-credito | 230 | 252,326 | 0 | 0 | 0 | 6 | 0 | 0 |
| **Total** | **1,105** | **540,740** | 0 | 2,118 | 0 | 10 | 2 | **0** |

Every file has a Posição date.

**Store performance (D5, 2026-12-06).** All 1,105 files parsed and stored in a fresh database: 540,740 rows in 19 s, plus 5 IF.data quarters (~5k rows each). With ZIP bytes, the database is ~370 MB.

| Query | First version (window functions) | Final |
|---|---|---|
| Lookup by CNPJ raiz (`cad_instituicao` + `cad_nome_historico`) | 10.3 s | 0.1–1.4 ms |
| Full scan of `cad_instituicao` (5,529 rows) | 10.3 s | 47 ms |
| Full scan of `cad_nome_historico` (20,821 rows) | 0.5 s | 0.47 s |

Two changes did it. First, the views use correlated lookups through the `cnpj_raiz` indexes instead of window functions, which SQLite cannot narrow to one CNPJ. Second, a covering index `(source, period, sha256, version_status)` on `cad_unicad_files` keeps the row-to-current-file join off the pages that hold the ZIP bytes.
Re-run: `BACEN_CAD_SWEEP=<dir> BACEN_CAD_IFDATA='<dir>/ifc_*.json' go test ./features/bacen_cadastro/store -run TestPerf -v`.
