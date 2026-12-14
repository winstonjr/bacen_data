# Spec: `bacen_dou`, BCB corporate decisions from the DOU Seção 3 (since 2020)

Status: draft for review (2026-12-06). **Amendment, approved 2026-12-14 (C-D2, C-D4 and C-D6 changed in
review): tolerant reading of capital amounts (parser v6)** (§4.3, §12, D17–D23). Spike: `docs/ideas/dou_secao3.md`. IDs here use the prefix **D**.

## 1. Goal

Collect, since **01/01/2020** (decision F5), the Banco Central do Brasil's decisions on supervised institutions that
are published only in the **Diário Oficial da União, Seção 3**: capital changes, control transfers, authorisations,
cancellations, name changes, incorporations and the like. Keep the published pages (raw) and turn each decision into
a structured row joined by CNPJ raiz to the cadastro, so that `bacen_app` (the "Créd. Trabalhador × capital" feed, the
institution timeline) and `bacen_refined` can use them.

## 2. Research findings (spike 2026-12-06)

| # | Finding |
|---|---|
| F1 | The DOU search portal `pesquisa.in.gov.br/imprensa` answers without login: a session (`start.action`), a form POST to `consulta.action;jsessionid=…` (term, Seção 3 code list, `dd/mm` start/end, year, page number; 10 results per page), result links `jsp/visualiza/index.jsp?jornal=530&pagina=N&data=dd/mm/aaaa`. |
| F2 | `servlet/INPDFViewer?jornal=530&pagina=N&data=…&captchafield=firstAccess` returns the page as a **one-page PDF** (235–440 KB); its text is extractable. |
| F3 | Decisions follow one shape since 2020: `<processo> - <instituição> (CNPJ 00.000.000). Assunto(s): <…>[. Decisão: <…>]. Data: d.m.aaaa.` under headings such as "PROCESSOS DECIDIDOS PELO DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO", "PROCESSO(S) DECIDIDO(S) PELO DIRETOR", "PROCESSO DECIDIDO PELA DIRETORIA COLEGIADA", inside the Banco Central do Brasil block, followed by a signature (name, "Chefe"). |
| F4 | **11/2026**: 17 pages, **47 decisions**: 26 capital changes, 8 cancellations of authorisation, 3–4 name changes, 3 authorisations, 2 requests archived, 1 denied, 1 control change, 1 incorporation, 1 change of corporate purpose, 1 transformation into S.A.; 5 decisions have several subjects (`;`-separated); 4 pages show the block continuing on the next page. |
| F5 | The search is **word-based** (all words, not a phrase) and **accent-sensitive**. "processos decididos pelo departamento de organização do sistema financeiro" finds 2026 pages but none in 01/2020 (different heading); "departamento de organização do sistema financeiro" finds 24 pages in 01/2020, some unrelated. |
| F6 | Two firewalls: the edge (Azion) rejects double quotes in the term (HTTP 400); a burst of requests once got an F5 "Request Rejected" page. 2–3 s between requests in one session passed. |
| F7 | Volume estimate 2020–2026: ~2,000 candidate pages (~500 MB of PDF), ~4,000 decisions. |

## 3. Scope

In: Seção 3 (ordinary and extra editions returned by the search) from 2020-01 to today; BCB decisions on
institutions (F3 headings); a daily check; a `/bko/dou` status page; views for other slices.

Out: Seções 1 and 2; non-BCB acts on the same pages; BCB acts already in our RSS/full text (comunicados, atos,
normativos); persons as entities (names in the decisions are kept as text; `bacen_refined` extracts them later).

## 4. Behaviour

### 4.1 Finding pages (per month)
- For each month from `from_month` (default `2020-01`) to the current one, search Seção 3 for the term
  "departamento de organização do sistema financeiro" and follow every result page (`paginaAtual`). (Amended during
  the live backfill: the portal matches all words, so the longer "processos decididos pelo departamento…" term only
  found a subset of these pages; a second search doubled the requests that trigger the firewall.)
- The (date, jornal, página) of the results are the month's candidate set. A month is `done` when every candidate was
  fetched and read; a month with a failed search or page stays `partial` and is retried with backoff.
