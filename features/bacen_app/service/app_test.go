package service_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
	"bacen/features/bacen_app/service"
	"bacen/features/bacen_app/store"
	"bacen/features/shared/sqlite"
)

// The raw features' views, stood in by tables with the same columns (the
// slice must not import the other slices; their own tests cover the views).
const rawViews = `
CREATE TABLE cad_instituicao (cnpj_raiz TEXT, nome TEXT, segmento TEXT, fonte_nome TEXT, unicad_source TEXT,
  em_funcionamento INTEGER, situacao_ifdata TEXT, sr TEXT, tc TEXT, unicad_primeiro_periodo TEXT,
  unicad_ultimo_periodo TEXT, ifdata_primeiro_periodo TEXT, ifdata_ultimo_periodo TEXT, credito_trabalhador INTEGER,
  credito_trabalhador_desde TEXT);
CREATE TABLE cad_nome_historico (cnpj_raiz TEXT, nome TEXT, fonte TEXT, primeiro_periodo TEXT, ultimo_periodo TEXT);
CREATE TABLE cad_credito_trabalhador_current (cnpj TEXT, cnpj_raiz TEXT, nome TEXT, data_habilitacao TEXT, last_seen_at TEXT);
CREATE TABLE cad_eventos (id INTEGER PRIMARY KEY, cnpj_raiz TEXT, fonte TEXT, evento TEXT, event_date TEXT, detail_json TEXT);
CREATE TABLE cad_baas_current (provedor_cnpj_raiz TEXT, provedor_nome TEXT, cliente_cnpj_raiz TEXT, cliente_nome TEXT,
  data_inicio TEXT, data_fim TEXT);
CREATE TABLE cad_unicad_conglomerados_current (period TEXT, cnpj_raiz TEXT, conglomerado TEXT, tipo_conglomerado TEXT);
CREATE TABLE cad_unicad_sedes_current (period TEXT, cnpj_raiz TEXT, municipio TEXT, uf TEXT);
CREATE TABLE cad_ifdata_current (period TEXT, cnpj_raiz TEXT, municipio TEXT, uf TEXT);
CREATE TABLE ft_documentos (feed TEXT, id TEXT, tipo TEXT, numero TEXT, titulo TEXT, data TEXT, assunto TEXT,
  texto TEXT, link TEXT, revogado INTEGER, cancelado INTEGER, has_pdf INTEGER, pdf_url TEXT, content_hash TEXT);
CREATE TABLE rss_publicacoes (feed TEXT, item_key TEXT, content_hash TEXT, title TEXT, link TEXT, published_at TEXT);
CREATE TABLE ref_eventos (fonte TEXT, doc_key TEXT, feed TEXT, doc_id TEXT, tipo TEXT, numero TEXT, data TEXT,
  evento TEXT, evento_pai TEXT, estagio TEXT, polaridade TEXT, confianca REAL, cnpj_raiz TEXT, how TEXT, span TEXT,
  extractor_version TEXT);
CREATE TABLE dou_eventos (page_id INTEGER, ordem INTEGER, cnpj_raiz TEXT, tipo TEXT, data_decisao TEXT,
  data_publicacao TEXT, capital_de REAL, capital_para REAL, processo TEXT, instituicao TEXT, orgao TEXT,
  assunto TEXT, link TEXT, flags TEXT);
`

// They are views in production: SourcesReady looks for views, so the test
// renames each table and puts a view with the real name over it.
func viewsOverTables(names ...string) string {
	var b strings.Builder
	for _, n := range names {
		fmt.Fprintf(&b, "ALTER TABLE %[1]s RENAME TO t_%[1]s; CREATE VIEW %[1]s AS SELECT * FROM t_%[1]s;\n", n)
	}
	return b.String()
}

