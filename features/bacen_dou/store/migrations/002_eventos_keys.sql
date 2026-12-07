-- dou_eventos gains the decision key (page_id, ordem), so a reader can group
-- the rows of one decision (bacen_app spec §3, A26).
DROP VIEW dou_eventos;
CREATE VIEW dou_eventos AS
SELECT d.page_id, d.ordem, d.cnpj_raiz, t.tipo, d.data_decisao, p.data AS data_publicacao,
       t.capital_de / 100.0 AS capital_de, t.capital_para / 100.0 AS capital_para,
       d.processo, d.instituicao, d.orgao, t.assunto, p.edicao, p.jornal, p.pagina, d.flags,
       'https://pesquisa.in.gov.br/imprensa/jsp/visualiza/index.jsp?jornal=' || p.jornal || '&pagina=' || p.pagina ||
         '&data=' || strftime('%d/%m/%Y', p.data) AS link
FROM dou_decisao_tipos t
JOIN dou_decisoes d ON d.page_id = t.page_id AND d.ordem = t.ordem
JOIN dou_pages p ON p.page_id = t.page_id AND p.version_status = 'current';
