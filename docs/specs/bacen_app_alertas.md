# Spec: `bacen_app` phase 4, accounts, company profile and alerts

Status: written 2026-12-07 under the user's instruction to proceed overnight without review and implemented before
review; **approved 2026-12-08** (L-D1–L-D3 as written; L-D4 leads to a separate spec for `/bko` access, §6).
Idea: `docs/ideas/app_frontend.md` §5 item 4 and §4 ("an alert is a feed with an owner and a delivery channel").
Base spec: `docs/specs/bacen_app.md` (phase 1). IDs here use the prefix **L**.

## 1. Goal

Let a user sign in, tie the account to their company (one CNPJ raiz), and follow what matters to them through alert
rules. Each rule is a custom feed with an owner; matches become notifications in `/app` and, when the server has an
SMTP relay configured and the user opted in, e-mails (immediate, daily or weekly).

## 2. Scope

In:
- Accounts created in the back office (`/bko/contas`), with a one-time link to set the password (no self sign-up,
  no outgoing e-mail needed to onboard).
- Sign in and sign out at `/app/entrar` and `/app/sair`; a password reset link generated in the back office.
- `/app/alertas`: company card, suggested alerts, the user's alerts (create, edit, pause, delete) and notifications
  (unread first, mark as read).
- The same rule model as custom feeds (`docs/specs/bacen_app.md` §4.5) plus name, frequency and e-mail opt-in.
- An alert job after every index run: new matches become notifications; e-mails go to an outbox.
- An SMTP mailer used only when `SMTP_HOST` is set; otherwise e-mails are recorded as `desativado` in the outbox.

Out: self sign-up, e-mail verification, more than one company per account, SSO, roles inside an account, push or
WhatsApp channels, protecting `/bko` (it stays as it is: an internal back office), any AI feature.

Public pages stay public: `/app` without signing in works exactly as in phase 1 (F2 stays true for reading).

## 3. Behaviour

### 3.1 Accounts (back office)
- `/bko/contas` lists accounts (e-mail, name, company, active, last sign-in, alerts count) and has "Nova conta".
- A new account needs e-mail (unique, case-insensitive), name and company CNPJ raiz (must exist in the registry).
- Creating an account, or asking for a reset, shows a link `/app/definir-senha?token=…` valid for 7 days, used once.
  The back office copies it to the user by its own means.
- An account can be deactivated: its sessions end and it cannot sign in; its alerts stop.

### 3.2 Passwords and sessions
- Password: at least 10 characters; stored with bcrypt (cost 12). Tokens (invite, reset, session) are random 32 bytes,
  stored only as SHA-256.
- Session cookie `bacen_sessao`: HttpOnly, SameSite=Lax, Secure when the request came over TLS, 30 days, renewed on use.
- Every form that changes state carries a per-session CSRF token; a POST without it answers 403.
- Five wrong passwords in a row lock the account for 15 minutes; the message never says whether the e-mail exists.

### 3.3 Company profile and suggestions
- `/app/alertas` shows the company (name, CNPJ raiz, segment, size, link to its page).
- Suggested alerts, each created with one click and then editable:
  1. **Minha empresa**: publications citing it, registry events and DOU decisions about it.
  2. **Meu conglomerado**: the same with its prudential conglomerado.
  3. **Mesmo segmento e porte**: DOU decisions and registry events of institutions in the company's segment and size.
  4. One per published custom feed ("Seguir Parceiros"): a copy of its rules.

### 3.4 Alert rules
- Fields: name; the four rule groups of a custom feed (institutions with optional conglomerado, registry attributes,
  what enters with DOU decision types, keywords); frequency `imediato` | `diario` | `semanal`; "também por e-mail";
  active.
- Validation as for custom feeds (at least one "O que entra"), plus name required; errors next to the field.
- A user sees and edits only their own alerts; another user's alert id answers 404.

### 3.5 Matching and notifications
- After every index run (and at least every 5 minutes), each active alert of an active account is evaluated with the
  same function as custom feeds, over items published since the alert was created (minus one day, to catch items
  indexed late). Items already notified for that alert are skipped. Each new match is one notification with the
  item's label, title, date, link and reasons.
