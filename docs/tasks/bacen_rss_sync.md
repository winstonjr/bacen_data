# Tasks: BACEN RSS Sync

> Plan: `docs/plans/bacen_rss_sync.md` · Spec: `docs/specs/bacen_rss_sync.md`

## A. Foundations
- [x] A1 Repo & scaffold (git `uat`, branch, go mod, makefile, air, main.go)
- [x] A2 Fixture capture script + testdata
- [x] A3 SQLite helper (WAL, writer/reader pools, migrations)

## B. Domain
- [x] B1 Feed, kinds, strategies, table-name validation, seed list (S05)
- [x] B2 ItemKey rules (S19, S20, S21)
- [x] B3 Normalisation & content hash (S16)
- [x] B4 Version decision (S16, S17, S18, S21)
- [x] B5 Backfill cursors, stop rules, gap rule (S07, S08, S09, S22, S23)
- [x] B6 Settings defaults & RunSummary (S06, S15)

## C. Store
- [x] C1 Control-table migrations (S01)
- [x] C2 Registry seed-if-empty & settings repo (S01, S02)
- [x] C3 Per-feed DDL with validation (S01, S03, S05)
- [x] C4 Item repo with transactional versioning (S15, S16, S17, S21)
- [x] C5 State & run log (S10, S11, S28)

## D. Outbound adapters
- [x] D1 HTTP client: per-host rate limit, retry, UA (S26, S27, S29)
- [x] D2 Atom parser with pt-br charset, verbatim entries (S24, S25, S28)
- [x] D3 Discovery adapter (S30, S31)

## E. History strategies (spike → build)
- [x] E1 normativos_search: normativos (S07, S08, S10, S22)
- [x] E2 normativos_search: atosecomunicados (S07)
- [x] E3 ptax_olinda: cambio (S09, S19)
- [x] E4 sml_olinda: sml (S09, S20)
- [x] E5 servico_list: noticias, notasimprensa, resenhamercadoaberto (S07, S16, S18)
- [x] E6 Spike remaining ~20 feeds (2 d box) and update spec §9 (S14)

## F. Services
- [x] F1 SyncRegistry (S01–S05)
- [x] F2 BackfillFeed (S07–S12, S14)
- [x] F3 PollFeed (S13, S15–S23, S25, S27, S28)
- [x] F4 Reconcile (S22)
- [x] F5 DiscoverFeeds (S30, S31)
- [x] F6 Status query (S32)

## G. Scheduler & wiring
- [x] G1 Scheduler (S06, S12, S13, S27, S29)
- [x] G2 Composition root + end-to-end integration test

## H. Status page
- [x] H1 Base layout port + HTMX static asset
- [x] H2 /bko/feeds page, auto-refresh fragment, run summary (S32)

## I. Hardening & docs
- [x] I1 Live smoke run
- [x] I2 Full live backfill, record counts
- [x] I3 Update architecture.md and CLAUDE.md
- [x] I4 PR to `uat` (#1)