- Search terms never contain double quotes (F6).

### 4.2 Fetching and keeping pages
- Each candidate page is downloaded once as PDF and stored with its SHA-256, text, edition number and date. A page
  already stored with the same SHA is not stored again; the same (date, jornal, página) with a different SHA is a new
  version (append-only, like the other raw features).
- A page whose text has no Banco Central do Brasil decision heading is kept as `irrelevant` (no decisions), so it is
  never fetched again for that month.
- **Continuation**: when the last decision of a page is cut (no decision date — `Data: d.m.aaaa.` or
  `Em d de <mês> de aaaa` — before the page ends) or the block says it continues, the next page (página + 1) is fetched
  and read as part of the same block. The page's `cut` flag always describes the page on its own (it stays set after
  the join), and a re-parse always offers the stored next page, so the continuation survives every re-parse.

### 4.3 Parsing decisions (parser version 1)
- Inside the BCB block, every decision matching F3 becomes a row: processo, instituição (as printed), CNPJ raiz
  (digits), assuntos (list, split on `;`), decisão (who decided, when present), data da decisão, heading (the deciding
  body: DEORF, Diretor, Diretoria Colegiada), data and edição da publicação, página, and the raw decision text.
- Each assunto gets a **tipo**: `capital` ("alteração do capital"; with `capital_de` and `capital_para` in reais when
  present; *v6*: amounts with typos are read as in §12), `controle` (transferência/alteração do controle, ingresso
  de controladores), `denominacao`,
  `autorizacao` (autorização para funcionamento, constituição), `cancelamento` (cancelamento da autorização),
  `incorporacao` / `fusao` / `cisao`, `transformacao`, `objeto_social`, `sede`, `arquivamento`, `indeferimento`,
  `outro` (anything else, text kept).
- A decision that does not match the shape is kept as a `parse_error` row with its text; the page stays readable by
  a later parser version (raising `parser_version` re-parses stored pages without downloading).
- The CNPJ raiz joins `cad_instituicao`; a raiz not in the cadastro is kept and flagged `cnpj_unknown`.

### 4.4 Schedule and politeness
- Same pattern as `bacen_cadastro`: a scheduler tick; settings in `dou_settings` (`enabled`, `from_month`,
  `check_days` default 5 business days, `gap_seconds` default 3, `batch_pages` default 100, `retry_max_hours`,
  `parser_version`).
- Backfill walks months oldest first, `batch_pages` per tick; after the backfill the daily check re-runs the
  searches for the last `check_days` business days (catching late or extra editions).
- All requests go through the shared HTTP client with the portal's own host bucket and at least `gap_seconds`
  between requests; one session reused until it expires (a new one is opened on a redirect to the start page or an
  error page). A firewall answer (HTTP 400 from the edge, or a "Request Rejected" page) counts as an error with
  backoff and **stops the current tick**.

### 4.5 Status page `/bko/dou`
- Per year: months done / partial / pending, pages (relevant, irrelevant), decisions by tipo, parse errors.
- Latest runs, the latest publication date read, and a CNPJ lookup listing that institution's decisions.

## 5. Data model (`raw_bc_rss.db`, migration namespace `bacen_dou`, prefix `dou_`)
- `dou_settings`, `dou_runs` (as in cadastro), `dou_months(month, status, candidates, fetched, attempts,
  next_attempt_at, searched_at)`.
- `dou_pages(data, jornal, pagina, sha256, edicao, pdf BLOB, text, relevant, parser_version, parse_error,
  fetched_at, version_status, …)` — append-only, one current per (data, jornal, pagina).
- `dou_decisoes(page_sha256, ordem, processo, instituicao, cnpj_raiz, assuntos_json, decisao, data_decisao,
  orgao, data_publicacao, edicao, pagina, texto, flags, parser_version)`.
- `dou_decisao_tipos(page_sha256, ordem, tipo, capital_de, capital_para, assunto)`.
- Views: `dou_decisoes_current` (decisions of current pages, one row per decision) and `dou_eventos` (one row per
  decision and tipo: cnpj_raiz, tipo, data_decisao, data_publicacao, capital_de, capital_para, processo, edicao,
  pagina, link to the page viewer) — the contract read by `bacen_app` and `bacen_refined`.

