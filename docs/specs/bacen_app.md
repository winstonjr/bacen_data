# Spec: `bacen_app`, the end-user frontend at `/app` (phase 1)

Status: approved 2026-12-06; **amendment approved 2026-12-07: BCB decisions from the DOU Seção 3**. **Second amendment approved 2026-12-08
(written 2026-12-07 overnight and implemented before review; approved as written): classified events from
`bacen_refined`** (§3, §4.3–§4.5, §4.7, §4.9, A31–A36, marked *Eventos*). **Third amendment, approved 2026-12-14 (C-D2 and
C-D6 changed in review): the amount and percentage of each capital change** (§4.4, §4.7, §7 F8, §12, A37–A41,
marked *Capital*); A42 added 2026-12-14 with the DOU parser v6 flags (`docs/specs/bacen_dou.md` §12). (§2–§4, §6–§8,
A25–A30, marked *DOU*). Idea and decisions: `docs/ideas/app_frontend.md` (F1–F5). Wireframes:
https://claude.ai/artifact/FmBgrJwvbgCEGZKz3hkN53. IDs here use the prefix **A**.

## 1. Goal

A read-only web app at `/app` where an end user follows what the Banco Central publishes and what it says about each
supervised institution, built **only on data the raw features already collect**. The back office (`/bko`) gains
one screen to define **custom feeds**, which `/app` lists as submenu items under Feed.

## 2. Scope

In:
- `/app` shell (top bar with global search, side menu, light base_template look), no login (F2).
- Início, Feed (all publications), custom feeds, Instituições, Instituição, Normas, document reader.
- `/bko/feeds-personalizados`: create, edit, preview, publish and hide custom feeds.
- A search index over the full text and a document → institution mention index, owned by `bacen_app`.
- Read-only SQL views added to `bacen_rss` and `bacen_fulltext` so `bacen_app` never reads their tables directly.
- *DOU*: the BCB corporate decisions collected by `bacen_dou` (capital changes, control, authorisations,
  cancellations, name and head-office changes…) in the Feed, Início, the institution timeline and custom feeds.

Out (later phases, `docs/ideas/app_frontend.md` §5):
- Event labels (liquidation, control, capital, appointment…), people and norm relations: `bacen_refined`.
- Capital social ranking (new source), accounts, user alerts, CADOCs, any AI feature.

The wireframe blocks marked "Requer bacen_refined", "Nova fonte" or "Futuro" are **not rendered** in phase 1 (no
empty placeholders shown to users), except the Alertas menu entry, which is not shown either.

## 3. Data the slice reads

| View (owner) | Content | Used by |
|---|---|---|
| `ft_documentos` (**new**, `bacen_fulltext`) | One row per current normativo, comunicado or ato: feed, id, tipo, número, título, data, assunto (ementa), texto (plain), link, revogado, cancelado, has_pdf | Feed, Normas, reader, search, mentions |
| `rss_publicacoes` (**new**, `bacen_rss`) | One row per current item of the other feeds (notícias, notas, relatórios…): feed, title, link, published_at, summary | Feed ("Notas e relatórios"), search |
| `cad_instituicao`, `cad_nome_historico`, `cad_credito_trabalhador_current`, `cad_eventos` (`bacen_cadastro`) | Registry, names, Crédito do Trabalhador, events | Instituições, Instituição, custom feeds |
| `cad_snapshot_rows` (olinda_baas, via a **new** view `cad_baas_current`) | BaaS provider → clients | Instituição, filters |
| `cad_unicad_conglomerados_current` (`bacen_cadastro`) | Prudential conglomerado members | "include the conglomerado" rule |
| `ref_eventos` (`bacen_refined`, *Eventos*) | One row per document × evento × institution (atos/comunicados classified by rules, plus DOU decisions mapped to the same codes): doc key, date, evento and its parent (`ma`), stage, polarity, CNPJ raiz, span | Feed event filter and labels, Início highlights, institution banner and timeline labels, custom feeds |
| `dou_eventos` (`bacen_dou`, *DOU*) | One row per (decision, tipo) on current DOU pages: CNPJ raiz, tipo, decision and publication dates, capital before/after, processo, institution as printed, deciding body, subject, DOU link, flags. Gains `page_id` and `ordem` so the rows of one decision can be grouped | Feed, Início, Instituição, custom feeds |

`bacen_app` writes only its own `app_*` tables (§6).

## 4. Behaviour

### 4.1 Shell and navigation
- Every `/app` page has the top bar (product name, global search) and the side menu: Início, Feed (with its
  submenu: "Todos" and one entry per **published** custom feed, ordered by position), Instituições, Normas.