const seed = `
INSERT INTO t_cad_instituicao VALUES
 ('34337707','BMP SOCIEDADE DE CRÉDITO DIRETO S.A','Sociedade de Crédito Direto','unicad','unicad_sociedades',1,'A','S5','2','201910','202610','201906','202606',1,'2025-04-01'),
 ('11581339','BMP SOCIEDADE DE CRÉDITO AO MICROEMPREENDEDOR E À EMPRESA DE PEQUENO PORTE LTDA','Sociedade de Crédito ao Microempreendedor','unicad','unicad_sociedades',1,'A','S5','2','201301','202610',NULL,NULL,0,NULL),
 ('32402502','QI SOCIEDADE DE CRÉDITO DIRETO S.A.','Sociedade de Crédito Direto','unicad','unicad_sociedades',1,'A','S4','2','201901','202610',NULL,NULL,1,'2025-03-21'),
 ('99887766','QI CORRETORA DE TÍTULOS E VALORES MOBILIÁRIOS S.A.','Sociedade Corretora de TVM','unicad','unicad_sociedades',1,'A','S4','2','202001','202610',NULL,NULL,0,NULL),
 ('41592532','TMB SOCIEDADE DE CRÉDITO DIRETO S.A.','Sociedade de Crédito Direto','unicad','unicad_sociedades',1,'A','S5','2','202101','202610',NULL,NULL,0,NULL),
 ('37414009','ZIPDIN SOLUÇÕES DIGITAIS SOCIEDADE DE CRÉDITO DIRETO S.A.','Sociedade de Crédito Direto','unicad','unicad_sociedades',1,'A','S5','2','202001','202610',NULL,NULL,1,'2025-03-21'),
 ('27098060','BANCO DIGIO S.A.','Banco Múltiplo','unicad','unicad_bancos',1,'A','S3','2','201601','202610',NULL,NULL,0,NULL),
 ('62144175','BANCO PINE S.A.','Banco Múltiplo','unicad','unicad_bancos',1,'A','S4','2','200701','202610',NULL,NULL,1,'2025-11-10'),
 ('00000001','BANCO EXTINTO S.A.','Banco Múltiplo','unicad','unicad_bancos',0,'LE','','2','200701','201512',NULL,NULL,0,NULL);
INSERT INTO t_cad_nome_historico VALUES
 ('34337707','BMP MONEY PLUS SOCIEDADE DE CRÉDITO DIRETO S.A.','unicad','201910','202208'),
 ('34337707','BMP SOCIEDADE DE CRÉDITO DIRETO S.A','unicad','202209','202610'),
 ('11581339','MONEY PLUS SOCIEDADE DE CRÉDITO AO MICROEMPREENDEDOR E À EMPRESA DE PEQUENO PORTE LTDA.','unicad','201301','202208'),
 ('11581339','BMP SOCIEDADE DE CRÉDITO AO MICROEMPREENDEDOR E À EMPRESA DE PEQUENO PORTE LTDA','unicad','202209','202610');
INSERT INTO t_cad_credito_trabalhador_current VALUES
 ('34337707000100','34337707','BMP SCD','2025-04-01','2026-12-07T10:00:00Z'),
 ('32402502000135','32402502','QI SCD','2025-03-21','2026-12-07T10:00:00Z');
INSERT INTO t_cad_eventos VALUES
 (1,'34337707','mte_credito_trabalhador','credito_trabalhador.habilitacao','2025-03-21',NULL),
 (2,'32402502','mte_credito_trabalhador','credito_trabalhador.habilitacao','2025-03-21',NULL),
 (3,'62144175','mte_credito_trabalhador','credito_trabalhador.rehabilitacao','2026-11-10',NULL);
INSERT INTO t_cad_baas_current VALUES
 ('34337707','BMP','11111111','Cliente A','2024-01-01',NULL),
 ('34337707','BMP','22222222','Cliente B','2023-01-01','2024-06-30');
INSERT INTO t_cad_unicad_conglomerados_current VALUES
 ('202610','32402502','QI SCD - PRUDENCIAL','prudencial'),
 ('202610','99887766','QI SCD - PRUDENCIAL','prudencial');
INSERT INTO t_cad_unicad_sedes_current VALUES ('202610','34337707','SAO PAULO','SP');
INSERT INTO t_ft_documentos VALUES
 ('atosecomunicados','136844','Ato do Presidente','1396','Ato do Presidente N° 1.396','2026-12-04T10:53:44Z',
  '<div>Decreta a liquidação extrajudicial da BMP Sociedade de Crédito Direto S.A.</div>',
  '<p>O Presidente decreta a liquidação extrajudicial da BMP Sociedade de Crédito Direto S.A.</p>','https://bcb/1396',0,0,0,NULL,'h1'),
 ('atosecomunicados','200001','Comunicado','46438','Comunicado Nº 46.438','2026-12-03T12:00:00Z',
  'Comunica decisão sobre a instituição de CNPJ 34.337.707.','<p>Texto. CNPJ 34.337.707.</p>','https://bcb/46438',0,0,0,NULL,'h2'),
 ('atosecomunicados','200002','Comunicado','46335','Comunicado Nº 46.335','2026-11-20T12:00:00Z',
  'Transferência de controle da TMB Sociedade de Crédito Direto S.A.','<p>Controle da TMB Sociedade de Crédito Direto S.A.</p>','https://bcb/46335',0,0,0,NULL,'h3'),
 ('atosecomunicados','200003','Comunicado','46437','Comunicado Nº 46.437','2026-12-04T12:00:00Z',
  'Cancelamento de autorização.','<p>Cancela a autorização da BMP Sociedade de Crédito ao Microempreendedor e à Empresa de Pequeno Porte Ltda.</p>','https://bcb/46437',0,0,0,NULL,'h4'),
 ('atosecomunicados','200004','Comunicado','46000','Comunicado Nº 46.000','2026-10-01T12:00:00Z',
  'Eleição de diretores.','<p>Eleição na QI Corretora de Títulos e Valores Mobiliários S.A.</p>','https://bcb/46000',0,0,0,NULL,'h5'),
 ('atosecomunicados','200005','Comunicado','45000','Comunicado Nº 45.000','2026-09-01T12:00:00Z',
  'Aviso geral.','<p>O Banco informa.</p>','https://bcb/45000',0,0,0,NULL,'h6'),
 ('normativos','300001','Resolução BCB','613','Resolução BCB Nº 613','2026-12-01T03:00:00Z',
  'Dispõe sobre o Pix.','<p>Texto da resolução.</p>','https://bcb/613',0,0,1,'https://normativos.bcb/613.pdf','h7'),
 ('normativos','300002','Resolução BCB','100','Resolução BCB Nº 100','2021-05-01T03:00:00Z',
  'Revogada.','<p>Texto.</p>','https://bcb/100',1,0,0,NULL,'h8');
INSERT INTO t_ref_eventos VALUES
 ('ato_comunicado','atosecomunicados:136844','atosecomunicados','136844','Ato do Presidente','1396','2026-12-04','liquidacao_extrajudicial',NULL,'aprovado_decretado','adverso',0.9,'34337707','nome','Decreta a liquidação extrajudicial','rules-1'),
 ('ato_comunicado','atosecomunicados:200001','atosecomunicados','200001','Comunicado','46438','2026-12-04','liquidacao_extrajudicial',NULL,'aprovado_decretado','adverso',0.9,'34337707','cnpj','liquidação','rules-1'),
 ('ato_comunicado','atosecomunicados:200001','atosecomunicados','200001','Comunicado','46438','2026-12-04','indisponibilidade_bens',NULL,'aprovado_decretado','adverso',0.9,'34337707','cnpj','indisponibilidade','rules-1'),
 ('ato_comunicado','atosecomunicados:200002','atosecomunicados','200002','Comunicado','46335','2026-11-20','ma.transferencia_controle','ma','consulta_publica','neutro',0.9,'41592532','nome','transferência de controle','rules-1'),
 ('ato_comunicado','atosecomunicados:200004','atosecomunicados','200004','Comunicado','46000','2026-10-01','nomeacao_administrador',NULL,'aprovado_decretado','neutro',0.9,'99887766','nome','eleição','rules-1'),
 ('ato_comunicado','atosecomunicados:200005','atosecomunicados','200005','Comunicado','45000','2026-09-01','divulgacao_taxa',NULL,NULL,'neutro',0.9,NULL,NULL,'taxa','rules-1'),
 ('ato_comunicado','atosecomunicados:200002','atosecomunicados','200002','Comunicado','46335','2026-11-20','inquerito',NULL,NULL,'adverso',0.9,'41592532','nome','inquérito','rules-1'),
 ('dou','dou:2:4','dou','2:4','Decisão DOU','5','2026-12-02','ma.transferencia_controle','ma','aprovado_decretado','neutro',1.0,'12345678','cnpj','transferência de controle','dou');
UPDATE t_ref_eventos SET data = '2023-01-10' WHERE doc_key = 'atosecomunicados:200002' AND evento = 'inquerito';
INSERT INTO t_dou_eventos VALUES
 (1,1,'32402502','capital','2024-10-15','2024-10-21',50000000,100000000,'1','QI Sociedade de Crédito Direto S.A.','deorf','aumento de capital','https://dou/1',NULL),
 (1,1,'32402502','outro','2024-10-15','2024-10-21',NULL,NULL,'1','QI Sociedade de Crédito Direto S.A.','deorf','reforma estatutária','https://dou/1',NULL),
 (2,1,'37414009','capital','2026-11-28','2026-12-02',3000000,6150000,'2','Zipdin Soluções Digitais SCD S.A.','deorf','aumento de capital','https://dou/2',NULL),
 (2,2,'27098060','capital','2026-11-10','2026-11-17',1523489590.81,2673489590.81,'3','Banco Digio S.A.','deorf','aumento de capital','https://dou/2',NULL),
 (2,3,NULL,'outro',NULL,'2026-12-02',NULL,NULL,'4','Fulano S.A.','deorf','texto ilegível','https://dou/2','parse_error'),
 (2,4,'12345678','controle','2026-11-30','2026-12-02',NULL,NULL,'5','Foreign SCA','diretor','transferência de controle','https://dou/2','cnpj_unknown'),
 (3,1,'34337707','capital','2022-03-01','2022-03-09',1000000,7000000,'6','Bmp Money Plus SCD S.A.','deorf','aumento de capital','https://dou/3',NULL),
 (4,1,'34337707','denominacao','2022-09-01','2022-09-08',NULL,NULL,'7','BMP Money Plus SCD S.A.','deorf','alteração da denominação social','https://dou/4',NULL);
`

