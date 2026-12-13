# Spec: back-office dashboard at `/bko`

Status: draft 2026-12-13, **approved 2026-12-13** (P-D1, P-D3–P-D6 and P-D8 as proposed; P-D2 and P-D7 changed in
review). IDs here use the prefix **P**.

## 1. Goal

`/bko` itself has no page: a signed-in operator who opens `/bko` (or `/bko/`) gets "404 page not found", and `/`
sends them to `/bko/feeds`. Each source has its own status page, but there is no single place that answers "is
everything synced, and when did each source last bring something new?".

This spec adds a dashboard at `/bko`, with the same sidebar as the other `/bko` pages, that sums up every source and
the derived layers in one screen. It becomes the back-office home page.

## 2. Scope

In:
- `GET /bko` and `GET /bko/` render the dashboard; `/` redirects to `/app` (it will get its own page later).
- One card per source or layer (§3.2): sync state, last check, last new data, a few key counts, link to its page.
- A summary line on top: everything in sync, or how many sources need attention.
- "Painel" as the first sidebar item.
- Automatic refresh while the page is open, plus an "Atualizar" button that locks for 2 minutes after a click.

Out:
- Actions from the dashboard (pause, retry, force a run). They stay on each source's page or in the settings tables.
- Alerting operators when a source falls behind (e-mail, push).
- History charts. The dashboard shows the current state only.
- `/app` user metrics (accounts, alerts, notifications sent).

## 3. Behaviour

### 3.1 States

Every card has one state, checked in this order (first match wins):

| State | Badge | Meaning |
|---|---|---|
| `indisponivel` | grey "Indisponível" | The dashboard couldn't read this source (query error or timeout). |
| `pausado` | grey "Pausado" | The source's `enabled` setting is 0. |
| `erro` | red "Erro" | The source's latest run failed, or it has a stored last error. |
| `atrasado` | amber "Atrasado" | The last check is older than the source's tolerance (§3.2). |
| `em_carga` | blue "Em carga" | Backfill, queue or reprocessing still running; shows progress. |
| `em_dia` | green "Em dia" | None of the above. |

The summary line says "Tudo em dia" when every card is `em_dia`; otherwise "N fontes precisam de atenção" (`erro`,
`atrasado`, `indisponivel`), plus "M em carga" when some are loading. `pausado` counts as attention.

### 3.2 Cards

Times show in Brasília, as "há 12 min" with the full date and time on hover. "Última verificação" is the end of the
latest successful run; "Último dado novo" is the latest moment the source stored something new.

| Card | Source data | Última verificação | Último dado novo | Counts | `atrasado` when | `em_carga` when |
|---|---|---|---|---|---|---|
| Feeds RSS (`/bko/feeds`) | `bacen_rss` feed status | latest successful poll of any feed | latest run that inserted rows | active feeds, current items, feeds failing | any active feed's last poll is older than 3× its interval | any feed in backfill (`pending` / `in_progress`) |
| Texto integral (`/bko/fulltext`) | `bacen_fulltext` snapshot | latest finished batch | latest batch with documents or files inserted | documents done / total (%), pending | no finished run for 2 h | pending > 0 (shows % and ETA) |
| Cadastro (`/bko/cadastro`), one line per source (Unicad, IF.data, BaaS, domínios, Crédito do Trabalhador) | `bacen_cadastro` snapshot | last check | per source: `LastFetched` and latest period done | rows per source | last check older than 2× `check_minutes` | queue > 0 |
| DOU Seção 3 (`/bko/dou`) | `bacen_dou` snapshot | latest finished run | latest publication date of a decision | decisions, months done / total | all months done and no finished run for 2× `check_hours` | any month pending or partial (shows %) |
| Eventos refinados (`/bko/refined`) | `bacen_refined` state | `LastRunAt` | latest `classified_at` in `ref_documents` | documents, labels, review queue | `LastRunAt` older than 30 min | stored rules version below the code's `RulesVersion` |
| Índice do `/app` (no page; links `/app/busca`) | `app_index_state` | `last_run_at` | latest `indexed_at` in `app_docs` | documents, mentions | `last_run_at` older than 30 min | stored version below `IndexVersion` |

The Cadastro card's state is the worst of its source lines (order of §3.1). A card with an `erro` shows the error
text (first 200 characters) or the failing feed's name.

### 3.3 Page

- Layout and sidebar as the other `/bko` pages; "Painel" (icon `fa-tachometer-alt`) is first and is active here.
- The cards refresh every 30 s through an HTMX fragment (`GET /bko/painel`), like the other status pages.
- An "Atualizar" button reloads the cards at once from the same fragment. After a click it is disabled for 2
  minutes and shows the time left ("Atualizar (1:45)"). The lock lives in the page; a full reload resets it.
  The button only re-reads the status: it never starts a sync run (P-D8).
- Each source is read with its own timeout (3 s). One slow or failing source makes only its card `indisponivel`.
- Read-only: the page has no forms, so no CSRF field.

## 4. Architecture

A new slice `features/bko_painel`:

```
features/bko_painel/
  domain/          Report (facts per card), State rules of §3.1–§3.2 (pure, clock passed in)
  port/input/      Dashboard (Snapshot)
  port/output/     Source (Name, Read(ctx) → domain.Report), Clock
  service/         reads every Source concurrently with the timeout, applies the rules, builds the summary
  adapter/input/   GET /bko, /bko/{$}, /bko/painel; templ view
```

