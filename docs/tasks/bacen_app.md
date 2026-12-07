# Tasks: `bacen_app` (phase 1)

> Plan: `docs/plans/bacen_app.md` · Spec: `docs/specs/bacen_app.md`

## A. Contracts (views owned by the raw features)
- [x] A1 `rss_publicacoes` view in `bacen_rss`, rebuilt when the feed registry changes (A24)
- [x] A2 `ft_documentos` view in `bacen_fulltext` (A24)
- [x] A3 `cad_baas_current` view in `bacen_cadastro` (A17)

## B. Slice skeleton
- [ ] B1 `/new-feature bacen_app`, migration 001, ports, wiring stub, nav entries (A1)

## C. Domain
- [ ] C1 Text normalisation and tokenizer
- [ ] C2 CNPJ finder (A19)
- [ ] C3 Name matcher (A19)
- [ ] C4 Search query parser (A2, A3, A4)
- [ ] C5 Custom feed rules, validation and match reasons (A9, A10, A11, A14)
- [ ] C6 Feed items and day grouping (A6)

## D. Store and indexer
- [ ] D1 Reads over the views with filters and paging (A6, A16, A21)
- [ ] D2 FTS5 search index (A3, A4)
- [ ] D3 Mention index, incremental runs, rebuild by version (A19, A20)
- [ ] D4 Custom feed versions (A13)
- [ ] D5 Indexer scheduler

## E. Pages
- [ ] E1 AppLayout, navigation with Feed submenu, phone width (A1, A23)
- [ ] E2 Início (A5)
- [ ] E3 Feed, filters, paging, registry events (A6, A7, A8)
- [ ] E4 Document reader (A22)
- [ ] E5 Normas (A21)
- [ ] E6 Instituições (A16)
- [ ] E7 Instituição and timeline, 404 (A17, A18)
- [ ] E8 Global search (A2, A3, A4)

## F. Custom feeds
- [ ] F1 Evaluation service and `/app/feed/{slug}` (A9, A10, A11, A12)
- [ ] F2 Back-office list, editor, preview, save/publish/hide (A13, A14, A15)

## G. Ship
- [ ] G1 End-to-end test in `cmd/web`
- [ ] G2 Docs: architecture, CLAUDE.md, spec §11
- [ ] G3 Live run: index build, mention check, timings, "Parceiros" feed
- [ ] G4 PR to `uat`