type clock struct{ t time.Time }

func (c clock) Now() time.Time { return c.t }

type env struct {
	t   *testing.T
	ctx context.Context
	db  *sqlite.DB
	st  *store.Store
	svc *service.Service
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "raw.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Write.ExecContext(ctx, rawViews+viewsOverTables("cad_instituicao", "cad_nome_historico",
		"cad_credito_trabalhador_current", "cad_eventos", "cad_baas_current", "cad_unicad_conglomerados_current",
		"cad_unicad_sedes_current", "cad_ifdata_current", "ft_documentos", "rss_publicacoes", "dou_eventos", "ref_eventos")+seed)
	require.NoError(t, err)
	for i := 0; i < 60; i++ {
		_, err = db.Write.ExecContext(ctx, `INSERT INTO t_rss_publicacoes VALUES ('notasimprensa', ?, ?, ?, 'https://bcb/n', ?)`,
			fmt.Sprintf("n%02d", i), fmt.Sprintf("hn%d", i), fmt.Sprintf("Nota %d", i),
			time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format(time.RFC3339))
		require.NoError(t, err)
	}
	st := store.New(db)
	require.NoError(t, st.Migrate(ctx))
	svc := service.New(service.Deps{Index: st, Reader: st, Feeds: st,
		Clock: clock{time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)}, RegistryTTL: time.Nanosecond})
	e := &env{t: t, ctx: ctx, db: db, st: st, svc: svc}
	res, err := svc.Index(ctx)
	require.NoError(t, err)
	require.True(t, res.Rebuilt)
	return e
}

func (e *env) count(q string, args ...any) int {
	e.t.Helper()
	var n int
	require.NoError(e.t, e.db.Read.QueryRowContext(e.ctx, q, args...).Scan(&n))
	return n
}

func allItems(days []domain.Day) []domain.Item {
	var out []domain.Item
	for _, d := range days {
		out = append(out, d.Items...)
	}
	return out
}

func find(items []domain.Item, pred func(domain.Item) bool) (domain.Item, bool) {
	for _, it := range items {
		if pred(it) {
			return it, true
		}
	}
	return domain.Item{}, false
}

func labeled(l string) func(domain.Item) bool {
	return func(it domain.Item) bool { return it.Label == l }
}

