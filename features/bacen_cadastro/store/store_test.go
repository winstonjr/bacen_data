package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/parse"
	"bacen/features/bacen_cadastro/port/output"
	"bacen/features/bacen_cadastro/store"
	"bacen/features/shared/sqlite"
)

var now = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

const (
	zips = "../parse/testdata/"
	jsns = "../adapter/output/testdata/"
	tmb  = "65815966"
)

type env struct {
	t   *testing.T
	ctx context.Context
	db  *sqlite.DB
	st  *store.Store
	run string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "raw_bc_rss.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	st := store.New(db)
	require.NoError(t, st.Migrate(ctx))
	seeded, err := st.SeedMissingSources(ctx, domain.SeedSources())
	require.NoError(t, err)
	require.Equal(t, len(domain.SeedSources()), seeded)
	run, err := st.StartRun(ctx, domain.RunKindBatch, now)
	require.NoError(t, err)
	return &env{t: t, ctx: ctx, db: db, st: st, run: run}
}

func (e *env) count(q string, args ...any) int {
	e.t.Helper()
	var n int
	require.NoError(e.t, e.db.Read.QueryRowContext(e.ctx, q, args...).Scan(&n))
	return n
}

func (e *env) str(q string, args ...any) string {
	e.t.Helper()
	var s *string
	require.NoError(e.t, e.db.Read.QueryRowContext(e.ctx, q, args...).Scan(&s))
	if s == nil {
		return ""
	}
	return *s
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return b
}

func item(name, period string, size int64, pub time.Time) domain.ListItem {
	return domain.ListItem{URL: "https://www.bcb.gov.br/content/x/" + name, Name: name, Size: size, PublishedAt: pub, Period: period}
}

// sedesSave parses a sedes fixture into a FileSave.
func (e *env) sedesSave(source, period, fixture string, pub time.Time) output.FileSave {
	e.t.Helper()
	z := read(e.t, zips+fixture)
	rows, meta, err := parse.Sedes(z)
	require.NoError(e.t, err)
	return output.FileSave{Source: source, Period: period, Item: item(fixture, period, int64(len(z)), pub), Zip: z,
		SHA256: domain.BytesHash(z), Inner: meta.Entry, Sedes: rows, ParserVersion: 1, RunID: e.run, Now: now}
}

// fakeSave is a tiny synthetic file with the given rows.
func (e *env) fakeSave(source, period, content string, rows ...domain.Sede) output.FileSave {
	z := []byte("zip:" + content)
	return output.FileSave{Source: source, Period: period, Item: item(period+".zip", period, int64(len(z)), now), Zip: z,
		SHA256: domain.BytesHash(z), Inner: period + ".xlsx", Sedes: rows, ParserVersion: 1, RunID: e.run, Now: now}
}

func sede(raiz, nome string, row int) domain.Sede {
	return domain.Sede{Sheet: "Plan1", RowNo: row, CNPJRaiz: raiz, Nome: nome, Segmento: "Sociedade Distribuidora de TVM"}
}