- Light theme from `docs/base_template` (top bar `#3F495E`, side menu `#ECF0F1`, blue `#2779bd`); at phone width the
  menu stacks above the content and wide tables scroll inside their box.
- All dates in Brasília time, `dd/mm/aaaa`; CNPJs formatted `00.000.000` (raiz) or `00.000.000/0000-00`.

### 4.2 Global search (`/app/busca?q=`)
- A query that is a CNPJ (raiz or full, any punctuation) opens that institution when it exists.
- Otherwise results come in two groups: **instituições** (current or old name contains all words, accent- and
  case-insensitive) and **documentos** (full-text match, best first, then newest), each with a count and paging.
- A query like "Resolução BCB 613" or "Comunicado 46.437" ranks the document with that type and number first.

### 4.3 Início (`/app`)
- Search box; the **last business day with publications**: counts of comunicados/atos and of normas in that week;
  "Mudanças no cadastro": latest Crédito do Trabalhador page date and count, latest Unicad month.
- *Eventos*: "Destaques": the latest 8 atos/comunicados with a notable classified event (liquidation, intervention,
  RAET, asset freeze, inquiry, cancellation, change of control, constitution), with the evento label and the
  institution, linking to the reader.
- *DOU*: "Decisões do BCB": the latest DOU edition with decisions, its count by tipo, and a link to
  `/app/feed?tipo=dou`.
- A list of that day's comunicados and atos (type, number, ementa), linking to the reader. (The wireframe's
  "Destaques" with event labels waits for `bacen_refined`.)

### 4.4 Feed (`/app/feed`)
- Items from `ft_documentos`, `rss_publicacoes` and registry events (`cad_eventos`), newest first, **grouped by
  day** (Brasília), 50 items per page with "carregar mais".
- Filter by publication kind: Todas, Normas, Comunicados, Atos do Presidente, Atos de Diretor, Cadastro, Notas e
  relatórios; and a text search inside the feed. Filters live in the URL (`?tipo=…&q=…`) so a view can be shared.
- Each row: kind and number, ementa (or title), and the institutions it cites when the mention index has any (§4.8).
- *DOU*: each BCB decision is **one row** dated by its DOU publication (all its tipos as labels): label(s) such as
  "Aumento de capital", "Redução de capital", "Transferência de controle", "Autorização", "Cancelamento",
  "Mudança de denominação", "Mudança de sede", "Incorporação", "Outros assuntos"; the institution (linked to its page
  when the CNPJ raiz is in the registry, as printed otherwise); for capital, "de R$ X para R$ Y" (*Capital*: followed
  by the change and its percentage of the previous capital, §12); the deciding body;
  and a link to the DOU page. A decision whose subject could not be read (`parse_error`) still appears, labelled
  "Outros assuntos".
- *Eventos*: every document row shows its classified events as labels (adverse ones highlighted). An event filter
  `?evento=<code>` (or `?evento=ma` for every M&A code) keeps only the atos/comunicados and DOU decisions with that
  event; it combines with `tipo` and `q`. Registry events and RSS items have no classified events, so they leave the
  list while the filter is on.
- *DOU*: a kind filter "Decisões do BCB" (`?tipo=dou`) with a second filter by decision tipo (`&decisao=capital`,
  `controle`, `autorizacao`, `cancelamento`, …). Capital decreases are labelled "Redução de capital" and are included
  in `decisao=capital`.

### 4.5 Custom feeds
- `/app/feed/<slug>` shows a published custom feed: name, description, the institutions it follows, and the matching
  items in the same layout as the Feed, plus a **"por que aparece"** column (e.g. "o CNPJ 34.337.707 está no
  texto", "o nome está no texto", "via conglomerado de QI SCD", "evento do cadastro", "decisão do BCB no DOU",
  *Eventos* "evento: Liquidação extrajudicial").
- An unknown or hidden slug answers 404.

Rules (edited in the back office, §4.9). A feed has rule groups; **OR inside a group, AND between groups; an empty
group does not filter**:
1. **Instituições**: a set of CNPJ raízes, each optionally "with its prudential conglomerado" (members of the
   conglomerado that root belongs to in the latest Unicad month, resolved at match time).
2. **Atributos do cadastro**: enabled for Crédito do Trabalhador; BaaS provider; segment; size (S1–S5).
3. **O que entra**: publications citing the institution; registry events; *DOU* BCB decisions about the institution,
   optionally only some decision tipos (e.g. only capital); *Eventos*: **classified events** with a list of evento
   codes (`ma` = every M&A code), matched through `ref_eventos`. At least one must be on.
4. **Palavras-chave**: full-text terms (any of them).

An item matches when it passes every non-empty group. With groups 1 or 2 set, an item must cite (or, for registry
events and DOU decisions, concern) an institution that passes them. Items are not stored per feed: the feed is evaluated on request
over the mention index, so editing a feed changes it at once, history included.