func (e *env) publish(f domain.CustomFeed) domain.CustomFeed {
	e.t.Helper()
	if f.Status == "" {
		f.Status = domain.StatusPublicado
	}
	saved, errs, err := e.svc.Save(e.ctx, f, "")
	require.NoError(e.t, err)
	require.Empty(e.t, errs)
	return saved
}

// A19, A20.
func TestMentionIndexAndIncremental(t *testing.T) {
	e := newEnv(t)
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM app_mentions WHERE doc_key = 'atosecomunicados:200001' AND cnpj_raiz = '34337707' AND how = 'cnpj'`))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM app_mentions WHERE doc_key = 'atosecomunicados:136844' AND cnpj_raiz = '34337707' AND how = 'nome'`))
	assert.Equal(t, 0, e.count(`SELECT COUNT(*) FROM app_mentions WHERE doc_key = 'atosecomunicados:200005'`))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM app_search WHERE app_search MATCH 'liquidacao' AND doc_key = 'atosecomunicados:136844'`))

	_, err := e.db.Write.ExecContext(e.ctx, `INSERT INTO t_ft_documentos VALUES ('atosecomunicados','200009','Comunicado','46500',
'Comunicado Nº 46.500','2026-12-07T12:00:00Z','Novo.','<p>TMB Sociedade de Crédito Direto S.A.</p>','https://bcb/46500',0,0,0,NULL,'h9')`)
	require.NoError(t, err)
	res, err := e.svc.Index(e.ctx)
	require.NoError(t, err)
	assert.False(t, res.Rebuilt)
	assert.Equal(t, 1, res.Indexed)
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM app_mentions WHERE doc_key = 'atosecomunicados:200009' AND cnpj_raiz = '41592532'`))

	res, err = e.svc.Index(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, res.Indexed)
}

// A6, A7, A8, A25, A26.
func TestFeed(t *testing.T) {
	e := newEnv(t)
	p, err := e.svc.Feed(e.ctx, input.FeedQuery{Tipo: "atos-presidente"})
	require.NoError(t, err)
	items := allItems(p.Days)
	require.Len(t, items, 1)
	assert.Equal(t, "Ato do Presidente nº 1.396", items[0].Label)
	assert.Equal(t, "BMP SCD", items[0].Institutions[0].Short)

	p, err = e.svc.Feed(e.ctx, input.FeedQuery{Tipo: "notas"})
	require.NoError(t, err)
	assert.Len(t, allItems(p.Days), 50)
	assert.True(t, p.HasMore)
	p, err = e.svc.Feed(e.ctx, input.FeedQuery{Tipo: "notas", Page: 2})
	require.NoError(t, err)
	assert.Len(t, allItems(p.Days), 10)
	assert.False(t, p.HasMore)

	p, err = e.svc.Feed(e.ctx, input.FeedQuery{Tipo: "cadastro"})
	require.NoError(t, err)
	_, ok := find(allItems(p.Days), func(it domain.Item) bool { return it.Title == "Banco Pine voltou à lista do Crédito do Trabalhador" })
	assert.True(t, ok)

	p, err = e.svc.Feed(e.ctx, input.FeedQuery{Tipo: "dou", Decisao: "capital"})
	require.NoError(t, err)
	assert.Equal(t, "capital", p.Query.Decisao)
	items = allItems(p.Days)
	require.Len(t, items, 4)
	for _, it := range items {
		assert.Equal(t, domain.KindDOU, it.Kind)
	}
	qi, ok := find(items, func(it domain.Item) bool { return len(it.Institutions) > 0 && it.Institutions[0].Raiz == "32402502" })
	require.True(t, ok)
	assert.Equal(t, []string{"Aumento de capital", "Outros assuntos"}, qi.Labels)
	assert.Contains(t, qi.Detail, "de R$ 50.000.000,00 para R$ 100.000.000,00 · +R$ 50.000.000,00 (+100,00%)")
	assert.False(t, qi.ChangeHighlight) // A41: exactly 100% is not highlighted
	digio, ok := find(items, func(it domain.Item) bool { return len(it.Institutions) > 0 && it.Institutions[0].Raiz == "27098060" })
	require.True(t, ok)
	assert.Equal(t, "+R$ 1.150.000.000,00 (+75,48%)", digio.Change) // A37
	assert.Equal(t, "21/10/2024", domain.FormatDate(qi.Date))
	assert.Equal(t, "https://dou/1", qi.Link)

	p, err = e.svc.Feed(e.ctx, input.FeedQuery{Tipo: "dou"})
	require.NoError(t, err)
	items = allItems(p.Days)
	unknown, ok := find(items, func(it domain.Item) bool { return it.Institutions[0].Name == "Foreign SCA" })
	require.True(t, ok)
	assert.Empty(t, unknown.Institutions[0].Raiz)
	pe, ok := find(items, func(it domain.Item) bool { return it.Institutions[0].Name == "Fulano S.A." })
	require.True(t, ok)
	assert.Equal(t, []string{"Outros assuntos"}, pe.Labels)

	p, err = e.svc.Feed(e.ctx, input.FeedQuery{Q: "liquidação"})
	require.NoError(t, err)
	_, ok = find(allItems(p.Days), labeled("Ato do Presidente nº 1.396"))
	assert.True(t, ok)
}

func parceiros() domain.CustomFeed {
	return domain.CustomFeed{Name: "Parceiros", Slug: "parceiros", Rules: domain.Rules{
		Institutions: []domain.InstRule{{Raiz: "34337707"}, {Raiz: "32402502", Conglomerado: true}, {Raiz: "11581339"}, {Raiz: "41592532"}},
		Include:      domain.Include{Mentions: true, Registry: true},
	}}
}

