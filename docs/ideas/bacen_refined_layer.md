# Idea: BACEN refined layer (classification + entity extraction)

> Status: approved idea (decisions in §5) · Source data: `raw_bc_rss.db` (feature `bacen_rss`)
> Goal: make BCB publications searchable by **what happened**, **to which institution**, **involving whom**, **when**.

## 1. What the data looks like today (measured, 2026-12-04)

`rss_atosecomunicados` holds 46,249 documents (1990 → today). This is where almost every
institution/person fact lives. Breakdown by issuing department (`ResponsavelOWSText`):

| Dept | Docs | Content | Entity value |
|---|---|---|---|
| DEORF (Organização do SFN) | 18,528 | authorisations, control changes, board elections, cancellations, declarações de propósito | **very high** |
| DEMAB (Mercado aberto) | 10,828 | public offers of federal bonds, TBF | none (market data) |
| DEPEC | 5,048 | TBF/TR rates | none |
| DEPIN (Câmbio/reservas) | 3,162 | FX auctions, swaps, results | low (theme only) |
| SECRE (Presidência/Diretoria acts) | 2,944 | decree/cessation of liquidation, inquiries, Selic | **high** |
| DEASF / DENOR | ~2,100 | TR, savings indexes | none |
| DEPAD, DELIQ, DERAD | ~1,160 | liquidation notices, liquidator changes, asset freezes, inquiries | **high** |
| others | ~2,500 | mixed | medium |

Key findings:

