# Spec: sign-in and access control for the back office at `/bko`

Status: draft 2026-12-08, **approved 2026-12-08** (K-D1–K-D5 as proposed); amended 2026-12-09 (K-D6: operators have no company). Comes from decision L-D4 of `docs/specs/bacen_app_alertas.md`
(`/bko` stayed open in phase 4; protecting it gets its own spec and plan). IDs here use the prefix **K**.

## 1. Goal

Today every `/bko` page and action is open to anyone who can reach the server. That includes creating `/app`
accounts and issuing their password links (`/bko/contas`), editing published custom feeds, and pages that show
registry data and account e-mails. Before the app is published (Docker Hub image, `main` branch), `/bko` must only
be usable by signed-in back-office operators.

## 2. Scope

In:
- A back-office permission on the existing `/app` accounts (`bacen_app`), granted and revoked at `/bko/contas`.
- One guard in front of every `/bko` route (GET and POST, HTMX fragments included), applied in `cmd/web`.
- CSRF protection on every `/bko` POST.
- A command-line way to create the first operator, since `/bko/contas` itself becomes protected.
- A small audit log of back-office actions that change data.

Out:
- Roles finer than "operator or not" (e.g. read-only operators).
- Two-factor authentication, SSO, IP allow lists (can be added in front by a reverse proxy).
- Protecting `/app` pages, which stay public as in phase 1 and 4.

## 3. Behaviour

### 3.1 Who is an operator
- An operator is an active `/app` account with the back-office permission (`app_accounts.bko = 1`). There are no
  separate operator accounts: the same e-mail, password, lockout and session rules of phase 4 apply (K-D1).
- Operators grant and revoke the permission at `/bko/contas` ("Acesso ao back-office"). An operator cannot revoke
  their own permission, so at least one operator always remains.
- Deactivating an account also removes its back-office access, because inactive accounts cannot sign in.

### 3.2 The guard
- Every path under `/bko` goes through one guard installed in `cmd/web` around the `/bko/` routes; features keep
  registering their routes as today and don't import `bacen_app` (K-D2).
- No session: a GET redirects to `/app/entrar?next=<path>`; an HTMX request gets `401` with `HX-Redirect` to the
  sign-in page; a POST gets `401`.
- A session without the permission: `403` with a short page "Sem acesso ao back-office" and a link to `/app`.
- After signing in, the user returns to the `/bko` page they asked for (the `next` check accepts `/app` and `/bko`
  paths only).
- The `/bko` top bar shows the operator's name and a "Sair" link.

### 3.3 Session cookie
- The session cookie `bacen_sessao` moves from `Path=/app` to `Path=/`, so one sign-in covers `/app` and `/bko`
  (K-D3). HttpOnly, SameSite=Lax, 30 days, renewal and expiry stay as in phase 4. `Secure` is set when
  `APP_BASE_URL` starts with `https://`.
- Existing sessions keep working: on the first request after the change the cookie is re-issued with the new path.

### 3.4 CSRF
- Every `/bko` POST must carry the session's CSRF token, either as the form field `csrf` or as the header
  `X-CSRF-Token` (HTMX requests get it from `hx-headers` set on the layout). A missing or wrong token gives `403`
  and changes nothing.

### 3.5 First operator
- `web_app bko-operador --email <e-mail> --name <nome>` (a subcommand of the existing binary,
  using `BACEN_RAW_DB`) creates the account if it doesn't exist, with no company (K-D6), grants the permission, and prints a one-time
  password link (7 days), the same link `/bko/contas` issues. For an existing account it only grants the permission
  and prints a new link if the account has no password yet.
- The command never prints or logs the full e-mail except in the link's confirmation line on the terminal that ran
  it. It works when the server is running (SQLite WAL).
- While there is no operator at all, every `/bko` page shows the `403` page with the command to run (K-D4).

### 3.6 Audit log
- Every successful `/bko` POST records who did it, when, the action (route) and the affected object (account id,
  feed slug), in `app_bko_audit`. Form contents are not stored, so passwords, links and e-mails never land there.
- `/bko/contas` shows the last 50 entries.

## 4. Data model (`bacen_app` migration 003)
- `app_accounts` gains `bko INTEGER NOT NULL DEFAULT 0`.
- `app_bko_audit(audit_id, account_id, action, object, created_at)`, indexed by `created_at`.