// A9, A12, A13.
func TestCustomFeedByInstitutions(t *testing.T) {
	e := newEnv(t)
	e.publish(parceiros())
	sh, err := e.svc.Shell(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, []input.MenuFeed{{Slug: "parceiros", Name: "Parceiros"}}, sh.Feeds)

	p, ok, err := e.svc.CustomFeed(e.ctx, "parceiros", input.FeedQuery{})
	require.NoError(t, err)
	require.True(t, ok)
	items := allItems(p.Days)
	ato, ok := find(items, labeled("Ato do Presidente nº 1.396"))
	require.True(t, ok)
	assert.Contains(t, ato.Reasons, "o nome está no texto (BMP SCD)")
	_, ok = find(items, labeled("Comunicado nº 46.335"))
	assert.True(t, ok)
	qic, ok := find(items, labeled("Comunicado nº 46.000"))
	require.True(t, ok)
	assert.Contains(t, qic.Reasons[0], "via conglomerado de QI SCD")
	cnpj, ok := find(items, labeled("Comunicado nº 46.438"))
	require.True(t, ok)
	assert.Contains(t, cnpj.Reasons[0], "o CNPJ 34.337.707 está no texto")
	var ct int
	for _, it := range items {
		if it.Kind == domain.KindCadastro {
			ct++
			assert.Contains(t, it.Reasons, "evento do cadastro")
		}
	}
	assert.Equal(t, 2, ct)
	_, ok = find(items, labeled("Comunicado nº 45.000"))
	assert.False(t, ok)

	f := parceiros()
	f.Status = domain.StatusOculto
	_, errs, err := e.svc.Save(e.ctx, f, "parceiros")
	require.NoError(t, err)
	require.Empty(t, errs)
	_, ok, err = e.svc.CustomFeed(e.ctx, "parceiros", input.FeedQuery{})
	require.NoError(t, err)
	assert.False(t, ok)
	sh, err = e.svc.Shell(e.ctx)
	require.NoError(t, err)
	assert.Empty(t, sh.Feeds)
	_, ok, err = e.svc.CustomFeed(e.ctx, "nao-existe", input.FeedQuery{})
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Equal(t, 2, e.count(`SELECT COUNT(*) FROM app_custom_feeds WHERE slug = 'parceiros'`))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM app_custom_feeds WHERE slug = 'parceiros' AND version_status = 'current'`))

	picks, err := e.svc.Pick(e.ctx, "money plus")
	require.NoError(t, err)
	require.Len(t, picks, 2)
	for _, pk := range picks {
		assert.NotEmpty(t, pk.OldNames, pk.Nome)
	}
}

// A10, A11, A28.
func TestCustomFeedAttributesAndGroups(t *testing.T) {
	e := newEnv(t)
	e.publish(domain.CustomFeed{Name: "CT", Slug: "ct", Rules: domain.Rules{Attrs: domain.Attrs{CreditoTrabalhador: true},
		Include: domain.Include{Mentions: true, Registry: true, DOU: true}}})
	p, ok, err := e.svc.CustomFeed(e.ctx, "ct", input.FeedQuery{})
	require.NoError(t, err)
	require.True(t, ok)
	ctRoots := map[string]bool{"34337707": true, "32402502": true, "37414009": true, "62144175": true}
	items := allItems(p.Days)
	require.NotEmpty(t, items)
	for _, it := range items {
		var hit bool
		for _, r := range it.Institutions {
			hit = hit || ctRoots[r.Raiz]
		}
		assert.True(t, hit, it.Label)
	}

	e.publish(domain.CustomFeed{Name: "Liq", Slug: "liq", Rules: domain.Rules{
		Institutions: []domain.InstRule{{Raiz: "34337707"}, {Raiz: "41592532"}}, Keywords: []string{"liquidação"},
		Include: domain.Include{Mentions: true}}})
	p, _, err = e.svc.CustomFeed(e.ctx, "liq", input.FeedQuery{})
	require.NoError(t, err)
	items = allItems(p.Days)
	_, ok = find(items, labeled("Ato do Presidente nº 1.396"))
	assert.True(t, ok)
	_, ok = find(items, labeled("Comunicado nº 46.335"))
	assert.False(t, ok)

	e.publish(domain.CustomFeed{Name: "CT × capital", Slug: "ct-capital", Rules: domain.Rules{
		Attrs: domain.Attrs{CreditoTrabalhador: true}, Include: domain.Include{DOU: true, DOUTipos: []string{"capital"}}}})
	p, _, err = e.svc.CustomFeed(e.ctx, "ct-capital", input.FeedQuery{})
	require.NoError(t, err)
	items = allItems(p.Days)
	require.NotEmpty(t, items)
	z, ok := find(items, func(it domain.Item) bool { return it.Institutions[0].Raiz == "37414009" })
	require.True(t, ok)
	assert.Equal(t, "02/12/2026", domain.FormatDate(z.Date))
	assert.Contains(t, z.Reasons, "decisão do BCB no DOU")
	for _, it := range items {
		assert.Equal(t, domain.KindDOU, it.Kind)
		assert.True(t, ctRoots[it.Institutions[0].Raiz])
		assert.Contains(t, it.Labels, "Aumento de capital")
	}
}

// A14, A15, A30.
func TestBackOffice(t *testing.T) {
	e := newEnv(t)
	e.publish(parceiros())
	bad := parceiros()
	bad.Slug = "Todos!"
	_, errs, err := e.svc.Save(e.ctx, bad, "")
	require.NoError(t, err)
	assert.Contains(t, errs, "slug")
	dup := parceiros()
	dup.Name = "Outro"
	_, errs, err = e.svc.Save(e.ctx, dup, "")
	require.NoError(t, err)
	assert.Contains(t, errs, "slug")
	none := parceiros()
	none.Slug = "novo"
	none.Rules.Include = domain.Include{}
	_, errs, err = e.svc.Save(e.ctx, none, "")
	require.NoError(t, err)
	assert.Contains(t, errs, "include")
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM app_custom_feeds`))

	f, _, err := e.svc.Get(e.ctx, "parceiros")
	require.NoError(t, err)
	pv, err := e.svc.Preview(e.ctx, f)
	require.NoError(t, err)
	p, _, err := e.svc.CustomFeed(e.ctx, "parceiros", input.FeedQuery{})
	require.NoError(t, err)
	since := time.Date(2026, 6, 7, 15, 0, 0, 0, time.UTC)
	var recent []domain.Item
	for _, it := range allItems(p.Days) {
		if !it.Date.Before(since) {
			recent = append(recent, it)
		}
	}
	assert.Equal(t, len(recent), pv.Count)
	require.NotEmpty(t, pv.Latest)
	assert.Equal(t, recent[0].Key, pv.Latest[0].Key)

	capOnly := domain.CustomFeed{Name: "Cap", Slug: "cap", Status: domain.StatusPublicado,
		Rules: domain.Rules{Include: domain.Include{DOU: true, DOUTipos: []string{"capital"}}}}
	pv, err = e.svc.Preview(e.ctx, capOnly)
	require.NoError(t, err)
	assert.Equal(t, 2, pv.Count) // Zipdin and Digio in the last 6 months
	for _, it := range pv.Latest {
		assert.Contains(t, it.Labels, "Aumento de capital")
	}
}

