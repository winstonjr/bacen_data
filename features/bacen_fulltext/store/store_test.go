package store_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/output"
	"bacen/features/bacen_fulltext/store"
	"bacen/features/shared/sqlite"
)

var now = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

type env struct {
	t    *testing.T
	ctx  context.Context
	db   *sqlite.DB
	st   *store.Store
	atos domain.Source
	norm domain.Source
	run  string
}

// feedDDL is the bacen_rss contract (spec §5): only the columns this feature
// reads, plus what makes the rows realistic.
const feedDDL = `CREATE TABLE IF NOT EXISTS %[1]s(
  item_key TEXT NOT NULL, content_hash TEXT NOT NULL, raw_format TEXT NOT NULL, raw TEXT NOT NULL,
  link TEXT, published_at TEXT, version_status TEXT NOT NULL DEFAULT 'current',
  PRIMARY KEY (item_key, content_hash));`

// readOnlyTriggers make any write to an rss_* table fail (S26).
const readOnlyTriggers = `
CREATE TRIGGER %[1]s_no_insert BEFORE INSERT ON %[1]s BEGIN SELECT RAISE(ABORT, 'rss table written'); END;
CREATE TRIGGER %[1]s_no_update BEFORE UPDATE ON %[1]s BEGIN SELECT RAISE(ABORT, 'rss table written'); END;
CREATE TRIGGER %[1]s_no_delete BEFORE DELETE ON %[1]s BEGIN SELECT RAISE(ABORT, 'rss table written'); END;`

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "raw_bc_rss.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	for _, tbl := range []string{"rss_atosecomunicados", "rss_normativos"} {
		_, err := db.Write.ExecContext(ctx, fmt.Sprintf(feedDDL, tbl))
		require.NoError(t, err)
	}
	st := store.New(db)
	require.NoError(t, st.Migrate(ctx))
	seeded, err := st.SeedSourcesIfEmpty(ctx, domain.SeedSources())
	require.NoError(t, err)
	require.True(t, seeded)
	src, invalid, err := st.ListSources(ctx)
	require.NoError(t, err)
	require.Empty(t, invalid)
	require.Len(t, src, 2)
	for _, s := range src {
		require.NoError(t, st.EnsureTables(ctx, s))
	}
	run, err := st.StartRun(ctx, domain.RunKindBatch, now)
	require.NoError(t, err)
	return &env{t: t, ctx: ctx, db: db, st: st, atos: src[0], norm: src[1], run: run}
}

// feedRow inserts a row into an rss_* table (test setup only, before lock()).
func (e *env) feedRow(table, key, hash, raw string, published time.Time, current bool) {
	e.t.Helper()
	format, link := domain.RawFormatJSON, ""
	if raw == "" {
		format, raw = domain.RawFormatAtom, "<entry/>"
		link = "https://www.bcb.gov.br//estabilidadefinanceira/exibenormativo?tipo=Comunicado&numero=" + key
	}
	status := "current"
	if !current {
		status = "deprecated"
	}
	_, err := e.db.Write.ExecContext(e.ctx, `INSERT INTO `+table+`(item_key, content_hash, raw_format, raw, link, published_at, version_status)
		VALUES (?,?,?,?,?,?,?)`, key, hash, format, raw, link, published.UTC().Format(time.RFC3339Nano), status)
	require.NoError(e.t, err)
}

func atoJSON(tipo, numero, dept string) string {
	return fmt.Sprintf(`{"TipodoNormativoOWSCHCS":%q,"NumeroOWSNMBR":"%s.0000000000","ResponsavelOWSText":%q}`, tipo, numero, dept)
}

// lock installs the read-only triggers on the rss_* tables (S26).
func (e *env) lock() {
	e.t.Helper()
	for _, tbl := range []string{"rss_atosecomunicados", "rss_normativos"} {
		_, err := e.db.Write.ExecContext(e.ctx, fmt.Sprintf(readOnlyTriggers, tbl))
		require.NoError(e.t, err)
	}
}

