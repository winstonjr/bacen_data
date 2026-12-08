-- bacen_app: search and mention indexes over the raw features' views, and the
-- custom feeds defined in the back office (spec §6). Only app_* objects.

-- One row per indexed document or RSS item (metadata for lists; the full text
-- lives only in app_search).
CREATE TABLE app_docs (
    doc_key      TEXT PRIMARY KEY,          -- "<feed>:<id>"
    kind         TEXT NOT NULL,             -- domain.Kind*
    feed         TEXT NOT NULL,
    doc_id       TEXT NOT NULL,
    tipo         TEXT,
    numero       TEXT,
    titulo       TEXT,
    ementa       TEXT,                      -- plain text
    published_at TEXT NOT NULL,             -- RFC 3339 UTC
    day          TEXT NOT NULL,             -- YYYY-MM-DD in Brasília
    link         TEXT,
    revogado     INTEGER NOT NULL DEFAULT 0,
    cancelado    INTEGER NOT NULL DEFAULT 0,
    has_pdf      INTEGER NOT NULL DEFAULT 0,
    pdf_url      TEXT,
    content_hash TEXT NOT NULL,
    indexed_at   TEXT NOT NULL
);
CREATE INDEX app_docs_kind_date ON app_docs (kind, published_at DESC);
CREATE INDEX app_docs_date ON app_docs (published_at DESC);
CREATE INDEX app_docs_tipo_numero ON app_docs (tipo, numero);

CREATE VIRTUAL TABLE app_search USING fts5(
    doc_key UNINDEXED, titulo, ementa, texto,
    tokenize = 'unicode61 remove_diacritics 2'
);

CREATE TABLE app_mentions (
    doc_key   TEXT NOT NULL,
    cnpj_raiz TEXT NOT NULL,
    how       TEXT NOT NULL,                -- cnpj | nome
    PRIMARY KEY (doc_key, cnpj_raiz)
) WITHOUT ROWID;
CREATE INDEX app_mentions_raiz ON app_mentions (cnpj_raiz, doc_key);

CREATE TABLE app_index_state (
    name        TEXT PRIMARY KEY,           -- 'documents'
    version     INTEGER NOT NULL,
    last_run_at TEXT,
    docs        INTEGER NOT NULL DEFAULT 0,
    mentions    INTEGER NOT NULL DEFAULT 0,
    names       INTEGER NOT NULL DEFAULT 0,
    last_error  TEXT
);

-- Custom feeds: append-only versions, one current per slug.
CREATE TABLE app_custom_feeds (
    feed_id        INTEGER PRIMARY KEY,
    slug           TEXT NOT NULL,
    version        INTEGER NOT NULL,
    name           TEXT NOT NULL,
    description    TEXT NOT NULL DEFAULT '',
    position       INTEGER NOT NULL DEFAULT 0,
    status         TEXT NOT NULL CHECK (status IN ('rascunho', 'publicado', 'oculto')),
    version_status TEXT NOT NULL DEFAULT 'current' CHECK (version_status IN ('current', 'deprecated')),
    created_at     TEXT NOT NULL,
    deprecated_at  TEXT,
    UNIQUE (slug, version)
);
CREATE UNIQUE INDEX app_custom_feeds_current ON app_custom_feeds (slug) WHERE version_status = 'current';

-- grupo: instituicao (valor = raiz, opcao = 'conglomerado' or ''), atributo
-- (valor = ct | baas | segmento | porte, opcao = the segment or size),
-- inclui (valor = mencoes | cadastro | dou), dou_tipo (valor = tipo),
-- palavra (valor = keyword).
CREATE TABLE app_custom_feed_rules (
    feed_id INTEGER NOT NULL REFERENCES app_custom_feeds (feed_id),
    grupo   TEXT NOT NULL,
    valor   TEXT NOT NULL,
    opcao   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX app_custom_feed_rules_feed ON app_custom_feed_rules (feed_id);
