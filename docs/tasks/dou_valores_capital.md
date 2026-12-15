# Tasks: tolerant capital amounts (DOU parser v6)

Specs: `docs/specs/bacen_dou.md` §12 (D17–D23), `docs/specs/bacen_app.md` §12 (A42) · Plan: `docs/plans/dou_valores_capital.md`

- [x] 1. Spec amendment and review (C-D1–C-D6, approved 2026-12-14)
- [x] 2. Parser v6: tolerant amounts, flags, control rule, unit tests (D17–D22)
- [x] 3. v5 vs v6 comparison on the live DB: 2,221 unchanged, 30 gained, 4 `capital_ajustado`, 1 `capital_incompleto`, C6 ×2 → controle
- [x] 4. `/app` warning on flagged cards (A42)
- [x] 5. Live re-parse and check (D23): 2,251 of 2,252 capital decisions with amounts; Credifit +53,61%; warnings on John Deere and Stonex
- [x] 6. PR