It imports no other slice. `cmd/web` wires one adapter per source that calls that feature's existing `Status`
port and maps the result to `domain.Report`. `bacen_app` and `bacen_refined` get a small read method if their
current ports don't expose what §3.2 needs (index state and code versions). No new tables, no migration.

## 5. Non-functional

- The page and its fragment answer in under 1 s on the live database (≈3.6 GB), sources read in parallel.
- It reads only; it never writes, and it doesn't wait on the single writer.
- No new dependencies.

## 6. Decisions (approved 2026-12-13)

| # | Decision | Review |
|---|---|---|
| P-D1 | The dashboard is a new slice (`bko_painel`) fed by per-source adapters in `cmd/web`, instead of SQL that reads every feature's tables. Features keep owning their data. | Approved 2026-12-13. |
| P-D2 | `/` redirects to `/app` (today it goes to `/bko/feeds`); `/` gets its own page in a later spec. | Changed in review 2026-12-13 (was: `/` → `/bko`). |
| P-D3 | Tolerances are fixed in code as in §3.2, derived from each source's own settings where it has one, instead of new settings. | Approved 2026-12-13. |
| P-D4 | `pausado` counts as needing attention in the summary line. | Approved 2026-12-13. |
| P-D5 | Cadastro is one card with a line per source, not five cards. | Approved 2026-12-13. |
| P-D6 | The `/app` search index is on the dashboard; `/app` alerts and e-mail outbox are not (out of scope). | Approved 2026-12-13. |
| P-D7 | Refresh every 30 s by HTMX polling, plus an "Atualizar" button that re-reads the status and is disabled for 2 minutes after each click. | Changed in review 2026-12-13 (was: no button). |
| P-D8 | No actions on the dashboard; it links to each source's page. | Approved 2026-12-13. |

## 7. Acceptance Tests

```gherkin
Feature: back-office dashboard at /bko

  Background:
    Given I am signed in as an operator

  @P1
  Scenario: /bko opens the dashboard
    When I open /bko
    Then I see the page "Painel" with the /bko sidebar
    And "Painel" is the first sidebar item and is active
    And /bko/ shows the same page
    And / redirects to /app

  @P2
  Scenario: Guarded like every /bko page
    When I open /bko without a session
    Then I am redirected to /app/entrar?next=/bko
    And a signed-in user without the back-office permission gets 403

  @P3
  Scenario: Everything in sync
    Given every source finished a run within its tolerance and has nothing pending
    When I open /bko
    Then the summary says "Tudo em dia"
    And every card shows "Em dia", "Última verificação" and "Último dado novo"

  @P4
  Scenario: A source falls behind
    Given the feed "normativos" polls every 10 min and last polled 45 min ago
    When I open /bko
    Then the "Feeds RSS" card shows "Atrasado"
    And the summary says "1 fonte precisa de atenção"

  @P5
  Scenario: A source's latest run failed
    Given the latest DOU run ended with status "error" and message "firewall"
    When I open /bko
    Then the "DOU Seção 3" card shows "Erro" and the text "firewall"

  @P6
  Scenario: Backfill in progress
    Given the full-text queue has 1200 pending of 60000 documents
    When I open /bko
    Then the "Texto integral" card shows "Em carga" with 98% and an ETA
    And the summary says "Tudo em dia" followed by "1 em carga"

  @P7
  Scenario: Paused source
    Given cad_settings has enabled = 0
    When I open /bko
    Then the "Cadastro" card shows "Pausado"
    And the summary counts it as needing attention

  @P8
  Scenario: Reprocessing after a rules change
    Given ref_state stores rules version 3 and the code's RulesVersion is 4
    When I open /bko
    Then the "Eventos refinados" card shows "Em carga"

  @P9
  Scenario: Cadastro takes the worst state of its sources
    Given the Unicad and IF.data lines are in sync and the Crédito do Trabalhador line has an error
    When I open /bko
    Then the "Cadastro" card shows "Erro" and each source line shows its own state and last fetch

  @P10
  Scenario: One source can't be read
    Given reading the DOU status takes longer than 3 s
    When I open /bko
    Then the page answers within 4 s
    And the "DOU Seção 3" card shows "Indisponível"
    And the other cards show their normal state

  @P11
  Scenario: Automatic refresh
    Given the dashboard is open
    When 30 s pass
    Then the cards are reloaded from /bko/painel without a full page load
    And /bko/painel without a session answers 401 with HX-Redirect to sign in

  @P12
  Scenario: Cards link to their pages
    When I click the "Texto integral" card
    Then I go to /bko/fulltext

  @P13
  Scenario: Manual refresh locks for 2 minutes
    Given the dashboard is open
    When I click "Atualizar"
    Then the cards are reloaded from /bko/painel at once
    And the button is disabled and counts down from 2:00
    And after 2 minutes it is enabled again
    And no source starts a sync run because of the click
```

## 8. Plan outline (detailed in `docs/plans/bko_painel.md` once this spec is approved)

1. `bko_painel` domain: `Report`, state rules and summary, table tests for P3–P9.
2. Service with concurrent reads and per-source timeout (P10); controller, templ view, sidebar item, `/` and `/bko`
   routes, "Atualizar" button (P1, P2, P11–P13).
3. Adapters in `cmd/web` for the six sources, plus the read methods `bacen_app` and `bacen_refined` need.
4. End-to-end test through the real mux; docs (`architecture.md`, `CLAUDE.md`); live check on the real DB.
