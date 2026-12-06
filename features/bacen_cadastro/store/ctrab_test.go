package store_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

func ctRow(raiz, date string) domain.CTrabRow {
	return domain.CTrabRow{CNPJ: raiz + "000199", CNPJRaiz: raiz, Nome: "INST " + raiz, DataHabilitacao: date}
}

// ctSave builds a stored page from rows; the HTML is unique per call content.
func (e *env) ctSave(origin, period, layout string, at time.Time, rows ...domain.CTrabRow) output.CTrabSave {
	e.t.Helper()
	page := domain.CTrabPage{Layout: layout, PageUpdated: at.Format("2006-01-02"), Rows: rows}
	snap, err := page.SnapshotRows(origin)
	require.NoError(e.t, err)
	html := []byte(origin + period + at.String())
	return output.CTrabSave{Period: period, Origin: origin, URL: domain.CTrabURL, Now: at, HTML: html,
		SHA256: domain.BytesHash(html), ParserVersion: 1, Page: page, Rows: snap, RunID: e.run}
}

func (e *env) ctChanges() map[string]string {
	e.t.Helper()
	rows, err := e.db.Read.Query(`SELECT cnpj_raiz, change FROM cad_presence_log ORDER BY id`)
	require.NoError(e.t, err)
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var r, c string
		require.NoError(e.t, rows.Scan(&r, &c))
		out[r] = out[r] + c + " "
	}
	return out
}

func TestCTrab_Lifecycle_T4_T5_T6_T7_T8_T9(t *testing.T) {
	e := newEnv(t)
	d0 := now
	live := func(at time.Time, rows ...domain.CTrabRow) output.CTrabResult {
		t.Helper()
		res, err := e.st.SaveCTrab(e.ctx, e.ctSave(domain.OriginLive, domain.PeriodCurrent, domain.CTrabLayoutV2, at, rows...))
		require.NoError(t, err)
		return res
	}
	exists, err := e.st.CTrabLiveExists(e.ctx)
	require.NoError(t, err)
	assert.False(t, exists)

	// T4: first snapshot.
	res := live(d0, ctRow("11111111", "2025-03-20"), ctRow("22222222", "2025-04-01"), ctRow("33333333", "2025-05-01"))
	assert.Len(t, res.Changes, 3)
	assert.Equal(t, 3, res.Snapshot.Inserted)
	assert.Equal(t, 3, e.count(`SELECT COUNT(*) FROM cad_eventos WHERE evento = 'credito_trabalhador.habilitacao' AND date_kind = 'habilitacao'`))
	assert.Equal(t, "2025-03-20", e.str(`SELECT event_date FROM cad_eventos WHERE cnpj_raiz = '11111111'`))
	assert.Equal(t, 3, e.count(`SELECT COUNT(*) FROM cad_credito_trabalhador_current`))
	assert.Equal(t, domain.StatusDone, e.str(`SELECT status FROM cad_state WHERE source = ? AND period = 'current'`, domain.SourceCTrab))
	exists, err = e.st.CTrabLiveExists(e.ctx)
	require.NoError(t, err)
	assert.True(t, exists)

	// T5: unchanged page → no version, no log row, last_seen_at moves.
	d1 := d0.Add(24 * time.Hour)
	res = live(d1, ctRow("11111111", "2025-03-20"), ctRow("22222222", "2025-04-01"), ctRow("33333333", "2025-05-01"))
	assert.Empty(t, res.Changes)
	assert.Equal(t, 3, res.Snapshot.Seen)
	assert.Equal(t, 3, e.count(`SELECT COUNT(*) FROM cad_presence_log`))

	// T6: 33333333 dropped.
	d2 := d1.Add(24 * time.Hour)
	res = live(d2, ctRow("11111111", "2025-03-20"), ctRow("22222222", "2025-04-01"))
	assert.Equal(t, "appeared disappeared ", e.ctChanges()["33333333"])
	assert.Equal(t, d1.Format("2006-01-02")+"|"+d2.Format("2006-01-02")+"|observado|",
		e.str(`SELECT date_from || '|' || date_to || '|' || date_kind || '|' || COALESCE(event_date, '') FROM cad_eventos
			WHERE cnpj_raiz = '33333333' AND evento = 'credito_trabalhador.descredenciamento'`))
	assert.Equal(t, 2, e.count(`SELECT COUNT(*) FROM cad_credito_trabalhador_current`))

	// T7: back with a new date; T8: 11111111 date corrected; T9: 22222222 contact changed.
	d3 := d2.Add(24 * time.Hour)
	back := ctRow("33333333", "2026-12-08")
	c22 := ctRow("22222222", "2025-04-01")
	c22.Canal = "0800 000"
	res = live(d3, ctRow("11111111", "2025-06-24"), c22, back)
	ch := e.ctChanges()
	assert.Equal(t, "appeared disappeared reappeared ", ch["33333333"])
	assert.Equal(t, "appeared date_changed ", ch["11111111"])
	assert.Equal(t, "appeared ", ch["22222222"], "T9: no event for a contact change")
	assert.Equal(t, 3, res.Snapshot.NewVersions, "date, contact and the comeback")
	assert.Equal(t, "2026-12-08|habilitacao", e.str(`SELECT event_date || '|' || date_kind FROM cad_eventos
		WHERE cnpj_raiz = '33333333' AND evento = 'credito_trabalhador.rehabilitacao'`))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM cad_eventos WHERE cnpj_raiz = '33333333' AND evento = 'credito_trabalhador.descredenciamento'`),
		"the earlier event stays")
	assert.Equal(t, `{"cnpj":"11111111000199","data_habilitacao":"2025-06-24","new":"2025-06-24","old":"2025-03-20"}`,
		e.str(`SELECT detail_json FROM cad_presence_log WHERE change = 'date_changed'`))
	assert.Equal(t, "2025-06-24", e.str(`SELECT event_date FROM cad_eventos WHERE evento = 'credito_trabalhador.data_alterada'`))
	// The habilitação event keeps the first published date.
	assert.Equal(t, "2025-03-20", e.str(`SELECT event_date FROM cad_eventos WHERE cnpj_raiz = '11111111' AND evento = 'credito_trabalhador.habilitacao'`))
}

func TestCTrab_TruncatedAndEmpty_T10(t *testing.T) {
	e := newEnv(t)
	var rows []domain.CTrabRow
	for _, r := range []string{"11111111", "22222222", "33333333", "44444444", "55555555"} {
		rows = append(rows, ctRow(r, "2025-03-20"))
	}
	_, err := e.st.SaveCTrab(e.ctx, e.ctSave(domain.OriginLive, domain.PeriodCurrent, domain.CTrabLayoutV2, now, rows...))
	require.NoError(t, err)
	_, err = e.st.SaveCTrab(e.ctx, e.ctSave(domain.OriginLive, domain.PeriodCurrent, domain.CTrabLayoutV2, now.Add(time.Hour), rows[:2]...))
	assert.ErrorIs(t, err, domain.ErrTruncatedPage)
	_, err = e.st.SaveCTrab(e.ctx, e.ctSave(domain.OriginLive, domain.PeriodCurrent, domain.CTrabLayoutV2, now.Add(time.Hour)))
	assert.ErrorIs(t, err, domain.ErrEmptyPage)
	assert.Equal(t, 5, e.count(`SELECT COUNT(*) FROM cad_credito_trabalhador_current`), "nothing removed")
	assert.Equal(t, 5, e.count(`SELECT COUNT(*) FROM cad_presence_log`))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM cad_html_pages`), "rejected pages are not kept")
}

