# Spec: `bacen_refined`, first slice: rule-based events for atos and comunicados

Status: written 2026-12-07 under the user's instruction to proceed overnight without review and implemented before
review; **approved 2026-12-08** (R-D1 and the cancellation polarity decided, §7).
Idea and decisions: `docs/ideas/bacen_refined_layer.md` (D1–D5), `docs/ideas/app_frontend.md` §5 item 2. IDs here
use the prefix **R**.

## 1. Goal

Say **what happened** and **to which institution** for every ato and comunicado the BCB publishes, so `/app` can
filter the feed by event, label timelines and warn about adverse events (e.g. "Ato do Presidente nº 1.396 decrees
the liquidation of 34.337.707"). Rules only: deterministic, auditable, re-runnable when the rules improve.

## 2. Scope

In (this slice):
- Atos and comunicados from `ft_documentos` (feed `atosecomunicados`, ~46k documents since 1990).
- Axes: **tema**, **evento** (with the `ma.*` parent), **estágio**, **polaridade**.
- Institutions the document is about: CNPJ/CGC raiz in the text (validated) and exact registry names (≥ 3 tokens),
  checked against the registry views.
- Process numbers (PE / Unicad / "Processo") as text.
- A review queue for documents the rules cannot settle (unresolved declarações de propósito, documents with no rule).
- The DOU decisions of `bacen_dou` (already structured) mapped to the same evento codes in the contract view, not
  re-classified.
- `/bko/refined`: status, counts by label, review queue size, samples per label, lookup by document.

Out (later slices): people and CPFs, roles and percentages (§3 of the idea), norm relations (alters/revokes), event
lifecycles joined by process number, normativos, RSS-only items, any LLM call (D4: the queue is worked by a separate
Claude Code batch later), the gold set measurement (a sample check is done in §11 instead).

## 3. Data read and written

Reads only views: `ft_documentos` (bacen_fulltext), `cad_instituicao`, `cad_nome_historico` (bacen_cadastro),
`dou_eventos` (bacen_dou). Writes only `ref_*` tables.

**Storage (decision R-D1).** The idea doc sketched a separate `refined_bc.db`. This slice keeps `ref_*` tables
in `raw_bc_rss.db`. The user prefers a separate file only if it costs the same, and it doesn't: `ref_eventos` joins
`ref_*` with `dou_eventos`, and `bacen_app` filters `app_docs` by `ref_eventos` in subqueries. SQLite doesn't let a
view in one file read tables in another, so a separate file would need `ATTACH` on every pooled connection,
temporary views recreated per connection, and cross-file queries in `bacen_app`. Moving later only changes the store
and the view owner.

## 4. Behaviour

### 4.1 Normalisation
- Título, ementa (`assunto`) and full text (`texto`) are turned into plain text (tags dropped, entities decoded),
  folded for matching (lower case, no accents, single spaces) and **de-hyphenated** (`acolhimen- to` →
  `acolhimento`, as in old ALL-CAPS texts). Spans are kept on the plain (unfolded) ementa or text.
- Rules read the ementa first; the text window is the first 4,000 characters of the plain text.

### 4.2 Labels
- **Tema** (one per document): `autorizacao`, `regime_especial`, `supervisao_sancao`, `politica_monetaria`,
  `mercado_aberto`, `cambio`, `taxas_referencia`, `regulacao` (retificações and procedures), `institucional`.
- **Evento** (zero or more): `ma.transferencia_controle`, `ma.participacao_qualificada`,
  `ma.reorganizacao_societaria`, `constituicao`, `aumento_capital`, `reducao_capital`, `transformacao`,
  `mudanca_denominacao`, `mudanca_sede`, `dependencia_exterior`, `cancelamento_autorizacao`,
  `nomeacao_administrador`, `declaracao_proposito` (only while unresolved), `liquidacao_extrajudicial`,
  `intervencao`, `raet`, `liquidante_interventor`, `indisponibilidade_bens`, `inquerito`, `processo_sancionador`,
  `penalidade`, `inabilitacao`, `termo_compromisso`, `leilao_cambio`, `leilao_swap`, `oferta_publica_titulos`,
  `resultado_leilao`, `decisao_copom`, `divulgacao_taxa`, `retificacao`. `ma` is the parent of every `ma.*` code: a
  filter on `ma` returns all of them.
- **Estágio** (per evento): `intencao_pedido`, `consulta_publica`, `aprovado_decretado`, `prorrogado`,
  `encerrado_cessado`, `arquivado`, `indeferido`, `retificacao`; empty when the text gives none.
- **Polaridade** (per evento): `adverso` (liquidation or intervention decreed, RAET, asset freeze, inquiry,
  sanction, the BCB's intention to cancel an authorisation), `expansao` (constitution, capital increase, branch abroad),
  `neutro` otherwise (including the end of a liquidation, and an institution's own request or declaração to
  cancel, R-D4).
- Every label stores its **span** (the matched words and their offsets in the ementa or text), the **source**
  (`ementa` | `texto`), a **confidence** (0.9 ementa, 0.7 text) and the **extractor version** (`rules-<n>`).

### 4.3 Declarações de propósito
- A declaração de propósito (~9.2k comunicados) is resolved from its text: "intenção de exercer cargo(s) de
  administração" → `nomeacao_administrador`; assuming/transferring/acquiring control → `ma.transferencia_controle`;
  qualifying holding → `ma.participacao_qualificada`; constituir / constituição → `constituicao`;
  incorporação/fusão/cisão → `ma.reorganizacao_societaria`. Stage `intencao_pedido`.
- When none applies it keeps `declaracao_proposito` and goes to the review queue (`declaracao_nao_resolvida`).

### 4.4 Institutions
- Every CNPJ (`00.000.000/0000-00`, check digits valid), CGC in the same format, and raiz (`00.000.000` next to
  "CNPJ" or "CGC") in the ementa or the text window whose raiz exists in `cad_instituicao`.
- Every registry name (current or old, ≥ 3 tokens after legal suffixes, ambiguous names dropped unless exactly one
  institution holds it as current name) found in the ementa or the text window.
- When the ementa names institutions, they are the document's subject and the text's are not added (texts often
  cite related institutions); otherwise the text window's are used. Each mention keeps `how` (`cnpj` | `nome`) and
  `source`.
- Market, rates and monetary-policy documents get no institutions.

### 4.5 Processing
- Incremental: a document is (re)classified when it is new, its content hash changed, or its rules version is
  older than the current one; documents no longer current are removed. Batches of 500 per transaction.
- Raising the rules version re-classifies everything from the stored texts (no network: the texts are read from
  `ft_documentos`).
- Review queue: documents with no tema and no evento (`sem_regra`) and unresolved declarações. A later rules run that
  settles a document removes it from the queue.
- Scheduler: every 5 minutes; waits until the source views exist.

### 4.6 Contract view `ref_eventos`
One row per (document, evento, institution) — institution NULL when none was resolved — with: `fonte`
(`ato_comunicado` | `dou`), `doc_key`, `feed`, `doc_id`, `tipo`, `numero`, `data` (Brasília date of publication),
`evento`, `evento_pai` (`ma` for `ma.*`), `estagio`, `polaridade`, `confianca`, `cnpj_raiz`, `how`, `span`,
`extractor_version`. DOU decisions appear with `fonte = 'dou'`, `doc_key = 'dou:<page_id>:<ordem>'`, mapped:
capital → `aumento_capital` / `reducao_capital` (by the amounts), controle → `ma.transferencia_controle`,
incorporacao/fusao/cisao → `ma.reorganizacao_societaria`, autorizacao → `constituicao`, cancelamento →
`cancelamento_autorizacao`, denominacao → `mudanca_denominacao`, sede → `mudanca_sede`, transformacao and
objeto_social → `transformacao`; stage `aprovado_decretado`. DOU arquivamentos, indeferimentos and "outro" have
no evento code and are left out.

### 4.7 Back office `/bko/refined`
- Rules version, last run, documents classified, labels by evento (count, adverse count), review queue size by
  reason.
- `?evento=<code>`: the latest 20 documents with that label, with span and institutions.
- `?doc=<feed:id>` or `?doc=<Tipo> <número>`: every label, institution and process of one document.

## 5. Data model (`raw_bc_rss.db`, migration namespace `bacen_refined`)
- `ref_state(name, rules_version, last_run_at, docs, labels, queued, last_error)`.
- `ref_documents(doc_key, feed, doc_id, tipo, numero, data, tema, content_hash, rules_version, classified_at)`.
- `ref_labels(doc_key, evento, evento_pai, estagio, polaridade, confianca, source, span, span_start, span_end, extractor_version)`.
- `ref_mentions(doc_key, cnpj_raiz, how, source)`; `ref_processos(doc_key, processo)`.
- `ref_review_queue(doc_key, reason, queued_at)`.
- View `ref_eventos` (§4.6).

## 6. Non-functional
- Full classification of the live corpus in under 2 minutes; an incremental run with nothing new under 2 s.
- Rules live in Go code (`domain/rules.go`) with a version constant; every change that alters output bumps it.

## 7. Decisions
| # | Decision |
|---|---|
| R-D1 | `ref_*` in `raw_bc_rss.db`, not `refined_bc.db`: a separate file would make queries harder (§3). Decided 2026-12-08. |
| R-D2 | Rules only; the review queue is for a later Claude Code batch (idea D4). |
| R-D3 | First slice = events and institutions; people, roles and norm relations later. |
| R-D4 | A voluntary cancellation ("pedido de cancelamento", declarações) stays `neutro`; only cancellations imposed by the BCB are `adverso`. Decided 2026-12-08. |

## 8. Open questions
None.

## 9. Acceptance Tests

```gherkin
Feature: bacen_refined, rule-based events for atos and comunicados

  Background:
    Given bacen_fulltext has stored atos and comunicados and bacen_cadastro the registry

  @R1
  Scenario: Liquidation decreed
    Given Ato do Presidente nº 1.396 "Decreta a liquidação extrajudicial da BMP Sociedade de Crédito Direto S.A."
    When it is classified
    Then it has tema regime_especial and evento liquidacao_extrajudicial, stage aprovado_decretado, polarity adverso
    And the span is "liquidação extrajudicial" from the ementa with confidence 0.9
    And its institution is 34337707 found by name in the ementa

  @R2
  Scenario: Liquidation comunicado with liquidator and asset freeze
    Given Comunicado nº 46.438 "Comunica a decretação da liquidação extrajudicial da BMP Sociedade de Crédito Direto S.A., a nomeação do liquidante extrajudicial e a indisponibilidade dos bens …"
    Then it has eventos liquidacao_extrajudicial, liquidante_interventor and indisponibilidade_bens

  @R3
  Scenario: End of a liquidation is not adverse
    Given an ato "Declara cessada a liquidação extrajudicial da …"
    Then evento liquidacao_extrajudicial has stage encerrado_cessado and polarity neutro

  @R4
  Scenario: Change of control request (M&A)
    Given Comunicado nº 46.335 announcing people interested in assuming control of TMB Sociedade de Crédito Direto S.A.
    Then it has evento ma.transferencia_controle with parent ma, stage consulta_publica (the text opens the objection window)
    And its institution is 65815966
    And a filter on ma returns it

  @R5
  Scenario: Board appointment for objections
    Given a comunicado "Divulga, para fins de recebimento de eventuais objeções, nomes de pessoas eleitas …"
    Then it has evento nomeacao_administrador with stage consulta_publica

  @R6
  Scenario: Declaração de propósito resolved from the text
    Given a declaração de propósito whose text says "DECLARA … sua intenção de exercer cargos de administração no BANCO RODOBENS S.A."
    Then it has evento nomeacao_administrador, stage intencao_pedido, source texto, confidence 0.7
    And it is not in the review queue

  @R7
  Scenario: Unresolved declaração goes to the review queue
    Given a declaração de propósito whose text matches no resolution rule
    Then it keeps evento declaracao_proposito and is queued with reason declaracao_nao_resolvida

  @R8
  Scenario: Market and rates documents
    Given "Divulga a Taxa Básica Financeira (TBF), o Redutor "R" e a Taxa Referencial (TR) …" and "Divulga o resultado de leilões de swap"
    Then the first has tema taxas_referencia and evento divulgacao_taxa, the second tema cambio and evento resultado_leilao
    And neither gets institutions

  @R9
  Scenario: Inquiry and cancellation intent
    Given "Designa servidores para compor a Comissão que procederá a inquérito na Frente Corretora de Câmbio S.A." and "Divulga intenção de cancelar a autorização para funcionamento da Qesh Instituição de Pagamento Ltda."
    Then the first is inquerito (adverso) and the second cancelamento_autorizacao with stage intencao_pedido (adverso)

  @R10
  Scenario: CNPJ and process number from the text
    Given a text with "CNPJ: 65.815.966/0001-22" (valid) and "Processo: 274618"
    Then the institution 65815966 is found by cnpj and the process 274618 is stored

  @R11
  Scenario: Old hyphenated text
    Given an old text "DIVULGA CONDICOES PARA ACOLHIMEN- TO DE PROPOSTAS"
    Then the folded text reads "acolhimento" before the rules run

  @R12
  Scenario: Document with no rule
    Given a comunicado about a new digital certificate
    Then it has no evento and is queued with reason sem_regra

  @R13
  Scenario: Incremental and rules-version runs
    Given every document is classified
    When one comunicado is added
    Then the next run classifies only that one
    When the rules version is raised
    Then the next run re-classifies every document from the stored text, without network

  @R14
  Scenario: Contract view with DOU decisions
    Then ref_eventos has one row per document, evento and institution
    And a DOU capital decision appears with fonte dou and evento aumento_capital, a decrease as reducao_capital

  @R15
  Scenario: Back-office page
    When I open /bko/refined
    Then I see the rules version, the counts by evento and the review queue size
    When I open /bko/refined?doc=Ato do Presidente 1396
    Then I see its labels, spans and institutions

  @R16
  Scenario: Boundaries
    Then bacen_refined reads only ft_documentos, cad_instituicao, cad_nome_historico and dou_eventos and writes only ref_* tables
```

## 10. Plan outline
1. Domain: normalisation, lexicon rules, declaração resolution, CNPJ/process/name finders, classifier.
2. Store: migration, incremental reads, batch writes, `ref_eventos`.
3. Service + scheduler; `/bko/refined`.
4. Wiring, end-to-end test, live measurement on a copy (§11), PR.

## 11. Live results (copy of the live DB, 2026-12-07)

**Run.** All 46,260 atos and comunicados were classified in 17.7 s (rules v1), giving 43,622 evento labels and
2,134 adverse ones. 18,696 documents got at least one institution (20,819 by CNPJ, 24,466 by name), and 34,508
process numbers were stored. `ref_eventos` has 70,147 rows from atos/comunicados and 5,594 from the DOU. An
incremental run with nothing new takes well under a second. `/bko/refined` answers in ~40 ms; the sample list first
took 1.8 s because joining the `cad_instituicao` view per row scans it, so names are now fetched with an `IN`
filter.

| Evento | Docs | Adverse | | Evento | Docs | Adverse |
|---|---|---|---|---|---|---|
| nomeacao_administrador | 16,424 | 0 | | ma.transferencia_controle | 667 | 0 |
| divulgacao_taxa | 10,396 | 0 | | constituicao | 536 | 0 |
| leilao_swap | 4,238 | 0 | | transformacao | 398 | 0 |
| oferta_publica_titulos | 4,169 | 0 | | indisponibilidade_bens | 370 | 201 |
| liquidacao_extrajudicial | 1,236 | 766 | | decisao_copom | 324 | 0 |
| leilao_cambio | 995 | 0 | | declaracao_proposito (unresolved) | 138 | 0 |
| liquidante_interventor | 968 | 0 | | intervencao | 93 | 83 |
| resultado_leilao | 955 | 0 | | retificacao | 76 | 0 |
| inquerito | 853 | 716 | | raet | 58 | 51 |
| cancelamento_autorizacao | 715 | 317 | | others (denominação, reorganização, participação) | 13 | 0 |

Temas: autorizacao 18.1k, taxas_referencia 9.9k, cambio 6.1k, mercado_aberto 5.3k, regime_especial 2.2k, regulacao
1.3k, institucional 1.1k, politica_monetaria 1.1k, supervisao_sancao 0.8k. **Review queue: 535** (397 `sem_regra`,
138 `declaracao_nao_resolvida`).

**Precision check** (random samples read by hand; not a gold set):

| Label | Sample | Correct | Notes |
|---|---|---|---|
| liquidacao_extrajudicial | 10 | 10 | decreed / ceased stages right, including old hyphenated texts |
| inquerito | 10 | 10 | one with no stage |
| cancelamento_autorizacao | 10 | 10 | polarity fixed: declarações and requests to cancel are voluntary (neutro) |
| ma.transferencia_controle | 10 | 10 | declarações get `consulta_publica` (their text opens the objection window) |
| constituicao | 10 | 10 | |
| indisponibilidade_bens | 10 | 10 | court orders lifting a freeze are `encerrado_cessado` / neutro |
| liquidante_interventor | 8 | 8 | rule window widened to catch "dispensar o Sr. … das funções de liquidante" |
| intervencao, raet | 8 + 8 | 16 | |
| transformacao | 8 | 8 | cooperatives "em transformação", no stage |
| ma.participacao_qualificada | 8 | 0 → fixed | matched the template field "detentores de participação qualificada"; the rule now needs a verb (2 left) |
| ma.reorganizacao_societaria | 8 | 1 → fixed | procedural texts deep in the window; rules on the text now read only its first 600 characters (5 left) |
| mudanca_denominacao | 16 | 6 → fixed | BCB's own departments renamed; excluded (6 left) |
| institutions by name | 10 | 9 | one generic registry name ("Cooperativa de Crédito, Poupança e Serviços Financeiros") |

Known gaps: `sem_regra` is mostly old comunicados whose text starts with a header ("COMUNICADO N. 004796 --") and
court-order transmittals; 138 declarações name no resolvable intent. Both wait for the Claude Code batch (D4).
Recall was not measured (no gold set yet).