// A16.
func TestInstitutionsList(t *testing.T) {
	e := newEnv(t)
	p, err := e.svc.Institutions(e.ctx, input.InstQuery{})
	require.NoError(t, err)
	assert.Equal(t, 9, p.KPIs.Total)
	assert.Equal(t, 8, p.KPIs.Operando)
	assert.Equal(t, 4, p.KPIs.CT)
	assert.Equal(t, 1, p.KPIs.BaaSProviders)
	assert.Equal(t, "Sociedade de Crédito Direto", p.Segments[0].Label)
	assert.Equal(t, "S3", p.Rows[0].Porte)
	assert.Equal(t, "", p.Rows[len(p.Rows)-1].Porte)

	p, err = e.svc.Institutions(e.ctx, input.InstQuery{CT: true, Porte: "S5"})
	require.NoError(t, err)
	require.Len(t, p.Rows, 2)
	for _, r := range p.Rows {
		assert.Equal(t, "S5", r.Porte)
		assert.NotEmpty(t, r.CTDesde)
	}
	p, err = e.svc.Institutions(e.ctx, input.InstQuery{Q: "money plus"})
	require.NoError(t, err)
	assert.Len(t, p.Rows, 2)
}

// A17, A18, A27.
func TestInstitutionPage(t *testing.T) {
	e := newEnv(t)
	p, ok, err := e.svc.Institution(e.ctx, "34337707", "")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "SAO PAULO", p.Inst.Municipio)
	assert.Equal(t, "201910", p.Inst.UnicadPrimeiro)
	assert.Equal(t, 1, p.Inst.BaaSClients)
	assert.Equal(t, 2, p.DocCount)
	assert.Equal(t, 2, p.DOUCount)
	assert.Equal(t, "R$ 7.000.000,00 em 09/03/2022", p.LastCapital)
	var all []domain.Item
	for _, y := range p.Timeline {
		all = append(all, y.Items...)
	}
	_, ok = find(all, labeled("Ato do Presidente nº 1.396"))
	assert.True(t, ok)
	nome, ok := find(all, labeled("Mudança de nome"))
	require.True(t, ok)
	assert.Contains(t, nome.Title, "BMP MONEY PLUS")
	assert.Equal(t, "01/09/2022", domain.FormatDate(nome.Date))
	first, ok := find(all, func(it domain.Item) bool { return it.Kind == "unicad" })
	require.True(t, ok)
	assert.Contains(t, first.Title, "10/2019")
	capital, ok := find(all, func(it domain.Item) bool {
		return it.Kind == domain.KindDOU && strings.Contains(it.Detail, "R$ 7.000.000,00")
	})
	require.True(t, ok)
	assert.Equal(t, "09/03/2022", domain.FormatDate(capital.Date))
	assert.Contains(t, capital.Detail, "de R$ 1.000.000,00 para R$ 7.000.000,00 · +R$ 6.000.000,00 (+600,00%)") // A37 timeline
	assert.True(t, capital.ChangeHighlight)                                                                     // A41
	den, ok := find(all, func(it domain.Item) bool { return it.Kind == domain.KindDOU && it.Label == "Mudança de denominação" })
	require.True(t, ok)
	assert.Equal(t, "08/09/2022", domain.FormatDate(den.Date))
	_, ok = find(all, func(it domain.Item) bool { return it.Kind == domain.KindCadastro })
	assert.True(t, ok)
	assert.Equal(t, 2022, p.Timeline[len(p.Timeline)-2].Year)

	p, _, err = e.svc.Institution(e.ctx, "34337707", "baas")
	require.NoError(t, err)
	assert.Len(t, p.BaaS, 2)

	_, ok, err = e.svc.Institution(e.ctx, "99999999", "")
	require.NoError(t, err)
	assert.False(t, ok)
}