## 6. Non-functional
- Backfill of 2020–2026 at 3 s per request: ~2 h of requests for ~2,000 pages plus searches; resumable at any point.
- Storage ~500 MB of PDF in the DB (kept, like the Unicad ZIPs, for re-parsing).
- Fixtures: the 04/12/2026 p. 150 and 31/01/2020 p. 31 pages and one search result page (public publications;
  personal names there are public acts, kept as published).

## 7. Decisions
| # | Decision |
|---|---|
| D-D1 | Source: the public DOU search portal (spike route §2.1); INLABS and dados.gov.br only as fallback. |
| D-D2 | Since 01/01/2020 only (F5 of the app idea). |
| D-D3 | Keep the page PDFs and their text; re-parse without downloading. |
| D-D4 | A new raw slice `bacen_dou`, same append-only and politeness rules as the other raw features. |

## 8. Open questions
- PDF text extraction in Go (library choice, two-column reading order): decided in the plan with a test on the
  fixtures; the spike used `pdftotext`.

## 9. Acceptance Tests

```gherkin
Feature: bacen_dou, BCB corporate decisions from the DOU Seção 3

  Background:
    Given bacen_dou is enabled with from_month "2020-01"

  @D1
  Scenario: Schema and seed on first start
    When the app starts on an empty database
    Then the dou_* tables and views exist and the settings have their defaults

  @D2
  Scenario: Finding a month's pages with both searches
    Given the portal returns pages 150 and 151 of 04/12/2026 over two result pages
    When the month 2026-12 is searched
    Then the candidate set is {04/12/2026 p.150, 04/12/2026 p.151}
    And every result page was followed

  @D3
  Scenario: Parse the 04/12/2026 page
    Given the fixture page 04/12/2026 p.150
    When it is parsed
    Then there are 3 decisions
    And "317296 - Banco Digimais S.A." has CNPJ raiz 92874270, tipo capital, capital_de 1040000000.00, capital_para 2254266048.00, decisão "Gerente-Técnico da GTSP3", data 02/12/2026
    And "311827 - Banco Porto Real de Investimentos S.A." has tipo controle and denominacao, órgão "Diretoria Colegiada", data 11/11/2026
    And "314045 - Consclic Administradora de Consórcios Ltda." has tipo capital from 3100000.00 to 3300000.00

  @D4
  Scenario: The format is the same in 2020
    Given the fixture page 31/01/2020 p.31
    When it is parsed
    Then "169039 - J. P. Morgan Corretora de Câmbio e Valores Mobiliários S.A." has CNPJ raiz 32588139 and tipo capital, data 29/01/2020

  @D5
  Scenario: Several subjects in one decision
    Given a decision with "Assuntos: autorização para funcionamento; sede em Eusébio - CE; capital social de R$ …; controladores: …"
    When it is parsed
    Then it has one row in dou_decisoes and one tipo row per subject, unknown ones as "outro" with their text

  @D6
  Scenario: Irrelevant page
    Given a candidate page without a Banco Central do Brasil decision heading
    When it is read
    Then it is stored as irrelevant with no decisions and is not fetched again for that month

  @D7
  Scenario: Block continued on the next page
    Given page 152 ends in the middle of a decision
    When it is read
    Then page 153 is fetched and the decision is parsed whole, recorded on page 152
    And page 152 stays flagged cut, so every later re-parse joins page 153 again

  @D3
  Scenario: Long-form decision date
    Given a decision ending "Decisão: Gerente-Técnico da GTSP1. Em 23 de dezembro de 2022."
    When it is read
    Then its decision date is 2022-12-23 and it has no parse_error flag

  @D8
  Scenario: Unparseable decision
    Given a decision block that does not match the shape
    Then it is stored with flag parse_error and its text
    And raising parser_version re-parses the stored page without downloading it

  @D9
  Scenario: Republished page
    Given 04/12/2026 p.150 is stored
    When the same page is downloaded again with the same bytes
    Then nothing new is stored
    When it comes back with different bytes
    Then a new page version is stored and its decisions replace the old ones in dou_decisoes_current

  @D10
  Scenario: Backfill oldest first and resumable
    Given no month is done
    When the scheduler runs with batch_pages 100
    Then months are processed from 2020-01 onward, at most 100 pages per tick
    And after a restart it continues from the first month not done

  @D11
  Scenario: Daily check
    Given the backfill is done
    When the scheduler runs on 07/12/2026
    Then it searches the last 5 business days and fetches only pages not stored yet

  @D12
  Scenario: Politeness and firewall
    Given gap_seconds is 3
    Then no two requests to the portal start less than 3 s apart
    And the search term never contains a double quote
    When the portal answers with the edge 400 page or "Request Rejected"
    Then the request is an error with backoff and the tick stops

  @D13
  Scenario: Expired session
    When the portal redirects a search to its start page
    Then a new session is opened and the search is retried once

  @D14
  Scenario: CNPJ not in the cadastro
    Given a decision for CNPJ 12.345.678 that is not in cad_instituicao
    Then the decision is stored with flag cnpj_unknown

  @D15
  Scenario: Events view for other slices
    When I query dou_eventos for cnpj_raiz 92874270
    Then I get a capital event dated 02/12/2026, published 04/12/2026, from 1040000000.00 to 2254266048.00, with the page link

  @D16
  Scenario: Status page
    When I open /bko/dou
    Then I see months done, partial and pending per year, decisions by tipo, parse errors and the latest runs
    And a CNPJ lookup lists that institution's decisions

  @D17
  Scenario: Repeated or incomplete currency sign
    Given the assunto "alteração do capital de R$ R$5.100.000,00 para R$7.834.214,25 (AGE de 15.6.2026)"
    Then capital_de is 5100000.00 and capital_para is 7834214.25
    And the same holds for "R$R$", "R$$", "R$$ ", "para R$ R$" and "para $6.770.000,00"

  @D18
  Scenario: Missing space before "para"
    Given the assunto "alteração do capital de R$25.714.222,51para R$32.514.222,51 (AGE de 15.9.2026)"
    Then capital_de is 25714222.51 and capital_para is 32514222.51

  @D19
  Scenario: Point or comma typed in the wrong place
    Given the assunto "alteração do capital de R$3.000.000,00 para R$8.000.000.00"
    Then capital_para is 8000000.00
    And "R$1.557.409.574.27" reads 1557409574.27
    And "R$1.305.000,000,00" reads 1305000000.00 and "R$ 11.627,290,00" reads 11627290.00, flagged capital_ajustado
    And "R$1.069.967.757, 00" reads 1069967757.00
    And "R$84.056.072,000" reads 84056072.00, flagged capital_ajustado
    And the decisions read with only a repeated sign, a missing space or a point for the decimal comma are not flagged

  @D20
  Scenario: Only the new capital
    Given the assunto "alteração do capital para R$3.950.000,00"
    Then capital_de is empty and capital_para is 3950000.00

  @D21
  Scenario: Unreadable amounts stay empty
    Given the assunto "alteração do capital de R$40.102.774,00 para" (text cut by the page)
    Then capital_de and capital_para are empty, the decision keeps tipo capital and is flagged capital_incompleto
    And an amount with letters or with more than one decimal separator that the §12 rules don't cover stays empty,
      flagged capital_incompleto

  @D21b
  Scenario: Implausible corrected amounts
    Given a capital assunto whose amounts needed a correction and differ by more than 1,000×
    Then capital_de and capital_para are empty and the decision is flagged capital_suspeito

  @D22
  Scenario: A control change that mentions a capital reduction
    Given the assunto "alteração do controle direto para a N7 Holding S.A. (CNPJ 41.667.329), decorrente da redução de
      capital do Banco C6 S.A., com transferência das ações detidas à nova controladora"
    Then its tipo is controle, not capital
    And "alteração do capital e transferência do controle" keeps tipo capital

  @D23
  Scenario: Stored pages are re-parsed
    Given parser version 6 is deployed over pages parsed by version 5
    Then the stored pages are re-parsed without downloading
    And the Credifit SCD decision published on 02/10/2026 has capital from 5100000.00 to 7834214.25
    And /app shows it as "de R$ 5.100.000,00 para R$ 7.834.214,25 · +R$ 2.734.214,25 (+53,61%)"
```

