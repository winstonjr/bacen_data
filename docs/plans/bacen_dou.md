# Plan: `bacen_dou`, BCB corporate decisions from the DOU Seção 3 (since 2020)

> Spec: `docs/specs/bacen_dou.md` (approved 2026-12-06) · Checklist: `docs/tasks/bacen_dou.md`
> Branch: `feat/bacen-dou` (from `feat/app-frontend`, PR #7) · Slice: `features/bacen_dou/` (new)

## 0. Scenario index

| ID | Scenario | ID | Scenario |
|---|---|---|---|
| D1 | Schema and seed on first start | D9 | Republished page |
| D2 | Finding a month's pages with both searches | D10 | Backfill oldest first and resumable |
| D3 | Parse the 04/12/2026 page | D11 | Daily check |
| D4 | The format is the same in 2020 | D12 | Politeness and firewall |
| D5 | Several subjects in one decision | D13 | Expired session |
| D6 | Irrelevant page | D14 | CNPJ not in the cadastro |
| D7 | Block continued on the next page | D15 | Events view for other slices |
| D8 | Unparseable decision | D16 | Status page |

## 1. Choices settled before the plan

- **PDF text: `github.com/klippa-app/go-pdfium` in WebAssembly mode** (pure Go, PDFium run by wazero, no cgo, no
  system library). The DOU pages keep their text inside Form XObjects; `ledongthuc/pdf` returned no text at all.
  PDFium gave the same 3 decisions (04/12/2026 p.150) and 1 (31/01/2020 p.31) as `pdftotext`, and 51 on the 17
  November pages (pdftotext: 47, it merges columns). 1.2 s to start the WASM instance, ~10 ms per page.
- **Honest User-Agent works**: the app's own `bacen-rss-sync/0.1` passed session, search and PDF on 2026-12-06; no
  browser impersonation.
- **HTTP**: the shared `bcbhttp.Client` only does GETs. It gains `Do(ctx, *http.Request)` returning status, headers
  and body, through the same per-host limiter and User-Agent, **without retries** (the portal adapter decides).
  `bacen_dou` keeps its own cookie jar and adds its `gap_seconds` on top of the limiter.

## 2. Target layout

```
features/bacen_rss/adapter/output/bcbhttp/client.go   # + Do(ctx, req) (status, header, body, error)
features/bacen_dou/
  domain/
    settings.go     # dou_settings keys, defaults, parse
    calendar.go     # months from from_month, business days (Mon–Fri) back from a date, dd/mm helpers
    decision.go     # ParseBlock(text) → Block{Relevant, Decisions, Cut}; Decision fields; flags
    tipo.go         # assunto → tipo; capital_de/para from "R$1.040.000.000,00"
    due.go          # month queue: pending/partial (backoff)/done; daily window
    summary.go      # run summary (counts, errors, warnings: firewall, session)
  port/output/      # Portal (Search, Page), TextExtractor, repos, Clock
  port/input/       # Dou (Bootstrap, Tick), Status (Snapshot, Lookup)
  adapter/output/portal/   # session, consulta.action POST + paging, result HTML parse, INPDFViewer GET,
                           #   firewall and expired-session detection; testdata: search result HTML, error pages
  adapter/output/pdftext/  # go-pdfium WASM, one lazily started instance, mutex
  store/migrations/001_init.sql  # dou_settings, dou_runs, dou_months, dou_pages, dou_decisoes,
                                 #   dou_decisao_tipos, views dou_decisoes_current, dou_eventos
  store/…           # pages (append-only), decisions per page version, months, runs, status, lookup
  service/          # Bootstrap; Tick: backfill month by month (batch_pages), then daily window; reparse
  sync/scheduler.go # same pattern as cadastro
  adapter/input/    # /bko/dou page + lookup
  testdata/         # dou_20261204_p150.pdf, dou_20200131_p31.pdf, search_*.html
cmd/web/app.go      # wire it; nav entry "DOU" in /bko
```

## 3. Key design choices

1. **Month processing** (D2, D10): one month = two searches × all result pages → candidate set → fetch each
   unseen page → extract text → parse → store page (+ decisions) in one transaction per page. The month row records
   candidates and fetched counts; it is `done` only when all candidates are stored.
2. **Continuation** (D7): if a page's block is cut, fetch `pagina+1` immediately (it is usually a candidate anyway)
   and parse the concatenated text; decisions are recorded on the first page; the second page is stored too.
3. **Re-parse** (D8): a bump of `parser_version` makes the service re-parse stored pages from their stored text
   (PDF kept too) in the next ticks, before any new fetch.
4. **Republished pages** (D9): pages are versioned by SHA; decisions belong to a page version; the current-view joins
   current page versions only.
5. **Politeness** (D12): every portal request waits `gap_seconds` since the previous one (in the adapter) plus the
   shared limiter; a firewall page returns `ErrBlocked`, which marks the item failed with backoff and stops the tick.
6. **Sessions** (D13): a session is opened lazily; a redirect to `start.action`, a missing result block or HTTP 302
   to the start page reopens it once and retries the request.
7. **Events view** (D15): `dou_eventos` = one row per (decision, tipo) of current pages, with the viewer link
   `https://pesquisa.in.gov.br/imprensa/jsp/visualiza/index.jsp?jornal=…&pagina=…&data=…`.

## 4. Phases

**A. Foundations** (S): fixtures (2 PDFs, search result and error pages, all public), `bcbhttp.Client.Do` + test,
go-pdfium dependency and extractor test on the fixtures.

**B. Domain** (M): settings, calendar, decision parser (D3, D4, D5, D7, D8), tipo/capital, month queue (D10, D11).

**C. Adapters** (M): portal session/search/paging/page (D2, D12, D13), pdftext (D3, D4).

**D. Store** (M): migrations and seed (D1), pages and decisions (D6, D9, D14), months, runs, views (D15).

**E. Service and scheduler** (M): backfill, daily check, continuation, re-parse, firewall stop (D2, D6–D13).

**F. Page** (S): `/bko/dou` (D16).

**G. Ship** (L): end-to-end test with a fake portal; docs; **live backfill 2020→today** with results in spec §11;
PR to `uat`.

## 5. Risks

| Risk | Mitigation |
|---|---|
| Portal blocks the collector during the 2 h backfill | 3 s gap, stop the tick on any firewall page, backoff; resumable per month |
| WASM PDFium adds binary size and memory | one instance, started on first use; measured in G |
| Loose search misses pages in some months | strict + loose terms; months with zero relevant pages flagged in the status page for review |
| Decisions span pages in other ways | continuation rule + parse_error rows kept for a later parser version |
