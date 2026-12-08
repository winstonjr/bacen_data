# Plan: `bacen_app`, the end-user frontend at `/app` (phase 1)

> Spec: `docs/specs/bacen_app.md` (approved 2026-12-06) · Checklist: `docs/tasks/bacen_app.md`
> Branch: `feat/app-frontend` from `uat` · Slice: `features/bacen_app/` (new, via `/new-feature bacen_app`)

## 0. Scenario index

| ID | Scenario | ID | Scenario |
|---|---|---|---|
| A1 | Shell and navigation | A13 | Create and publish a custom feed in the back office |
| A2 | Search by CNPJ opens the institution | A14 | Back-office validation |
| A3 | Search by name, old name and text | A15 | Preview uses the same rules as /app |
| A4 | Search by norm type and number | A16 | Institutions list |
| A5 | Home shows the last business day | A17 | Institution page timeline from existing data |
| A6 | Feed grouped by day with filters in the URL | A18 | Unknown institution |
| A7 | Feed paging | A19 | Mention index by CNPJ and by name |
| A8 | Registry events in the feed | A20 | Incremental indexing |
| A9 | Custom feed by institutions | A21 | Normas list and reader |
| A10 | Custom feed by registry attribute | A22 | Reader for a comunicado with cited institutions |
| A11 | OR inside a group, AND between groups | A23 | Phone width |
| A12 | Hidden or unknown custom feed | A24 | Raw features keep their boundaries |
| A25 | BCB decisions in the feed (DOU) | A28 | Custom feed CT × capital (DOU) |
| A26 | One row per decision (DOU) | A29 | Home shows the latest BCB decisions (DOU) |
| A27 | DOU decisions in the timeline | A30 | Back-office decision tipos (DOU) |

Existing scenarios of `bacen_rss` (S*), `bacen_fulltext` (S*) and `bacen_cadastro` (K*, T*) must keep passing.

## 1. Spike results already in hand

- **FTS5 works on the modernc driver** (checked 2026-12-06): `fts5(…, tokenize='unicode61 remove_diacritics 2')`
  matches "liquidacao" against "liquidação", and `bm25()` and `snippet()` work. No fallback needed.
- Mentions by text scan cost ~0.2 s per institution with `LIKE`; lists need the index (§3.3).

## 2. Target layout

```
features/
  bacen_rss/store/migrations/00N_publicacoes_view.sql   # rss_publicacoes view (rebuilt by the store when feeds change)
  bacen_rss/store/…                                      # RebuildPublicacoesView after registry sync / discovery
  bacen_fulltext/store/migrations/00N_documentos_view.sql # ft_documentos view over ft_normativos + ft_atosecomunicados
  bacen_cadastro/store/migrations/004_app_views.sql      # cad_baas_current
  common/view/applayout.templ                            # /app shell: top bar + search, side menu with Feed submenu
  bacen_app/
    domain/
      text.go          # HTML → plain text, normalisation (upper, no accents), tokenizer shared by search and mentions
      cnpj.go          # CNPJ finder in text (raiz and full, check digits) → roots
      names.go         # name index: normalised names ≥ 3 words, keyed by their first 3 tokens; matcher over a token stream
      feedrules.go     # custom feed: Feed, RuleGroup, Rules; Validate (slug, groups); Match(item, attrs) + reason
      feeditem.go      # FeedItem (doc or registry event), kinds, day grouping in Brasília time
      query.go         # search query parsing: CNPJ, "<tipo> <número>", free text → FTS5 MATCH string
    port/output/       # DocumentReader, PublicationReader, RegistryReader, MentionRepo, SearchIndex, CustomFeedRepo, Clock
    port/input/        # Pages (Home, Feed, CustomFeed, Institutions, Institution, Normas, Document, Search), FeedAdmin, Indexer
    store/
      migrations/001_init.sql  # app_search (fts5), app_search_docs, app_mentions, app_index_state,
                               #   app_custom_feeds, app_custom_feed_rules
      reads.go         # queries on the views (§3 of the spec), paging, filters
      index.go         # upserts into app_search / app_mentions, state
      feeds.go         # custom feed versions (append-only), current per slug
    service/
      indexer.go       # incremental: new/changed documents since last run (content hash), batches of 500
      pages.go         # read models for each page
      feeds.go         # evaluation of a custom feed over mentions + registry, preview, admin save/publish/hide
    sync/scheduler.go  # index tick (default every 5 min; first run builds everything)
    adapter/input/
      controller/app.go   # GET /app, /app/busca, /app/feed, /app/feed/{slug}, /app/instituicoes, /app/instituicoes/{raiz},
                          #     /app/normas, /app/documentos/{feed}/{id}; HTMX fragments for paging/filters
      controller/bko.go   # GET/POST /bko/feeds-personalizados[...] (list, edit, preview, save, publish, hide)
      view/*.templ        # pages and fragments
cmd/web/app.go            # wire bacen_app store/service/scheduler; routes; bko nav entry
```

