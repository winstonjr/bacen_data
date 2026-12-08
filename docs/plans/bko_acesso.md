# Plan: sign-in and access control for `/bko`

> Spec: `docs/specs/bko_acesso.md` (K1–K8, approved 2026-12-08) · Checklist: `docs/tasks/bko_acesso.md`

## Shape

- **`bacen_app`** owns accounts, so it owns the operator flag, the audit table and the use cases:
  - migration 003 (`app_accounts.bko`, `app_bko_audit`);
  - `input.Viewer.Bko`;
  - a new `input.Operators` port (`HasOperator`, `RecordBkoAction`, `EnsureOperator` for the CLI);
  - `AccountsAdmin` gains `SetOperator` (refuses self-revoke) and `RecentAudit`.
- **`features/common`** gets what every `/bko` page needs without importing `bacen_app`:
  - `common/view`: `Operator{AccountID, Name, CSRF}` in the request context, `CSRFField()` for forms, the layout
    top bar (name, "Sair") and `hx-headers` with the CSRF token, and the `BkoForbidden` page;
  - `common/audit.go`: a per-request note a handler can fill with the affected object.
- **`cmd/web/bko.go`**: the guard (K-D2) wraps the whole mux.
  - Requests outside `/bko` pass through untouched.
  - Inside `/bko`, in order: no operator in the database → `403` with the command; no session → redirect, or `401`
    with `HX-Redirect`, or `401`; not an operator → `403`; a POST with a wrong CSRF token → `403`; otherwise the
    operator goes into the context, the route runs, and a successful POST is written to the audit log.
  - `app.handler` is the guarded server handler. `app.mux` stays the bare feature routes, which the existing
    feature tests keep using; the K tests and `main` use `app.handler`.
- **`cmd/web/main.go`**: the `bko-operador` subcommand (K6) runs before the server starts and uses the same `build`.
- **Cookie** (K-D3): `Path=/`. A signed-in `/app` page re-issues it with `Path=/` and expires the old `Path=/app`
  one. `/app/entrar` with a live session re-issues it and follows `next`. `safeNext` accepts `/bko`. `Secure`
  follows `APP_BASE_URL`.

## Order (each step builds and passes tests)

1. Migration 003, domain types (`AuditEntry`), store methods, ports, service methods, and unit tests (K5 self-revoke,
   `EnsureOperator`).
2. Common: operator context, CSRF field, layout top bar and `hx-headers`, forbidden page, audit note.
3. Guard in `cmd/web` with `app.handler`; `main` serves it.
4. Cookie path, re-issue and `next`; CSRF field on every `/bko` form (`/bko/contas`, custom feed editor).
5. `/bko/contas`: operator toggle, audit list.
6. `bko-operador` subcommand.
7. `cmd/web/bko_test.go`: K1–K8, with K2 sweeping every `/bko` route pattern found in the source.
8. Docs (architecture, CLAUDE.md), live run: create the first operator, restart, check pages.

## Scenario map
| Scenario | Where |
|---|---|
| K1, K2, K3 | guard (`cmd/web/bko.go`), `bko_test.go` |
| K4 | guard CSRF check, `CSRFField`, `hx-headers` |
| K5 | `SetOperator`, `/bko/contas` toggle |
| K6 | `EnsureOperator`, `bko-operador`, forbidden page with the command |
| K7 | cookie changes in the `bacen_app` controller |
| K8 | audit note, `RecordBkoAction`, `/bko/contas` list |

## Risks
- **Locking yourself out on deploy:** the live app locks `/bko` as soon as it restarts with this code. Run
  `bko-operador` against the live DB first, which works while the old server is still running.
- **HTMX and `401`:** htmx follows `HX-Redirect` whatever the status, so the fragments send the user to sign in.