### 4.6 Instituições (`/app/instituicoes`)
- KPIs: institutions in the registry, operating, enabled for Crédito do Trabalhador, BaaS providers.
- Segment cards (operating counts), filters: status (operating, not operating, IF.data LE/LO/F), size S1–S5,
  Crédito do Trabalhador, BaaS provider, text search (current or old name, CNPJ). Filters live in the URL.
- Table: name + CNPJ raiz, segment, size, status, Crédito do Trabalhador ("desde dd/mm/aaaa"), BaaS clients, first
  Unicad month. Ordered by size (S1 → S5, none last), then name; 50 per page.

### 4.7 Instituição (`/app/instituicoes/<cnpj_raiz>`)
- Header: name, CNPJ raiz, segment, size, city/UF, badges (status in the registry and its month, Crédito do
  Trabalhador, BaaS provider). KPIs: first Unicad month, Crédito do Trabalhador date, BaaS clients, documents citing it,
  *DOU* BCB decisions about it and its latest capital in the DOU ("R$ Y em dd/mm/aaaa"; *Capital*: see C-D5).
- Tabs: **Linha do tempo** (default), **Documentos**, **Clientes BaaS** (when a provider), **Nomes**.
- The timeline, newest first, grouped by year, merges: documents citing the institution (type, number, ementa,
  link to the reader); Crédito do Trabalhador events; name changes (from `cad_nome_historico`, dated by the first
  month of the new name); the first appearance in Unicad; *DOU* BCB decisions (labels as in the Feed, capital
  amounts, DOU link), dated by publication.
- *Eventos*: an **alert banner** above the header when the institution has an adverse classified event in the last 24
  months (the latest one): evento label, stage, date and the document, linking to the reader. Timeline documents show
  their event labels.
- Unknown raiz → 404 page with a link to Instituições; a raiz that is not 8 digits → normalised or 400.

### 4.8 Mention index
- For every document in `ft_documentos` (and later new ones), store the institutions it cites:
  - **by CNPJ**: any CNPJ in the text (`00.000.000`, `00.000.000/0000-00`, or 14/8 bare digits next to "CNPJ") whose
    raiz exists in `cad_instituicao` (check digits validated for full CNPJs);
  - **by name**: an exact, accent- and case-insensitive match of a current or old registry name of at least 3 words
    (common short names like "BANCO" alone never match).
- Each mention records how it was found (`cnpj` | `nome`). Indexing is incremental (new or changed documents) and
  can be rebuilt from scratch with an index version bump.

### 4.9 Back office: `/bko/feeds-personalizados`
- A list of custom feeds (name, slug, status: rascunho/publicado/oculto, institutions count) and "Novo feed".
- Edit form: name in the menu, slug (`[a-z0-9-]`, unique, not "todos"), description, position, visible in `/app`;
  the four rule groups. The institution picker searches current name, old name and CNPJ and shows old names, and has a
  "com o conglomerado prudencial" checkbox per institution.
- *Eventos*: "O que entra" has "Eventos classificados" with checkboxes for the evento codes (and "M&A (todos)").
- *DOU*: "O que entra" has "Decisões do BCB no DOU" with checkboxes for the decision tipos (none checked = all).
- **Prévia**: the count of matching items in the last 6 months and the latest 5, computed with the same code as
  `/app/feed/<slug>`.
- "Salvar rascunho", "Salvar e publicar", "Ocultar"; every save keeps the previous version (append-only).
- Validation errors are shown next to the field; nothing is saved.

### 4.10 Normas and reader
- `/app/normas`: normativos from `ft_documentos`, newest first; filters: type (Resolução CMN, Resolução BCB, Instrução
  Normativa BCB, conjuntas, historical types), "só vigentes" (not revoked or cancelled), text search; 50 per page.
- `/app/documentos/<feed>/<id>`: type, number, date, status (vigente/revogada/cancelada), ementa, full text, link to
  the BCB page, the original PDF when one exists, and the institutions it cites (§4.8). Unknown id → 404.

## 5. Non-functional
- Pages render server-side (templ) with HTMX for filters and paging; no SPA, no client framework.
- p95 under 300 ms on the live DB for list pages and the institution page; global search under 500 ms.
- Search: SQLite FTS5 over título + ementa + texto (to confirm on the modernc driver in the first task; fallback
  documented in the plan if unavailable).
- No personal data beyond what BCB publishes; no tracking; no login.
- Fixtures for tests are built from existing fixtures (cadastro, fulltext); no new captures.