## 10. Plan outline (detailed in `docs/plans/` once this spec is approved)
1. Fixtures (2 pages, 1 search result) and the PDF text extractor choice (test on the fixtures).
2. Domain: decision parser, tipo classifier, capital values, continuation, month/business-day math.
3. Adapter: portal session, search with paging, page PDF download, firewall detection.
4. Store: migrations, pages (append-only), decisions, months, runs, views.
5. Service + scheduler: backfill, daily check, re-parse; `/bko/dou`.
6. End-to-end test, docs, live backfill 2020→today (results in §11), PR.

## 11. Live results (backfill 2026-12-06 → 2026-12-07)

**Coverage.** All 84 months (2020-01 → 2026-12) are `done`. Every month has at least one relevant page, so no month
is flagged for review. The daily check took over on 2026-12-07 at 15:05.

| Measure | Value |
|---|---|
| Pages stored (current) | 2,598, of which 1,455 relevant |
| Decisions (current) | 4,717, on 1,604 distinct CNPJ roots |
| Decisions with `parse_error` | 23 (0.5 %), kept for a later parser version |
| Decisions with `cnpj_unknown` | 54 (mostly foreign entities and new institutions not yet in the cadastro) |
| Decisions per year | 2020: 684 · 2021: 770 · 2022: 601 · 2023: 610 · 2024: 631 · 2025: 702 · 2026: 618 (plus 8 decided late in 2019 and published in 2020) |
| Deciding body | DEORF 4,359 · Diretor 226 · Diretoria Colegiada 46 |
| Events by tipo | capital 2,208 · outro 1,054 · autorizacao 980 · denominacao 839 · sede 534 · cancelamento 335 · controle 290 · incorporacao 172 · transformacao 34 · cisao 29 · arquivamento 17 · indeferimento 10 · objeto_social 3 |
| Storage | 1.27 GB of page PDFs, 32 MB of text |
| Binary | 34.5 MB (go-pdfium WASM adds ~11 MB) |
| Runs | 38 backfill runs (23 ok, 15 partial), 18 re-parse runs, 13 runs ended by the firewall |

