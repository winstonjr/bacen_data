# Idea: end-user frontend at `/app`

Status: decided 2026-12-06 (§7). Wireframes: https://claude.ai/artifact/FmBgrJwvbgCEGZKz3hkN53

## 1. Goal

Give end users one place to follow what changes at the Banco Central: new publications, institutions and their
history, and the normative text behind them. In a later phase, users get **personalised feeds and alerts** about
matters that concern their own company.

Constraints from the request:
- It lives under **`/app`**; the back office stays under `/bko`.
- The reference screenshots are inspiration only, not a copy. **CADOCs are out of scope.**
- The visual model is the one in `docs/base_template` (top bar, side menu, cards, tables), like `/bko`.
- It should use data we already have; personalised alerts come later.

## 2. Screens (wireframed)

| Route | Screen | Purpose |
|---|---|---|
| `/app` | Início | Global search, the last business day at a glance, highlights, entry to alerts (future) |
| `/app/feed` | Feed | Every publication by day, filtered by publication type (and by event type once classified) |
| `/app/instituicoes` | Instituições | Registry list with segment, size (S1–S5), status, Crédito do Trabalhador, BaaS |
| `/app/instituicoes/{cnpj_raiz}` | Instituição | Header, alert banner, timeline, documents citing it, names, BaaS clients, people (later) |
| `/app/normas` (+ `/app/documentos/{feed}/{id}`) | Normas and reader | Normativos list by type and status; the same reader opens comunicados and atos from the feed |
| `/app/feed/{slug}` | Custom feed | A feed defined in the back office, listed as a submenu item under Feed; each item says why it matched |
| `/bko/feeds-personalizados` | Custom feeds (back office) | Create, edit, preview and publish custom feeds |
| `/app/alertas` | Alertas (future) | Company profile, suggested alerts, rule list and rule builder |

## 3. What the data supports today

Probed on the live `raw_bc_rss.db` (2026-12-06).

| Block | Source | Status |
|---|---|---|
| Publications by day (type, number, date, ementa, link) | `rss_*`, `ft_*` (61,181 documents, all with text or PDF) | **Exists** |
| Full-text reader, PDF, revoked/cancelled flags | `ft_normativos`, `ft_atosecomunicados` | **Exists** |
| Search by name, old name or CNPJ | `cad_instituicao`, `cad_nome_historico` (5,565 institutions) | **Exists** |
| Segment, size S1–S5, IF.data status, operating flag | `cad_instituicao` | **Exists** |
| Crédito do Trabalhador (enabled since, events) | `cad_credito_trabalhador_current`, `cad_eventos` | **Exists** |
| BaaS provider and clients (38 providers; BMP SCD has 280 clients) | `cad_snapshot_rows` (olinda_baas) | **Exists** |
| Name changes, first appearance in Unicad | `cad_nome_historico`, `cad_unicad_*` | **Exists** (derivable) |
| Documents that cite an institution | text scan for CNPJ or name (0.2 s per institution today) | **Exists**, needs an index for lists |
| Event type (liquidation, control transfer, capital increase, appointment, authorisation, cancellation) | text of comunicados and atos | **Requires `bacen_refined`** |
| Institution linked to a publication, people (CPF, role) | text | **Requires `bacen_refined`** |
| Norm relations (alters, revokes, legal basis) | text | **Requires `bacen_refined`** |
| Capital social and ranking by capital | not collected | **New source** (IF.data financial reports) |
| Capital increases (Deorf decisions) | published in the DOU, Seção 3, not in BCB's RSS feeds; no collected comunicado or ato carries one | **New source** (DOU Seção 3); BCB's monthly "Autorizações e alterações societárias" table is a lagged PDF alternative |
| AI chat, AI summaries and slides | — | **Out** (decision D4: no LLM in the app) |

Example of the gap: on 04/12/2026 the BCB decreed the liquidation of BMP SCD (Ato do Presidente nº 1.396). We hold
the act and its text, and BMP SCD's registry (enabled for Crédito do Trabalhador since 01/04/2025, 280 BaaS
clients). But nothing yet says "this act is a liquidation of 34.337.707", and Unicad still lists it as operating.
That link is what makes the feed and the timelines valuable.