## 6. Data model (`bacen_app`, migration namespace `bacen_app`, tables `app_*`, in `raw_bc_rss.db`)
- `app_search` (FTS5) and `app_search_docs(doc_key, content_hash, indexed_at)`.
- `app_mentions(doc_key, cnpj_raiz, how, index_version)`, indexed by `cnpj_raiz` and `doc_key`.
- `app_index_state(name, version, last_run_at, last_doc_seen)`.
- `app_custom_feeds(feed_id, slug, name, description, position, status, version, version_status, created_at, …)`
  (append-only versions, one current per slug) and `app_custom_feed_rules(feed_id, version, grupo, valor, opcao)`.

## 7. Decisions (from the idea doc)
F1 phase 1 first · F2 no login · F3 light theme · F4 slice `bacen_app` · F5 DOU spike in parallel, since 2020.
F7 (*Eventos*, 2026-12-07, approved 2026-12-08): `bacen_app` reads classified events only through `ref_eventos`; labels
are shown as found by the rules (confidence and span stay in `/bko/refined`).
F6 (*DOU*, 2026-12-07): `bacen_dou` shipped first (PR #8), so its decisions are part of phase 1 through the
`dou_eventos` view; DOU decisions are not full-text indexed (their institution and tipo are structured already).

F8 (*Capital*, approved 2026-12-14): the change is computed when the page is built, from `capital_de` and
`capital_para` that `bacen_dou` already stores; nothing new is collected or stored (§12).

## 8. Open questions
None blocking. To confirm in the plan: FTS5 on modernc; how many name mentions the 3-word rule misses or adds
(measured on the live DB before freezing it).

## 9. Acceptance Tests

```gherkin
Feature: bacen_app, the end-user frontend at /app

  Background:
    Given the raw features have stored normativos, comunicados, atos, RSS items and the cadastro
    And bacen_app has built its search and mention indexes

  @A1
  Scenario: Shell and navigation
    When I open /app
    Then I see the top bar with a search box and the side menu Início, Feed, Instituições, Normas
    And the Feed menu lists "Todos" and each published custom feed by position
    And no menu entry, badge or block refers to features of later phases

  @A2
  Scenario: Search by CNPJ opens the institution
    When I search "34.337.707/0001-00"
    Then I am taken to /app/instituicoes/34337707

  @A3
  Scenario: Search by name, old name and text
    When I search "money plus"
    Then the institutions group lists BMP SCD and BMP SCMEPP with their old names
    When I search "liquidação extrajudicial BMP"
    Then the documents group lists Ato do Presidente nº 1.396 and Comunicado nº 46.438 first

  @A4
  Scenario: Search by norm type and number
    When I search "Resolução BCB 613"
    Then the first document is Resolução BCB nº 613

  @A5
  Scenario: Home shows the last business day
    Given the latest publications are from 04/12/2026
    When I open /app
    Then I see "04/12/2026" with 14 comunicados and atos
    And the list of that day's acts links each item to the reader

  @A6
  Scenario: Feed grouped by day with filters in the URL
    When I open /app/feed?tipo=atos-presidente
    Then I see only Atos do Presidente, newest first, grouped under day headings
    And reloading the URL shows the same filter selected

  @A7
  Scenario: Feed paging
    Given more than 50 items match
    When I click "carregar mais"
    Then the next 50 items are appended without reloading the page

  @A8
  Scenario: Registry events in the feed
    When I open /app/feed?tipo=cadastro
    Then I see Crédito do Trabalhador events such as "Banco Pine voltou à lista"

  @A9
  Scenario: Custom feed by institutions
    Given a published custom feed "parceiros" with Credifit SCD, QI SCD with its conglomerado, BMP SCD, BMP SCMEPP and TMB SCD
    When I open /app/feed/parceiros
    Then I see Ato do Presidente nº 1.396 with "o nome está no texto" for BMP SCD
    And Comunicado nº 46.335 for TMB SCD
    And a QI Corretora item with "via conglomerado de QI SCD"
    And the Crédito do Trabalhador events of Credifit SCD, QI SCD and BMP SCD

  @A10
  Scenario: Custom feed by registry attribute
    Given a published custom feed "ct" whose only rule is "habilitada no Crédito do Trabalhador"
    When I open /app/feed/ct
    Then every item cites or concerns an institution enabled for Crédito do Trabalhador

  @A11
  Scenario: OR inside a group, AND between groups
    Given a custom feed with institutions BMP SCD and TMB SCD and the keyword "liquidação"
    Then it shows the BMP SCD liquidation acts
    And it does not show TMB SCD's change-of-control comunicado

  @A12
  Scenario: Hidden or unknown custom feed
    Given the custom feed "parceiros" is hidden
    Then /app/feed/parceiros answers 404 and the submenu does not list it

  @A13
  Scenario: Create and publish a custom feed in the back office
    When I open /bko/feeds-personalizados and create "Parceiros" with slug "parceiros"
    And I add "money plus" from the institution picker
    Then the picker shows BMP SCD and BMP SCMEPP with their old names
    When I save and publish
    Then /app shows "Parceiros" under Feed
    And the previous version of the feed is kept

  @A14
  Scenario: Back-office validation
    When I save a custom feed with slug "Todos!" or a slug already in use, or with no "O que entra" option
    Then the form shows the error next to the field and nothing is saved

  @A15
  Scenario: Preview uses the same rules as /app
    When I edit "parceiros" and look at the preview
    Then its count and latest items equal what /app/feed/parceiros shows for the last 6 months

  @A16
  Scenario: Institutions list
    When I open /app/instituicoes
    Then I see the KPIs and the segment cards with operating counts
    And the table is ordered S1 to S5, then by name, 50 per page
    When I filter "Crédito do Trabalhador" and size "S5"
    Then every row is S5 and shows "desde" with a date

  @A17
  Scenario: Institution page timeline from existing data
    When I open /app/instituicoes/34337707
    Then the header shows BMP Sociedade de Crédito Direto S.A., CNPJ raiz 34.337.707, SCD, S5, São Paulo/SP
    And the KPIs show Unicad since 10/2019, Crédito do Trabalhador 01/04/2025, 280 BaaS clients and the documents count
    And the timeline lists Ato do Presidente nº 1.396 (04/12/2026), the Crédito do Trabalhador events,
      the name change from BMP Money Plus (09/2022) and the first Unicad appearance (10/2019)

  @A18
  Scenario: Unknown institution
    When I open /app/instituicoes/99999999
    Then I get a 404 page with a link back to Instituições

  @A19
  Scenario: Mention index by CNPJ and by name
    Given Comunicado nº 46.438 contains "34.337.707" and Ato do Presidente nº 1.396 contains "BMP Sociedade de Crédito Direto S.A."
    When the mention index runs
    Then 46.438 is linked to 34337707 with how "cnpj"
    And 1.396 is linked to 34337707 with how "nome"
    And a text containing only "Banco" links to nothing

  @A20
  Scenario: Incremental indexing
    Given the indexes are up to date
    When bacen_fulltext stores a new comunicado
    Then the next index run adds it to the search and mention indexes without reprocessing the others

  @A21
  Scenario: Normas list and reader
    When I open /app/normas with "só vigentes" and type "Resolução BCB"
    Then I see Resolução BCB nº 613 first and no revoked norm
    When I open it
    Then I see its ementa, full text, the BCB link and the PDF link when there is one

  @A22
  Scenario: Reader for a comunicado with cited institutions
    When I open Comunicado nº 46.437 in the reader
    Then I see its text and "BMP SCMEPP" linked to /app/instituicoes/11581339

  @A23
  Scenario: Phone width
    When I open any /app page 390 px wide
    Then the menu stacks above the content and no page scrolls sideways

  @A24
  Scenario: Raw features keep their boundaries
    Then bacen_app reads only the views of section 3 (dou_eventos included) and writes only app_* tables

  @A25 @DOU
  Scenario: BCB decisions in the feed
    When I open /app/feed?tipo=dou&decisao=capital
    Then I see only BCB decisions with "Aumento de capital" or "Redução de capital", grouped by publication day
    And QI Sociedade de Crédito Direto S.A. on 21/10/2024 shows "de R$ 50.000.000,00 para R$ 100.000.000,00",
      links to /app/instituicoes/32402502 and has a link to the DOU page
    And reloading the URL keeps both filters selected

  @A26 @DOU
  Scenario: One row per decision, unknown CNPJ and unreadable subject
    Given a decision with the subjects "aumento de capital" and "reforma estatutária"
    Then the feed shows it once with both labels
    And a decision whose CNPJ raiz is not in the registry shows the institution as printed, without a link
    And a decision flagged parse_error appears labelled "Outros assuntos"

  @A27 @DOU
  Scenario: DOU decisions in the institution timeline
    When I open /app/instituicoes/34337707
    Then the timeline lists the capital increase published on 09/03/2022 "de R$ 1.000.000,00 para R$ 7.000.000,00"
      and the change of name published on 08/09/2022, each with a link to the DOU page
    And the KPIs show the count of BCB decisions and the latest capital in the DOU

  @A28 @DOU
  Scenario: Custom feed crossing Crédito do Trabalhador and capital increases
    Given a published custom feed "ct-capital" with the attribute "habilitada no Crédito do Trabalhador"
      and "O que entra" = BCB decisions of tipo capital only
    When I open /app/feed/ct-capital
    Then I see the decision about Zipdin Soluções Digitais SCD published on 02/12/2026 with "decisão do BCB no DOU"
    And every item is a capital decision about an institution enabled for Crédito do Trabalhador
    And no publication or registry event is listed

  @A29 @DOU
  Scenario: Home shows the latest BCB decisions
    When I open /app
    Then "Decisões do BCB" shows the latest DOU publication date with decisions and its count by tipo
    And it links to /app/feed?tipo=dou

  @A30 @DOU
  Scenario: Back-office decision tipos
    When I edit a custom feed and tick "Decisões do BCB no DOU" with only "capital"
    Then the preview counts only capital decisions, with the same result as /app/feed/<slug>

  @A31 @Eventos
  Scenario: Event filter in the feed
    When I open /app/feed?evento=liquidacao_extrajudicial
    Then I see Ato do Presidente nº 1.396 and Comunicado nº 46.438 and no document without that event
    And /app/feed?evento=ma shows change-of-control comunicados (e.g. nº 46.335) and DOU control decisions
    And the filter stays selected when the page reloads

  @A32 @Eventos
  Scenario: Event labels on rows and timeline
    When I open /app/feed
    Then Ato do Presidente nº 1.396 shows the label "Liquidação extrajudicial" marked adverse
    And on /app/instituicoes/34337707 its timeline entry shows the same label

  @A33 @Eventos
  Scenario: Alert banner for an adverse event
    When I open /app/instituicoes/34337707
    Then a banner says "Liquidação extrajudicial" decreed on 04/12/2026 by Ato do Presidente nº 1.396, linking to the reader
    And an institution whose last adverse event is older than 24 months, or that has none, shows no banner

  @A34 @Eventos
  Scenario: Highlights on the home page
    When I open /app
    Then "Destaques" lists the latest atos/comunicados with notable events, each with its label and institution

  @A35 @Eventos
  Scenario: Custom feed by classified events
    Given a published custom feed "regimes" with "Eventos classificados" = liquidacao_extrajudicial and intervencao
    When I open /app/feed/regimes
    Then every item has one of those events and the reason "evento: Liquidação extrajudicial" or "evento: Intervenção"
    And with an institution rule BMP SCD, only the events about 34337707 remain

  @A36 @Eventos
  Scenario: Back-office classified events
    When I edit a custom feed and tick "Eventos classificados" with only "M&A (todos)"
    Then it is saved, and the preview counts only items with an ma.* event

  @A37 @Capital
  Scenario: Capital increase shows the amount added and its percentage
    When I open /app/feed?tipo=dou&decisao=capital
    Then Bmp Money Plus SCD S.A. on 09/03/2022 shows
      "de R$ 1.000.000,00 para R$ 7.000.000,00 · +R$ 6.000.000,00 (+600,00%)"
    And QI Sociedade de Crédito Direto S.A. on 21/10/2024 shows
      "de R$ 50.000.000,00 para R$ 100.000.000,00 · +R$ 50.000.000,00 (+100,00%)"
    And Banco Digio S.A. on 17/11/2026 shows
      "de R$ 1.523.489.590,81 para R$ 2.673.489.590,81 · +R$ 1.150.000.000,00 (+75,48%)"
    And the same text appears for those decisions in the institution timeline, custom feeds and the home page

  @A38 @Capital
  Scenario: Capital reduction shows a negative change
    Given a capital decision "de R$ 10.000.000,00 para R$ 4.000.000,00"
    Then it is labelled "Redução de capital"
    And it shows "de R$ 10.000.000,00 para R$ 4.000.000,00 · −R$ 6.000.000,00 (−60,00%)"

  @A39 @Capital
  Scenario: Percentages are rounded as in §12
    Given capital decisions from R$ 3.000.000,00 to R$ 3.010.000,00, from R$ 4.000.000,00 to R$ 3.704.000.000,00,
      and from R$ 1.000.000.000,00 to R$ 1.000.000.050,00
    Then the first shows "+R$ 10.000,00 (+0,33%)"
    And the second shows "+R$ 3.700.000.000,00 (+92.500,00%)"
    And the third shows "+R$ 50,00 (+<0,01%)"

  @A40 @Capital
  Scenario: No change shown when an amount is missing
    Given a capital decision with only "para R$ 7.000.000,00"
    Then it shows "para R$ 7.000.000,00" with no change or percentage
    And a capital decision with no amounts shows no capital text, as today
    And a decision whose amounts are equal shows "de R$ X para R$ X" with no change or percentage

  @A41 @Capital
  Scenario: Increases above 100% are highlighted
    When I open /app/feed?tipo=dou&decisao=capital
    Then the change "+R$ 6.000.000,00 (+600,00%)" of Bmp Money Plus SCD S.A. is highlighted
    And the change "+R$ 50.000.000,00 (+100,00%)" of QI Sociedade de Crédito Direto S.A. is not
    And no capital reduction is highlighted

  @A42 @Capital
  Scenario: Possibly wrong capital information is marked
    Given a capital decision flagged capital_ajustado, capital_suspeito or capital_incompleto by bacen_dou
    Then its card shows "⚠ Possível informação equivocada" with the reason:
      | flag               | reason                                                              |
      | capital_ajustado   | valor lido com correção dos separadores do DOU; confira a publicação |
      | capital_suspeito   | valores do DOU incoerentes; confira a publicação                    |
      | capital_incompleto | texto do capital incompleto no DOU; confira a publicação            |
    And a capital_ajustado card still shows the change and percentage, never highlighted
    And capital_suspeito and capital_incompleto cards show the subject as published, with no change or percentage
```

## 10. Plan outline (detailed in `docs/plans/` once this spec is approved)
1. Views in `bacen_rss` (`rss_publicacoes`), `bacen_fulltext` (`ft_documentos`), `bacen_cadastro` (`cad_baas_current`).
2. Slice skeleton (`/new-feature bacen_app`), FTS5 check, migrations, indexers (search, mentions) with a scheduler.
3. Read models and pages: shell, Início, Feed, reader, Normas, Instituições, Instituição, search.
4. Custom feeds: rule engine, back-office editor, `/app/feed/<slug>`.
5. *DOU*: `dou_eventos` gains `page_id`/`ordem`; decisions in the Feed, Início, timeline and custom feeds (A25–A30).
6. *Eventos*: read `ref_eventos`; feed filter and labels, highlights, banner, custom feed rule (A31–A36).
7. End-to-end test, docs, live run (index build time, mention counts), PR to `uat`.

## 11. Live results (copy of the live DB, 2026-12-07)

Measured on a snapshot of `raw_bc_rss.db` (the live file stays with the running app until this ships), with the
collectors paused.

**Index build.** The first run indexed 65,115 documents in 30.5 s: 44,129 comunicados, 14,961 normas, 1,394 Atos do
Presidente, 706 Atos de Diretor and 3,925 RSS items. The app tables add ~370 MB to the file. A first version that
deleted FTS rows by `doc_key` took ~20 min; FTS rows now share the rowid of their `app_docs` row.

**Mentions.** 69,407 links on 20,393 documents: 30,650 by CNPJ (3,158 institutions) and 38,757 by name (3,235
institutions), from 15,176 matchable names (current and old, ≥ 3 tokens after legal suffixes, ambiguous names kept only
when exactly one institution holds them as its current name). The most-mentioned names are the public banks (Banco do
Brasil 898, BNDES 530, Caixa 504); they are real mentions. Old names count too: Kirton Bank gets its HSBC-era
mentions. No rule change was needed (§8).

**Page timings** (warm, three requests each, the slowest shown):

| Page | Time |
|---|---|
| `/app` | 130 ms |
| `/app/feed` | 39 ms |
| `/app/feed?tipo=dou&decisao=capital` | 9 ms |
| `/app/feed?q=liquidação` | 203 ms |
| `/app/instituicoes` | 88 ms |
| `/app/instituicoes/34337707` | 6 ms |
| `/app/busca?q=money+plus` | 3 ms |
| `/app/busca?q=liquidacao+extrajudicial` | 12 ms |
| reader, `/app/normas` | < 10 ms |

All within §5 (300 ms for lists and the institution page, 500 ms for search). The registry (5.6k institutions and
25k names) is cached in memory for 5 minutes; joining the `cad_instituicao` view per page cost ~90 ms and was dropped.

**"Parceiros".** Built in the back office with Credifit SCD (39.676.772), QI SCD (32.402.502) with its conglomerado,
BMP SCD (34.337.707), BMP SCMEPP (11.581.339) and TMB SCD (65.815.966), including publications, registry events and
DOU decisions. The picker finds BMP SCD and BMP SCMEPP for "money plus" with their old names (A13). The feed shows
Ato do Presidente nº 1.396 and Comunicados nº 46.438/46.454 (BMP), nº 46.335 (TMB), the QI Corretora items "via
conglomerado de QI SCD", the Crédito do Trabalhador events of BMP and QI, and Credifit's capital increases in the
DOU; the preview counted 12 items in the last 6 months. Difference from A9: Ato nº 1.396 also prints the CNPJs, so
its reason is "o CNPJ … está no texto" (a CNPJ match wins over a name match).

**Differences from the plan.**
- `rss_publicacoes` and `ft_documentos` are rebuilt by their stores (their tables are created at runtime), not
  created in migrations; `ft_documentos` hands out HTML and UTC timestamps, so `bacen_app` stores plain text and
  Brasília days in `app_docs` and the list pages never read the view.
- `ft_documentos` gained `pdf_url` for the reader's "PDF original" link.
- The indexer waits for the raw views at first start (they appear at the raw features' bootstrap).
- In the search box a full CNPJ with wrong check digits still opens its institution; check digits stay mandatory for
  mentions in texts.

### 11.1 Classified events (second amendment, copy of the live DB, 2026-12-07)

With `bacen_refined` rules v1 on the copy:

| Page | Time |
|---|---|
| `/app` (with Destaques) | 143 ms |
| `/app/feed?evento=liquidacao_extrajudicial` | 90 ms |
| `/app/feed?evento=ma` | 89 ms |
| `/app/feed?evento=nomeacao_administrador` (16k documents) | 139 ms |
| `/app/instituicoes/34337707` (banner + labelled timeline) | 10 ms |

- BMP SCD's banner reads "Liquidação extrajudicial (decretado) em 04/12/2026 · Ato do Presidente nº 1.396". On the
  same date the most severe event wins, and the ato over the comunicado that announces it; the first version showed
  the asset freeze of Comunicado nº 46.438.
- TMB SCD shows no banner (no adverse event in 24 months).
- Destaques opens with the 04/12/2026 liquidations (Conta Pronta, BMP SCD, BMP SCMEPP).
- Market and rates codes (`divulgacao_taxa`, auctions, Copom) are not shown as row labels: they would label half the
  corpus without saying anything about an institution.

## 12. Capital change (third amendment, approved 2026-12-14)

**Why.** "de R$ 1.000.000,00 para R$ 7.000.000,00" makes the reader compute how much was added and how large that is.
The two amounts are already in `dou_eventos` for 2,221 of 2,254 capital decisions (98.5%, live DB 2026-12-14); 33 have
none and keep today's text.

**Behaviour.**
- Wherever a capital decision is shown (feed, custom feeds, Início, institution timeline, search), when both amounts
  are present and differ, the capital text becomes
  `de R$ X para R$ Y · +R$ Δ (+P%)`, with Δ = Y − X and P = Δ / X × 100.
- A reduction uses the minus sign: `· −R$ Δ (−P%)`. Its label stays "Redução de capital".
- Rounding: P always has two decimals, with thousands separators (`+75,48%`, `+100,00%`, `+92.500,00%`). A non-zero
  change that rounds to 0,00 shows `+<0,01%` (or `−<0,01%`).
- Increases above 100% (strictly: `+100,00%` is not) have the change and percentage highlighted (bold, green). The
  rest of the line keeps the muted style; reductions are never highlighted.
- Only `para R$ Y`, no amounts, or equal amounts: no change or percentage (A40). No capital decision on the live DB
  starts from R$ 0, but if one does, the change shows without a percentage.
- Nothing is stored: `bacen_dou`, `bacen_refined` and the indexes are unchanged; no reindex.

**Decisions (approved 2026-12-14).**

| # | Question | Proposal |
|---|---|---|
| C-D1 | Format of the line | `de R$ X para R$ Y · +R$ Δ (+P%)`, after the amounts and before "decidido por …" |
| C-D2 | Rounding of P | **Changed:** always two decimals (biggest on the live DB: +92.500,00%, Redecard SCD 2022) |
| C-D3 | Reductions | Same format with "−" (127 reductions on the live DB) |
| C-D4 | Amounts in full or abbreviated ("R$ 6 mi", "R$ 1,15 bi") | In full, like the amounts already shown |
| C-D5 | Institution page KPI "último capital no DOU" | Unchanged ("R$ Y em dd/mm/aaaa"); the change is on the timeline row |
| C-D6 | Highlight large increases | **Changed:** increases above 100% are highlighted (A41) |
| C-D7 | Filter or custom-feed rule by size ("aumentos acima de X%") | Out of scope; a later amendment if wanted |

**Live results (live DB, 2026-12-14).** `/app/feed?tipo=dou&decisao=capital` in 10 ms; Banco Digimais reads
"de R$ 1.040.000.000,00 para R$ 2.254.266.048,00 · +R$ 1.214.266.048,00 (+116,76%)", highlighted. Bmp Money Plus's
timeline shows "+R$ 6.000.000,00 (+600,00%)", highlighted; a reduction on 28080769 shows "−R$ 4.590.000,00 (−4,99%)";
the custom feed `credito-trabalhador-capital` shows the same text.

**Possibly wrong information (A42, 2026-12-14).** A capital decision flagged by `bacen_dou` (parser v6) shows an amber
line "⚠ Possível informação equivocada: <reason>" under the detail, on every card where the decision appears. A
`capital_ajustado` change is never highlighted, even above 100%.
