package service_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_refined/domain"
	"bacen/features/bacen_refined/service"
	"bacen/features/bacen_refined/store"
	"bacen/features/shared/sqlite"
)

// Source views stood in by tables under a view of the real name (the slice
// must not import the other slices).
const raw = `
CREATE TABLE t_ft (feed TEXT, id TEXT, tipo TEXT, numero TEXT, titulo TEXT, data TEXT, assunto TEXT, texto TEXT, content_hash TEXT);
CREATE VIEW ft_documentos AS SELECT * FROM t_ft;
CREATE TABLE t_inst (cnpj_raiz TEXT, nome TEXT);
CREATE VIEW cad_instituicao AS SELECT * FROM t_inst;
CREATE TABLE t_nomes (cnpj_raiz TEXT, nome TEXT);
CREATE VIEW cad_nome_historico AS SELECT * FROM t_nomes;
CREATE TABLE t_dou (page_id INTEGER, ordem INTEGER, cnpj_raiz TEXT, tipo TEXT, data_publicacao TEXT, capital_de REAL,
  capital_para REAL, processo TEXT, instituicao TEXT, assunto TEXT, flags TEXT);
CREATE VIEW dou_eventos AS SELECT * FROM t_dou;
INSERT INTO t_inst VALUES ('34337707', 'BMP SOCIEDADE DE CRÉDITO DIRETO S.A'), ('65815966', 'TMB SOCIEDADE DE CRÉDITO DIRETO S.A.'),
  ('37414009', 'ZIPDIN SOLUÇÕES DIGITAIS SCD S.A.');
INSERT INTO t_nomes VALUES ('34337707', 'BMP MONEY PLUS SOCIEDADE DE CRÉDITO DIRETO S.A.');
INSERT INTO t_ft VALUES
 ('atosecomunicados', '136844', 'Ato do Presidente', '1396', 'Ato do Presidente N° 1.396', '2026-12-04T10:53:44Z',
  '<div>Decreta a liquidação extrajudicial da BMP Sociedade de Crédito Direto S.A.</div>', '<p>…</p>', 'h1'),
 ('atosecomunicados', '200002', 'Comunicado', '46335', 'Comunicado Nº 46.335', '2026-11-23T12:00:00Z',
  'Divulga nomes de pessoas com interesse em assumir a condição de controladores de Sociedade de Crédito Direto',
  '<p>Denominação social: TMB Sociedade de Crédito Direto S.A. CNPJ: 65.815.966/0001-22. Processo: 274618.</p><p>Eventuais objeções …</p>', 'h2'),
 ('atosecomunicados', '200010', 'Comunicado', '46448', 'Comunicado Nº 46.448', '2026-12-04T22:00:00Z',
  'Divulga a Taxa Básica Financeira (TBF) relativa a 4 de dezembro de 2026.', '<p>…</p>', 'h3'),
 ('atosecomunicados', '200011', 'Comunicado', '46408', 'Comunicado Nº 46.408', '2026-11-20T12:00:00Z',
  'Esclarece dúvidas gerais.', '<p>Nada.</p>', 'h4'),
 ('normativos', '300001', 'Resolução BCB', '613', 'Resolução BCB Nº 613', '2026-12-01T03:00:00Z', 'Pix.', '<p>…</p>', 'h5');
INSERT INTO t_dou VALUES
 (2, 1, '37414009', 'capital', '2026-12-02', 3000000, 6150000, '2', 'Zipdin', 'aumento de capital', NULL),
 (2, 2, '27098060', 'capital', '2026-11-17', 10, 5, '3', 'Digio', 'redução de capital', NULL),
 (2, 3, NULL, 'outro', '2026-12-02', NULL, NULL, '4', 'Fulano', 'texto', 'parse_error');
`

type clock struct{}

func (clock) Now() time.Time { return time.Date(2026, 12, 7, 23, 0, 0, 0, time.UTC) }

