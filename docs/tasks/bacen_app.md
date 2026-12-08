# Tasks: `bacen_app` (phase 1)

> Plan: `docs/plans/bacen_app.md` · Spec: `docs/specs/bacen_app.md`

## A. Contracts (views owned by the raw features)
- [x] A1 `rss_publicacoes` view in `bacen_rss`, rebuilt when the feed registry changes (A24)
- [x] A2 `ft_documentos` view in `bacen_fulltext` (A24)
- [x] A3 `cad_baas_current` view in `bacen_cadastro` (A17)

## B. Slice skeleton
- [x] B1 `/new-feature bacen_app`, migration 001, ports, wiring stub, nav entries (A1)

## C. Domain
- [x] C1 Text normalisation and tokenizer
- [x] C2 CNPJ finder (A19)
- [x] C3 Name matcher (A19)
- [x] C4 Search query parser (A2, A3, A4)
- [x] C5 Custom feed rules, validation and match reasons (A9, A10, A11, A14)
- [x] C6 Feed items and day grouping (A6)

## D. Store and indexer
- [x] D1 Reads over the views with filters and paging (A6, A16, A21)
- [x] D2 FTS5 search index (A3, A4)
- [x] D3 Mention index, incremental runs, rebuild by version (A19, A20)
- [x] D4 Custom feed versions (A13)
- [x] D5 Indexer scheduler

## E. Pages
- [x] E1 AppLayout, navigation with Feed submenu, phone width (A1, A23)
- [x] E2 Início (A5)
- [x] E3 Feed, filters, paging, registry events (A6, A7, A8)
- [x] E4 Document reader (A22)
- [x] E5 Normas (A21)
- [x] E6 Instituições (A16)
- [x] E7 Instituição and timeline, 404 (A17, A18)
- [x] E8 Global search (A2, A3, A4)

## F. Custom feeds
- [x] F1 Evaluation service and `/app/feed/{slug}` (A9, A10, A11, A12)
- [x] F2 Back-office list, editor, preview, save/publish/hide (A13, A14, A15)

## DOU (amendment 2026-12-07)
- [x] H1 `dou_eventos` with `page_id`/`ordem` (bacen_dou migration 002)
- [x] H2 Decisions in Feed, Início, timeline, custom feeds and back office (A25–A30)

## Eventos (second amendment, 2026-12-07, approved 2026-12-08)
- [x] I1 Read `ref_eventos`; feed filter `?evento=` and row labels (A31, A32)
- [x] I2 Institution banner and timeline labels (A32, A33)
- [x] I3 Início highlights (A34)
- [x] I4 Custom feed rule "Eventos classificados" and back office (A35, A36)

## G. Ship
- [x] G1 End-to-end test in `cmd/web`
- [x] G2 Docs: architecture, CLAUDE.md, spec §11
- [x] G3 Live run on a copy of the live DB: index build, mention check, timings, "Parceiros" feed (spec §11)
- [x] G4 PR to `uat` (#9)