func (e *env) params(limit int) output.QueueParams {
	return output.QueueParams{Priority: domain.DefaultSettings().PriorityDepartments, Limit: limit, Now: now}
}

func (e *env) pending(src domain.Source, p output.QueueParams) []output.QueueItem {
	e.t.Helper()
	items, err := e.st.Pending(e.ctx, src, p)
	require.NoError(e.t, err)
	return items
}

func itemKeys(items []output.QueueItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Row.ItemKey)
	}
	return out
}

func ref(src domain.Source, key, hash string) domain.DocRef {
	return domain.DocRef{FeedSlug: src.FeedSlug, ItemKey: key, SourceHash: hash, Tipo: "Comunicado", Numero: key}
}

func content(t *testing.T, id int64, texto string, versao float64) (*domain.Content, string) {
	t.Helper()
	body := fmt.Sprintf(`{"conteudo":[{"Id":%d,"Tipo":"Comunicado","Texto":%q,"VersaoNormativo":%v,"Revogado":false}]}`, id, texto, versao)
	c, err := domain.DecodeContent([]byte(body))
	require.NoError(t, err)
	h, err := c.Hash()
	require.NoError(t, err)
	return c, h
}

func (e *env) saveDoc(src domain.Source, key, sourceHash, texto string, versao float64, finalize bool) output.SaveResult {
	e.t.Helper()
	var id int64
	_, _ = fmt.Sscan(key, &id)
	c, h := content(e.t, id, texto, versao)
	res, err := e.st.SaveDocument(e.ctx, src, ref(src, key, sourceHash), output.DocVersion{
		Endpoint: domain.EndpointOutrasNormas, Content: c, Hash: h, HasText: c.HasText(40), RunID: e.run, Now: now,
	}, finalize)
	require.NoError(e.t, err)
	return res
}

func (e *env) count(q string, args ...any) int {
	e.t.Helper()
	var n int
	require.NoError(e.t, e.db.Read.QueryRowContext(e.ctx, q, args...).Scan(&n))
	return n
}

// ---------------- setup (S01) ----------------

func TestSetup_S01(t *testing.T) {
	e := newEnv(t)
	for _, tbl := range []string{"ft_sources", "ft_settings", "ft_state", "ft_runs", "ft_change_state",
		"ft_atosecomunicados", "ft_atosecomunicados_files", "ft_normativos", "ft_normativos_files"} {
		assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl), tbl)
	}
	// Seeding and migrating again changes nothing.
	seeded, err := e.st.SeedSourcesIfEmpty(e.ctx, domain.SeedSources())
	require.NoError(t, err)
	assert.False(t, seeded)
	require.NoError(t, e.st.Migrate(e.ctx))
	require.NoError(t, e.st.EnsureTables(e.ctx, e.atos))

	assert.NoError(t, e.st.CheckFeedContract(e.ctx, e.atos))
	assert.NoError(t, e.st.CheckFeedContract(e.ctx, e.norm))
}

func TestListSources_SkipsInactiveAndInvalid(t *testing.T) {
	e := newEnv(t)
	_, err := e.db.Write.ExecContext(e.ctx, `INSERT INTO ft_sources VALUES ('bad','rss_x','ft_x; drop','ft_x_files','departments',0,1),
		('off','rss_off','ft_off','ft_off_files','departments',0,0)`)
	require.NoError(t, err)
	src, invalid, err := e.st.ListSources(e.ctx)
	require.NoError(t, err)
	assert.Len(t, src, 2)
	assert.Contains(t, invalid, "bad")
	assert.NotContains(t, invalid, "off")
}

func TestCheckFeedContract_Failures(t *testing.T) {
	e := newEnv(t)
	_, err := e.db.Write.ExecContext(e.ctx, `CREATE TABLE rss_broken(item_key TEXT, raw TEXT)`)
	require.NoError(t, err)
	broken := e.atos
	broken.FeedTable = "rss_broken"
	err = e.st.CheckFeedContract(e.ctx, broken)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "content_hash")

	broken.FeedTable = "rss_missing"
	assert.ErrorContains(t, e.st.CheckFeedContract(e.ctx, broken), "does not exist")
}

