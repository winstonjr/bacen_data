# Tasks: sign-in and access control for `/bko`

Spec `docs/specs/bko_acesso.md` · Plan `docs/plans/bko_acesso.md`

- [x] 1. Migration 003, store, ports, service (operator flag, audit, `EnsureOperator`), unit tests (K5, K6)
- [x] 2. `features/common`: operator context, `CSRFField`, layout top bar and `hx-headers`, `BkoForbidden`, audit note
- [x] 3. Guard in `cmd/web/bko.go`; `app.handler` served by `main` (K1–K4, K8)
- [x] 4. Cookie `Path=/`, re-issue, `next` to `/bko`, `Secure` from `APP_BASE_URL` (K7); CSRF field on `/bko` forms
- [x] 5. `/bko/contas`: operator toggle and audit list (K5, K8)
- [x] 6. `bko-operador` subcommand (K6)
- [x] 7. `cmd/web/bko_test.go`: K1–K8 with the route sweep
- [x] 8. Docs
- [x] 9. Live run after merge: create the first operator with `bko-operador`, restart, check pages
