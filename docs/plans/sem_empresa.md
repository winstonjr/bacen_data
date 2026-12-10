# Plan: accounts without a company

> Spec: `docs/specs/bacen_app_alertas.md` §12 (L-D5–L-D8, L1, L2, L7, L8, L18–L23; approved 2026-12-10) ·
> Checklist: `docs/tasks/sem_empresa.md`

## Shape

- **Migration 004** drops `app_accounts.company_raiz` (L-D6). `domain.Account.CompanyRaiz` and
  `input.Viewer.CompanyRaiz` go away.
- **Accounts:** `CreateAccount(ctx, email, name)` without a company. `EnsureOperator` uses it as is. `/bko/contas`
  loses the field and the column (L1, L2, L23).
- **Alerts page:** `AlertsPage.Company` goes away. Suggestions are only one per published custom feed, and
  `CreateSuggested` accepts only `feed:` keys. With no alerts, the page shows the empty state with an institution
  search (L7). The new-alert form starts with no institution.
- **Acompanhar:** a new use case `Follow(ctx, viewer, raiz, kind)` on `input.Alerts`, with kind `instituicao` |
  `conglomerado` | `segmento`.
  - It builds the rules as the old company suggestions did, from the given institution, and names the alert after it.
  - Before saving, it looks for one of the viewer's alerts with exactly the same rules. If there is one, it returns that
    alert's id and `existing=true` (L-D8, L20).
- **Route:** `POST /app/instituicoes/{raiz}/acompanhar` (signed in, with CSRF) redirects to
  `/app/instituicoes/<raiz>?acompanhar=criado|existe&alerta=<id>`.
- **Institution page:**
  - Signed in: an "Acompanhar" card with up to three buttons. "Com o conglomerado" appears only when
    `ConglomeradoMembers` has more than one root; "Mesmo segmento e porte" only when there is a segment (L18, L19).
  - Signed out: a link to `/app/entrar?next=/app/instituicoes/<raiz>` (L21).
  - After a redirect, a flash says "Alerta criado" or "Você já acompanha", with a link to the alert.

## Order

1. Migration 004; domain, store, ports and service without a company; fix the tests (L1, L2, L23).
2. Alerts page: suggestions, empty state, new-alert form (L7).
3. `Follow` service with duplicate detection, and unit tests (L8, L18–L20, L22).
4. Route, institution page card and flash; e2e test through the mux (L8, L21).
5. Docs (`CLAUDE.md`, `docs/architecture.md`), full test run, PR.

## Scenario map

| Scenario | Where it's tested |
|---|---|
| L1, L2 | service `TestAccountsAndSignIn`, e2e `TestEndToEndAlertas` |
| L7 | service `TestFollow` (page), e2e |
| L8, L18, L19, L20, L22 | service `TestFollow` |
| L21 | e2e `TestEndToEndAlertas` |
| L23 | store migration test (`TestMigration004`) |