func TestCTrab_ParseError_T2(t *testing.T) {
	e := newEnv(t)
	s := e.ctSave(domain.OriginLive, domain.PeriodCurrent, domain.CTrabLayoutV2, now)
	s.Page, s.Rows, s.ParseError = domain.CTrabPage{}, nil, "unexpected header: [\"x\"]"
	_, err := e.st.SaveCTrab(e.ctx, s)
	require.NoError(t, err)
	assert.Equal(t, domain.StatusParseError, e.str(`SELECT status FROM cad_state WHERE source = ?`, domain.SourceCTrab))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM cad_html_pages WHERE parse_error IS NOT NULL AND layout IS NULL`))
	assert.Zero(t, e.count(`SELECT COUNT(*) FROM cad_snapshot_rows WHERE source = ?`, domain.SourceCTrab))
	exists, err := e.st.CTrabLiveExists(e.ctx)
	require.NoError(t, err)
	assert.False(t, exists, "a page that failed to parse is not a live snapshot")
}

func TestCTrab_WaybackThenLive_T11_T12_T13(t *testing.T) {
	e := newEnv(t)
	c1 := time.Date(2025, 4, 25, 20, 13, 8, 0, time.UTC)
	c2 := time.Date(2026, 11, 25, 4, 17, 28, 0, time.UTC)

	// v1: names only, roots from name resolution (done by the service).
	v1 := []domain.CTrabRow{
		{Nome: "BANCO MASTER S.A", CNPJRaiz: "33923798"},
		{Nome: "321 SCD", CNPJRaiz: "54647259"},
		{Nome: "COOPERTIVA Y", Flags: []string{domain.FlagNameUnresolved}},
	}
	res, err := e.st.SaveCTrab(e.ctx, e.ctSave(domain.OriginWayback, "wb:20250425201308", domain.CTrabLayoutV1, c1, v1...))
	require.NoError(t, err)
	assert.Len(t, res.Changes, 2, "T12: only resolved names get events")

	// v2 capture: Master gone, 321 with its date, a new one.
	_, err = e.st.SaveCTrab(e.ctx, e.ctSave(domain.OriginWayback, "wb:20261125041728", domain.CTrabLayoutV2, c2,
		ctRow("54647259", "2025-03-20"), ctRow("10664513", "2025-03-20")))
	require.NoError(t, err)

	// T13: the removal is a window between the captures.
	assert.Equal(t, "2025-04-25|2026-11-25|wayback", e.str(`SELECT date_from || '|' || date_to || '|' || origin FROM cad_eventos
		WHERE cnpj_raiz = '33923798' AND evento = 'credito_trabalhador.descredenciamento'`))
	// The 2025 habilitação of 321 gets its date from the later v2 row.
	assert.Equal(t, "2025-03-20|2025-04-25T20:13:08.000000000Z", e.str(`SELECT event_date || '|' || observed_at FROM cad_eventos
		WHERE cnpj_raiz = '54647259' AND evento = 'credito_trabalhador.habilitacao'`))
	assert.Equal(t, "appeared ", e.ctChanges()["54647259"], "v1 → v2 key change is not a removal")
	exists, err := e.st.CTrabLiveExists(e.ctx)
	require.NoError(t, err)
	assert.False(t, exists)

	// First live snapshot: unchanged rows are seen, not new.
	res, err = e.st.SaveCTrab(e.ctx, e.ctSave(domain.OriginLive, domain.PeriodCurrent, domain.CTrabLayoutV2, now,
		ctRow("54647259", "2025-03-20"), ctRow("10664513", "2025-03-20")))
	require.NoError(t, err)
	assert.Empty(t, res.Changes)
	assert.Equal(t, 2, res.Snapshot.Seen, "the same row from Wayback and live is one version")

	// cad_instituicao columns.
	insertSede(t, e, "54647259", "33923798")
	assert.Equal(t, "1|2025-03-20", e.str(`SELECT credito_trabalhador || '|' || credito_trabalhador_desde FROM cad_instituicao WHERE cnpj_raiz = '54647259'`))
	assert.Equal(t, "0|", e.str(`SELECT credito_trabalhador || '|' || COALESCE(credito_trabalhador_desde, '') FROM cad_instituicao WHERE cnpj_raiz = '33923798'`))

	// T16: status row and lookup reads.
	all, err := e.st.SourceStatuses(e.ctx)
	require.NoError(t, err)
	var ct output.SourceStatus
	for _, st := range all {
		if st.Source.Name == domain.SourceCTrab {
			ct = st
		}
	}
	assert.Equal(t, 2, ct.Rows)
	assert.Equal(t, "2026-12-06", ct.PageUpdated)
	assert.Equal(t, ct.PageUpdated, ct.LatestDone)
	assert.Equal(t, 1, ct.Unresolved)
	assert.Equal(t, 3, ct.ByStatus[domain.StatusDone])

	in, _, err := e.st.Lookup(e.ctx, "54647259")
	require.NoError(t, err)
	assert.True(t, in.CreditoTrabalhador)
	assert.Equal(t, "2025-03-20", in.CreditoTrabalhadorDesde)
	cur, events, err := e.st.CTrab(e.ctx, "54647259")
	require.NoError(t, err)
	require.Len(t, cur, 1)
	assert.Equal(t, "54647259000199", cur[0].CNPJ)
	assert.Equal(t, "2025-03-20", cur[0].DataHabilitacao)
	require.Len(t, events, 1)
	assert.Equal(t, "credito_trabalhador.habilitacao", events[0].Evento)
	assert.Equal(t, "wayback", events[0].Origin)
	cur, events, err = e.st.CTrab(e.ctx, "33923798")
	require.NoError(t, err)
	assert.Empty(t, cur)
	require.Len(t, events, 2)
	assert.Equal(t, "credito_trabalhador.descredenciamento", events[1].Evento)
	assert.Equal(t, "2025-04-25", events[1].DateFrom)
}

func TestCTrab_Names(t *testing.T) {
	e := newEnv(t)
	insertSede(t, e, "33923798")
	names, err := e.st.CTrabNames(e.ctx)
	require.NoError(t, err)
	assert.Contains(t, names, [2]string{"33923798", "INST 33923798"})
}

// insertSede stores one Unicad file with these roots so they exist in cad_instituicao
// and cad_nome_historico.
func insertSede(t *testing.T, e *env, raizes ...string) {
	t.Helper()
	var rows []domain.Sede
	for i, r := range raizes {
		rows = append(rows, domain.Sede{CNPJRaiz: r, Nome: "INST " + r, RowNo: i + 1})
	}
	_, err := e.st.SaveFile(e.ctx, e.fakeSave(domain.SourceUnicadBancos, "202610", "zip", rows...))
	require.NoError(t, err)
}
