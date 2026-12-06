-- bacen_cadastro tables (spec §5). Append-only: versions are deprecated, never
-- deleted; "one current" is enforced by partial unique indexes.

CREATE TABLE cad_sources(
  source TEXT PRIMARY KEY,
  kind   TEXT NOT NULL CHECK (kind IN ('olinda_quarter','unicad_file','olinda_snapshot')),
  pasta  TEXT,
  active INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE cad_settings(
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE cad_state(
  source           TEXT NOT NULL,
  period           TEXT NOT NULL,
  status           TEXT NOT NULL CHECK (status IN ('done','empty','parse_error','error')),
  published_at     TEXT,
  size             INTEGER,
  content_hash     TEXT,
  rows             INTEGER,
  parser_version   INTEGER,
  attempts         INTEGER NOT NULL DEFAULT 0,
  next_attempt_at  TEXT,
  last_error       TEXT,
  last_http_status INTEGER,
  fetched_at       TEXT,
  PRIMARY KEY (source, period)
);
CREATE INDEX ix_cad_state_status ON cad_state(source, status);

CREATE TABLE cad_runs(
  id            TEXT PRIMARY KEY,
  kind          TEXT NOT NULL CHECK (kind IN ('check','batch')),
  started_at    TEXT NOT NULL,
  finished_at   TEXT,
  status        TEXT NOT NULL CHECK (status IN ('running','ok','partial','error')),
  items_seen    INTEGER,
  items_changed INTEGER,
  rows_inserted INTEGER,
  summary       TEXT
);
CREATE INDEX ix_cad_runs_started ON cad_runs(started_at DESC);

-- Unicad -----------------------------------------------------------------------

CREATE TABLE cad_unicad_files(
  source         TEXT NOT NULL,
  period         TEXT NOT NULL,
  file_name      TEXT NOT NULL,
  url            TEXT NOT NULL,
  published_at   TEXT,
  size           INTEGER,
  inner_name     TEXT,
  sha256         TEXT NOT NULL,
  bytes          BLOB NOT NULL,
  run_id         TEXT NOT NULL,
  fetched_at     TEXT NOT NULL,
  version_status TEXT NOT NULL DEFAULT 'current' CHECK (version_status IN ('current','deprecated')),
  deprecated_at  TEXT,
  PRIMARY KEY (source, period, sha256)
);
CREATE UNIQUE INDEX ux_cad_unicad_files_current ON cad_unicad_files(source, period) WHERE version_status = 'current';
-- Covering index for the row → current-file joins: they never read the rows that hold the ZIP bytes.
CREATE INDEX ix_cad_unicad_files_status ON cad_unicad_files(source, period, sha256, version_status);

CREATE TABLE cad_unicad_sedes(
  source              TEXT NOT NULL,
  period              TEXT NOT NULL,
  file_sha256         TEXT NOT NULL,
  sheet               TEXT NOT NULL,
  row_no              INTEGER NOT NULL,
  posicao             TEXT,
  cnpj_raiz           TEXT,
  nome                TEXT,
  segmento            TEXT,
  endereco            TEXT,
  complemento         TEXT,
  bairro              TEXT,
  cep                 TEXT,
  municipio           TEXT,
  uf                  TEXT,
  ddd                 TEXT,
  telefone            TEXT,
  email               TEXT,
  site                TEXT,
  municipio_ibge      TEXT,
  carteira_comercial  TEXT,
  cod_compensacao     TEXT,
  tipo_cooperativa    TEXT,
  classe              TEXT,
  criterio_associacao TEXT,
  categoria_coop      TEXT,
  filiacao            TEXT,
  flags               TEXT, -- comma-separated: cnpj_invalid, no_cnpj
  extra_json          TEXT, -- unknown columns, by header text
  PRIMARY KEY (source, period, file_sha256, sheet, row_no)
);
CREATE INDEX ix_cad_unicad_sedes_cnpj ON cad_unicad_sedes(cnpj_raiz, period);

CREATE TABLE cad_unicad_conglomerados(
  period            TEXT NOT NULL,
  file_sha256       TEXT NOT NULL,
  sheet             TEXT NOT NULL,
  row_no            INTEGER NOT NULL,
  posicao           TEXT,
  tipo_conglomerado TEXT NOT NULL CHECK (tipo_conglomerado IN ('financeiro','prudencial')),
  conglomerado      TEXT,
  classe            TEXT,
  cnpj_raiz         TEXT, -- NULL for foreign participants (flag no_cnpj)
  participante      TEXT,
  tipo_participacao TEXT,
  data_inicio       TEXT,
  uf                TEXT,
  flags             TEXT,
  extra_json        TEXT,
  PRIMARY KEY (period, file_sha256, sheet, row_no)
);
CREATE INDEX ix_cad_unicad_conglomerados_cnpj ON cad_unicad_conglomerados(cnpj_raiz, period);

-- IF.data and snapshots ----------------------------------------------------------

CREATE TABLE cad_ifdata_cadastro(
  period                      TEXT NOT NULL,
  cnpj_raiz                   TEXT NOT NULL,
  nome                        TEXT,
  data_inicio_atividade       INTEGER, -- YYYYMM; 180001 = unknown
  tcb                         TEXT,
  td                          TEXT,
  tc                          INTEGER,
  segmento                    TEXT,
  atividade                   TEXT,
  uf                          TEXT,
  municipio                   TEXT,
  sr                          TEXT,
  cod_conglomerado_financeiro TEXT,
  cod_conglomerado_prudencial TEXT,
  cnpj_lider                  TEXT,
  situacao                    TEXT,
  raw_json                    TEXT NOT NULL,
  content_hash                TEXT NOT NULL,
  run_id                      TEXT NOT NULL,
  fetched_at                  TEXT NOT NULL,
  version_status              TEXT NOT NULL DEFAULT 'current' CHECK (version_status IN ('current','deprecated')),
  deprecated_at               TEXT,
  removed_at                  TEXT,
  PRIMARY KEY (period, cnpj_raiz, content_hash)
);
CREATE UNIQUE INDEX ux_cad_ifdata_current ON cad_ifdata_cadastro(period, cnpj_raiz) WHERE version_status = 'current';
CREATE INDEX ix_cad_ifdata_cnpj ON cad_ifdata_cadastro(cnpj_raiz, period);

CREATE TABLE cad_snapshot_rows(
  source         TEXT NOT NULL,
  row_key        TEXT NOT NULL,
  content_hash   TEXT NOT NULL,
  raw_json       TEXT NOT NULL,
  cnpj_raiz      TEXT,
  first_seen_at  TEXT NOT NULL,
  last_seen_at   TEXT NOT NULL,
  removed_at     TEXT,
  version_status TEXT NOT NULL DEFAULT 'current' CHECK (version_status IN ('current','deprecated')),
  deprecated_at  TEXT,
  PRIMARY KEY (source, row_key, content_hash)
);
CREATE UNIQUE INDEX ux_cad_snapshot_current ON cad_snapshot_rows(source, row_key) WHERE version_status = 'current';
CREATE INDEX ix_cad_snapshot_cnpj ON cad_snapshot_rows(cnpj_raiz);