func TestSettings_SeedAndLoad(t *testing.T) {
	e := newEnv(t)
	seeded, err := e.st.SeedSettingsIfEmpty(e.ctx, domain.DefaultSettingsMap(), now)
	require.NoError(t, err)
	assert.True(t, seeded)
	seeded, err = e.st.SeedSettingsIfEmpty(e.ctx, map[string]string{"batch_size": "1"}, now)
	require.NoError(t, err)
	assert.False(t, seeded)
	kv, err := e.st.LoadSettings(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, domain.DefaultSettingsMap(), kv)
}

// ---------------- queue (S03–S06, S16, S23) ----------------

func TestQueue_S03_NewRowsArePending(t *testing.T) {
	e := newEnv(t)
	e.feedRow("rss_atosecomunicados", "136740", "h1", atoJSON("Comunicado", "46335", "DEORF"), now, true)
	e.feedRow("rss_atosecomunicados", "136700", "old", atoJSON("Comunicado", "46300", "DEORF"), now, false) // deprecated
	e.lock()
	items := e.pending(e.atos, e.params(10))
	require.Len(t, items, 1)
	assert.Equal(t, "136740", items[0].Row.ItemKey)
	assert.Equal(t, "h1", items[0].Row.ContentHash)
	assert.Equal(t, domain.TierPriority, items[0].Tier)
	assert.False(t, items[0].Changed)
	assert.True(t, items[0].Row.PublishedAt.Equal(now))
}

func TestQueue_S04_TiersAndOrder(t *testing.T) {
	e := newEnv(t)
	e.feedRow("rss_atosecomunicados", "1", "a", atoJSON("Comunicado", "1", "DEMAB"), now, true)
	e.feedRow("rss_atosecomunicados", "2", "b", atoJSON("Comunicado", "2", "deorf"), now.AddDate(-27, 0, 0), true)
	e.feedRow("rss_atosecomunicados", "3", "c", atoJSON("Comunicado", "3", "SECRE"), now.AddDate(0, 0, -1), true)
	e.feedRow("rss_atosecomunicados", "4", "d", "", now, true) // Atom row: no department
	e.feedRow("rss_normativos", "50", "e", atoJSON("Resolução BCB", "609", "DINOR"), now.AddDate(0, 0, -1), true)
	e.lock()

	atos := e.pending(e.atos, e.params(10))
	assert.Equal(t, []string{"3", "2", "4", "1"}, itemKeys(atos), "priority depts newest first, then the rest newest first")
	assert.Equal(t, []int{1, 1, 3, 3}, []int{atos[0].Tier, atos[1].Tier, atos[2].Tier, atos[3].Tier})

	norm := e.pending(e.norm, e.params(10))
	require.Len(t, norm, 1)
	assert.Equal(t, domain.TierFixed, norm[0].Tier)

	noPrio := e.params(10)
	noPrio.Priority = nil
	for _, it := range e.pending(e.atos, noPrio) {
		assert.Equal(t, domain.TierRest, it.Tier)
	}
}

func TestQueue_S05_Limit(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 120; i++ {
		e.feedRow("rss_atosecomunicados", fmt.Sprint(1000+i), "h", atoJSON("Comunicado", fmt.Sprint(i), "DEMAB"), now.Add(-time.Duration(i)*time.Minute), true)
	}
	e.lock()
	assert.Len(t, e.pending(e.atos, e.params(50)), 50)
	assert.Empty(t, e.pending(e.atos, e.params(0)))
	n, err := e.st.PendingCount(e.ctx, e.atos, e.params(50))
	require.NoError(t, err)
	assert.Equal(t, 120, n)
}

