-- Crédito do Trabalhador source (spec cadastro_credito_trabalhador §5).
-- The source row itself is inserted by SeedMissingSources at bootstrap, so an
-- empty database still gets all nine sources.

-- cad_sources: allow kind 'html_snapshot' (SQLite cannot alter a CHECK).
CREATE TABLE cad_sources_new(
  source TEXT PRIMARY KEY,
  kind   TEXT NOT NULL CHECK (kind IN ('olinda_quarter','unicad_file','olinda_snapshot','html_snapshot')),
  pasta  TEXT,
  active INTEGER NOT NULL DEFAULT 1
);
INSERT INTO cad_sources_new(source, kind, pasta, active) SELECT source, kind, pasta, active FROM cad_sources;
DROP TABLE cad_sources;
ALTER TABLE cad_sources_new RENAME TO cad_sources;

-- One row per distinct page (live or Wayback capture), kept for re-parsing.
CREATE TABLE cad_html_pages(
  source         TEXT NOT NULL,
  sha256         TEXT NOT NULL,
  origin         TEXT NOT NULL CHECK (origin IN ('live','wayback')),
  url            TEXT NOT NULL,
  captured_at    TEXT NOT NULL,
  page_updated   TEXT,
  layout         TEXT,
  parser_version INTEGER NOT NULL,
  parse_error    TEXT,
  html           BLOB NOT NULL,
  run_id         TEXT,
  PRIMARY KEY (source, sha256)
);

-- Append-only presence changes per CNPJ raiz (spec §4.5).
CREATE TABLE cad_presence_log(
  id               INTEGER PRIMARY KEY,
  source           TEXT NOT NULL,
  cnpj_raiz        TEXT NOT NULL,
  change           TEXT NOT NULL CHECK (change IN ('appeared','disappeared','reappeared','date_changed')),
  observed_at      TEXT NOT NULL,
  prev_observed_at TEXT,
  origin           TEXT NOT NULL CHECK (origin IN ('live','wayback')),
  page_sha256      TEXT NOT NULL,
  detail_json      TEXT,
  run_id           TEXT
);
CREATE INDEX ix_cad_presence_root ON cad_presence_log(cnpj_raiz, observed_at);
CREATE INDEX ix_cad_presence_source ON cad_presence_log(source, cnpj_raiz);

-- Institutions enabled today, one row per CNPJ.
CREATE VIEW cad_credito_trabalhador_current AS
SELECT json_extract(raw_json, '$.cnpj') AS cnpj,
       cnpj_raiz,
       json_extract(raw_json, '$.nome') AS nome,
       json_extract(raw_json, '$.data_habilitacao') AS data_habilitacao,
       json_extract(raw_json, '$.canal') AS canal,
       json_extract(raw_json, '$.site') AS site,
       json_extract(raw_json, '$.flags') AS flags,
       first_seen_at, last_seen_at
FROM cad_snapshot_rows
WHERE source = 'mte_credito_trabalhador' AND version_status = 'current' AND removed_at IS NULL
  AND json_extract(raw_json, '$.layout') = 'v2';

-- Structured events per CNPJ raiz, read by bacen_refined with confidence 1.
CREATE VIEW cad_eventos AS
SELECT l.id, l.cnpj_raiz, l.source AS fonte,
       CASE l.change
         WHEN 'appeared'     THEN 'credito_trabalhador.habilitacao'
         WHEN 'disappeared'  THEN 'credito_trabalhador.descredenciamento'
         WHEN 'reappeared'   THEN 'credito_trabalhador.rehabilitacao'
         WHEN 'date_changed' THEN 'credito_trabalhador.data_alterada'
       END AS evento,
       CASE l.change
         WHEN 'appeared' THEN COALESCE(json_extract(l.detail_json, '$.data_habilitacao'),
           (SELECT MIN(json_extract(r.raw_json, '$.data_habilitacao')) FROM cad_snapshot_rows r
             WHERE r.source = l.source AND r.cnpj_raiz = l.cnpj_raiz))
         WHEN 'disappeared' THEN NULL
         WHEN 'reappeared' THEN COALESCE(json_extract(l.detail_json, '$.new'), substr(l.observed_at, 1, 10))
         WHEN 'date_changed' THEN json_extract(l.detail_json, '$.new')
       END AS event_date,
       CASE
         WHEN l.change = 'disappeared' THEN 'observado'
         WHEN l.change = 'reappeared' AND json_extract(l.detail_json, '$.new') IS NULL THEN 'observado'
         ELSE 'habilitacao'
       END AS date_kind,
       CASE WHEN l.change IN ('disappeared','reappeared') THEN substr(l.prev_observed_at, 1, 10) END AS date_from,
       CASE WHEN l.change IN ('disappeared','reappeared') THEN substr(l.observed_at, 1, 10) END AS date_to,
       l.observed_at, l.origin, l.detail_json
