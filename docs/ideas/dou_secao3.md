# Idea / spike: DOU Seção 3 as a raw source (BCB acts since 2020)

Status: spike started 2026-12-06, blocked on credentials (§4). Scope decided: **only publications since 01/01/2020**.

## 1. Why

Decisions of the BCB's Departamento de Organização do Sistema Financeiro (Deorf) on capital changes (and other
corporate acts) are published in the **Diário Oficial da União, Seção 3**, not in the BCB RSS feeds we collect: no
collected comunicado or ato carries one. The "Créd. Trabalhador × capital" custom feed (`docs/ideas/app_frontend.md`
§4) needs them, and they would add structured corporate events for `bacen_refined`.

## 2. Access routes found

| Route | Coverage | Access | Status from here |
|---|---|---|---|
| **INLABS** (`inlabs.in.gov.br`) | **Last 4 months** only; full editions per day and section (`DO3`, `DO3E` extra) as XML zip or PDF | Free, but needs a **registered account** (e-mail, password, name, phone, city, company). Login `POST /logar.php` sets `inlabs_session_cookie`; download `GET /index.php?p=<yyyy-mm-dd>&dl=<yyyy-mm-dd>-DO3.zip` (per the official scripts at github.com/Imprensa-Nacional/inlabs) | Portal up (registration form served) |
| **Monthly open-data collections** (`S03MMYYYY.zip`, XML) | History; INLABS points here for anything older than 4 months; published by the 5th business day of the next month | Listed on dados.gov.br ("Diário Oficial da União – matérias publicadas em <ano>"); the dados.gov.br API answers **401 without a token** | The old in.gov.br pages (`/acesso-a-informacao/dados-abertos/base-de-dados`, `/dados-abertos/base-de-dados/publicacoes-do-dou/<ano>/<mês>`) return 404 |
| Public reading page (`in.gov.br/leiturajornal?data=…&secao=do3`) | Daily HTML with an embedded JSON of the section | No login | Returns a generic 404 to this environment (same 97 KB page for any date); `imprensanacional.gov.br` does not connect from here |
| BCB monthly table "Autorizações e alterações societárias" (Evolução do SFN, Quadro 04) | Monthly summary of DOU acts (incl. capital changes) | Public PDF on bcb.gov.br | Not probed yet; lagged, PDF, and BCB says it does not replace the DOU |

## 3. Proposed approach (to confirm once access works)

- **History 2020 → 4 months ago**: the monthly `S03` XML collections (≈ 80 files for 2020–2026).
- **Recent and daily**: INLABS `DO3` + `DO3E` per business day.
- Keep only items whose organ hierarchy is the Banco Central do Brasil (Deorf and others), store them append-only
  like the other raw features (a new slice, e.g. `bacen_dou`), with the XML kept for re-parsing.
- Parse the Deorf decision blocks ("Despacho/Processo nº … – <instituição> (CNPJ …). Assunto: alteração do capital
  de R$ … para R$ … (AGE de …). Decisão: … Data: …") into structured rows; `bacen_refined` and `bacen_app` read them.

## 4. Blocked on (needs the user)

1. An **INLABS account**: create it at inlabs.in.gov.br, then put `INLABS_EMAIL` and `INLABS_PASSWORD` in the local
   environment (never in the repo).
2. A **dados.gov.br API token** (free, from the user's gov.br login) in `DADOS_GOV_TOKEN`, to list the monthly
   collections and their download URLs. Alternatively, the download links of one `S03` month copied from the
   dados.gov.br page in a browser.

With those, the spike measures: file sizes, the XML schema, how BCB/Deorf items are marked, how many capital-change
decisions per month, and whether 2020-onward is complete.
