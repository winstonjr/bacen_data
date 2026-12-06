# Tasks: Crédito do Trabalhador source (in `bacen_cadastro`)

> Plan: `docs/plans/cadastro_credito_trabalhador.md` · Spec: `docs/specs/cadastro_credito_trabalhador.md`

## A. Foundations
- [ ] A1 Fixtures (live, Wayback v1, Wayback v2 gzip) + capture script, masked and trimmed
- [ ] A2 `golang.org/x/net/html` as a direct dependency

## B. Domain
- [ ] B1 Source `mte_credito_trabalhador`, kind `html_snapshot`, setting `ct_wayback_backfill` (K01, T15)
- [ ] B2 Rows, keys, hash, name normaliser and resolver (T1, T3, T12)
- [ ] B3 Presence diff and truncation guard (T4–T10, T13)
- [ ] B4 Queue rules and ordering for backfill + live (T11, T15)

## C. Parser
- [ ] C1 Live layout v2, `page_updated`, flags, duplicates (T1, T2, T3)
- [ ] C2 Old layout v1, Wayback only (T12, T14)

## D. Store
- [ ] D1 Migration 003: `cad_sources` rebuild, seed, setting, `cad_html_pages`, `cad_presence_log` (K01)
- [ ] D2 Extract `saveSnapshotRows` from `SaveSnapshot` (K22, K23 unchanged)
- [ ] D3 `SaveCTrab`, `CTrabPresence`, `NameIndex`, `LiveExists` (T2, T4–T10, T12, T13)
- [ ] D4 Views `cad_credito_trabalhador_current`, `cad_eventos`, `cad_instituicao` columns; status + lookup reads (T6, T7, T13, T16)

## E. Adapters
- [ ] E1 gov.br page fetcher
- [ ] E2 Wayback CDX + capture, gzip (T11)

## F. Service
- [ ] F1 Check branch for `html_snapshot` (T11, T15)
- [ ] F2 Item processing and summaries (T2, T10, T14)

## G. Page
- [ ] G1 Source row, unresolved names, lookup block, events timeline (T16)

## H. Ship
- [ ] H1 End-to-end test in `cmd/web`
- [ ] H2 Docs: architecture, CLAUDE.md, idea doc taxonomy (§2.3), spec §11
- [ ] H3 Live load (backfill + live), results in spec §11
- [ ] H4 PR to `uat`