func TestQueue_S06_ResumeAfterRestart(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 100; i++ {
		e.feedRow("rss_atosecomunicados", fmt.Sprint(1000+i), "h", atoJSON("Comunicado", fmt.Sprint(i), "DEMAB"), now, true)
	}
	e.lock()
	for i := 0; i < 30; i++ {
		e.saveDoc(e.atos, fmt.Sprint(1000+i), "h", "<p>texto suficiente para contar como texto real do documento</p>", 0, true)
	}
	n, err := e.st.PendingCount(e.ctx, e.atos, e.params(50))
	require.NoError(t, err)
	assert.Equal(t, 70, n)
	for _, it := range e.pending(e.atos, e.params(100)) {
		assert.GreaterOrEqual(t, it.Row.ItemKey, "1030")
	}
}

func TestQueue_S16_NewFeedVersionIsTierZero(t *testing.T) {
	e := newEnv(t)
	e.feedRow("rss_normativos", "51108", "h2", atoJSON("Resolução CMN", "4839", "DINOR"), now.AddDate(-6, 0, 0), true)
	e.feedRow("rss_normativos", "53000", "x", atoJSON("Resolução CMN", "5300", "DINOR"), now, true)
	e.lock()
	e.saveDoc(e.norm, "51108", "h1", "<p>versão anterior do texto integral da resolução</p>", 1, true) // answered h1
	items := e.pending(e.norm, e.params(10))
	assert.Equal(t, []string{"51108", "53000"}, itemKeys(items))
	assert.True(t, items[0].Changed)
	assert.Equal(t, domain.TierChanged, items[0].Tier)
}

func TestQueue_ChangedStatusIsTierZero(t *testing.T) { // S21
	e := newEnv(t)
	e.feedRow("rss_normativos", "51805", "h", atoJSON("Resolução BCB", "229", "DINOR"), now.AddDate(-4, 0, 0), true)
	e.lock()
	e.saveDoc(e.norm, "51805", "h", "<p>texto integral da resolução na versão doze</p>", 12, true)
	assert.Empty(t, e.pending(e.norm, e.params(10)), "S22: unchanged documents are not re-fetched")

	marked, ignored, err := e.st.MarkChanged(e.ctx, "normativos", []string{"51805", "53070"}, now)
	require.NoError(t, err)
	assert.Equal(t, []string{"51805"}, marked)
	assert.Equal(t, []string{"53070"}, ignored, "S22c")
	items := e.pending(e.norm, e.params(10))
	require.Len(t, items, 1)
	assert.True(t, items[0].Changed)
}

func TestQueue_S23_BackoffDoesNotBlock(t *testing.T) {
	e := newEnv(t)
	e.feedRow("rss_atosecomunicados", "40000", "h", atoJSON("Comunicado", "1", "DEORF"), now, true)
	for i := 0; i < 10; i++ {
		e.feedRow("rss_atosecomunicados", fmt.Sprint(50000+i), "h", atoJSON("Comunicado", fmt.Sprint(i), "DEMAB"), now, true)
	}
	e.lock()
	r := ref(e.atos, "40000", "h")
	for i := 0; i < 3; i++ {
		require.NoError(t, e.st.MarkFailed(e.ctx, r, output.Failure{Status: domain.StatusNotFound, Now: now, RetryMaxHours: 168}))
	}
	assert.Equal(t, 3, e.count(`SELECT attempts FROM ft_state WHERE item_key='40000'`))

	items := e.pending(e.atos, e.params(50))
	assert.Len(t, items, 10)
	assert.NotContains(t, itemKeys(items), "40000")

	later := e.params(50)
	later.Now = now.Add(4 * time.Hour) // 2^(3-1) h
	assert.Contains(t, itemKeys(e.pending(e.atos, later)), "40000")
}

