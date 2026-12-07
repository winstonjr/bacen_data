-- Read-only contract for bacen_app (spec bacen_app §3).

-- BaaS provider → client links of the latest olinda_baas snapshot: current
-- rows still present in the latest response. Dates as ISO yyyy-mm-dd;
-- data_fim is NULL while the link is "AINDA VIGENTE".
CREATE VIEW cad_baas_current AS
SELECT r.cnpj_raiz AS provedor_cnpj_raiz,
       json_extract(r.raw_json, '$.InstituicaoFinanceira') AS provedor_nome,
       json_extract(r.raw_json, '$.CnpjTomadorDeServicos') AS cliente_cnpj_raiz,
       json_extract(r.raw_json, '$.TomadorDeServicos') AS cliente_nome,
       CASE WHEN json_extract(r.raw_json, '$.DataInicioVinculo') GLOB '[0-9][0-9]/[0-9][0-9]/[0-9][0-9][0-9][0-9]'
            THEN substr(json_extract(r.raw_json, '$.DataInicioVinculo'), 7, 4) || '-' ||
                 substr(json_extract(r.raw_json, '$.DataInicioVinculo'), 4, 2) || '-' ||
                 substr(json_extract(r.raw_json, '$.DataInicioVinculo'), 1, 2) END AS data_inicio,
       CASE WHEN json_extract(r.raw_json, '$.DataFimVinculo') GLOB '[0-9][0-9]/[0-9][0-9]/[0-9][0-9][0-9][0-9]'
            THEN substr(json_extract(r.raw_json, '$.DataFimVinculo'), 7, 4) || '-' ||
                 substr(json_extract(r.raw_json, '$.DataFimVinculo'), 4, 2) || '-' ||
                 substr(json_extract(r.raw_json, '$.DataFimVinculo'), 1, 2) END AS data_fim,
       r.first_seen_at, r.last_seen_at
FROM cad_snapshot_rows r
WHERE r.source = 'olinda_baas' AND r.version_status = 'current' AND r.removed_at IS NULL;