**Throttling (differs from §6).** The 3 s gap was not enough: the F5 firewall answers "Request Rejected" (HTTP 200)
after bursts of roughly 100–150 requests. The collector now stops the tick on the first block, resets the session
and waits `block_cooldown_minutes`; the live DB runs with `gap_seconds=10` and `block_cooldown_minutes=45`. The
backfill took ~23 h of wall time instead of ~2 h, with the machine asleep for part of it. The strict search term was
dropped (§4.1, D2): the loose term alone returned every relevant page and halved the searches.

**Parser fixes found live.**
- v2: decisions of foreign entities without CNPJ ("Mirabaud SCA. Sede: Genebra") made the block regex span two
  decisions and panic; blocks are now split on the `NNNNNN - ` markers, the parse is guarded by `recover`, and the
  scheduler recovers from panics.
- v3: dates with an ordinal first day ("Data: 1º.6.2020").
- v4: decisions ending with a long-form date ("Em 23 de dezembro de 2022", month matched by its first three
  letters to tolerate typos), and a control character printed in place of a hyphen.

Each bump re-parsed the stored pages from their text, without new downloads (D8).

## 12. Tolerant capital amounts (amendment, approved 2026-12-14, parser v6)

**Why.** 33 of 2,254 capital decisions (live DB, 2026-12-14) have no `capital_de`/`capital_para`, so `/app` can't show
the change and its percentage (`docs/specs/bacen_app.md` §12). Almost all are typos in the DOU text; the parser only
accepts `R$` plus at most one space and the exact form `1.234,56`.

