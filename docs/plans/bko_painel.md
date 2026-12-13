# Plan: back-office dashboard at `/bko`

> Spec: `docs/specs/bko_painel.md` (P1–P13, P-D1–P-D8; approved 2026-12-13) · Checklist: `docs/tasks/bko_painel.md`

## Shape

- **New slice `features/bko_painel`** (P-D1). It imports no other slice.
  - `domain/`: `Report` (the facts of one card: enabled, last error, last check, last new data, tolerance, progress,
    counts, lines), `Evaluate(report, now)` applying §3.1–§3.2 in order, `Worst` for the Cadastro lines (P9), and
    `Summary` for the top line (P3, P4, P6, P7). Pure, clock passed in.
  - `port/output.Source`: `Key()`, `Title()`, `Href()`, `Read(ctx) (domain.Report, error)`.
  - `service`: reads every source concurrently, each with a 3 s timeout; an error or timeout gives an
    `indisponivel` card (P10). Cards keep the registration order.
  - `adapter/input`: `GET /bko/{$}` (covers `/bko` through the mux's redirect and `/bko/`), `GET /bko/painel` (cards
    fragment). The page polls the fragment every 30 s (P11); "Atualizar" fetches it at once and locks itself for
    2 min with a countdown (P13), all in the page.
- **Source adapters in `cmd/web/painel.go`** map each feature's status port to `domain.Report`:
  - Feeds RSS: `ListStatus`. The tolerance is checked per feed against 3× its effective poll interval, so the
    adapter does that check itself and reports the worst feed. `em_carga` while a feed is `pending`/`in_progress`.
  - Texto integral: `Snapshot(ctx, 100)`: enabled, pending/total, ETA, latest finished run (any kind), latest run
    with documents, versions or files inserted, error when the latest finished run of any kind is `error`. 2 h.
  - Cadastro: `Snapshot(ctx, 50)` and `Settings`: one line per source (`LastFetched`, latest period done, rows,
    error when `ByStatus["error"] > 0`). Tolerance 2× check interval on `LastCheck`; `em_carga` while queued > 0.
  - DOU: `Snapshot(ctx, 50)` and `Settings`: months done / total, decisions, latest publication, latest finished
    run, error when it is `error`. `atrasado` only when every month is done and the latest run is older than 2× the
    check interval; `em_carga` while any month is pending or partial.
  - Eventos refinados and Índice do `/app`: new small read methods (below), 30 min tolerance, `em_carga` while the
    stored version is below the code's.
- **Feature read methods** (no migrations):
  - `bacen_rss`: `FeedStatus.LastNewAt` (latest run that inserted items or versions) and `FeedStatus.PollEvery`
    (effective interval, filled by the service from `settings`).
  - `bacen_refined`: `input.Status.Health` → state, code `RulesVersion`, `MAX(classified_at)`.
  - `bacen_app`: `input.IndexHealth.IndexHealth` → index state, code `IndexVersion`, `MAX(indexed_at)`.
- **Routes:** `/` moves out of `bacen_rss` into `cmd/web` and redirects to `/app` (P-D2). Sidebar gets "Painel" first.

## Order

1. Domain rules and table tests (P3–P9).
2. Service with concurrency and timeout, fake sources (P10).
3. Controller, view, sidebar, `/` redirect (P1, P11–P13).
4. Feature read methods and `cmd/web` adapters; end-to-end test through the guarded handler (P1, P2, P11).
5. Docs, full test run, live check on the real DB (page under 1 s).