type env struct {
	ctx context.Context
	db  *sqlite.DB
	st  *store.Store
	svc *service.Service
	t   *testing.T
}

func newEnv(t *testing.T) *env {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "raw.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Write.ExecContext(ctx, raw)
	require.NoError(t, err)
	st := store.New(db)
	require.NoError(t, st.Migrate(ctx))
	return &env{ctx: ctx, db: db, st: st, t: t, svc: service.New(service.Deps{Repo: st, Status: st, Clock: clock{}})}
}

func (e *env) count(q string, args ...any) int {
	e.t.Helper()
	var n int
	require.NoError(e.t, e.db.Read.QueryRowContext(e.ctx, q, args...).Scan(&n))
	return n
}

func (e *env) str(q string, args ...any) string {
	e.t.Helper()
	var s string
	require.NoError(e.t, e.db.Read.QueryRowContext(e.ctx, q, args...).Scan(&s))
	return s
}

// R1, R4, R8, R10, R12, R13, R14.
func TestRunAndContract(t *testing.T) {
	e := newEnv(t)
	res, err := e.svc.Run(e.ctx)
	require.NoError(t, err)
	assert.True(t, res.Rebuilt)
	assert.Equal(t, 4, res.Classified, "normativos are out of this slice")
	assert.Equal(t, "2026-12-04", e.str(`SELECT data FROM ref_documents WHERE doc_key = 'atosecomunicados:136844'`))

	assert.Equal(t, "liquidacao_extrajudicial|aprovado_decretado|adverso|34337707|nome",
		e.str(`SELECT evento||'|'||estagio||'|'||polaridade||'|'||cnpj_raiz||'|'||how FROM ref_eventos WHERE doc_key = 'atosecomunicados:136844'`))
	assert.Equal(t, "ma|consulta_publica|65815966", e.str(`SELECT evento_pai||'|'||estagio||'|'||cnpj_raiz FROM ref_eventos
WHERE doc_key = 'atosecomunicados:200002' AND evento = 'ma.transferencia_controle'`))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM ref_processos WHERE doc_key = 'atosecomunicados:200002' AND processo = '274618'`))
	assert.Equal(t, "taxas_referencia", e.str(`SELECT tema FROM ref_documents WHERE doc_key = 'atosecomunicados:200010'`))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM ref_eventos WHERE doc_key = 'atosecomunicados:200010' AND cnpj_raiz IS NULL`))
	assert.Equal(t, "sem_regra", e.str(`SELECT reason FROM ref_review_queue WHERE doc_key = 'atosecomunicados:200011'`))

	// R14: DOU decisions in the contract view.
	assert.Equal(t, "dou|aumento_capital|expansao|37414009", e.str(`SELECT fonte||'|'||evento||'|'||polaridade||'|'||cnpj_raiz
FROM ref_eventos WHERE doc_key = 'dou:2:1'`))
	assert.Equal(t, "reducao_capital", e.str(`SELECT evento FROM ref_eventos WHERE doc_key = 'dou:2:2'`))
	assert.Equal(t, 0, e.count(`SELECT COUNT(*) FROM ref_eventos WHERE doc_key = 'dou:2:3'`))

	// R13: nothing new → nothing classified; one new document → only it.
	res, err = e.svc.Run(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, res.Classified)
	_, err = e.db.Write.ExecContext(e.ctx, `INSERT INTO t_ft VALUES ('atosecomunicados', '200012', 'Ato de Diretor', '707',
'Ato de Diretor Nº 707', '2026-12-07T12:00:00Z', 'Designa servidores para compor a Comissão que procederá a inquérito na Simpala.', '', 'h6')`)
	require.NoError(t, err)
	res, err = e.svc.Run(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Classified)
	assert.Equal(t, "inquerito", e.str(`SELECT evento FROM ref_labels WHERE doc_key = 'atosecomunicados:200012'`))

	// A changed text is re-classified; a document no longer current is dropped.
	_, err = e.db.Write.ExecContext(e.ctx, `UPDATE t_ft SET assunto = 'Divulga a meta para a taxa Selic.', content_hash = 'h4b' WHERE id = '200011';
DELETE FROM t_ft WHERE id = '200010'`)
	require.NoError(t, err)
	res, err = e.svc.Run(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Classified)
	assert.Equal(t, 1, res.Deleted)
	assert.Equal(t, 0, e.count(`SELECT COUNT(*) FROM ref_review_queue WHERE doc_key = 'atosecomunicados:200011'`), "settled → leaves the queue")
	assert.Equal(t, 0, e.count(`SELECT COUNT(*) FROM ref_labels WHERE doc_key = 'atosecomunicados:200010'`))

	// R13: a rules-version change re-classifies everything.
	_, err = e.db.Write.ExecContext(e.ctx, `UPDATE ref_state SET rules_version = 0; UPDATE ref_documents SET rules_version = 0`)
	require.NoError(t, err)
	res, err = e.svc.Run(e.ctx)
	require.NoError(t, err)
	assert.True(t, res.Rebuilt)
	assert.Equal(t, 4, res.Classified)
	assert.Equal(t, domain.RulesVersion, e.count(`SELECT MIN(rules_version) FROM ref_documents`))
}