## 4. Custom feeds (added 2026-12-06)

A custom feed is a set of rules, created and edited **only in the back office** (`/bko/feeds-personalizados`) and
shown to every user as a submenu item under Feed (`/app/feed/{slug}`).

Rule groups (OR inside a group, AND between groups; an empty group does not filter):
- **Institutions**: picked by current name, old name or CNPJ, stored as CNPJ raiz; optionally "include the prudential
  conglomerado" (from `cad_unicad_conglomerados`).
- **Registry attributes**: enabled for Crédito do Trabalhador, BaaS provider, segment, size.
- **What enters**: publications citing the institution, registry events, and later classified events.
- **Keywords** in the full text.

Each item shows why it entered (e.g. "the CNPJ 34.337.707 is in the text", "via the QI SCD conglomerado").

The two feeds requested:

| Feed | Rules | Today |
|---|---|---|
| **Parceiros** | Credifit SCD (39676772); QI SCD (32402502) plus its conglomerado (adds QI Corretora 62285390); BMP SCD (34337707, formerly BMP Money Plus); BMP SCMEPP (11581339, formerly Money Plus); TMB SCD (65815966) | **Works with existing data**: 10 publications since 01/06/2026 (the BMP liquidations of 04/12, a TMB change-of-control request on 23/11, appointments at BMP and QI Corretora) plus Crédito do Trabalhador events |
| **Créd. Trabalhador × capital** | Enabled for Crédito do Trabalhador (163) AND event = capital increase | The first half works; capital increases need the **DOU Seção 3** source |

Notes found while checking:
- "QI Tech" is a group: the prudential conglomerado "QI SCD - PRUDENCIAL" holds QI SCD and QI Corretora. The former
  QI SEP (35340796) is now INCO SEP, so rules keep CNPJs, not names.
- The same rule model serves user alerts later (phase 3): an alert is a feed with an owner and a delivery channel.

## 5. Proposed phases

1. **`/app` on existing data.** Shell, search, Feed (by publication type), **custom feeds and their back-office
   editor**, Instituições, Instituição (registry, names, Crédito do Trabalhador, BaaS, documents citing it), Normas
   and reader. Includes a search index (SQLite
   FTS5 over the full text; to be confirmed on the modernc driver in a spike) and a document → institution mention
   index (CNPJ and exact names), which phase 3 reuses.
2. **First slice of `bacen_refined`.** Classify ementas with the rule lexicon (liquidation, appointment,
   authorisation, control, capital, cancellation; the 04/12 acts state it in the ementa) and resolve the institution.
   This turns on event filters, timeline labels, the alert banner and highlights. People and norm relations come
   in later slices.
3. **New source: DOU Seção 3** (BCB/Deorf decisions: capital changes, control transfers, authorisations), as a raw
   feature like the others. This completes the second custom feed and adds structured corporate events.
4. **Accounts, company profile and alerts.** Login, one company (CNPJ raiz) per account, alert rules (scope,
   condition, channel, frequency), notifications, e-mail.

Phase 1 is useful on its own, and each later phase fills blocks the wireframes already reserve. Phases 2 and 3 are
independent and can swap.

## 6. Architecture notes

- Roadmap fit: this is close to what the idea doc calls `bacen_search` (FTS5, facets, entity pages), moved
  earlier and given a user-facing shell.
- Slice rules: a frontend slice must not import other slices' stores. Each raw feature exposes read-only SQL views
  (cadastro already does: `cad_instituicao`, `cad_eventos`, …; rss and fulltext would add theirs). The app slice
  reads only those views plus its own derived tables (search index, mention index).
- Public or logged-in: phase 1 can be open (read-only public data); phase 3 needs accounts.

## 7. Decisions (2026-12-06)

| # | Decision |
|---|---|
| F1 | **Phase 1 first**: `/app` on existing data, including custom feeds. |
| F2 | **No login** until the accounts and alerts phase. |
| F3 | **Light** theme from `docs/base_template`, as wireframed. |
| F4 | New slice **`bacen_app`**. |
| F5 | **Spike DOU Seção 3 now, publications since 2020 only** (`docs/ideas/dou_secao3.md`). |

Spec: `docs/specs/bacen_app.md`.
