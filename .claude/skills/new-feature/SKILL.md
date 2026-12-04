---
name: new-feature
description: Scaffold a new vertical-slice feature under features/<name>/ with the hexagonal folder layout, and wire it into cmd/web/main.go. Use when the user asks to create, add or scaffold a new feature/slice/module.
argument-hint: <feature_name in snake_case>
---

# Scaffold a new feature: `$ARGUMENTS`

1. **Check prerequisites.**
   - The feature name must be snake_case. Ask the user if none was given.
   - Make sure you are on a `feat/` branch from `uat`, not on `uat`.
   - Look for a spec in `docs/specs/` with Gherkin acceptance tests. If there is none, say so and offer to write the spec first. Do not invent behaviour that isn't in a spec.
   - Read `docs/architecture.md`.

2. **Create only the layers the feature needs**, under `features/<name>/`:
   - `domain/`: entities and pure logic (always)
   - `port/input/`: use-case interface(s) (always)
   - `port/output/`: interfaces for persistence and external calls (if any)
   - `service/`: implements `port/input` and depends on `port/output` (always)
   - `store/`: SQLite implementations of `port/output` (if it persists)
   - `adapter/output/`: HTTP clients such as the BACEN RSS fetcher (if it calls out)
   - `sync/` or `worker/`: schedulers or queue workers (if it runs in the background)
   - `adapter/input/controller/routes.go` with `func RegisterRoutes(mux *http.ServeMux, ...)` (if it has HTTP routes)
   - `adapter/input/view/*.templ` using the `features/common` layout (if it has UI)

   Skip layers the feature doesn't need. Don't create empty folders.

3. **Wire it in `cmd/web/main.go`**: construct store → service → controller, start any sync/worker, and call `RegisterRoutes`. No other file should construct the feature's dependencies.

4. **Add tests next to the code.** Unit-test `domain`/`service` with fakes of the `port/output` interfaces, and make them mirror the spec's Gherkin scenarios.

5. **Verify:** `templ generate && go build ./... && go test ./features/<name>/...`

6. **Update docs:** add the feature (and any new database or background job) to `docs/architecture.md`.