func TestQueue_RefreshSafetyNet(t *testing.T) {
	e := newEnv(t)
	e.feedRow("rss_normativos", "53057", "h", atoJSON("Resolução BCB", "609", "DINOR"), now, true)
	e.feedRow("rss_normativos", "39798", "h", atoJSON("Carta Circular", "2038", "DEPEC"), now, true)
	e.feedRow("rss_atosecomunicados", "136740", "h", atoJSON("Comunicado", "46335", "DEORF"), now, true)
	e.lock()
	e.saveDoc(e.norm, "53057", "h", "<p>texto integral da resolução bcb seiscentos e nove</p>", 1, true)
	e.saveDoc(e.atos, "136740", "h", "<p>texto integral do comunicado quarenta e seis mil</p>", 0, true)
	// A revoked normativo is never refreshed.
	raw := `{"Id":39798,"Tipo":"Carta Circular","Texto":"<p>revogada há muito tempo, texto longo o bastante</p>","Revogado":true}`
	c, err := domain.DecodeContent([]byte(`{"conteudo":[` + raw + `]}`))
	require.NoError(t, err)
	h, _ := c.Hash()
	_, err = e.st.SaveDocument(e.ctx, e.norm, ref(e.norm, "39798", "h"), output.DocVersion{Endpoint: domain.EndpointNormativo,
		Content: c, Hash: h, HasText: true, RunID: e.run, Now: now}, true)
	require.NoError(t, err)

	p := e.params(10)
	p.Now = now.Add(31 * 24 * time.Hour)
	assert.Empty(t, e.pending(e.norm, p), "refresh_days = 0: no blind refresh")
	p.RefreshDays = 30
	items := e.pending(e.norm, p)
	assert.Equal(t, []string{"53057"}, itemKeys(items))
	assert.Equal(t, domain.TierRefresh, items[0].Tier)
	assert.Empty(t, e.pending(e.atos, p), "atos are never refreshed")
}

// ---------------- documents & files (S11–S15, S17, S20) ----------------

func TestSaveDocument_VersionsAndState(t *testing.T) {
	e := newEnv(t)
	e.lock()
	res := e.saveDoc(e.norm, "51119", "f1", "<p>versão quatro do texto da resolução bcb número dois</p>", 4, true)
	assert.Equal(t, output.SaveResult{Inserted: true}, res) // S13
	var status, srcHash string
	var attempts int
	require.NoError(t, e.db.Read.QueryRow(`SELECT status, source_content_hash, attempts FROM ft_state WHERE item_key='51119'`).Scan(&status, &srcHash, &attempts))
	assert.Equal(t, "done", status)
	assert.Equal(t, "f1", srcHash)

	res = e.saveDoc(e.norm, "51119", "f1", "<p>versão quatro do texto da resolução bcb número dois</p>", 4, true)
	assert.Equal(t, output.SaveResult{}, res, "S14: identical content adds nothing")

	res = e.saveDoc(e.norm, "51119", "f1", "<p>versão cinco do texto da resolução bcb número dois</p>", 5, true)
	assert.Equal(t, output.SaveResult{Inserted: true, NewVersion: true}, res, "S15")
	assert.Equal(t, 2, e.count(`SELECT COUNT(*) FROM ft_normativos WHERE item_key='51119'`))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM ft_normativos WHERE item_key='51119' AND version_status='current' AND versao_normativo=5`))
	var supersededBy string
	require.NoError(t, e.db.Read.QueryRow(`SELECT superseded_by FROM ft_normativos WHERE item_key='51119' AND version_status='deprecated'`).Scan(&supersededBy))
	_, h5 := content(t, 51119, "<p>versão cinco do texto da resolução bcb número dois</p>", 5)
	assert.Equal(t, h5, supersededBy)

	// Content flips back: the old row is restored, nothing new inserted.
	res = e.saveDoc(e.norm, "51119", "f1", "<p>versão quatro do texto da resolução bcb número dois</p>", 4, true)
	assert.True(t, res.NewVersion)
	assert.Equal(t, 2, e.count(`SELECT COUNT(*) FROM ft_normativos WHERE item_key='51119'`))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM ft_normativos WHERE item_key='51119' AND version_status='current' AND versao_normativo=4`))
}

