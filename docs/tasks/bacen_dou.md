# Tasks: `bacen_dou`

> Plan: `docs/plans/bacen_dou.md` · Spec: `docs/specs/bacen_dou.md`

## A. Foundations
- [ ] A1 Fixtures: 04/12/2026 p.150, 31/01/2020 p.31, search result and error pages
- [ ] A2 `bcbhttp.Client.Do` (POST/headers/cookies through the shared limiter, no retries)
- [ ] A3 go-pdfium (WASM) dependency and extractor test on the fixtures

## B. Domain
- [ ] B1 Settings and calendar (D1, D11)
- [ ] B2 Decision parser, continuation, parse errors (D3, D4, D5, D7, D8)
- [ ] B3 Tipo classifier and capital values (D3, D5)
- [ ] B4 Month queue and daily window (D10, D11)

## C. Adapters
- [ ] C1 Portal: session, search with paging, page PDF, firewall and session detection (D2, D12, D13)
- [ ] C2 PDF text extractor (D3, D4)

## D. Store
- [ ] D1 Migration and seed (D1)
- [ ] D2 Pages (append-only) and decisions (D6, D9, D14)
- [ ] D3 Months, runs, views `dou_decisoes_current` and `dou_eventos` (D10, D15)

## E. Service and scheduler
- [ ] E1 Month processing, continuation, re-parse (D2, D6, D7, D8)
- [ ] E2 Backfill, daily check, firewall stop, scheduler (D10, D11, D12, D13)

## F. Page
- [ ] F1 `/bko/dou` with lookup (D16)

## G. Ship
- [ ] G1 End-to-end test with a fake portal
- [ ] G2 Docs: architecture, CLAUDE.md, spec §11
- [ ] G3 Live backfill 2020 → today
- [ ] G4 PR to `uat`