- Items published before the alert existed are never notified; the editor's preview shows them.
- The top bar shows the unread count to a signed-in user; `/app/alertas` lists notifications, newest first, unread
  first, 50 per page, with "marcar como lida" and "marcar todas".

### 3.6 E-mail
- E-mail opted in: `imediato` sends one message per alert per run with its new matches; `diario` sends one digest at
  08:00 (Brasília) with the previous day's matches of every daily alert; `semanal` on Mondays at 08:00.
- Every message goes through `app_email_outbox` (to, subject, body, status `pendente` | `enviado` | `falhou` |
  `desativado`, attempts). Without `SMTP_HOST` the status is `desativado` and nothing leaves the server.
- With SMTP: STARTTLS when offered, `SMTP_USER`/`SMTP_PASS` auth, `SMTP_FROM` sender; three attempts with backoff.
- Message body: plain text, the items with their links to `/app` (absolute when `APP_BASE_URL` is set).

## 4. Data model (`bacen_app` migration 002, tables `app_*`)
- `app_accounts(account_id, email, name, company_raiz, password_hash, active, created_at, last_login_at,
  failed_logins, locked_until)`.
- `app_account_tokens(token_hash, account_id, kind, created_at, expires_at, used_at)`; kind `convite` | `redefinicao`.
- `app_sessions(token_hash, account_id, csrf, created_at, expires_at, last_seen_at)`.
- `app_alerts(alert_id, account_id, name, rules_json, frequency, email, active, created_at, updated_at, last_run_at)`.
- `app_alert_hits(alert_id, item_key, kind, item_date, label, title, link, reasons, created_at, read_at, emailed_at)`,
  unique `(alert_id, item_key)`.
- `app_email_outbox(email_id, account_id, to_addr, subject, body, status, attempts, created_at, sent_at, error)`.

## 5. Non-functional
- No new external dependency besides `golang.org/x/crypto/bcrypt`.
- The alert job must not block the index scheduler for more than a few seconds on the live DB (target < 2 s for 100
  alerts).
- E-mail addresses are personal data: stored only in `app_accounts` and the outbox, never logged in full (logs mask
  the local part), never sent anywhere except the configured SMTP relay.

## 6. Decisions (approved 2026-12-08)
| # | Decision | Review |
|---|---|---|
| L-D1 | Accounts are created in the back office with a one-time link; no self sign-up and no onboarding e-mail. | Ok |
| L-D2 | Alerts reuse the custom feed rule model and evaluation (no second rule engine). | Ok |
| L-D3 | E-mail is off unless `SMTP_HOST` is configured; the outbox records every message either way. | Ok |
| L-D4 | `/bko` stays unauthenticated (internal) in this phase; protecting it is a separate decision. | Ok for now; protecting `/bko` gets its own spec and plan (`docs/specs/bko_acesso.md`). |

## 7. Acceptance Tests

