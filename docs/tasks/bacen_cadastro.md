# Tasks: BACEN Cadastro

> Plan: `docs/plans/bacen_cadastro.md` · Spec: `docs/specs/bacen_cadastro.md`

## A. Foundations
- [x] A1 Fixture capture script with sanitising, testdata
- [x] A2 xls library spike: `sergrom/xls-reader` 655/655 (plan §6)
- [x] A3 Nav entry `/bko/cadastro` (K29)

## B. Domain
- [x] B1 Sources & settings (K01, K02, K07)
- [x] B2 Periods, conglomerado type (K13, K17)
- [x] B3 CNPJ & header normalisation, alias table (K10, K11, K14)
- [x] B4 Rows & hashing (K20, K22)
- [x] B5 Due rules & backoff (K03, K04, K06, K16–K19, K24)
- [x] B6 Run summary (K15, K25)

## C. Parsers
- [x] C1 Zip + xls/xlsx sheet readers (K08, K09, K15)
- [x] C2 Sedes parser (K08, K09, K12, K14)
- [x] C3 Conglomerados parser (K10, K11, K13)
- [x] C4 Sweep test over all downloaded files

## D. Store
- [x] D1 Migrations & seed (K01)
- [x] D2 Unicad file repo (K05, K06, K15, K16)
- [x] D3 IF.data repo (K18, K20, K21)
- [x] D4 Snapshot repo (K22, K23)
- [x] D5 State, runs, status, views, lookup (K24, K26, K27, K29)

## E. Adapters
- [x] E1 Unicad list + download (K03–K06)
- [x] E2 Olinda IF.data (K17, K18)
- [x] E3 Olinda snapshots (K22, K23)

## F. Services
- [x] F1 Check (K03, K04, K06, K07, K16)
- [x] F2 Process item (K05, K08–K24)
- [x] F3 RunBatch (K07, K25)
- [x] F4 Status & lookup (K26, K27, K29)

## G. Scheduler, wiring, UI
- [x] G1 Scheduler (K02, K07)
- [x] G2 Composition root, shared client (K28)
- [x] G3 `/bko/cadastro` page with lookup (K29)
- [x] G4 Integration test (K01, K05, K26, K28)

## H. Hardening & docs
- [x] H1 Live smoke (found and fixed: DST-shifted listing dates, shutdown inside a save)
- [x] H2 Live load, results in spec §11
- [x] H3 architecture.md, CLAUDE.md
- [x] H4 PR to `uat` (#3)
