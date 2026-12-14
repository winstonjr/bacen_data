# Tasks: back-office dashboard at `/bko`

> Plan: `docs/plans/bko_painel.md` · Spec: `docs/specs/bko_painel.md`

- [x] 1. `bko_painel` domain: report, state rules, worst line, summary (P3–P9)
- [x] 2. Service: concurrent reads, 3 s timeout per source (P10)
- [x] 3. Controller, view, "Painel" sidebar item, `/` → `/app`, refresh and "Atualizar" (P1, P11–P13)
- [x] 4. Read methods in `bacen_rss`, `bacen_refined`, `bacen_app`; adapters and wiring in `cmd/web` (P2)
- [x] 5. Docs, full test run
- [x] 6. Live check on the real DB: every card "Em dia", page in ~110 ms (a copy from before the restart showed every card "Atrasado", as expected)
- [x] 7. PR (#25, merged 2026-12-13)
