# Plan: tolerant capital amounts (DOU parser v6) and the warning on `/app` cards

> Specs: `docs/specs/bacen_dou.md` §12, D17–D23 (amendment approved 2026-12-14) and `docs/specs/bacen_app.md` §12, A42 ·
> Checklist: `docs/tasks/dou_valores_capital.md`

## Shape

- **`bacen_dou/domain/tipo.go`**: `capitalAmounts` replaces the single regex. The strict v5 form is tried first; then a
  tolerant "de … para …" (sign = any run of `R`, `$`, spaces; "para" may be glued), then "para R$ Y" alone.
  `ReaisTolerant` reads an amount (last separator + 2 digits = decimal; others thousands; `,000` → `,00`) and says
  whether an ambiguous rule was used. Plausibility guard 1,000× on corrected amounts. `Assunto.Flag` carries
  `capital_ajustado` / `capital_suspeito` / `capital_incompleto`.
- A control-change rule placed before capital (C-D5).
- **`decision.go`**: flag constants; the assunto flags are copied to `Decision.Flags` (stored in `dou_decisoes.flags`,
  already exposed by `dou_eventos.flags`; no migration). `ParserVersion` 5 → 6: the service re-parses stored pages.
- **`bacen_app`**: `Decision.Aviso` from the flags; `Item.Warning`; the card shows an amber "⚠ Possível informação
  equivocada: …" line; a flagged change is never highlighted. CSS `.item .aviso`.

## Tests (map to scenarios)

| Test | Scenarios |
|---|---|
| `bacen_dou/domain`: `TestCapitalAmounts_V6` (every live typo, cut text, guard, C6), `TestCapitalFlagsOnDecision` | D17–D22 |
| `bacen_app/domain`: `TestCapitalAviso` | A42 |
| v5 vs v6 comparison on the live DB (2,221 unchanged, 30 gained, 4 ajustado, 1 incompleto, 2 retyped) | D23 |
| Live re-parse after restart; Credifit card | D23 |