1. **The ementa (summary) is not enough.** TMB appears in 6 comunicados, but its name is in none of
   the ementas ("Divulga nomes de pessoas com interesse em assumir a condição de controladores de
   Sociedade de Crédito Direto…"). Names, CPFs, CNPJs, roles and dates are only in the full text.
2. **Full text is available** (field `Texto`, HTML) from two endpoints, chosen by document type:
   - atos and comunicados: `GET /api/conteudo/app/normativos/exibeoutrasnormas?p1=<Tipo>&p2=<Número>`,
     back to at least 1996;
   - normativos (Resolução CMN/BCB, Circular, IN…): `GET /api/conteudo/app/normativos/exibenormativo?p1=<Tipo>&p2=<Número>`.
     The response carries `VersaoNormativo`: an amended resolution is republished as a consolidated
     new version, so each version must be stored, not overwritten.

   Each endpoint returns an empty `conteudo` for the other's types. Old texts are ALL CAPS,
   accent-less, hyphenated at line breaks, and use **CGC** (the pre-1998 name of CNPJ).
3. **9,257 "Declaração de Propósito"** items (1999–2025) hide the event type in the text: the ementa
   only says "de responsabilidade do Banco X". The text says *constituir*, *transferência de controle*,
   *aumento de participação*, *incorporação*, with capital amounts and shareholder tables.
4. "Aumento de capital", "participação qualificada", "incorporação/fusão/cisão" occur **0–1 times in
   ementas**: they will only be found in full text.
5. Recent DEORF texts are **highly templated** (`Instituição:`, `CNPJ:`, `Órgão estatutário:`,
   `Nomes: <nome>, CPF <cpf>`, `Processo: <n>. Data do despacho: <d>`), so rule-based extraction is
   reliable for them. Older/narrative texts need a fallback.
6. **Process numbers link documents.** PE 274618 ties TMB's 2024 controller consultation to its 2025
   board approval. This is the best key for joining an event's lifecycle across documents.

## 2. Classification axes

A document gets **several independent labels**, not one category. Each label stores
`confidence`, `extractor_version` and the span that justified it.

### 2.1 Document metadata (free, already in raw JSON)
- **Tipo**: Comunicado, Comunicado Conjunto, Ato do Presidente, Ato de Diretor, Ato Normativo Conjunto,
  Resolução CMN/BCB, Circular, Carta Circular, Instrução Normativa, Resolução Conjunta.
- **Departamento emissor**: DEORF, SECRE, DELIQ, DERAD, DEPAD, DEMAB, DEPIN, …
- **Feed / source**: atos e comunicados, normativos, notas à imprensa, notícias, Copom, relatórios.
- **Status**: revogado, cancelado (fields `RevogadoOWS`, `CanceladoOWSBOOL`).

### 2.2 Tema (top-level theme)
| Code | Tema | Typical sources |
|---|---|---|
| `autorizacao` | Autorização e organização do SFN | DEORF |
| `regime_especial` | Regimes especiais e resolução (liquidação, intervenção, RAET) | SECRE, DELIQ, DERAD, DEPAD |
| `supervisao_sancao` | Supervisão e sanções (inquérito, PAS, penalidades, inabilitação, termo de compromisso) | SECRE, DERAD, DECAP |
| `politica_monetaria` | Copom, Selic, compulsório | SECRE, Copom feeds |
| `mercado_aberto` | Ofertas públicas e leilões de títulos | DEMAB |
| `cambio` | Leilões de câmbio/swap, PTAX, intervenção | DEPIN, DECAM |
| `taxas_referencia` | TR, TBF, TJLP, poupança, UPC | DEPEC, DEASF, DENOR |
| `regulacao` | Novo normativo, alteração, revogação | normativos feed |
| `estatistica_publicacao` | Relatórios, séries, boletins | report feeds |
| `institucional` | Notícias, notas, discursos | notícias, notas |

### 2.3 Tipo de evento (your categories, expanded)
Grouped by theme. **Bold** = your examples.

**Societário / M&A** (parent category `ma`, which groups every change in who owns or controls an institution)
- `ma.transferencia_controle`: transferência/alteração de controle, direct or indirect, including
  "pessoas com interesse em assumir a condição de controlador" and a holding taking control
  (e.g. TMB → Paketá Holding, Comunicado 46.335). **This is M&A**: an acquisition of control.
- `ma.participacao_qualificada`: acquisition or increase of a qualifying (non-controlling) holding
- `ma.reorganizacao_societaria`: incorporação, fusão, cisão
- `ma.alienacao`: sale or transfer of a stake, portfolio or business unit, when the text says so

A search for "M&A" returns all four. A search for "Transferência de controle" returns only its own
subcategory. When a document carries a `ma.*` label, the relations (§3.2) record the acquirer, the
target and, when stated, the percentage.

**Autorização / Societário (other)**
- `constituicao`: constituição / autorização para funcionamento (new institution).
  When the controllers of a *new* institution are disclosed, it is `constituicao`, not M&A.
- `aumento_capital` / `reducao_capital` (**Aumento de Capital**)
- `transformacao`: mudança de tipo/objeto social (e.g. SCFI → banco múltiplo)
- `mudanca_denominacao`, `mudanca_sede`
- `dependencia_exterior`: abertura/encerramento de agência, subsidiária ou representação no exterior
- `cancelamento_autorizacao`: intenção de cancelar, pedido de cancelamento, cancelamento (voluntário ou compulsório)
- `nomeacao_administrador`: eleição/nomeação de diretores, conselheiros, conselho fiscal, comitês (**Nomeações**)
- `declaracao_proposito`: wrapper; must be resolved to one of the events above from the text
  (most often `constituicao` or `ma.*`)

**Habilitações** (structured, from `bacen_cadastro`'s `cad_eventos` view; confidence 1, no extraction)
- `credito_trabalhador.habilitacao`: institution enabled by the MTE to grant Crédito do Trabalhador
  (`date_kind=habilitacao`, the date published by the MTE). Polarity `expansao`.
- `credito_trabalhador.descredenciamento`: no longer listed. The page gives no reason, so the date is a window
  between two snapshots (`date_kind=observado`). Polarity `neutro`.
- `credito_trabalhador.rehabilitacao`: listed again after a removal. Polarity `expansao`.
- `credito_trabalhador.data_alterada`: the published habilitação date changed (old and new in the detail). Polarity `neutro`.

**Regimes especiais**
- `liquidacao_extrajudicial` (**Liquidações**): decretação, prorrogação, cessação, conversão em falência
- `intervencao`, `raet`: decretação, prorrogação, cessação
- `liquidante_interventor`: nomeação, substituição, dispensa
- `indisponibilidade_bens`: decretação, levantamento (often by court order)

**Supervisão / Sanções**
- `inquerito`: instauração (designa comissão), prorrogação, arquivamento, conclusão
- `processo_sancionador`, `penalidade`, `inabilitacao`, `termo_compromisso`, `acordo_administrativo`

**Mercado / Política / Regulação** (theme-level is usually enough)
- `leilao_cambio`, `leilao_swap`, `oferta_publica_titulos`, `resultado_leilao`, `decisao_copom`,
  `divulgacao_taxa`, `novo_normativo`, `alteracao_normativo`, `revogacao`, `retificacao`

### 2.4 Estágio (lifecycle stage)
This axis matters a lot: "people **interested in** becoming controllers" is a *proposal*, not a fact.
`intencao_pedido` → `consulta_publica` (15-day objection window) → `aprovado_decretado` →
`prorrogado` → `encerrado_cessado` / `arquivado` / `indeferido`, plus `retificacao`.

### 2.5 Tipo de instituição (segment)
Based on BCB's Unicad segments:
- **Bancos**: Banco Múltiplo, Banco Comercial, Banco de Investimento, Banco de Desenvolvimento,
  Banco de Câmbio, Banco Cooperativo, Caixa Econômica
- **Crédito não bancário**: **SCFI** (financeira), **SCD**, **SEP** (empréstimo entre pessoas),
  SCMEPP, SCI, APE, Companhia Hipotecária, Sociedade de Arrendamento Mercantil, Agência de Fomento
- **Mercado de capitais**: **DTVM**, **CTVM**, Corretora de Câmbio
- **Cooperativismo** (**Cooperativas**): singular, central, confederação; also livre admissão, crédito
  rural, empresários, etc. as a sub-attribute
- **Pagamentos** (**IP**): emissor de moeda eletrônica, emissor de pós-pago, credenciador,
  iniciador de transação de pagamento (ITP), instituidor de arranjo
- **Ativos virtuais**: PSAV (prestadora de serviços de ativos virtuais) and its intermediária/custodiante/corretora subtypes, new from 2025/2026
- **Consórcio**: Administradora de Consórcio
- **Infraestrutura**: bolsa, câmara de compensação, depositário central
- **Outros**: instituição estrangeira / representação, holding não financeira, empresa não financeira, fundo

Derived from the legal-name suffix (e.g. "… Sociedade de Crédito Direto S.A."), the text
("instituição de pagamento na modalidade…"), and later from Unicad/IF.data enrichment.

### 2.6 Other useful classifications
- **Signal / risk polarity**: `adverso` (liquidation, intervention, asset freeze, inquiry, compulsory
  cancellation, penalty), `neutro`, `expansao` (constitution, new license, capital increase). Useful for monitoring
  counterparties.
- **Geografia**: sede (município/UF), foreign jurisdiction of controllers (e.g. Singapore for SHPP).
- **Base legal citada**: Lei 6.024/74, DL 2.321/87, Lei 9.447/97, Res. CMN/BCB numbers.
- **Relevância de entidade**: whether a document is worth NER at all. About 25k of the 46k items are
  rates and auctions with no entities; skipping them saves fetch time and noise.

## 3. Named entities and relations

### 3.1 Entities
| Entity | Attributes | Notes |
|---|---|---|
| **Pessoa física** | nome, **CPF** (digits, check-digit validated), nome normalizado, RG when present | identity key = CPF; no CPF → unresolved mention. **Some recent acts publish masked CPFs** (`***.394.***-22`, seen in Ato do Presidente 1383, 2026, next to the RG): store the visible digits as a partial key and resolve only together with the name. Check digits can't be validated on a masked CPF. |
| **Pessoa jurídica / Instituição** | razão social, **CNPJ** (14), **CNPJ raiz** (8), tipo (2.5), status ("em processo de autorização", "CNPJ inexistente") | identity key = CNPJ raiz; also parse **CGC** (pre-1998), foreign "domiciliada no exterior" CNPJs, and partial CNPJ (8 digits, as in "CNPJ 65.815.966") |
| Nome histórico | org_id, name, first_seen, last_seen | institutions get renamed; the CNPJ raiz stays the same |
| Processo | número PE/Unicad | links lifecycle across documents |
| Referência normativa | tipo + número + data | "Ato PRESI nº 605, de 30.12.96", "retifica Comunicado nº 43.503" |
| Valor monetário | amount, currency, purpose | capital inicial, aumento de capital |
| Percentual | % of capital/voting shares | controller tables |
| Local | município, UF, país | sede, jurisdiction |
| Servidor BCB | name, role | signatories and inquiry committee members; keep separate from market actors |

### 3.2 Relations (the core output)
`(sujeito) —[papel]→ (instituição)` with `event_type`, `stage`, `event_date`, `date_kind`, `process`, `source_doc`, `span`.

Person roles: controlador direto / indireto / final, acionista, diretor, conselheiro de administração,
conselheiro fiscal, membro de comitê de auditoria/remuneração, ouvidor, liquidante, interventor,
membro de conselho diretor (RAET), ex-administrador (asset freeze), sócio.

Organisation roles: controladora direta/indireta, adquirente, alvo, incorporadora/incorporada,
liquidante PJ, instituição sujeita.

**Dates are of several kinds**, and each relation keeps its own: `publicacao` (document), `despacho`
(BCB decision), `assembleia` (corporate act), `pedido` (application), `decretacao`, `termo_legal`
(liquidation), `cessacao`. Example: TMB's directors were elected at an assembly on 5.8.2024, approved
by a decision on 7.10.2025, and that approval was published on 16.10.2025.

## 4. Suggested approach

### 4.1 Split into features (decided, D5)
1. **`bacen_fulltext`** (raw layer, prerequisite). Fetch `Texto` for every atos/comunicados item
   **and every normativo** (decided, §5) into an append-only raw table keyed by `(feed, item_key)`.
   Version it with the same hash rule the feeds use, plus `VersaoNormativo` for normativos.
   That is ~61k documents, ~17 h at 1 req/s for the first load. Order: entity-relevant departments
   (~23k, ~6–7 h), then normativos (~15k, ~4 h), then the rest. New items are fetched as they arrive.
2. **`bacen_cadastro`** (raw layer, enrichment; decided, §5). Ingest BCB's open registry data
   (Unicad institution list, IF.data) into raw tables: CNPJ, legal name, segment, S1–S5, status. The
   refined layer uses it to confirm institution types inferred from text. Sources and their
   history coverage still need a spike.
3. **`bacen_refined`** (refined DB, separate file e.g. `refined_bc.db`). A pipeline with versioned
   stages so the whole corpus can be re-run when rules improve:
   - **Normalise**: HTML→text, de-hyphenate, fix old accent-less ALL-CAPS text, keep char offsets.
   - **Classify**: assign tema, evento, estágio and tipo de instituição.
   - **Extract**: find the entities in §3.1.
   - **Resolve**: link mentions by CPF / CNPJ raiz; fuzzy-match names only as flagged suggestions.
   - **Relate**: build the relations in §3.2.
   Every fact keeps provenance (doc, content_hash, span, extractor_version, confidence).
4. **`bacen_search`** (later). SQLite FTS5 over the normalised text, plus facet filters on the labels and
   entity pages (institution timeline, person timeline). This is the view that would have answered the
   TMB question in one click.

### 4.2 Extraction technique
- **Rules first.** Regex with check-digit validation for CPF/CNPJ/CGC; template parsers for the
  DEORF blocks; a lexicon of institution-type suffixes; an event lexicon on ementa + first paragraph.
  This is deterministic, cheap and auditable, which matters in a regulated context.
- **Review queue + Claude Code batch (D4).** Documents the rules can't fully parse (narrative
  declarações de propósito, 1990s free text, the event behind "declaração de propósito") go to a
  `review_queue` table with the reason. A batch job run with Claude Code reads the queue, returns structured
  output, and writes labels/entities back; every value must appear verbatim in the text (span-checked)
  before it is stored, otherwise the document stays queued. An in-app Claude API adapter can be added
  later behind the same port.
- **Gold set.** Hand-label ~200 documents across eras and departments, and measure precision/recall
  per label before trusting it.

### 4.3 Data model sketch (refined DB)
`documents`, `document_labels(doc, axis, code, stage, confidence, version, span)`,
`organizations(org_id, cnpj_raiz, cnpj, tipo)`, `organization_names`, `persons(person_id, cpf, nome)`,
`mentions(doc, entity, surface, span)`, `events(event_id, doc, tipo, estagio, processo, org_id)`,
`event_participants(event_id, entity, papel, cargo, percentual)`, `event_dates(event_id, kind, date)`, `review_queue(doc, stage, reason, queued_at, resolved_by)`,
`documents_fts` (FTS5).

## 5. Decisions

| # | Topic | Decision |
|---|---|---|
| D1 | LGPD / CPF | CPFs and names are stored and shown **unmasked**: they are public in BCB's official publications. Note: LGPD art. 7 §3–§4 still applies to publicly available data (use consistent with the purpose it was published for, good faith), so the docs should state the purpose, e.g. regulatory monitoring of counterparties. |
| D2 | Normativos full text | **Fetch now**, as part of `bacen_fulltext` (§4.1). |
| D3 | Enrichment | **Yes**: Unicad / IF.data, as the raw feature `bacen_cadastro` (§4.1). |
| D4 | LLM fallback | **No LLM inside the app for now.** The rules put documents they can't fully parse into a **review queue**. A separate batch job, run with Claude Code, labels the queued documents and writes the results back with `extractor_version = llm-<date>`, under the same span-check as the rules (§4.2). No restriction on which entities it may extract. Document text is sent to Anthropic during these runs. A Claude API call from the Go app (Anthropic SDK) is deferred. |
| D5 | Feature split | **Four features, in order**: `bacen_fulltext` → `bacen_cadastro` → `bacen_refined` → `bacen_search` (§4.1). |