// A2, A3, A4.
func TestSearch(t *testing.T) {
	e := newEnv(t)
	p, err := e.svc.Search(e.ctx, "34.337.707/0001-00", 1)
	require.NoError(t, err)
	assert.Equal(t, "/app/instituicoes/34337707", p.Redirect)

	p, err = e.svc.Search(e.ctx, "money plus", 1)
	require.NoError(t, err)
	assert.Equal(t, 2, p.InstTotal)

	p, err = e.svc.Search(e.ctx, "liquidacao", 1)
	require.NoError(t, err)
	require.NotEmpty(t, p.Docs)
	assert.Equal(t, "Ato do Presidente nº 1.396", p.Docs[0].Label)

	p, err = e.svc.Search(e.ctx, "Resolução BCB 613", 1)
	require.NoError(t, err)
	require.NotEmpty(t, p.Docs)
	assert.Equal(t, "Resolução BCB nº 613", p.Docs[0].Label)
}

// A5, A21, A22, A29.
func TestHomeNormasAndReader(t *testing.T) {
	e := newEnv(t)
	h, err := e.svc.Home(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, "04/12/2026", domain.FormatDate(h.Day))
	assert.Equal(t, 1, h.DayCounts[domain.KindComunicado])
	assert.Equal(t, 1, h.DayCounts[domain.KindAtoPresident])
	assert.Equal(t, 1, h.WeekNormas)
	assert.Equal(t, 2, h.CTCount)
	assert.Equal(t, "10/2026", h.UnicadMonth)
	assert.Equal(t, "02/12/2026", domain.FormatDate(h.DOUDate))
	assert.Equal(t, 3, h.DOUTotal)

	n, err := e.svc.Normas(e.ctx, input.NormasQuery{Tipo: "Resolução BCB", Vigente: true})
	require.NoError(t, err)
	require.Len(t, n.Items, 1)
	assert.Equal(t, "Resolução BCB nº 613", n.Items[0].Label)

	d, ok, err := e.svc.Document(e.ctx, "normativos", "300001")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "vigente", d.Status)
	assert.Equal(t, "https://normativos.bcb/613.pdf", d.PDFLink)
	assert.Equal(t, "Texto da resolução.", d.Texto)

	d, ok, err = e.svc.Document(e.ctx, "atosecomunicados", "200003")
	require.NoError(t, err)
	require.True(t, ok)
	require.Len(t, d.Institutions, 1)
	assert.Equal(t, "11581339", d.Institutions[0].Raiz)

	_, ok, err = e.svc.Document(e.ctx, "atosecomunicados", "999")
	require.NoError(t, err)
	assert.False(t, ok)
}

// A31, A32.
func TestEventFilterAndLabels(t *testing.T) {
	e := newEnv(t)
	p, err := e.svc.Feed(e.ctx, input.FeedQuery{Evento: "liquidacao_extrajudicial"})
	require.NoError(t, err)
	assert.Equal(t, "liquidacao_extrajudicial", p.Query.Evento)
	items := allItems(p.Days)
	require.Len(t, items, 2)
	for _, it := range items {
		assert.Contains(t, []string{"Ato do Presidente nº 1.396", "Comunicado nº 46.438"}, it.Label)
	}
	ato, _ := find(items, labeled("Ato do Presidente nº 1.396"))
	assert.Equal(t, []domain.EventTag{{Code: "liquidacao_extrajudicial", Label: "Liquidação extrajudicial", Adverse: true}}, ato.Events)

	p, err = e.svc.Feed(e.ctx, input.FeedQuery{Evento: "ma"})
	require.NoError(t, err)
	items = allItems(p.Days)
	_, ok := find(items, labeled("Comunicado nº 46.335"))
	assert.True(t, ok)
	_, ok = find(items, func(it domain.Item) bool { return it.Kind == domain.KindDOU && it.Key == "dou:2:4" })
	assert.True(t, ok, "DOU control decision")
	for _, it := range items {
		assert.NotEqual(t, domain.KindCadastro, it.Kind)
		assert.NotEqual(t, domain.KindRSS, it.Kind)
	}

	p, err = e.svc.Feed(e.ctx, input.FeedQuery{Evento: "nao-existe"})
	require.NoError(t, err)
	assert.Empty(t, p.Query.Evento)

	// Market codes do not label rows.
	p, err = e.svc.Feed(e.ctx, input.FeedQuery{Tipo: "comunicados"})
	require.NoError(t, err)
	c, ok := find(allItems(p.Days), labeled("Comunicado nº 45.000"))
	require.True(t, ok)
	assert.Empty(t, c.Events)

	// A32: timeline labels.
	inst, _, err := e.svc.Institution(e.ctx, "34337707", "")
	require.NoError(t, err)
	var all []domain.Item
	for _, y := range inst.Timeline {
		all = append(all, y.Items...)
	}
	ato, ok = find(all, labeled("Ato do Presidente nº 1.396"))
	require.True(t, ok)
	require.NotEmpty(t, ato.Events)
	assert.True(t, ato.Events[0].Adverse)
}

