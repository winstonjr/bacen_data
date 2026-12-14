# Plan: amount and percentage of capital changes

> Spec: `docs/specs/bacen_app.md` §12, F8, A37–A41 (third amendment, approved 2026-12-14) · Checklist:
> `docs/tasks/capital_aumento_percentual.md`

## Shape

All in `features/bacen_app`; no other slice, migration or reindex.

- **`domain/dou.go`**
  - `Decision.CapitalChange() (text string, highlight bool)`: `+R$ Δ (+P%)` / `−R$ Δ (−P%)` when both amounts are
    present and differ; empty otherwise (A40). P has two decimals with thousands separators, `<0,01%` when a
    non-zero change rounds to zero, no percentage when the previous capital is 0 (A37–A39). `highlight` when the
    rounded P is above 100,00% on an increase (A41).
  - `CapitalText()` appends ` · <change>` after "de R$ X para R$ Y" (C-D1).
  - `FormatPercent(p float64) string` next to `FormatBRL`.
  - `Decision.Item` fills two new `Item` fields: `Change` (the change text, also inside `Detail`) and
    `ChangeHighlight`.
- **`adapter/input/view/components.templ`**: the detail line wraps `Change` in `<span class="capital-change">`,
  with `destaque` when highlighted; `Detail` stays the full plain text for search and tests.
- **`features/common/static/css/app.css`**: `.capital-change.destaque { font-weight: 600; color: #1f6f43; }`.
- The institution page KPI is unchanged (C-D5).

## Tests (map to scenarios)

| Test | Scenarios |
|---|---|
| `domain`: table test of `CapitalChange`/`CapitalText`/`FormatPercent` (increase, reduction, rounding, `<0,01%`, only "para", none, equal, previous 0, highlight edges 100,00% / 100,01%) | A37–A41 |
| `service/app_test.go`: feed rows for Bmp, QI and Digio carry the new text; Bmp highlighted, QI not | A37, A41 |
| `cmd/web` end-to-end: `/app/feed?tipo=dou&decisao=capital` HTML has the change and the `destaque` class | A37, A41 |
