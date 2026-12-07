-- bacen_dou tables (spec docs/specs/bacen_dou.md §5). Pages are append-only:
-- new bytes deprecate the current version; decisions belong to a page version.

CREATE TABLE dou_settings(
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE dou_runs(
  id          TEXT PRIMARY KEY,
  kind        TEXT NOT NULL CHECK (kind IN ('backfill','daily','reparse')),
  started_at  TEXT NOT NULL,
  finished_at TEXT,
  status      TEXT NOT NULL CHECK (status IN ('running','ok','partial','error')),
  summary     TEXT
);
CREATE INDEX ix_dou_runs_started ON dou_runs(started_at DESC);

CREATE TABLE dou_months(
  month           TEXT PRIMARY KEY,                 -- yyyy-mm
  status          TEXT NOT NULL CHECK (status IN ('pending','partial','done')),
  candidates      INTEGER NOT NULL DEFAULT 0,
  fetched         INTEGER NOT NULL DEFAULT 0,
  attempts        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at TEXT,
  last_error      TEXT,
  searched_at     TEXT
);

-- Pages found by the searches (or needed as a continuation) that must be fetched.
CREATE TABLE dou_candidates(
  data             TEXT NOT NULL,                   -- yyyy-mm-dd
  jornal           TEXT NOT NULL,
  pagina           INTEGER NOT NULL,
  month            TEXT NOT NULL,
  status           TEXT NOT NULL CHECK (status IN ('pending','done','error')),
  attempts         INTEGER NOT NULL DEFAULT 0,
  next_attempt_at  TEXT,
  last_error       TEXT,
  last_http_status INTEGER,
  found_at         TEXT NOT NULL,
  PRIMARY KEY (data, jornal, pagina)
);
CREATE INDEX ix_dou_candidates_due ON dou_candidates(status, month, data, pagina);

CREATE TABLE dou_pages(
  page_id        INTEGER PRIMARY KEY,
  data           TEXT NOT NULL,
  jornal         TEXT NOT NULL,
  pagina         INTEGER NOT NULL,
  sha256         TEXT NOT NULL,
  edicao         TEXT,
  pdf            BLOB NOT NULL,
  text           TEXT NOT NULL,
  relevant       INTEGER NOT NULL,
  cut            INTEGER NOT NULL DEFAULT 0,
  parser_version INTEGER NOT NULL,
  fetched_at     TEXT NOT NULL,
  run_id         TEXT,
  version_status TEXT NOT NULL DEFAULT 'current' CHECK (version_status IN ('current','deprecated')),
  deprecated_at  TEXT,
  UNIQUE (data, jornal, pagina, sha256)
);
CREATE UNIQUE INDEX ux_dou_pages_current ON dou_pages(data, jornal, pagina) WHERE version_status = 'current';
CREATE INDEX ix_dou_pages_reparse ON dou_pages(version_status, relevant, parser_version);

CREATE TABLE dou_decisoes(
  page_id      INTEGER NOT NULL REFERENCES dou_pages(page_id),
  ordem        INTEGER NOT NULL,
  processo     TEXT,
  instituicao  TEXT,
  cnpj_raiz    TEXT,
  orgao        TEXT,
  decisao      TEXT,
  data_decisao TEXT,
  texto        TEXT NOT NULL,
  flags        TEXT,
  PRIMARY KEY (page_id, ordem)
);
CREATE INDEX ix_dou_decisoes_cnpj ON dou_decisoes(cnpj_raiz);

CREATE TABLE dou_decisao_tipos(
  page_id      INTEGER NOT NULL,
  ordem        INTEGER NOT NULL,
  n            INTEGER NOT NULL,
  tipo         TEXT NOT NULL,
  assunto      TEXT NOT NULL,
  capital_de   INTEGER,
  capital_para INTEGER,
  PRIMARY KEY (page_id, ordem, n)
);

-- Decisions of current page versions.
CREATE VIEW dou_decisoes_current AS
SELECT d.page_id, d.ordem, d.processo, d.instituicao, d.cnpj_raiz, d.orgao, d.decisao, d.data_decisao, d.texto, d.flags,
       p.data AS data_publicacao, p.edicao, p.jornal, p.pagina
FROM dou_decisoes d JOIN dou_pages p ON p.page_id = d.page_id AND p.version_status = 'current';

-- One row per decision and type: the contract read by bacen_app and bacen_refined (D15).
CREATE VIEW dou_eventos AS
SELECT d.cnpj_raiz, t.tipo, d.data_decisao, p.data AS data_publicacao,
       t.capital_de / 100.0 AS capital_de, t.capital_para / 100.0 AS capital_para,
       d.processo, d.instituicao, d.orgao, t.assunto, p.edicao, p.jornal, p.pagina, d.flags,
       'https://pesquisa.in.gov.br/imprensa/jsp/visualiza/index.jsp?jornal=' || p.jornal || '&pagina=' || p.pagina ||
         '&data=' || strftime('%d/%m/%Y', p.data) AS link
FROM dou_decisao_tipos t
JOIN dou_decisoes d ON d.page_id = t.page_id AND d.ordem = t.ordem
JOIN dou_pages p ON p.page_id = t.page_id AND p.version_status = 'current';