FROM cad_presence_log l;

-- cad_instituicao gains the Crédito do Trabalhador columns.
DROP VIEW cad_instituicao;
CREATE VIEW cad_instituicao AS
SELECT k.cnpj_raiz,
       COALESCE(u.nome, i.nome) AS nome,
       COALESCE(u.segmento,
                CASE u.source WHEN 'unicad_cooperativas' THEN 'Cooperativa de Crédito'
                              WHEN 'unicad_consorcios' THEN 'Administradora de Consórcio' END,
                i.segmento) AS segmento,
       CASE WHEN u.cnpj_raiz IS NOT NULL THEN 'unicad' ELSE 'ifdata' END AS fonte_nome,
       u.source AS unicad_source,
       CASE WHEN u.period = (SELECT MAX(st.period) FROM cad_state st WHERE st.source = u.source AND st.status = 'done')
            THEN 1 ELSE 0 END AS em_funcionamento,
       i.situacao AS situacao_ifdata, i.sr, i.tc,
       (SELECT MIN(s.period) FROM cad_unicad_sedes s
          JOIN cad_unicad_files f ON f.source = s.source AND f.period = s.period AND f.sha256 = s.file_sha256 AND f.version_status = 'current'
         WHERE s.cnpj_raiz = k.cnpj_raiz) AS unicad_primeiro_periodo,
       u.period AS unicad_ultimo_periodo,
       (SELECT MIN(c.period) FROM cad_ifdata_cadastro c
         WHERE c.cnpj_raiz = k.cnpj_raiz AND c.version_status = 'current' AND c.removed_at IS NULL) AS ifdata_primeiro_periodo,
       i.period AS ifdata_ultimo_periodo,
       EXISTS (SELECT 1 FROM cad_snapshot_rows ct
                WHERE ct.cnpj_raiz = k.cnpj_raiz AND ct.source = 'mte_credito_trabalhador'
                  AND ct.version_status = 'current' AND ct.removed_at IS NULL) AS credito_trabalhador,
       (SELECT MIN(json_extract(ct.raw_json, '$.data_habilitacao')) FROM cad_snapshot_rows ct
         WHERE ct.cnpj_raiz = k.cnpj_raiz AND ct.source = 'mte_credito_trabalhador'
           AND ct.version_status = 'current' AND ct.removed_at IS NULL) AS credito_trabalhador_desde
FROM (SELECT cnpj_raiz FROM cad_unicad_sedes WHERE cnpj_raiz IS NOT NULL
      UNION
      SELECT cnpj_raiz FROM cad_ifdata_cadastro) k
LEFT JOIN cad_unicad_sedes u ON u.rowid = (
  SELECT s.rowid FROM cad_unicad_sedes s
    JOIN cad_unicad_files f ON f.source = s.source AND f.period = s.period AND f.sha256 = s.file_sha256 AND f.version_status = 'current'
   WHERE s.cnpj_raiz = k.cnpj_raiz AND (s.flags IS NULL OR s.flags NOT LIKE '%cnpj_invalid%')
   ORDER BY s.period DESC, s.source LIMIT 1)
LEFT JOIN cad_ifdata_cadastro i ON i.rowid = (
  SELECT c.rowid FROM cad_ifdata_cadastro c
   WHERE c.cnpj_raiz = k.cnpj_raiz AND c.version_status = 'current' AND c.removed_at IS NULL
   ORDER BY c.period DESC LIMIT 1)
WHERE u.cnpj_raiz IS NOT NULL OR i.cnpj_raiz IS NOT NULL;