```gherkin
Feature: accounts, company profile and alerts in /app

  @L1
  Scenario: Back office creates an account with a one-time link
    When I create the account "ana@example.com" for company 34.337.707 at /bko/contas
    Then I see a link /app/definir-senha?token=… valid for 7 days
    And /bko/contas lists the account as active with no sign-in yet

  @L2
  Scenario: Account validation
    When I create an account with an e-mail already in use, or a CNPJ raiz that is not in the registry
    Then the form shows the error next to the field and nothing is saved

  @L3
  Scenario: Set the password once
    Given the one-time link of "ana@example.com"
    When I set a password of at least 10 characters
    Then I am signed in and sent to /app/alertas
    And opening the same link again says it is no longer valid

  @L4
  Scenario: Sign in, sign out and lockout
    When I sign in with the right password
    Then the top bar shows my name and the unread count
    When I type a wrong password five times
    Then sign-in is refused for 15 minutes with the same message as for an unknown e-mail
    When I sign out
    Then /app/alertas sends me to /app/entrar

  @L5
  Scenario: Public pages stay public
    When I open /app, /app/feed and /app/instituicoes without signing in
    Then they answer 200 and show "Entrar" in the top bar

  @L6
  Scenario: CSRF
    When a signed-in user's browser posts to /app/alertas/salvar without the form token
    Then the answer is 403 and nothing changes

  @L7
  Scenario: Company card and suggestions
    Given I am signed in as a user of company 34.337.707
    When I open /app/alertas
    Then I see BMP Sociedade de Crédito Direto S.A. with its segment and size
    And the suggestions "Minha empresa", "Meu conglomerado", "Mesmo segmento e porte" and one per published custom feed

  @L8
  Scenario: Create an alert from a suggestion and edit it
    When I click "Minha empresa"
    Then an alert "Minha empresa" exists with my company, publications, registry events and DOU decisions
    When I change its frequency to "diario" and tick "também por e-mail"
    Then the alert is saved with those values

  @L9
  Scenario: Alerts belong to their owner
    Given another user's alert 7
    When I open /app/alertas/7
    Then the answer is 404

  @L10
  Scenario: New matches become notifications once
    Given my alert "Minha empresa" created yesterday
    When a comunicado citing 34.337.707 is indexed and the alert job runs
    Then I have one unread notification with the comunicado, its link and "o CNPJ 34.337.707 está no texto"
    When the job runs again
    Then there is still one notification

  @L11
  Scenario: Nothing from before the alert
    Given documents citing my company published last month
    When I create the alert today and the job runs
    Then no notification is created for them
    And the editor's preview lists them

  @L12
  Scenario: Read and unread
    When I mark a notification as read
    Then the unread count drops by one
    When I click "marcar todas"
    Then the unread count is zero

  @L13
  Scenario: E-mail disabled without SMTP
    Given SMTP_HOST is not set and my alert has "também por e-mail" with frequency "imediato"
    When the job creates a notification
    Then the outbox has one message to me with status "desativado"
    And no network connection is made

  @L14
  Scenario: E-mail through SMTP
    Given SMTP_HOST points to a test SMTP server
    When the job creates notifications for an "imediato" alert with e-mail
    Then the server receives one message with the items and their links, and the outbox row is "enviado"

  @L15
  Scenario: Daily digest
    Given a "diario" alert with e-mail and two matches yesterday
    When the job runs at 08:00 Brasília
    Then one digest message lists both items, and running again the same day sends nothing

  @L16
  Scenario: Deactivated account
    When the back office deactivates my account
    Then my session ends, I cannot sign in, and my alerts are not evaluated

  @L17
  Scenario: Raw features and phase 1 keep their boundaries
    Then bacen_app still reads only the views of its spec §3 and writes only app_* tables
```

## 8. Plan outline
1. Migration 002, domain (password policy, tokens, alert validation, digest schedule), ports.
2. Store: accounts, tokens, sessions, alerts, hits, outbox.
3. Service: auth (invite, set password, sign in/out, lockout, sessions, CSRF), alerts (CRUD, suggestions, preview),
   alert job (evaluate, hits, outbox), mailer adapter (SMTP / disabled).
4. Controllers and views: `/app/entrar`, `/app/sair`, `/app/definir-senha`, `/app/alertas…`, top bar, `/bko/contas`.
5. Scheduler hook after index runs; e2e test; docs; PR.

## 11. Results (2026-12-07)

- **Tests:** domain (password, e-mail, digest windows), service (accounts, sign-in, lockout, alerts, notifications,
  e-mail with retries and digests, on stand-in views), the SMTP adapter against an in-test SMTP server, and
  `TestEndToEndAlertas` through the real mux (sign-up link, password, cookie flags, CSRF 403, suggestions, editor
  validation, 404 for another user's alert, open-redirect refusal, deactivation). L17 is the existing
  `TestAppBoundaries`.
- **Live timing** (a temporary copy of the live DB, 100 alerts of four kinds looking back 30 days): the first run made
  1,015 notifications and queued 38 immediate e-mails (status `desativado`, no SMTP) in 0.73 s; a run with nothing new
  takes 0.71 s. Target < 2 s (§5).
- **Not done:** no e-mail was sent for real (no relay configured); "Mesmo segmento e porte" stores the institutions of
  that segment and size at creation time (an AND of two attributes does not fit the OR inside rule group 2), so it
  does not follow later registry changes.
