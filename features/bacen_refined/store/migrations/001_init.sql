-- bacen_refined, first slice: rule-based events for atos and comunicados
-- (spec docs/specs/bacen_refined.md §5). Only ref_* objects.

CREATE TABLE ref_state (
    name          TEXT PRIMARY KEY,         -- 'atosecomunicados'
    rules_version INTEGER NOT NULL,
    last_run_at   TEXT,
    docs          INTEGER NOT NULL DEFAULT 0,
    labels        INTEGER NOT NULL DEFAULT 0,
    queued        INTEGER NOT NULL DEFAULT 0,
    last_error    TEXT
);

CREATE TABLE ref_documents (
    doc_key       TEXT PRIMARY KEY,         -- "<feed>:<id>"
    feed          TEXT NOT NULL,
    doc_id        TEXT NOT NULL,
    tipo          TEXT,
    numero        TEXT,
    data          TEXT NOT NULL,            -- YYYY-MM-DD, Brasília
    tema          TEXT,
    content_hash  TEXT NOT NULL,
    rules_version INTEGER NOT NULL,
    classified_at TEXT NOT NULL
);
CREATE INDEX ref_documents_data ON ref_documents (data DESC);
CREATE INDEX ref_documents_tipo ON ref_documents (tipo, numero);

CREATE TABLE ref_labels (
    doc_key           TEXT NOT NULL,
    evento            TEXT NOT NULL,
    evento_pai        TEXT,
    estagio           TEXT,
    polaridade        TEXT NOT NULL,
    confianca         REAL NOT NULL,
    source            TEXT NOT NULL,        -- ementa | texto
    span              TEXT,
    span_start        INTEGER,
    span_end          INTEGER,
    extractor_version TEXT NOT NULL,
    PRIMARY KEY (doc_key, evento)
) WITHOUT ROWID;
CREATE INDEX ref_labels_evento ON ref_labels (evento, doc_key);

CREATE TABLE ref_mentions (
    doc_key   TEXT NOT NULL,
    cnpj_raiz TEXT NOT NULL,
    how       TEXT NOT NULL,                -- cnpj | nome
    source    TEXT NOT NULL,                -- ementa | texto
    PRIMARY KEY (doc_key, cnpj_raiz)
) WITHOUT ROWID;
CREATE INDEX ref_mentions_raiz ON ref_mentions (cnpj_raiz, doc_key);

CREATE TABLE ref_processos (
    doc_key  TEXT NOT NULL,
    processo TEXT NOT NULL,
    PRIMARY KEY (doc_key, processo)
) WITHOUT ROWID;

CREATE TABLE ref_review_queue (
    doc_key   TEXT PRIMARY KEY,
    reason    TEXT NOT NULL,                -- sem_regra | declaracao_nao_resolvida
    queued_at TEXT NOT NULL
);
CREATE INDEX ref_review_queue_reason ON ref_review_queue (reason);

-- Contract view (spec §4.6): one row per document × evento × institution, plus
-- the DOU decisions of bacen_dou mapped to the same codes.
CREATE VIEW ref_eventos AS
SELECT 'ato_comunicado' AS fonte, d.doc_key, d.feed, d.doc_id, d.tipo, d.numero, d.data,
       l.evento, l.evento_pai, l.estagio, l.polaridade, l.confianca, m.cnpj_raiz, m.how, l.span,
       l.extractor_version
FROM ref_labels l
JOIN ref_documents d ON d.doc_key = l.doc_key
LEFT JOIN ref_mentions m ON m.doc_key = l.doc_key
UNION ALL
SELECT 'dou', 'dou:' || e.page_id || ':' || e.ordem, 'dou', e.page_id || ':' || e.ordem, 'Decisão DOU', e.processo,
       e.data_publicacao,
       CASE e.tipo
         WHEN 'capital' THEN CASE WHEN e.capital_para < e.capital_de THEN 'reducao_capital' ELSE 'aumento_capital' END
         WHEN 'controle' THEN 'ma.transferencia_controle'
         WHEN 'incorporacao' THEN 'ma.reorganizacao_societaria'
         WHEN 'fusao' THEN 'ma.reorganizacao_societaria'
         WHEN 'cisao' THEN 'ma.reorganizacao_societaria'
         WHEN 'autorizacao' THEN 'constituicao'
         WHEN 'cancelamento' THEN 'cancelamento_autorizacao'
         WHEN 'denominacao' THEN 'mudanca_denominacao'
         WHEN 'sede' THEN 'mudanca_sede'
         WHEN 'transformacao' THEN 'transformacao'
         WHEN 'objeto_social' THEN 'transformacao'
       END,
       CASE WHEN e.tipo IN ('controle', 'incorporacao', 'fusao', 'cisao') THEN 'ma' END,
       'aprovado_decretado',
       CASE
         WHEN e.tipo = 'capital' AND NOT (e.capital_para < e.capital_de) THEN 'expansao'
         WHEN e.tipo = 'autorizacao' THEN 'expansao'
         ELSE 'neutro'
       END,
       1.0, e.cnpj_raiz, 'cnpj', e.assunto, 'dou'
FROM dou_eventos e
WHERE e.tipo IN ('capital', 'controle', 'incorporacao', 'fusao', 'cisao', 'autorizacao', 'cancelamento',
                 'denominacao', 'sede', 'transformacao', 'objeto_social');