func TestSaveDocument_RawIsVerbatim(t *testing.T) { // S13
	e := newEnv(t)
	body, err := os.ReadFile("../adapter/output/testdata/content/comunicado_46447.json")
	require.NoError(t, err)
	c, err := domain.DecodeContent(body)
	require.NoError(t, err)
	h, err := c.Hash()
	require.NoError(t, err)
	_, err = e.st.SaveDocument(e.ctx, e.atos, ref(e.atos, "136856", "s"), output.DocVersion{
		Endpoint: domain.EndpointOutrasNormas, Content: c, Hash: h, HasText: true, RunID: e.run, Now: now}, true)
	require.NoError(t, err)
	var raw, tipo, numero string
	var hasText int
	require.NoError(t, e.db.Read.QueryRow(`SELECT raw, tipo, numero, has_text FROM ft_atosecomunicados WHERE item_key='136856'`).Scan(&raw, &tipo, &numero, &hasText))
	assert.Equal(t, string(c.Raw), raw)
	assert.Equal(t, "Comunicado", tipo)
	assert.Equal(t, "136856", numero)
	assert.Equal(t, 1, hasText)
}

func TestSaveDocument_WithoutFinalizeLeavesStateAlone(t *testing.T) {
	e := newEnv(t)
	e.saveDoc(e.norm, "39798", "h", "", 0, false)
	assert.Equal(t, 0, e.count(`SELECT COUNT(*) FROM ft_state`))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM ft_normativos WHERE has_text = 0`))
}

func TestSaveFile_S17(t *testing.T) {
	e := newEnv(t)
	e.lock()
	pdf, err := os.ReadFile("../adapter/output/testdata/pdf/C_Circ_2038_v2_L.pdf")
	require.NoError(t, err)
	r := ref(e.norm, "39798", "h")
	e.saveDoc(e.norm, "39798", "h", "", 0, false)
	require.NoError(t, e.st.MarkFailed(e.ctx, r, output.Failure{Status: domain.StatusError, Error: "pdf timeout", Now: now, RetryMaxHours: 168}))

	fv := output.FileVersion{File: domain.PDFFile{Name: "C_Circ_2038_v2_L.pdf", Version: 2, Variant: "L"},
		URL:   "https://normativos.bcb.gov.br/Lists/Normativos/Attachments/39798/C_Circ_2038_v2_L.pdf",
		Bytes: pdf, Hash: sha(pdf), RunID: e.run, Now: now}
	res, err := e.st.SaveFile(e.ctx, e.norm, r, domain.EndpointNormativo, fv)
	require.NoError(t, err)
	assert.Equal(t, output.SaveResult{Inserted: true}, res)

	var status string
	var attempts int
	var lastErr sql.NullString
	require.NoError(t, e.db.Read.QueryRow(`SELECT status, attempts, last_error FROM ft_state WHERE item_key='39798'`).Scan(&status, &attempts, &lastErr))
	assert.Equal(t, "pdf_only", status)
	assert.Zero(t, attempts, "success clears the retry state")
	assert.False(t, lastErr.Valid)
	assert.Equal(t, len(pdf), e.count(`SELECT size FROM ft_normativos_files WHERE item_key='39798' AND doc_version=2 AND variant='L'`))

	res, err = e.st.SaveFile(e.ctx, e.norm, r, domain.EndpointNormativo, fv)
	require.NoError(t, err)
	assert.Equal(t, output.SaveResult{}, res, "same file and bytes: nothing new")

	fv.File = domain.PDFFile{Name: "C_Circ_2038_v3_L.pdf", Version: 3, Variant: "L"}
	fv.Bytes = append([]byte("%PDF-1.4 new"), pdf...)
	fv.Hash = sha(fv.Bytes)
	res, err = e.st.SaveFile(e.ctx, e.norm, r, domain.EndpointNormativo, fv)
	require.NoError(t, err)
	assert.Equal(t, output.SaveResult{Inserted: true, NewVersion: true}, res)
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM ft_normativos_files WHERE version_status='current' AND doc_version=3`))
}