// A33, A34.
func TestBannerAndHighlights(t *testing.T) {
	e := newEnv(t)
	p, _, err := e.svc.Institution(e.ctx, "34337707", "")
	require.NoError(t, err)
	require.NotNil(t, p.Banner)
	assert.Equal(t, "Liquidação extrajudicial", p.Banner.Label)
	assert.Equal(t, "decretado", p.Banner.Stage)
	assert.Equal(t, "04/12/2026", domain.FormatDate(p.Banner.Date))
	assert.Equal(t, "Ato do Presidente nº 1.396", p.Banner.Doc)
	assert.Equal(t, "/app/documentos/atosecomunicados/136844", p.Banner.Link)

	p, _, err = e.svc.Institution(e.ctx, "41592532", "")
	require.NoError(t, err)
	assert.Nil(t, p.Banner, "TMB's only adverse event is from 2023, older than 24 months")
	p, _, err = e.svc.Institution(e.ctx, "27098060", "")
	require.NoError(t, err)
	assert.Nil(t, p.Banner)

	h, err := e.svc.Home(e.ctx)
	require.NoError(t, err)
	require.NotEmpty(t, h.Highlights)
	assert.Equal(t, "Ato do Presidente nº 1.396", h.Highlights[0].Label)
	assert.Equal(t, "34337707", h.Highlights[0].Institutions[0].Raiz)
	for _, it := range h.Highlights {
		assert.NotEqual(t, "Comunicado nº 45.000", it.Label, "rates are not highlights")
		assert.NotEqual(t, "Comunicado nº 46.000", it.Label, "appointments are not highlights")
	}
}

// A35, A36.
func TestCustomFeedByEvents(t *testing.T) {
	e := newEnv(t)
	e.publish(domain.CustomFeed{Name: "Regimes", Slug: "regimes", Rules: domain.Rules{
		Include: domain.Include{Eventos: []string{"liquidacao_extrajudicial", "intervencao"}}}})
	p, ok, err := e.svc.CustomFeed(e.ctx, "regimes", input.FeedQuery{})
	require.NoError(t, err)
	require.True(t, ok)
	items := allItems(p.Days)
	require.Len(t, items, 2)
	for _, it := range items {
		assert.Contains(t, it.Reasons, "evento: Liquidação extrajudicial")
	}
	assert.Contains(t, p.Custom.Rules[0], "eventos classificados (liquidação extrajudicial, intervenção)")

	e.publish(domain.CustomFeed{Name: "MA TMB", Slug: "ma-tmb", Rules: domain.Rules{
		Institutions: []domain.InstRule{{Raiz: "41592532"}}, Include: domain.Include{Eventos: []string{"ma"}}}})
	p, _, err = e.svc.CustomFeed(e.ctx, "ma-tmb", input.FeedQuery{})
	require.NoError(t, err)
	items = allItems(p.Days)
	require.Len(t, items, 1, "the DOU control decision is about another institution")
	assert.Equal(t, "Comunicado nº 46.335", items[0].Label)
	assert.Contains(t, items[0].Reasons, "evento: Transferência de controle")

	f, ok, err := e.svc.Get(e.ctx, "ma-tmb")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, []string{"ma"}, f.Rules.Include.Eventos, "saved")
	pv, err := e.svc.Preview(e.ctx, domain.CustomFeed{Name: "x", Slug: "x", Status: domain.StatusPublicado,
		Rules: domain.Rules{Include: domain.Include{Eventos: []string{"ma"}}}})
	require.NoError(t, err)
	assert.Equal(t, 2, pv.Count)

	_, errs, err := e.svc.Save(e.ctx, domain.CustomFeed{Name: "y", Slug: "y", Status: domain.StatusPublicado,
		Rules: domain.Rules{Include: domain.Include{Eventos: []string{"xyz"}}}}, "")
	require.NoError(t, err)
	assert.Contains(t, errs, "eventos")
}

// Pages never wait for a registry reload: a stale copy is served while it
// refreshes, and WarmRegistry (called by the scheduler) swaps it in.
func TestRegistryServedStaleUntilWarm(t *testing.T) {
	e := newEnv(t)
	slow := service.New(service.Deps{Index: e.st, Reader: e.st, Feeds: e.st,
		Clock: clock{time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)}, RegistryTTL: time.Hour})
	p, err := slow.Institutions(e.ctx, input.InstQuery{})
	require.NoError(t, err)
	assert.Equal(t, 9, p.KPIs.Total)
	_, err = e.db.Write.ExecContext(e.ctx, `INSERT INTO t_cad_instituicao (cnpj_raiz, nome, em_funcionamento) VALUES ('12121212', 'NOVA S.A.', 1)`)
	require.NoError(t, err)
	p, err = slow.Institutions(e.ctx, input.InstQuery{})
	require.NoError(t, err)
	assert.Equal(t, 9, p.KPIs.Total, "cached copy")
	require.NoError(t, slow.WarmRegistry(e.ctx))
	p, err = slow.Institutions(e.ctx, input.InstQuery{})
	require.NoError(t, err)
	assert.Equal(t, 10, p.KPIs.Total)
}

// bko_painel: the dashboard's short read of the index.
func TestIndexHealth(t *testing.T) {
	e := newEnv(t)
	h, err := e.svc.IndexHealth(e.ctx)
	require.NoError(t, err)
	assert.True(t, h.Found)
	assert.Equal(t, service.IndexVersion, h.CodeVersion)
	assert.True(t, h.LastIndexedAt.IsZero(), "no IndexHealth reader wired")

	svc := service.New(service.Deps{Index: e.st, Reader: e.st, Feeds: e.st, IndexHealth: e.st,
		Clock: clock{time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)}})
	h, err = svc.IndexHealth(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, service.IndexVersion, h.State.Version)
	assert.Equal(t, time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC), h.LastIndexedAt.UTC())
	assert.Greater(t, h.State.Docs, 0)
}