func TestMigrate_SchemaAndSeed_K01(t *testing.T) {
	e := newEnv(t)
	for _, tbl := range []string{"cad_sources", "cad_settings", "cad_state", "cad_runs", "cad_unicad_files",
		"cad_unicad_sedes", "cad_unicad_conglomerados", "cad_ifdata_cadastro", "cad_snapshot_rows"} {
		assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl), tbl)
	}
	for _, v := range []string{"cad_instituicao", "cad_nome_historico", "cad_unicad_sedes_current", "cad_ifdata_current"} {
		assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM sqlite_master WHERE type='view' AND name=?`, v), v)
	}
	srcs, err := e.st.ListSources(e.ctx)
	require.NoError(t, err)
	assert.Len(t, srcs, 9)
	assert.Equal(t, 9, e.count(`SELECT COUNT(*) FROM cad_sources`))

	// Migrating and seeding again changes nothing.
	require.NoError(t, e.st.Migrate(e.ctx))
	_, err = e.db.Write.Exec(`UPDATE cad_sources SET active = 0 WHERE source = ?`, domain.SourceBaaS)
	require.NoError(t, err)
	seeded, err := e.st.SeedMissingSources(e.ctx, domain.SeedSources())
	require.NoError(t, err)
	assert.Zero(t, seeded)
	assert.Equal(t, 0, e.count(`SELECT active FROM cad_sources WHERE source = ?`, domain.SourceBaaS), "operator flag kept")

	// A source added in a later release is inserted into an existing table.
	_, err = e.db.Write.Exec(`DELETE FROM cad_sources WHERE source = ?`, domain.SourceCTrab)
	require.NoError(t, err)
	seeded, err = e.st.SeedMissingSources(e.ctx, domain.SeedSources())
	require.NoError(t, err)
	assert.Equal(t, 1, seeded)

	n, err := e.st.SeedSettings(e.ctx, domain.DefaultSettingsMap(), now)
	require.NoError(t, err)
	assert.Equal(t, len(domain.DefaultSettingsMap()), n)
	_, err = e.db.Write.Exec(`UPDATE cad_settings SET value = '0' WHERE key = ?`, domain.SettingEnabled)
	require.NoError(t, err)
	n, err = e.st.SeedSettings(e.ctx, domain.DefaultSettingsMap(), now)
	require.NoError(t, err)
	assert.Zero(t, n)
	kv, err := e.st.LoadSettings(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, "0", kv[domain.SettingEnabled], "an operator's value is never overwritten")
}

func TestSaveFile_RealFixtureAndUnchanged(t *testing.T) {
	e := newEnv(t)
	f := e.sedesSave(domain.SourceUnicadSociedades, "202610", "202610SOCIEDADES.zip", now)
	res, err := e.st.SaveFile(e.ctx, f)
	require.NoError(t, err)
	assert.True(t, res.NewFile)
	assert.False(t, res.NewVersion)
	assert.Equal(t, len(f.Sedes), res.RowsInserted)
	assert.Equal(t, len(f.Sedes), e.count(`SELECT COUNT(*) FROM cad_unicad_sedes_current WHERE source = ? AND period = ?`, f.Source, f.Period))
	assert.Equal(t, "TMB SOCIEDADE DE CRÉDITO DIRETO S.A.", e.str(`SELECT nome FROM cad_unicad_sedes WHERE cnpj_raiz = ?`, tmb))
	assert.Equal(t, "2026-10-30", e.str(`SELECT posicao FROM cad_unicad_sedes WHERE cnpj_raiz = ?`, tmb))
	assert.Equal(t, f.SHA256, e.str(`SELECT sha256 FROM cad_unicad_files`))
	assert.Equal(t, len(f.Zip), e.count(`SELECT length(bytes) FROM cad_unicad_files`))

	states, err := e.st.States(e.ctx, f.Source)
	require.NoError(t, err)
	st := states["202610"]
	assert.Equal(t, domain.StatusDone, st.Status)
	assert.Equal(t, f.SHA256, st.ContentHash)
	assert.True(t, st.PublishedAt.Equal(now))
	assert.Equal(t, int64(len(f.Zip)), st.Size)
	assert.Equal(t, 1, st.ParserVersion)

	// Same bytes listed again with a later date: only the listing metadata moves (K05 negative).
	later := now.Add(24 * time.Hour)
	f.Item.PublishedAt = later
	res, err = e.st.SaveFile(e.ctx, f)
	require.NoError(t, err)
	assert.Equal(t, output.FileResult{}, res)
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM cad_unicad_files`))
	assert.Equal(t, len(f.Sedes), e.count(`SELECT COUNT(*) FROM cad_unicad_sedes`))
	states, _ = e.st.States(e.ctx, f.Source)
	assert.True(t, states["202610"].PublishedAt.Equal(later))
}