func TestMarkFailed_S11_S12(t *testing.T) {
	e := newEnv(t)
	r := ref(e.atos, "136740", "h")
	require.NoError(t, e.st.MarkFailed(e.ctx, r, output.Failure{Status: domain.StatusIDMismatch, Error: "got Id 99999",
		Endpoint: domain.EndpointOutrasNormas, HTTPStatus: 200, Now: now, RetryMaxHours: 168}))
	var status, next, lastErr string
	require.NoError(t, e.db.Read.QueryRow(`SELECT status, next_attempt_at, last_error FROM ft_state WHERE item_key='136740'`).Scan(&status, &next, &lastErr))
	assert.Equal(t, "id_mismatch", status)
	assert.Equal(t, now.Add(time.Hour).Format("2006-01-02T15:04:05.000000000Z"), next)
	assert.Equal(t, "got Id 99999", lastErr)
	assert.Equal(t, 0, e.count(`SELECT COUNT(*) FROM ft_atosecomunicados`), "nothing stored")

	assert.Error(t, e.st.MarkFailed(e.ctx, r, output.Failure{Status: domain.StatusDone, Now: now}))
}

func TestSaveDocument_RejectsMissingContent(t *testing.T) {
	e := newEnv(t)
	_, err := e.st.SaveDocument(e.ctx, e.atos, ref(e.atos, "1", "h"), output.DocVersion{RunID: e.run, Now: now}, true)
	assert.Error(t, err)
	_, err = e.st.SaveFile(e.ctx, e.norm, ref(e.norm, "1", "h"), domain.EndpointNormativo, output.FileVersion{})
	assert.Error(t, err)
}

func sha(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// ---------------- change state, runs, progress (S22b, S22c, S27, S28) ----------------

func TestChangeState_Head(t *testing.T) {
	e := newEnv(t)
	head, last, ok, err := e.st.Head(e.ctx, "normativos")
	require.NoError(t, err)
	assert.False(t, ok, "S22b: no head before the first check")
	assert.Nil(t, head)
	assert.True(t, last.IsZero())

	require.NoError(t, e.st.PutHead(e.ctx, "normativos", []string{"53066", "53065"}, 0, now))
	require.NoError(t, e.st.PutHead(e.ctx, "normativos", []string{"51805", "53066"}, 1, now.Add(time.Hour)))
	head, last, ok, err = e.st.Head(e.ctx, "normativos")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, []string{"51805", "53066"}, head)
	assert.True(t, last.Equal(now.Add(time.Hour)))

	marked, ignored, err := e.st.MarkChanged(e.ctx, "normativos", nil, now)
	require.NoError(t, err)
	assert.Empty(t, marked)
	assert.Empty(t, ignored)
}

func TestRuns_S27(t *testing.T) {
	e := newEnv(t)
	var sum domain.RunSummary
	for i := 0; i < 48; i++ {
		sum.Count(domain.DocRef{ItemKey: fmt.Sprint(i)}, domain.StatusDone, "")
	}
	sum.Count(domain.DocRef{ItemKey: "39798"}, domain.StatusPDFOnly, "")
	sum.Count(domain.DocRef{ItemKey: "40000"}, domain.StatusNotFound, "empty")
	require.NoError(t, e.st.FinishRun(e.ctx, output.RunResult{ID: e.run, Status: sum.RunStatus(), DocsInserted: 49,
		FilesInserted: 1, Summary: sum, Finished: now.Add(time.Minute)}))

	runs, err := e.st.LatestRuns(e.ctx, 5)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, "partial", runs[0].Status)
	assert.Equal(t, 50, runs[0].DocsSeen)
	assert.Equal(t, 1, runs[0].FilesInserted)
	assert.Contains(t, runs[0].Summary, `"item_key":"40000"`)
	assert.True(t, runs[0].Finished.Equal(now.Add(time.Minute)))

	assert.Error(t, e.st.FinishRun(e.ctx, output.RunResult{ID: "nope", Status: "ok"}))
}

