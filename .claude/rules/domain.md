---
paths:
  - "features/**/domain/**"
  - "features/**/port/**"
  - "features/**/service/**"
---

# Hexagonal core (domain / port / service)

- `domain/` is pure Go. It must not import `database/sql`, `net/http`, templ, SQLite, or any other package from this project.
- `port/input` holds use-case interfaces that `service/` implements. `port/output` holds interfaces such as repositories and RSS fetchers, implemented by `store/` and `adapter/output/`.
- `service/` depends only on `domain` and `port` interfaces, never on concrete stores or adapters. The wiring happens in `cmd/web/main.go`.
- Never import another feature's `domain`, `service` or `store`. Shared needs go in `features/shared` / `features/common` or through the composition root.
- Unit-test `domain` and `service` with fakes of the `port/output` interfaces (testify for assertions).