func TestSaveFile_NewVersionAndRestore_K05(t *testing.T) {
	e := newEnv(t)
	src := domain.SourceUnicadSociedades
	a := e.fakeSave(src, "202610", "A", sede(tmb, "TMB A", 11), sede("00066670", "BEM", 12))
	b := e.fakeSave(src, "202610", "B", sede(tmb, "TMB B", 11))
	_, err := e.st.SaveFile(e.ctx, a)
	require.NoError(t, err)
	res, err := e.st.SaveFile(e.ctx, b)
	require.NoError(t, err)
	assert.True(t, res.NewFile)
	assert.True(t, res.NewVersion)
	assert.Equal(t, 1, res.RowsInserted)
	assert.Equal(t, "TMB B", e.str(`SELECT nome FROM cad_unicad_sedes_current WHERE cnpj_raiz = ?`, tmb))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM cad_unicad_sedes_current`))
	assert.Equal(t, 3, e.count(`SELECT COUNT(*) FROM cad_unicad_sedes`), "old rows are kept")
	assert.Equal(t, "deprecated", e.str(`SELECT version_status FROM cad_unicad_files WHERE sha256 = ?`, a.SHA256))
	assert.NotEmpty(t, e.str(`SELECT deprecated_at FROM cad_unicad_files WHERE sha256 = ?`, a.SHA256))

	// BCB puts the first file back: it is restored, not duplicated.
	res, err = e.st.SaveFile(e.ctx, a)
	require.NoError(t, err)
	assert.True(t, res.Restored)
	assert.True(t, res.NewVersion)
	assert.Zero(t, res.RowsInserted)
	assert.Equal(t, 2, e.count(`SELECT COUNT(*) FROM cad_unicad_files`))
	assert.Equal(t, "TMB A", e.str(`SELECT nome FROM cad_unicad_sedes_current WHERE cnpj_raiz = ?`, tmb))
	assert.Equal(t, 3, e.count(`SELECT COUNT(*) FROM cad_unicad_sedes`))
	states, _ := e.st.States(e.ctx, src)
	assert.Equal(t, a.SHA256, states["202610"].ContentHash)
}

func TestSaveFile_ParseErrorThenReparse_K15_K16(t *testing.T) {
	e := newEnv(t)
	src := domain.SourceUnicadBancos
	f := e.fakeSave(src, "200803", "broken", sede("1", "X", 1))
	broken := f
	broken.Sedes, broken.ParseError = nil, "zip must contain exactly one .xls or .xlsx"
	res, err := e.st.SaveFile(e.ctx, broken)
	require.NoError(t, err)
	assert.True(t, res.NewFile)
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM cad_unicad_files`), "the ZIP is stored")
	assert.Zero(t, e.count(`SELECT COUNT(*) FROM cad_unicad_sedes`))
	states, _ := e.st.States(e.ctx, src)
	assert.Equal(t, domain.StatusParseError, states["200803"].Status)
	assert.Contains(t, e.str(`SELECT last_error FROM cad_state WHERE source = ?`, src), "exactly one")

	none, err := e.st.ReparseCandidates(e.ctx, 1)
	require.NoError(t, err)
	assert.Empty(t, none, "same parser version: nothing to re-parse")
	cands, err := e.st.ReparseCandidates(e.ctx, 2)
	require.NoError(t, err)
	require.Len(t, cands, 1)
	assert.Equal(t, f.Zip, cands[0].Zip)
	assert.Equal(t, f.SHA256, cands[0].SHA256)
	assert.Equal(t, "200803", cands[0].Item.Period)
	assert.Equal(t, f.Item.Name, cands[0].Item.Name)

	// The new parser reads it: same file, rows inserted, state done.
	f.ParserVersion = 2
	res, err = e.st.SaveFile(e.ctx, f)
	require.NoError(t, err)
	assert.False(t, res.NewFile)
	assert.Equal(t, 1, res.RowsInserted)
	states, _ = e.st.States(e.ctx, src)
	assert.Equal(t, domain.StatusDone, states["200803"].Status)
	assert.Equal(t, 2, states["200803"].ParserVersion)
	assert.Empty(t, e.str(`SELECT last_error FROM cad_state WHERE source = ?`, src))
	cands, _ = e.st.ReparseCandidates(e.ctx, 2)
	assert.Empty(t, cands)
}

