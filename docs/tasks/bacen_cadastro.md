# Tasks: BACEN Cadastro

> Plan: `docs/plans/bacen_cadastro.md` · Spec: `docs/specs/bacen_cadastro.md`

## A. Foundations
- [x] A1 Fixture capture script with sanitising, testdata
- [x] A2 xls library spike: `sergrom/xls-reader` 655/655 (plan §6)
- [x] A3 Nav entry `/cadastro` (K29)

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
- [ ] D1 Migrations & seed (K01)
- [ ] D2 Unicad file repo (K05, K06, K15, K16)
- [ ] D3 IF.data repo (K18, K20, K21)
- [ ] D4 Snapshot repo (K22, K23)
- [ ] D5 State, runs, status, views, lookup (K24, K26, K27, K29)

## E. Adapters
- [ ] E1 Unicad list + download (K03–K06)
- [ ] E2 Olinda IF.data (K17, K18)
- [ ] E3 Olinda snapshots (K22, K23)

## F. Services
- [ ] F1 Check (K03, K04, K06, K07, K16)
- [ ] F2 Process item (K05, K08–K24)
- [ ] F3 RunBatch (K07, K25)
- [ ] F4 Status & lookup (K26, K27, K29)

## G. Scheduler, wiring, UI
- [ ] G1 Scheduler (K02, K07)
- [ ] G2 Composition root, shared client (K28)
- [ ] G3 `/cadastro` page with lookup (K29)
- [ ] G4 Integration test (K01, K05, K26, K28)

## H. Hardening & docs
- [ ] H1 Live smoke
- [ ] H2 Live load, results in spec §11
- [ ] H3 architecture.md, CLAUDE.md
- [ ] H4 PR to `uat`
