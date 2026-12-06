# Tasks: BACEN Full Text

> Plan: `docs/plans/bacen_fulltext.md` · Spec: `docs/specs/bacen_fulltext.md`

## A. Foundations
- [x] A1 Branch `feat/bacen-fulltext` + fixture capture script and testdata
- [x] A2 Shared nav in `features/common` (Feeds, Full text)

## B. Domain
- [x] B1 Sources & settings defaults (S01, S02, S05, S22e)
- [x] B2 Endpoint map, number normalisation, Atom link parsing (S07, S08, S09, S10)
- [x] B3 Content decode, HasText, canonical hash (S11, S13, S14, S15)
- [x] B4 Documentos parsing, PDF selection, IsPDF (S17, S18, S19, S20)
- [x] B5 Tiering & backoff (S04, S16, S23)
- [x] B6 Change-feed walk + property tests (S21, S22a, S22a', S22b, S22d)
- [x] B7 Run summary (S10, S22d, S27)

## C. Store
- [x] C1 Migrations, seed, per-source DDL (S01)
- [x] C2 Queue query with tiering and backoff filter (S03, S04, S05, S06, S16, S23); real DB copy: 110 ms atos, 18 ms normativos
- [x] C3 Versioned document and file repos (S11–S15, S17, S20, S23)
- [x] C4 Change state, runs, progress (S22b, S22c, S27, S28)
- [x] C5 rss_* isolation test (S26)

## D. Outbound adapters
- [x] D1 Content fetcher (S07, S08, S10, S12)
- [x] D2 PDF fetcher (S17, S20, S25)
- [x] D3 Change feed (S21, S22a, S22d)

## E. Services
- [x] E1 Fetch one document (S07–S15, S17–S20)
- [x] E2 RunBatch (S02, S03, S05, S06, S23, S27)
- [x] E3 CheckChanges (S16, S21, S22, S22a–S22e)
- [x] E4 Progress (S28)

## F. Scheduler, wiring, UI
- [x] F1 Scheduler (S02, S05, S22e)
- [x] F2 Composition root with shared HTTP client (S24, S25)
- [x] F3 /bko/fulltext status page (S28)
- [x] F4 Integration test (S01, S13, S15, S17, S21, S24, S26)

## G. Hardening & docs
- [x] G1 Live smoke run
- [x] G2 Full live load, record counts in spec §11
- [x] G3 Update architecture.md and CLAUDE.md
- [x] G4 PR to `uat` (#2, merged)