// R15 (read model).
func TestStatus(t *testing.T) {
	e := newEnv(t)
	_, err := e.svc.Run(e.ctx)
	require.NoError(t, err)
	snap, err := e.svc.Snapshot(e.ctx)
	require.NoError(t, err)
	assert.True(t, snap.Found)
	assert.Equal(t, 4, snap.State.Docs)
	assert.Equal(t, 1, snap.QueueSize)
	var liq bool
	for _, l := range snap.Labels {
		if l.Evento == "liquidacao_extrajudicial" {
			liq = true
			assert.Equal(t, 1, l.Adverse)
			assert.Equal(t, "Liquidação extrajudicial", l.Label)
		}
	}
	assert.True(t, liq)

	samples, err := e.svc.Samples(e.ctx, "liquidacao_extrajudicial")
	require.NoError(t, err)
	require.Len(t, samples, 1)
	assert.Equal(t, []string{"34337707 BMP SOCIEDADE DE CRÉDITO DIRETO S.A"}, samples[0].Institutions)

	d, ok, err := e.svc.Lookup(e.ctx, "Ato do Presidente 1396")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "atosecomunicados:136844", d.DocKey)
	assert.Equal(t, "Decreta a liquidação extrajudicial", d.Labels[0].Span)
	d, ok, err = e.svc.Lookup(e.ctx, "atosecomunicados:200002")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, []string{"274618"}, d.Processos)
	_, ok, err = e.svc.Lookup(e.ctx, "Comunicado 1")
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestNotReady(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "raw.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	st := store.New(db)
	require.NoError(t, st.Migrate(ctx))
	res, err := service.New(service.Deps{Repo: st, Status: st, Clock: clock{}}).Run(ctx)
	require.NoError(t, err)
	assert.True(t, res.NotReady)
}

// bko_painel: the dashboard's short read.
func TestHealth(t *testing.T) {
	e := newEnv(t)
	h, err := e.svc.Health(e.ctx)
	require.NoError(t, err)
	assert.False(t, h.Found)
	assert.True(t, h.LastClassifiedAt.IsZero())
	assert.Equal(t, domain.RulesVersion, h.CodeVersion)

	_, err = e.svc.Run(e.ctx)
	require.NoError(t, err)
	h, err = e.svc.Health(e.ctx)
	require.NoError(t, err)
	assert.True(t, h.Found)
	assert.Equal(t, 4, h.State.Docs)
	assert.Equal(t, domain.RulesVersion, h.State.RulesVersion)
	assert.False(t, h.LastClassifiedAt.IsZero())
}
