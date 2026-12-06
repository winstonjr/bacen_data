# Idea / spike: DOU Seção 3 as a raw source (BCB acts since 2020)

Status: spike done 2026-12-06: **the public search portal works without credentials** (§2.1). Scope decided: **only publications since 01/01/2020**.

## 1. Why

Decisions of the BCB's Departamento de Organização do Sistema Financeiro (Deorf) on capital changes (and other
corporate acts) are published in the **Diário Oficial da União, Seção 3**, not in the BCB RSS feeds we collect: no
collected comunicado or ato carries one. The "Créd. Trabalhador × capital" custom feed (`docs/ideas/app_frontend.md`
§4) needs them, and they would add structured corporate events for `bacen_refined`.

## 2. Access routes found

### 2.1 Chosen route: the DOU search portal (`pesquisa.in.gov.br`), no login

Suggested by the user and verified from this environment on 2026-12-06:

1. `GET https://pesquisa.in.gov.br/imprensa/core/start.action` opens a session (cookie + `jsessionid` in the form
   action).
2. `POST /imprensa/core/consulta.action;jsessionid=…` (form-encoded, with `Referer` and `Origin` of the portal):
   `edicao.txtPesquisa`, `edicao.jornal` and `__checkbox_edicao.jornal` = the Seção 3 code list
   (`3,3000,3020,1040,526,530,608,…,677`), `edicao.dtInicio`/`edicao.dtFim` (`dd/mm`), `edicao.ano`,
   `edicao.paginaAtual` (10 results per page). Results: "N itens encontrados", each with a page link
   `../jsp/visualiza/index.jsp?jornal=530&pagina=<n>&data=<dd/mm/aaaa>` and a text snippet.
3. `GET /imprensa/servlet/INPDFViewer?jornal=530&pagina=<n>&data=<dd/mm/aaaa>&captchafield=firstAccess` (with the
   session cookie and the viewer as `Referer`) returns that **page as a one-page PDF** (235–440 KB).
4. The PDF text (extracted with `pdftotext` here; a Go extractor to be chosen in the plan) holds the Banco Central do
   Brasil block, e.g. on 04/12/2026 p. 150:

   > PROCESSOS DECIDIDOS PELO DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO
   > 317296 - Banco Digimais S.A. (CNPJ 92.874.270). Assunto: alteração do capital de R$1.040.000.000,00 para
   > R$2.254.266.048,00 (AGE de 15.10.2026). Decisão: Gerente-Técnico da GTSP3. Data: 2.12.2026.

   The same page carries the Nubank change of control (311827 – Banco Porto Real de Investimentos S.A., "PROCESSO
   DECIDIDO PELA DIRETORIA COLEGIADA") and the Consclic capital change.

Measured:
- **One rule parses 2020 and 2026 alike**: `<processo> - <instituição> (CNPJ 00.000.000). Assunto(s): … [Decisão:
  ….] Data: d.m.aaaa.` (3 decisions on 04/12/2026 p. 150; 1 on 31/01/2020 p. 31, J. P. Morgan CCVM, capital).
- **Finding the pages**: the query "processos decididos pelo departamento de organização do sistema financeiro"
  gives 17 pages for 11/2026 (about one per business day) but none for 01/2020, whose heading differs; the looser
  "departamento de organização do sistema financeiro" gives 24 pages for 01/2020, some unrelated (contracts), which
  are dropped after reading the page. Estimate for 2020–2026: ~2,000 candidate pages, ~500 MB of PDF.
- **The search is word-based, not phrase-based**, and is **accent-sensitive** ("alteracao" finds nothing).
- **Firewalls**: double quotes in the query are rejected by the edge WAF (Azion, HTTP 400); fast consecutive
  requests got an F5 "Request Rejected" page once. Requests 2–3 s apart, one session, passed.

### 2.2 Other routes (kept as fallback)

| Route | Coverage | Access | Status from here |
|---|---|---|---|
| **INLABS** (`inlabs.in.gov.br`) | **Last 4 months** only; full editions per day and section (`DO3`, `DO3E` extra) as XML zip or PDF | Free, but needs a **registered account** (e-mail, password, name, phone, city, company). Login `POST /logar.php` sets `inlabs_session_cookie`; download `GET /index.php?p=<yyyy-mm-dd>&dl=<yyyy-mm-dd>-DO3.zip` (per the official scripts at github.com/Imprensa-Nacional/inlabs) | Portal up (registration form served) |
| **Monthly open-data collections** (`S03MMYYYY.zip`, XML) | History; INLABS points here for anything older than 4 months; published by the 5th business day of the next month | Listed on dados.gov.br ("Diário Oficial da União – matérias publicadas em <ano>"); the dados.gov.br API answers **401 without a token** | The old in.gov.br pages (`/acesso-a-informacao/dados-abertos/base-de-dados`, `/dados-abertos/base-de-dados/publicacoes-do-dou/<ano>/<mês>`) return 404 |
| Public reading page (`in.gov.br/leiturajornal?data=…&secao=do3`) | Daily HTML with an embedded JSON of the section | No login | Returns a generic 404 to this environment (same 97 KB page for any date); `imprensanacional.gov.br` does not connect from here |
| BCB monthly table "Autorizações e alterações societárias" (Evolução do SFN, Quadro 04) | Monthly summary of DOU acts (incl. capital changes) | Public PDF on bcb.gov.br | Not probed yet; lagged, PDF, and BCB says it does not replace the DOU |

## 3. Proposed approach

- New raw slice (e.g. `bacen_dou`), same patterns as the other raw features: append-only, rate-limited through
  the shared client (its own host bucket, ≥ 2 s), resumable per month, page PDFs kept for re-parsing.
- **Backfill 2020-01 → today** month by month with the search portal (§2.1); then a **daily check** of the last
  few business days.
- Keep only pages with a Banco Central do Brasil / DEORF block; parse each decision into: processo, instituição,
  CNPJ raiz, assunto(s), tipo (capital, controle, denominação, eleição, autorização, cancelamento, …), valores
  (capital de/para), decisão, data, edição, página.
- `bacen_app` then fills the "Créd. Trabalhador × capital" feed; `bacen_refined` reads the decisions as structured
  events.

## 4. No longer blocking (INLABS / dados.gov.br)

1. An **INLABS account**: create it at inlabs.in.gov.br, then put `INLABS_EMAIL` and `INLABS_PASSWORD` in the local
   environment (never in the repo).
2. A **dados.gov.br API token** (free, from the user's gov.br login) in `DADOS_GOV_TOKEN`, to list the monthly
   collections and their download URLs. Alternatively, the download links of one `S03` month copied from the
   dados.gov.br page in a browser.

Not needed for the chosen route; kept in case the portal blocks automated access. With those, a spike would measure: file sizes, the XML schema, how BCB/Deorf items are marked, how many capital-change
decisions per month, and whether 2020-onward is complete.
