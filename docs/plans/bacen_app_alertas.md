# Plan: `bacen_app` phase 4, accounts and alerts

> Spec: `docs/specs/bacen_app_alertas.md` (L1–L17, approved 2026-12-08) · Checklist: `docs/tasks/bacen_app_alertas.md`
> Branch: `feat/app-alertas` from `uat` · Slice: `features/bacen_app/` (extended)

## Layout
```
features/bacen_app/
  domain/accounts.go              accounts, password policy, token hashing, alert validation, digest windows
  store/migrations/002_alertas.sql app_accounts, app_account_tokens, app_sessions, app_alerts, app_alert_hits,
                                  app_email_outbox
  store/accounts.go, alerts.go    accounts/tokens/sessions; alerts, hits, outbox
  service/auth.go                 invite/reset links, set password, sign in/out, lockout, sessions, viewer
  service/alerts.go               alerts page, suggestions, editor, preview, read/unread
  service/job.go                  alert job: evaluate → hits → immediate e-mails → digests → delivery with retries
  adapter/output/mailer/          SMTP relay (STARTTLS, AUTH PLAIN), disabled without SMTP_HOST
  adapter/input/controller/alertas.go  session middleware, CSRF, /app/entrar|sair|definir-senha|alertas…, /bko/contas
  adapter/input/view/alertas.templ     sign-in, set password, alerts, editor, back-office accounts
  sync/scheduler.go               runs the alert job after every index run
features/common/view/applayout.templ    top bar: Entrar / user name + unread count; Alertas menu entry
cmd/web                          SMTP_* and APP_BASE_URL env; wiring; alertas_test.go
```

## Choices
1. Alerts reuse the custom feed rule model and `evaluate` (L-D2); hits are unique per (alert, item).
2. Accounts come from the back office with one-time links (L-D1): no outgoing e-mail is needed to onboard.
3. E-mail goes through an outbox; without `SMTP_HOST` rows are `desativado` (L-D3).
4. Sessions: random 32-byte tokens stored as SHA-256, HttpOnly + SameSite=Lax cookie scoped to `/app`, renewed at
   most every 10 minutes; CSRF token per session checked on every signed POST.