## 5. Non-functional
- The guard adds at most one indexed session lookup per request (the same one `/app` already does), under 1 ms.
- No new dependency.
- `go test ./...` keeps covering every `/bko` page. Feature tests call the bare routes (`app.mux`); the K tests go
  through the guarded handler (`app.handler`) and sign in as an operator, and K2 sweeps every `/bko` route pattern
  found in the source.
- Personal data rules of phase 4 apply: e-mails only in `app_accounts` and the outbox, masked in logs.

## 6. Decisions (approved 2026-12-08)
| # | Decision | Review |
|---|---|---|
| K-D1 | Operators are `/app` accounts with a permission flag, not a separate account table or a shared password. One sign-in, one set of password rules. | ok |
| K-D2 | The guard lives in `cmd/web` (composition root) and wraps every `/bko/` route; features don't change their routes or import `bacen_app`. | ok |
| K-D3 | The session cookie moves to `Path=/` so one sign-in covers `/app` and `/bko`. | ok |
| K-D4 | The first operator is created by a CLI subcommand; there is no "first visitor becomes admin" and no admin password in env vars. | ok |
| K-D5 | One permission level (operator); finer roles only when someone needs them. | ok |
| K-D6 | Operators don't work at a supervised institution, so an account made by `bko-operador` has no company (`company_raiz` empty). In `/app` such an account sees no "Sua empresa" card and no company suggestions (Minha empresa, Meu conglomerado, Mesmo segmento e porte), and a new alert starts with no institution. `/bko/contas` still requires a company for the accounts it creates, and shows "—" for accounts without one. | requested 2026-12-09 |

## 7. Acceptance Tests

```gherkin
Feature: sign-in and access control for /bko

  Background:
    Given the account "op@example.com" with the back-office permission
    And the account "ana@example.com" without it

  @K1
  Scenario: Anonymous visitor is sent to sign in
    When I open /bko/cadastro without a session
    Then I am redirected to /app/entrar?next=/bko/cadastro
    And after signing in as "op@example.com" I land on /bko/cadastro

  @K2
  Scenario: Every /bko route is guarded
    When I request each registered /bko route without a session, including HTMX fragments and POSTs
    Then GETs redirect to /app/entrar, HTMX requests get 401 with HX-Redirect, and POSTs get 401
    And no route under /bko answers 200 without a session

  @K3
  Scenario: Signed-in user without permission
    When "ana@example.com" opens /bko/feeds
    Then they get 403 with the page "Sem acesso ao back-office" and a link to /app
    And /app/alertas still works for them

  @K4
  Scenario: CSRF on back-office actions
    Given I am signed in as "op@example.com"
    When I POST /bko/feeds-personalizados/salvar without the CSRF token, or with another session's token
    Then I get 403 and the feed is unchanged
    And the same POST with the right token saves the feed

  @K5
  Scenario: Grant and revoke the permission
    Given I am signed in as "op@example.com"
    When I grant "Acesso ao back-office" to "ana@example.com" at /bko/contas
    Then "ana@example.com" can open /bko/feeds
    And after I revoke it they get 403 on their next request
    And I cannot revoke my own permission

  @K6
  Scenario: First operator from the command line
    Given a database with no operator
    When I open /bko/feeds
    Then I get 403 with the command "web_app bko-operador"
    When I run "web_app bko-operador --email op2@example.com --name Op"
    Then it prints a one-time link /app/definir-senha?token=…
    And the account has no company
    And after setting the password through it, "op2@example.com" can open /bko/feeds

  @K7
  Scenario: One sign-in for /app and /bko
    Given I signed in at /app/entrar as "op@example.com" before this change (cookie Path=/app)
    When I open /app and then /bko/contas
    Then the cookie is re-issued with Path=/ and both pages work without signing in again
    And "Sair" on either page ends the session for both

  @K8
  Scenario: Audit log
    Given I am signed in as "op@example.com"
    When I create an account and save a custom feed
    Then /bko/contas lists both actions with my name, the time, the route and the object
    And no audit row contains an e-mail, a password or a token
```

## 8. Plan outline (detailed in `docs/plans/bko_acesso.md` once this spec is approved)
1. Migration 003 (`bko` flag, audit table); repo and service methods (`IsOperator`, grant/revoke, audit).
2. Cookie path change with re-issue; `next` accepts `/bko`.
3. Guard and CSRF in `cmd/web` around `/bko/`; CSRF token in the `/bko` layout (`hx-headers`) and forms.
4. `/bko/contas`: permission toggle, audit list; top bar with name and "Sair".
5. `bko-operador` subcommand.
6. Tests (K1–K8, and the route sweep for K2), docs, deploy note: create the first operator before restarting the
   live app with this change.