func TestSaveFile_Conglomerados(t *testing.T) {
	e := newEnv(t)
	z := read(t, zips+"102026CONGLOMERADO.zip")
	rows, meta, err := parse.Conglomerados(z, "202610")
	require.NoError(t, err)
	f := output.FileSave{Source: domain.SourceUnicadConglomerado, Period: "202610", Item: item("102026CONGLOMERADO.zip", "202610", int64(len(z)), now),
		Zip: z, SHA256: domain.BytesHash(z), Inner: meta.Entry, Conglomerados: rows, ParserVersion: 1, RunID: e.run, Now: now}
	res, err := e.st.SaveFile(e.ctx, f)
	require.NoError(t, err)
	assert.Equal(t, len(rows), res.RowsInserted)
	assert.Equal(t, len(rows), e.count(`SELECT COUNT(*) FROM cad_unicad_conglomerados_current`))
	assert.Equal(t, meta.NoCNPJ, e.count(`SELECT COUNT(*) FROM cad_unicad_conglomerados WHERE cnpj_raiz IS NULL AND flags = 'no_cnpj'`))
	assert.Equal(t, "prudencial", e.str(`SELECT DISTINCT tipo_conglomerado FROM cad_unicad_conglomerados`))
	assert.Equal(t, "2024-07-10", e.str(`SELECT data_inicio FROM cad_unicad_conglomerados WHERE cnpj_raiz = '24313102' AND row_no = 11`))

	// Rows of the wrong kind are refused and nothing is written.
	bad := e.fakeSave(domain.SourceUnicadConglomerado, "202611", "bad", sede("1", "X", 1))
	_, err = e.st.SaveFile(e.ctx, bad)
	assert.Error(t, err)
	assert.Zero(t, e.count(`SELECT COUNT(*) FROM cad_unicad_files WHERE period = '202611'`))
}

func TestSaveFile_ExtraAndFlags(t *testing.T) {
	e := newEnv(t)
	r := sede("12AB", "ESTRANHO", 5)
	r.Flags, r.Extra = []string{domain.FlagCNPJInvalid}, map[string]string{"NOVA COLUNA": "valor"}
	_, err := e.st.SaveFile(e.ctx, e.fakeSave(domain.SourceUnicadBancos, "202610", "x", r))
	require.NoError(t, err)
	assert.Equal(t, "cnpj_invalid", e.str(`SELECT flags FROM cad_unicad_sedes`))
	var extra map[string]string
	require.NoError(t, json.Unmarshal([]byte(e.str(`SELECT extra_json FROM cad_unicad_sedes`)), &extra))
	assert.Equal(t, map[string]string{"NOVA COLUNA": "valor"}, extra)
	assert.Empty(t, e.str(`SELECT complemento FROM cad_unicad_sedes`), "empty strings are NULL")
}

func TestMarkFailed_Backoff_K24(t *testing.T) {
	e := newEnv(t)
	src := domain.SourceUnicadSociedades
	f := e.fakeSave(src, "202610", "A", sede(tmb, "TMB", 1))
	_, err := e.st.SaveFile(e.ctx, f)
	require.NoError(t, err)
	for i := 1; i <= 3; i++ {
		require.NoError(t, e.st.MarkFailed(e.ctx, output.Failure{Source: src, Period: "202610", Error: "HTTP 503",
			HTTPStatus: 503, Now: now, RetryMaxHours: 168}))
	}
	states, _ := e.st.States(e.ctx, src)
	st := states["202610"]
	assert.Equal(t, domain.StatusError, st.Status)
	assert.Equal(t, 3, st.Attempts)
	assert.True(t, st.NextAttemptAt.Equal(now.Add(4*time.Hour)), st.NextAttemptAt)
	assert.Equal(t, f.SHA256, st.ContentHash, "the stored file is still known")
	assert.True(t, st.PublishedAt.Equal(now))
	assert.Equal(t, 503, e.count(`SELECT last_http_status FROM cad_state`))

	// A failure on an item never seen creates its state.
	require.NoError(t, e.st.MarkFailed(e.ctx, output.Failure{Source: domain.SourceIFData, Period: "202606", Error: "timeout", Now: now, RetryMaxHours: 168}))
	states, _ = e.st.States(e.ctx, domain.SourceIFData)
	assert.Equal(t, 1, states["202606"].Attempts)
	assert.True(t, states["202606"].NextAttemptAt.Equal(now.Add(time.Hour)))

	// Success clears the schedule.
	f.Item.PublishedAt = now.Add(time.Hour)
	_, err = e.st.SaveFile(e.ctx, f)
	require.NoError(t, err)
	states, _ = e.st.States(e.ctx, src)
	assert.Zero(t, states["202610"].Attempts)
	assert.True(t, states["202610"].NextAttemptAt.IsZero())
}

