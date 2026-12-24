# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Status

Implemented:
- `features/bacen_rss`: raw ingestion of all BCB feeds into `raw_bc_rss.db`; status page at `/bko/feeds`.
- `features/bacen_fulltext`: full text of atos, comunicados and normativos, plus PDFs for documents without text, in the same DB; status page at `/bko/fulltext`.
- `features/bacen_cadastro`: registry of supervised institutions (Unicad monthly files since 2007, IF.data cadastro quarters since 2000, BaaS and verified-domain snapshots, and the MTE list of institutions enabled for Crédito do Trabalhador with its history as events in `cad_eventos`) in the same DB; page with CNPJ lookup at `/bko/cadastro`.
- `features/bacen_app`: the end-user frontend at `/app` (Início, Feed with custom feeds, Instituições, Instituição, Normas, reader, global search) over the raw features' views, with its own FTS5 search index and document → institution mention index; custom feeds are edited at `/bko/feeds-personalizados`. Phase 4 adds accounts (created at `/bko/contas` with a one-time password link; accounts have no company), sign-in, and alerts at `/app/alertas` (custom-feed rules with an owner; notifications, optional e-mail through SMTP). Users follow an institution with "Acompanhar" on its page, which creates an alert. Teams (`docs/specs/bacen_app_equipes.md`) are created at `/bko/equipes`; members see theirs at `/app/equipe`, share team alerts in `/app/alertas` (every alert read is scoped by `output.Scope`) and edit team feeds at `/app/equipe/feeds`, shown at `/app/feed/equipe/<slug>` (feed reads take a team id; 0 = global only). Alerts carry up to 5 tags, filtered with `/app/alertas?tag=`. `/bko` is protected: only operators (accounts with the back-office permission) get in, with CSRF on every POST and an audit log (`docs/specs/bko_acesso.md`).
- `features/bacen_refined` (first slice): rule-based events (tema, evento, estágio, polaridade) and the institutions they concern for every ato and comunicado, plus the DOU decisions mapped to the same codes, in the view `ref_eventos`; status page at `/bko/refined`. Raise `RulesVersion` in `features/bacen_refined/domain/rules.go` when a rule change alters the output.
- `features/bacen_dou`: BCB corporate decisions (capital changes, control transfers, authorisations, cancellations…) published in the DOU Seção 3 since 2020, collected from the public DOU search portal as page PDFs and parsed per decision, in the same DB; status page with CNPJ lookup at `/bko/dou`.
- `features/bko_painel`: the back-office home at `/bko`: one card per source (RSS, full text, cadastro, DOU, refined, `/app` index) with its sync state, last check and last new data, refreshed every 30 s; fed by adapters in `cmd/web/painel.go` over each feature's status port. `/` redirects to `/app`. When a feature adds a source or changes its status port, update its card there.

Next: later `bacen_refined` slices (people, roles, norm relations; the review-queue batch; `docs/ideas/bacen_refined_layer.md`). Specs, plans and task lists are under `docs/`. Keep `docs/architecture.md` and this file current as features land.

## Architecture

Go + templ + HTMX + SQLite web app that ingests BACEN RSS feeds. It uses vertical slices under `features/<name>/` with hexagonal layers inside each slice, and `cmd/web/main.go` as the composition root. **Read `docs/architecture.md` before creating or restructuring any feature.**

## Branching

The default branch is `uat`, not `main`. **Never commit directly to `uat`.** Branch from it and merge back via PR:

```bash
git checkout uat && git pull origin uat
git checkout -b feat/<description>   # or bug/<description>
# implement, commit, push
gh pr create --base uat
```

Keep `main`: it is the release branch. Pushes to `main` (promoting `uat` to it) will trigger publishing the image to Docker Hub; that pipeline doesn't exist yet. Never delete it, and never target feature PRs at it.

## Commands

```bash
air                    # hot reload (or ~/go/bin/air); runs templ generate on change; server on :8081
make build             # templ generate + go build → tmp/web_app
templ generate         # regenerate *_templ.go from .templ files
go test ./...                                    # all tests
go test ./features/<feature>/...                 # one feature
go test ./features/<feature>/... -run TestName   # one test
./scripts/capture_fixtures.sh                    # refresh BCB fixtures in features/bacen_rss/adapter/output/testdata
./scripts/capture_fulltext_fixtures.sh           # refresh full-text fixtures (repo is public: no personal data in fixtures)
./scripts/capture_cadastro_fixtures.sh           # refresh registry fixtures (incl. Crédito do Trabalhador pages); masks e-mail local parts
BACEN_CAD_SWEEP=<dir> go test ./features/bacen_cadastro/parse -run TestSweep -v   # parse a full Unicad download (local only)
BACEN_DOU_TEXTS=<dir> go test ./features/bacen_dou/domain -run TestSweep -v     # parse a folder of DOU page texts (local only)
./tmp/web_app bko-operador --email <e-mail> --name <nome>     # create or promote a /bko operator; prints a one-time password link
```

`/bko` needs a signed-in operator (`docs/specs/bko_acesso.md`). Until the database has one, every `/bko` page answers
403 with the command above. Every `/bko` form needs `@common.CSRFField()`.

Runtime env: `ADDR` (default `:8081`), `BACEN_RAW_DB` (default `./raw_bc_rss.db`); for `/app` alert e-mails `SMTP_HOST`, `SMTP_PORT` (587), `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM` (without `SMTP_HOST` e-mail is off and only recorded in `app_email_outbox`) and `APP_BASE_URL` (absolute links in e-mails). Runtime knobs (poll interval, rate limit, retries) live in the `settings` table; feeds live in the `feeds` table. Full-text knobs (batch size, priority departments, change-check cadence) live in `ft_settings`; `enabled=0` pauses it. Cadastro knobs (check cadence, batch size, first IF.data quarter, parser version, `ct_wayback_backfill`) live in `cad_settings`; `enabled=0` pauses it. DOU knobs (`from_month`, `batch_pages`, `gap_seconds`, `check_days`, `check_hours`, parser version) live in `dou_settings`; `enabled=0` pauses it. The `/app` indexer runs every 5 minutes; raise `IndexVersion` in `features/bacen_app/service/indexer.go` to rebuild the search and mention indexes.

Every `makefile` build target must run `templ generate` first. Air should watch `.go`, `.templ`, `.css`, `.js`.

## Documentation

Planning artefacts go under `docs/`, never in the project root or `tasks/`:

| Directory | Contents |
|---|---|
| `docs/ideas/` | Idea one-pagers (`/agent-skills:idea-refine`) |
| `docs/specs/` | Feature specs (`/agent-skills:spec`); they must include Gherkin acceptance tests |
| `docs/plans/` | Implementation plans (`/agent-skills:plan`) |
| `docs/tasks/` | Task checklists |
| `docs/base_template/` | Visual reference for all UI |