func TestProgress_S28(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 5; i++ {
		e.feedRow("rss_atosecomunicados", fmt.Sprint(100+i), "h", atoJSON("Comunicado", fmt.Sprint(i), "DEMAB"), now, true)
	}
	e.lock()
	e.saveDoc(e.atos, "100", "h", "<p>texto integral do comunicado número cem, completo</p>", 0, true)
	require.NoError(t, e.st.MarkFailed(e.ctx, ref(e.atos, "101", "h"), output.Failure{Status: domain.StatusNotFound, Now: now, RetryMaxHours: 168}))
	pr, err := e.st.Progress(e.ctx, e.atos, e.params(50))
	require.NoError(t, err)
	assert.Equal(t, 5, pr.Total)
	assert.Equal(t, map[domain.Status]int{domain.StatusDone: 1, domain.StatusNotFound: 1}, pr.ByStatus)
	assert.Equal(t, 3, pr.Pending, "the not_found document waits for its backoff")
}

// ---------------- isolation (S26) ----------------

func TestIsolation_S26_RssTablesNeverWritten(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 20; i++ {
		e.feedRow("rss_atosecomunicados", fmt.Sprint(100+i), fmt.Sprint("h", i), atoJSON("Comunicado", fmt.Sprint(i), "DEORF"), now, true)
		e.feedRow("rss_normativos", fmt.Sprint(900+i), fmt.Sprint("n", i), atoJSON("Resolução", fmt.Sprint(i), "DINOR"), now, true)
	}
	before := e.checksum()
	e.lock() // from here on, any write to rss_* aborts

	// Exercise every store write path.
	for _, it := range e.pending(e.atos, e.params(50)) {
		e.saveDoc(e.atos, it.Row.ItemKey, it.Row.ContentHash, "<p>texto integral do ato com tamanho suficiente</p>", 0, true)
	}
	for i, it := range e.pending(e.norm, e.params(50)) {
		r := ref(e.norm, it.Row.ItemKey, it.Row.ContentHash)
		if i%2 == 0 {
			require.NoError(t, e.st.MarkFailed(e.ctx, r, output.Failure{Status: domain.StatusError, Now: now, RetryMaxHours: 1}))
			continue
		}
		e.saveDoc(e.norm, it.Row.ItemKey, it.Row.ContentHash, "", 0, false)
		pdf := []byte("%PDF-1.4 test")
		_, err := e.st.SaveFile(e.ctx, e.norm, r, domain.EndpointNormativo, output.FileVersion{
			File: domain.PDFFile{Name: "x_v1_O.pdf", Version: 1, Variant: "O"}, URL: "u", Bytes: pdf, Hash: sha(pdf), RunID: e.run, Now: now})
		require.NoError(t, err)
	}
	_, _, err := e.st.MarkChanged(e.ctx, "atosecomunicados", []string{"100", "101"}, now)
	require.NoError(t, err)
	require.NoError(t, e.st.PutHead(e.ctx, "atosecomunicados", []string{"100"}, 2, now))
	_, err = e.st.Progress(e.ctx, e.norm, e.params(50))
	require.NoError(t, err)

	assert.Equal(t, before, e.checksum(), "rss_* tables unchanged")
}

// checksum hashes every row of the rss_* tables.
func (e *env) checksum() string {
	e.t.Helper()
	h := sha256.New()
	for _, tbl := range []string{"rss_atosecomunicados", "rss_normativos"} {
		rows, err := e.db.Read.QueryContext(e.ctx, `SELECT item_key, content_hash, raw, version_status FROM `+tbl+` ORDER BY item_key, content_hash`)
		require.NoError(e.t, err)
		for rows.Next() {
			var a, b, c, d string
			require.NoError(e.t, rows.Scan(&a, &b, &c, &d))
			fmt.Fprintf(h, "%s|%s|%s|%s\n", a, b, c, d)
		}
		require.NoError(e.t, rows.Err())
		rows.Close()
	}
	return hex.EncodeToString(h.Sum(nil))
}