func ifdataRows(t *testing.T, edit func(m map[string]any) bool) []domain.IFDataRow {
	t.Helper()
	var env struct{ Value []map[string]any }
	require.NoError(t, json.Unmarshal(read(t, jsns+"ifdata_cadastro_202606.json"), &env))
	var keep []map[string]any
	for _, m := range env.Value {
		if edit == nil || edit(m) {
			keep = append(keep, m)
		}
	}
	b, err := json.Marshal(map[string]any{"value": keep})
	require.NoError(t, err)
	rows, err := domain.DecodeIFData(b)
	require.NoError(t, err)
	return rows
}

func TestSaveQuarter_Lifecycle_K18_K20_K21(t *testing.T) {
	e := newEnv(t)
	rows := ifdataRows(t, nil)
	res, err := e.st.SaveQuarter(e.ctx, "202606", rows, e.run, now)
	require.NoError(t, err)
	assert.Equal(t, output.QuarterResult{Inserted: len(rows)}, res)
	assert.Equal(t, "I", e.str(`SELECT situacao FROM cad_ifdata_current WHERE cnpj_raiz = ?`, tmb))
	assert.Equal(t, "S5", e.str(`SELECT sr FROM cad_ifdata_current WHERE cnpj_raiz = ?`, tmb))
	states, _ := e.st.States(e.ctx, domain.SourceIFData)
	assert.Equal(t, domain.StatusDone, states["202606"].Status)

	// Same response: nothing new.
	res, err = e.st.SaveQuarter(e.ctx, "202606", rows, e.run, now)
	require.NoError(t, err)
	assert.Equal(t, output.QuarterResult{Unchanged: len(rows)}, res)

	// K20: TMB changes in place.
	changed := ifdataRows(t, func(m map[string]any) bool {
		if m["CodInst"] == tmb {
			m["Situacao"] = "A"
		}
		return true
	})
	res, err = e.st.SaveQuarter(e.ctx, "202606", changed, e.run, now.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, output.QuarterResult{Inserted: 1, Unchanged: len(rows) - 1}, res)
	assert.Equal(t, "A", e.str(`SELECT situacao FROM cad_ifdata_current WHERE cnpj_raiz = ?`, tmb))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM cad_ifdata_cadastro WHERE cnpj_raiz = ? AND version_status = 'deprecated'`, tmb))
	assert.Equal(t, len(rows)+1, e.count(`SELECT COUNT(*) FROM cad_ifdata_cadastro`))

	// Back to I: the old version is restored, not duplicated.
	res, err = e.st.SaveQuarter(e.ctx, "202606", rows, e.run, now.Add(2*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, res.Restored)
	assert.Equal(t, "I", e.str(`SELECT situacao FROM cad_ifdata_current WHERE cnpj_raiz = ?`, tmb))
	assert.Equal(t, len(rows)+1, e.count(`SELECT COUNT(*) FROM cad_ifdata_cadastro`))

	// K21: TMB disappears; its row is kept with removed_at.
	without := ifdataRows(t, func(m map[string]any) bool { return m["CodInst"] != tmb })
	res, err = e.st.SaveQuarter(e.ctx, "202606", without, e.run, now.Add(3*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, res.Removed)
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM cad_ifdata_cadastro WHERE cnpj_raiz = ? AND version_status = 'current' AND removed_at IS NOT NULL`, tmb))
	assert.Zero(t, e.count(`SELECT COUNT(*) FROM cad_ifdata_current WHERE cnpj_raiz = ?`, tmb))
	// It comes back unchanged: removed_at is cleared.
	_, err = e.st.SaveQuarter(e.ctx, "202606", rows, e.run, now.Add(4*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM cad_ifdata_current WHERE cnpj_raiz = ?`, tmb))

	// K18: an empty response is "empty" for that quarter and removes nothing.
	res, err = e.st.SaveQuarter(e.ctx, "202609", nil, e.run, now)
	require.NoError(t, err)
	assert.Equal(t, output.QuarterResult{}, res)
	states, _ = e.st.States(e.ctx, domain.SourceIFData)
	assert.Equal(t, domain.StatusEmpty, states["202609"].Status)
	assert.Equal(t, domain.StatusDone, states["202606"].Status)
	assert.Equal(t, len(rows), e.count(`SELECT COUNT(*) FROM cad_ifdata_current`))
}

func TestSaveQuarter_DuplicateRollsBack(t *testing.T) {
	e := newEnv(t)
	rows := ifdataRows(t, nil)
	_, err := e.st.SaveQuarter(e.ctx, "202606", append(rows, rows[0]), e.run, now)
	assert.Error(t, err)
	assert.Zero(t, e.count(`SELECT COUNT(*) FROM cad_ifdata_cadastro`))
	assert.Zero(t, e.count(`SELECT COUNT(*) FROM cad_state`))
}

func snap(key, raiz, content string) domain.SnapshotRow {
	raw := json.RawMessage(fmt.Sprintf(`{"k":%q,"v":%q}`, key, content))
	h, _ := domain.CanonicalHash(raw)
	return domain.SnapshotRow{Key: key, CNPJRaiz: raiz, Raw: raw, Hash: h}
}

func TestSaveSnapshot_Lifecycle_K22_K23(t *testing.T) {
	e := newEnv(t)
	yesterday := now.Add(-24 * time.Hour)
	res, err := e.st.SaveSnapshot(e.ctx, domain.SourceBaaS, []domain.SnapshotRow{snap("A|B", "A", "1"), snap("E|F", "E", "1")}, yesterday)
	require.NoError(t, err)
	assert.Equal(t, output.SnapshotResult{Inserted: 2}, res)

	res, err = e.st.SaveSnapshot(e.ctx, domain.SourceBaaS, []domain.SnapshotRow{snap("C|D", "C", "1"), snap("E|F", "E", "2")}, now)
	require.NoError(t, err)
	assert.Equal(t, output.SnapshotResult{Inserted: 1, NewVersions: 1, Removed: 1}, res)
	assert.NotEmpty(t, e.str(`SELECT removed_at FROM cad_snapshot_rows WHERE row_key = 'A|B'`))
	assert.Equal(t, e.str(`SELECT first_seen_at FROM cad_snapshot_rows WHERE row_key = 'C|D'`),
		e.str(`SELECT last_seen_at FROM cad_snapshot_rows WHERE row_key = 'C|D'`))
	assert.Equal(t, 2, e.count(`SELECT COUNT(*) FROM cad_snapshot_rows WHERE row_key = 'E|F'`))
	assert.Contains(t, e.str(`SELECT raw_json FROM cad_snapshot_rows WHERE row_key = 'E|F' AND version_status = 'current'`), `"2"`)

	// K23: an empty response (or a failure, which never reaches the store) removes nothing.
	res, err = e.st.SaveSnapshot(e.ctx, domain.SourceBaaS, nil, now.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, output.SnapshotResult{}, res)
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM cad_snapshot_rows WHERE removed_at IS NOT NULL`))
	states, _ := e.st.States(e.ctx, domain.SourceBaaS)
	assert.Equal(t, domain.StatusEmpty, states[domain.PeriodCurrent].Status)

	// A→B comes back: seen again, not removed any more; other sources untouched.
	res, err = e.st.SaveSnapshot(e.ctx, domain.SourceBaaS, []domain.SnapshotRow{snap("A|B", "A", "1"), snap("C|D", "C", "1"), snap("E|F", "E", "2")}, now.Add(2*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, output.SnapshotResult{Seen: 3}, res, "a key that comes back unchanged is seen again")
	assert.Zero(t, e.count(`SELECT COUNT(*) FROM cad_snapshot_rows WHERE removed_at IS NOT NULL`))

	_, err = e.st.SaveSnapshot(e.ctx, domain.SourceDominios, []domain.SnapshotRow{snap("X|", "X", "1")}, now)
	require.NoError(t, err)
	assert.Equal(t, 3, e.count(`SELECT COUNT(*) FROM cad_snapshot_rows WHERE source = ? AND version_status = 'current'`, domain.SourceBaaS))

	// Real fixture decodes and stores.
	baas, err := domain.DecodeSnapshot(domain.SourceBaaS, read(t, jsns+"baas.json"))
	require.NoError(t, err)
	res, err = e.st.SaveSnapshot(e.ctx, domain.SourceBaaS, baas, now.Add(3*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, len(baas), res.Inserted)
	assert.Equal(t, 3, res.Removed)
}

func TestRuns(t *testing.T) {
	e := newEnv(t)
	var sum domain.RunSummary
	sum.Count(domain.SourceIFData, "202606", domain.StatusDone, "")
	require.NoError(t, e.st.FinishRun(e.ctx, output.RunResult{ID: e.run, Status: domain.RunOK, ItemsChanged: 1,
		RowsInserted: 16, Summary: sum, Finished: now.Add(time.Minute)}))
	assert.Error(t, e.st.FinishRun(e.ctx, output.RunResult{ID: "nope", Status: domain.RunOK, Finished: now}))

	last, err := e.st.LastCheckFinished(e.ctx)
	require.NoError(t, err)
	assert.True(t, last.IsZero(), "no check finished yet")
	stale, err := e.st.StartRun(e.ctx, domain.RunKindCheck, now.Add(time.Hour))
	require.NoError(t, err)
	n, err := e.st.CloseStaleRuns(e.ctx, now.Add(2*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	last, err = e.st.LastCheckFinished(e.ctx)
	require.NoError(t, err)
	assert.True(t, last.Equal(now.Add(2*time.Hour)))
	runs, err := e.st.LatestRuns(e.ctx, 10)
	require.NoError(t, err)
	require.Len(t, runs, 2)
	assert.Equal(t, stale, runs[0].ID)
	assert.Equal(t, domain.RunPartial, runs[0].Status)
	assert.Contains(t, runs[0].Summary, domain.WarnInterrupted)
	assert.Equal(t, domain.RunOK, runs[1].Status)
	assert.Equal(t, 1, runs[1].ItemsSeen)
	assert.Equal(t, 16, runs[1].RowsInserted)
	assert.True(t, runs[1].Finished.Equal(now.Add(time.Minute)))
}

func TestViews_Institution_K26(t *testing.T) {
	e := newEnv(t)
	_, err := e.st.SaveFile(e.ctx, e.sedesSave(domain.SourceUnicadSociedades, "202610", "202610SOCIEDADES.zip", now))
	require.NoError(t, err)
	_, err = e.st.SaveQuarter(e.ctx, "202606", ifdataRows(t, nil), e.run, now)
	require.NoError(t, err)

	in, names, err := e.st.Lookup(e.ctx, tmb)
	require.NoError(t, err)
	require.NotNil(t, in)
	assert.Equal(t, "TMB SOCIEDADE DE CRÉDITO DIRETO S.A.", in.Nome)
	assert.Equal(t, "Sociedade de Crédito Direto", in.Segmento)
	assert.Equal(t, "unicad", in.FonteNome)
	assert.Equal(t, domain.SourceUnicadSociedades, in.UnicadSource)
	assert.True(t, in.EmFuncionamento)
	assert.Equal(t, "I", in.SituacaoIFData)
	assert.Equal(t, "S5", in.SR)
	assert.Equal(t, "202610", in.UnicadLast)
	assert.Equal(t, "202606", in.IFDataLast)
	require.NotEmpty(t, names)

	// A later month without TMB: no longer operating, name still from Unicad.
	_, err = e.st.SaveFile(e.ctx, e.fakeSave(domain.SourceUnicadSociedades, "202611", "nov", sede("00066670", "BEM", 11)))
	require.NoError(t, err)
	in, _, err = e.st.Lookup(e.ctx, tmb)
	require.NoError(t, err)
	assert.False(t, in.EmFuncionamento)
	assert.Equal(t, "TMB SOCIEDADE DE CRÉDITO DIRETO S.A.", in.Nome)

	// Only in IF.data: name and segment come from there.
	var only domain.IFDataRow
	for _, r := range ifdataRows(t, nil) {
		if e.count(`SELECT COUNT(*) FROM cad_unicad_sedes WHERE cnpj_raiz = ?`, r.CNPJRaiz()) == 0 {
			only = r
			break
		}
	}
	require.NotEmpty(t, only.CodInst)
	in, _, err = e.st.Lookup(e.ctx, only.CNPJRaiz())
	require.NoError(t, err)
	require.NotNil(t, in)
	assert.Equal(t, "ifdata", in.FonteNome)
	assert.Equal(t, only.NomeInstituicao, in.Nome)
	assert.False(t, in.EmFuncionamento)

	// Unknown CNPJ raiz.
	in, names, err = e.st.Lookup(e.ctx, "99999999")
	require.NoError(t, err)
	assert.Nil(t, in)
	assert.Nil(t, names)

	// Cooperativas have no segment column: the folder names it.
	_, err = e.st.SaveFile(e.ctx, e.fakeSave(domain.SourceUnicadCooperativas, "202610", "coop", domain.Sede{Sheet: "Plan1", RowNo: 11, CNPJRaiz: "00068987", Nome: "SICOOB ARACREDI"}))
	require.NoError(t, err)
	in, _, err = e.st.Lookup(e.ctx, "00068987")
	require.NoError(t, err)
	assert.Equal(t, "Cooperativa de Crédito", in.Segmento)
	assert.True(t, in.EmFuncionamento)
}

func TestViews_NameHistory_K27(t *testing.T) {
	e := newEnv(t)
	src := domain.SourceUnicadSociedades
	for _, p := range []struct{ period, nome string }{
		{"201001", "ALFA DTVM LTDA"}, {"201012", " alfa dtvm ltda "}, {"201501", "BETA DTVM S.A."}, {"202610", "BETA DTVM S.A."},
	} {
		_, err := e.st.SaveFile(e.ctx, e.fakeSave(src, p.period, p.period, sede("12345678", p.nome, 11)))
		require.NoError(t, err)
	}
	_, names, err := e.st.Lookup(e.ctx, "12345678")
	require.NoError(t, err)
	assert.Equal(t, []output.NameHistory{
		{Nome: "ALFA DTVM LTDA", Fonte: "unicad", First: "201001", Last: "201012"},
		{Nome: "BETA DTVM S.A.", Fonte: "unicad", First: "201501", Last: "202610"},
	}, names)
	in, _, err := e.st.Lookup(e.ctx, "12345678")
	require.NoError(t, err)
	assert.Equal(t, "201001", in.UnicadFirst)
	assert.Equal(t, "BETA DTVM S.A.", in.Nome)
}

func TestSourceStatuses_K29(t *testing.T) {
	e := newEnv(t)
	src := domain.SourceUnicadSociedades
	_, err := e.st.SaveFile(e.ctx, e.fakeSave(src, "202609", "a", sede(tmb, "TMB", 11), sede("1", "X", 12)))
	require.NoError(t, err)
	_, err = e.st.SaveFile(e.ctx, e.fakeSave(src, "202610", "b", sede(tmb, "TMB", 11)))
	require.NoError(t, err)
	require.NoError(t, e.st.MarkFailed(e.ctx, output.Failure{Source: src, Period: "202611", Error: "x", Now: now, RetryMaxHours: 168}))
	_, err = e.st.SaveQuarter(e.ctx, "202609", nil, e.run, now)
	require.NoError(t, err)

	all, err := e.st.SourceStatuses(e.ctx)
	require.NoError(t, err)
	require.Len(t, all, 9)
	by := map[string]output.SourceStatus{}
	for _, s := range all {
		by[s.Source.Name] = s
	}
	soc := by[src]
	assert.Equal(t, map[string]int{"done": 2, "error": 1}, soc.ByStatus)
	assert.Equal(t, "202610", soc.LatestDone)
	assert.Equal(t, 3, soc.Rows)
	assert.True(t, soc.LastFetched.Equal(now))
	assert.Equal(t, map[string]int{"empty": 1}, by[domain.SourceIFData].ByStatus)
	assert.Empty(t, by[domain.SourceIFData].LatestDone)
	assert.Empty(t, by[domain.SourceBaaS].ByStatus)
	assert.True(t, strings.HasPrefix(by[domain.SourceUnicadBancos].Source.Pasta, "Bancos_"))
}