| Case | Example (as published) | Decisions | v6 |
|---|---|---|---|
| Repeated or partial currency sign | `R$ R$5.100.000,00`, `R$R$8.002…`, `R$$4.610…`, `para R$ R$4.725…`, `para $6.770…` | 17 | read |
| No space before "para" | `R$ 699.704.845,26para R$…` | 2 | read |
| Point instead of the decimal comma | `R$8.000.000.00`, `R$1.557.409.574.27` | 5 | read |
| Comma as thousands separator | `R$1.305.000,000,00`, `R$ 11.627,290,00`, `R$1.069.967.757, 00` | 3 | read |
| Three decimal digits | `R$84.056.072,000` | 1 | read (C-D3) |
| Only the new capital | `alteração do capital para R$3.950.000,00` | 2 | `capital_para` only |
| Text cut by the page | `…de R$40.102.774,00 para` | 1 | stays empty |
| Control change citing a capital reduction (C6) | `alteração do controle direto …, decorrente da redução de capital …` | 2 | tipo `controle` (C-D5) |

**Reading rules (v6).**
- Currency: any run of `R`, `$` and spaces before the number counts as the sign (`R$ R$`, `R$$`, `$`).
- "para" may follow the first amount with no space.
- The number is digits with `.`, `,` and at most one space right after the last separator. The **last** separator
  followed by exactly two digits is the decimal one (comma or point); every other separator is a thousands
  separator. A last group of three digits after a comma that ends in `0` (`,000`) is read as `,00` (C-D3). Anything
  else (letters, a last group of 1 or 4+ digits) leaves the amount empty.
- `para R$ Y` without `de R$ X` stores only `capital_para` (`/app` shows "para R$ Y").
- **Plausibility guard (C-D4):** when an amount needed one of these corrections and the two amounts differ by more than
  1,000×, both stay empty, so a misread typo is never shown as a giant change.
- **Flags** (in `dou_decisoes.flags`, next to `parse_error` and `cnpj_unknown`; exposed by `dou_eventos.flags`):
  - `capital_ajustado`: an amount was read with the ambiguous-separator or three-decimal rule (C-D2, C-D3).
  - `capital_suspeito`: the plausibility guard emptied the amounts (C-D4).
  - `capital_incompleto`: a capital assunto has "de R$" or "para R$" but an amount couldn't be read (C-D6).
  A repeated sign, a missing space or a point for the decimal comma is a safe correction and is not flagged.
- `/app` shows these flags on the card (`docs/specs/bacen_app.md` §12, A42).
- `ParserVersion` goes from 5 to 6; stored pages are re-parsed without downloading (D-D3). Nothing changes for the
  2,221 decisions read today (checked by comparing v5 and v6 on the live DB before the PR).

**Decisions (approved 2026-12-14).**

| # | Question | Decision |
|---|---|---|
| C-D1 | Scope | The cases above; no change to how pages are found or fetched |
| C-D2 | Ambiguous separators (`11.627,290,00`) | Read (every separator but the decimal one is thousands); **changed:** flagged `capital_ajustado` and the card warns that the value may be wrong |
| C-D3 | `R$84.056.072,000` | Read as R$ 84.056.072,00; flagged `capital_ajustado` like C-D2 |
| C-D4 | Plausibility guard | **Changed:** amounts stay empty, flagged `capital_suspeito`; the card shows the amounts as published (the assunto) and warns that they may be wrong |
| C-D5 | C6 decisions (control change mentioning a capital reduction of another company) | Tipo `controle`: an assunto that starts with a control change is `controle` even when it mentions capital |
| C-D6 | Cut texts (Stonex 2021) | Stay empty; **changed:** flagged `capital_incompleto` and the card warns that the information may be wrong |

**Live results (live DB, 2026-12-14).** The v6 re-parse ran from the stored pages in about 2 minutes, with no download.
Compared with v5: 2,221 decisions unchanged, 30 gained amounts (28 both, 2 only `capital_para`), 4 flagged
`capital_ajustado` (Super Pagamentos, Adiq, John Deere, Badesul), Stonex 2021 flagged `capital_incompleto`, and the two
C6 decisions retyped `controle`. Capital decisions: 2,252, of which 2,251 have amounts. Credifit SCD (02/10/2026) reads
5100000.00 → 7834214.25.
