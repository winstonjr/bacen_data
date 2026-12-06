-- Read-only conveniences for bacen_refined and bacen_search (spec §5.4).

-- Rows of the current file of each (source, period).
CREATE VIEW cad_unicad_sedes_current AS
SELECT s.* FROM cad_unicad_sedes s
JOIN cad_unicad_files f ON f.source = s.source AND f.period = s.period AND f.sha256 = s.file_sha256
WHERE f.version_status = 'current';

CREATE VIEW cad_unicad_conglomerados_current AS
SELECT c.* FROM cad_unicad_conglomerados c
JOIN cad_unicad_files f ON f.source = 'unicad_conglomerados' AND f.period = c.period AND f.sha256 = c.file_sha256
WHERE f.version_status = 'current';

-- Current IF.data rows still present in the latest response of their quarter.
CREATE VIEW cad_ifdata_current AS
SELECT * FROM cad_ifdata_cadastro WHERE version_status = 'current' AND removed_at IS NULL;

-- One row per CNPJ raiz. Name and segment come from the latest Unicad month
-- when the institution appears there, otherwise from the latest IF.data
-- quarter. em_funcionamento: present in the latest done month of its folder.
-- Written as a key set plus indexed correlated lookups (no window functions)
-- so that "WHERE cnpj_raiz = ?" reaches the indexes: ~1 ms per lookup and
-- well under a second for a full scan over the whole history (plan §6).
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
       i.period AS ifdata_ultimo_periodo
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

-- Every distinct (trimmed, upper-case) name a CNPJ raiz was listed under, per
-- source. Grouped per branch so a filter on cnpj_raiz is pushed into each one.
CREATE VIEW cad_nome_historico AS
SELECT s.cnpj_raiz, UPPER(TRIM(s.nome)) AS nome, 'unicad' AS fonte, MIN(s.period) AS primeiro_periodo, MAX(s.period) AS ultimo_periodo
FROM cad_unicad_sedes s
JOIN cad_unicad_files f ON f.source = s.source AND f.period = s.period AND f.sha256 = s.file_sha256 AND f.version_status = 'current'
WHERE s.cnpj_raiz IS NOT NULL AND s.nome IS NOT NULL
GROUP BY s.cnpj_raiz, UPPER(TRIM(s.nome))
UNION ALL
SELECT c.cnpj_raiz, UPPER(TRIM(c.participante)), 'unicad_conglomerados', MIN(c.period), MAX(c.period)
FROM cad_unicad_conglomerados c
JOIN cad_unicad_files f ON f.source = 'unicad_conglomerados' AND f.period = c.period AND f.sha256 = c.file_sha256 AND f.version_status = 'current'
WHERE c.cnpj_raiz IS NOT NULL AND c.participante IS NOT NULL
GROUP BY c.cnpj_raiz, UPPER(TRIM(c.participante))
UNION ALL
SELECT cnpj_raiz, UPPER(TRIM(nome)), 'ifdata', MIN(period), MAX(period)
FROM cad_ifdata_cadastro
WHERE version_status = 'current' AND removed_at IS NULL AND nome IS NOT NULL
GROUP BY cnpj_raiz, UPPER(TRIM(nome));