Boundary rules: `bacen_app` imports no other slice; it reads only the views `rss_publicacoes`, `ft_documentos`,
`cad_instituicao`, `cad_nome_historico`, `cad_credito_trabalhador_current`, `cad_eventos`, `cad_baas_current`,
`cad_unicad_conglomerados_current`, `dou_eventos`, and writes only `app_*` (A24 is a test that greps the slice's SQL).

## 3. Key design choices

1. **Views as the contract.** Each raw feature owns the view over its tables. `rss_publicacoes` unions the current
   rows of every `rss_<slug>` table except the two covered by `ft_documentos` (atos e comunicados, normativos); the
   store recreates it inside the registry-sync transaction when a feed is added.
2. **One search index** (`app_search`, FTS5 with diacritics removed): `doc_key`, `kind`, `titulo`, `ementa`, `texto`,
   `data`. Rank: exact `tipo + número` match first (domain/query.go), then `bm25`, then date.
3. **Mention index** built in Go:
   - CNPJ: regex for `\d{2}\.\d{3}\.\d{3}(/\d{4}-\d{2})?` and bare 14 digits after "CNPJ"; full CNPJs need valid check
     digits; the root must exist in `cad_instituicao`.
   - Names: every current or old name with ≥ 3 normalised tokens, after dropping legal suffixes; a map keyed by the first
     3 tokens; the matcher walks the document's token stream once and verifies candidates. Generic names that are a
     prefix of many others ("BANCO DO BRASIL" style collisions) are measured on the live DB before freezing (spec §8).
   - A version number in `app_index_state`; bumping it rebuilds both indexes.
4. **Incremental indexing** keyed by `ft_documentos.content_hash` (and rss item hash): new or changed documents
   only (A20). The first run indexes ~61k documents in batches of 500 inside short transactions so the web keeps
   answering.
5. **Custom feeds evaluated on request** (spec §4.5): resolve the institution set (plus conglomerado members from
   the latest Unicad month) and attributes into a root set, then select documents through `app_mentions` and registry
   events through `cad_eventos`, apply keywords with FTS5, merge by date, page by 50. The back-office preview calls the
   same service function (A15).
6. **Shell**: a new `common/view.AppLayout` (the bko `Layout` stays); classes come from the bundled base_template CSS;
   anything missing goes into a small `static/css/app.css` (no build step).
7. **DOU decisions** (amendment 2026-12-07): read from `dou_eventos` (gains `page_id`, `ordem`), grouped per
   decision in Go; feed kind `dou` with a `decisao` sub-filter; custom feed option `dou` with optional tipos; not in
   the FTS index (F6).
8. **Pages are server-rendered** with HTMX for filters and "carregar mais" (A7); filters are query parameters (A6).

## 4. Phases and tasks

**A. Contracts** (S): views in rss (with rebuild on feed change), fulltext, cadastro; tests in each slice (A24).

**B. Slice skeleton** (S): `/new-feature bacen_app`, migrations, ports, wiring stub in `cmd/web`, nav entries.

**C. Domain** (M): text normalisation, CNPJ finder (A19), name matcher (A19), query parser (A2–A4), feed rules +
validation + reasons (A9–A11, A14), day grouping (A6).

**D. Store and indexer** (L): reads over views with filters and paging; FTS5 index; mention index; incremental
runs and rebuild (A19, A20); custom feed versions (A13).

**E. Pages** (L): AppLayout and navigation (A1, A23); Início (A5); Feed and paging (A6–A8); reader (A22); Normas
(A21); Instituições (A16); Instituição and timeline (A17, A18); search (A2–A4).

**F. Custom feeds** (M): evaluation service, `/app/feed/{slug}` (A9–A12), back-office list/editor/preview (A13–A15).

**G. Ship** (M): end-to-end test in `cmd/web` with the existing fixtures; docs (architecture, CLAUDE.md, spec §11);
live run (index build time, mention counts and the name-rule check, page timings vs §5 targets); create the
"Parceiros" feed on the live DB; PR to `uat`.

## 5. Risks

| Risk | Mitigation |
|---|---|
| Name matching adds false mentions (short or generic names) | ≥ 3 tokens, suffixes dropped, measured on live DB; mentions record `how` so a rule change is a version bump |
| First index build blocks the single writer | batches of 500 in short transactions; scheduler yields between batches |
| `rss_publicacoes` goes stale when discovery adds a feed | recreated in the same transaction that adds the feed; test covers it |
| Page timings on the live DB | indexes on `app_mentions(cnpj_raiz, doc_key)`; timings measured in G before the PR |
| Base_template CSS lacks classes the wireframes use | small static `app.css`, no new build step |

## 6. Done when
- A1–A24 pass; all existing tests pass; `make build` and `go test ./...` green.
- Live DB: indexes built, timings within spec §5, the "Parceiros" feed published and matching the spec's A9 items.
