package domain

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidCNPJ(t *testing.T) {
	for _, ok := range []string{"54647259000158", "33264668000286", "15124464001159"} {
		assert.True(t, ValidCNPJ(ok), ok)
	}
	for _, bad := range []string{"54647259000159", "11111111111111", "5464725900015", "5464725900015x", ""} {
		assert.False(t, ValidCNPJ(bad), bad)
	}
}

func TestNormalizeName_F11(t *testing.T) {
	for _, pair := range [][2]string{
		{"BANCO MASTER S.A", "Banco Master S/A"},
		{"BANCO MASTER S.A.", "banco master sa"},
		{"ZIPDIN SOLUÇÕES DIGITAS SOCIEDADE DE CRÉDITO DIRETO SA", "Zipdin Soluções Digitas Sociedade de Crédito Direto S/A"},
		{"COOPERATIVA DE CRÉDITO LTDA", "Cooperativa de Credito"},
	} {
		assert.Equal(t, NormalizeName(pair[0]), NormalizeName(pair[1]), pair[0])
	}
	assert.Equal(t, "COOPERATIVASAPIRANGA", NormalizeName("Cooperativa Sapiranga"), "SA inside a word stays")
}

func TestResolveNames_T12(t *testing.T) {
	idx := BuildNameIndex([][2]string{
		{"33923798", "BANCO MASTER S.A."}, {"33923798", "Banco Master S/A"},
		{"11111111", "COOP X"}, {"22222222", "COOP X LTDA"},
	})
	assert.Equal(t, []string{"33923798"}, idx[NormalizeName("banco master")])
	rows := []CTrabRow{{Nome: "BANCO MASTER S.A"}, {Nome: "COOP X"}, {Nome: "COOPERTIVA Y"}, {Nome: "Kept", CNPJRaiz: "99999999"}}
	assert.Equal(t, 2, ResolveNames(rows, idx))
	assert.Equal(t, "33923798", rows[0].CNPJRaiz)
	assert.Equal(t, "", rows[1].CNPJRaiz)
	assert.True(t, rows[1].HasFlag(FlagNameAmbiguous))
	assert.True(t, rows[2].HasFlag(FlagNameUnresolved))
	assert.Equal(t, "99999999", rows[3].CNPJRaiz)
}

func TestSnapshotRows_KeysAndHash(t *testing.T) {
	r := CTrabRow{CNPJ: "54647259000158", CNPJRaiz: "54647259", Nome: "321 SCD", DataHabilitacao: "2025-03-20"}
	live, err := CTrabPage{Layout: CTrabLayoutV2, Rows: []CTrabRow{r}}.SnapshotRows(OriginLive)
	require.NoError(t, err)
	wb, err := CTrabPage{Layout: CTrabLayoutV2, Rows: []CTrabRow{r}}.SnapshotRows(OriginWayback)
	require.NoError(t, err)
	assert.Equal(t, "54647259000158", live[0].Key)
	assert.Equal(t, "54647259", live[0].CNPJRaiz)
	assert.Equal(t, live[0].Hash, wb[0].Hash, "origin is not hashed")
	var m map[string]any
	require.NoError(t, json.Unmarshal(wb[0].Raw, &m))
	assert.Equal(t, "wayback", m["origin"])
	assert.Equal(t, "v2", m["layout"])

	r2 := r
	r2.Canal = "0800" // T9: a contact change is a new version
	v2, _ := CTrabPage{Layout: CTrabLayoutV2, Rows: []CTrabRow{r2}}.SnapshotRows(OriginLive)
	assert.NotEqual(t, live[0].Hash, v2[0].Hash)

	old, err := CTrabPage{Layout: CTrabLayoutV1, Rows: []CTrabRow{{Nome: "Banco Master S/A"}}}.SnapshotRows(OriginWayback)
	require.NoError(t, err)
	assert.Equal(t, "nome:BANCOMASTER", old[0].Key)

	_, err = CTrabPage{Layout: CTrabLayoutV2, Rows: []CTrabRow{r, r}}.SnapshotRows(OriginLive)
	assert.ErrorContains(t, err, "duplicate")
}

func row(raiz, date string) CTrabRow {
	return CTrabRow{CNPJ: raiz + "000100", CNPJRaiz: raiz, Nome: raiz, DataHabilitacao: date}
}

func changes(cs []PresenceChange) map[string]string {
	out := map[string]string{}
	for _, c := range cs {
		out[c.CNPJRaiz] = c.Change
	}
	return out
}

func TestDiff_T4_T6_T7_T8(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	now := t0.Add(24 * time.Hour)

	// T4: first snapshot.
	first := Diff(PresencePrev{}, []CTrabRow{row("11111111", "2025-03-20"), row("22222222", ""), {Nome: "no root"}}, now)
	assert.Equal(t, map[string]string{"11111111": ChangeAppeared, "22222222": ChangeAppeared}, changes(first))
	assert.True(t, first[0].PrevObservedAt.IsZero())
	assert.Equal(t, "2025-03-20", first[0].Detail["data_habilitacao"])

	prev := PresencePrev{
		Present:        map[string]bool{"AAAAAAAA": true, "BBBBBBBB": true, "CCCCCCCC": true, "MMMMMMMM": true},
		EverSeen:       map[string]bool{"AAAAAAAA": true, "BBBBBBBB": true, "CCCCCCCC": true, "MMMMMMMM": true, "DDDDDDDD": true},
		LastDate:       map[string]string{"MMMMMMMM": "2025-03-27", "CCCCCCCC": "2025-05-01", "DDDDDDDD": "2025-01-01"},
		PrevObservedAt: t0,
	}
	got := Diff(prev, []CTrabRow{row("AAAAAAAA", ""), row("BBBBBBBB", ""), row("MMMMMMMM", "2025-06-24"), row("DDDDDDDD", "2026-12-05")}, now)
	assert.Equal(t, map[string]string{
		"CCCCCCCC": ChangeDisappeared, // T6
		"DDDDDDDD": ChangeReappeared,  // T7
		"MMMMMMMM": ChangeDateChanged, // T8
	}, changes(got))
	for _, c := range got {
		assert.Equal(t, t0, c.PrevObservedAt)
		assert.Equal(t, now, c.ObservedAt)
		switch c.CNPJRaiz {
		case "MMMMMMMM":
			assert.Equal(t, map[string]string{"cnpj": "MMMMMMMM000100", "data_habilitacao": "2025-06-24", "old": "2025-03-27", "new": "2025-06-24"}, c.Detail)
		case "CCCCCCCC":
			assert.Equal(t, "2025-05-01", c.Detail["data_habilitacao"])
		case "DDDDDDDD":
			assert.Equal(t, "2026-12-05", c.Detail["new"])
		}
	}

	// T5/T9: same roots and dates → no change.
	assert.Empty(t, Diff(PresencePrev{Present: map[string]bool{"AAAAAAAA": true}, EverSeen: map[string]bool{"AAAAAAAA": true},
		LastDate: map[string]string{"AAAAAAAA": "2025-01-01"}}, []CTrabRow{row("AAAAAAAA", "2025-01-01")}, now))
	// A date that becomes known (v1 → v2) is not a change.
	assert.Empty(t, Diff(PresencePrev{Present: map[string]bool{"AAAAAAAA": true}, EverSeen: map[string]bool{"AAAAAAAA": true}},
		[]CTrabRow{row("AAAAAAAA", "2025-01-01")}, now))
}

func TestPageRoots_BranchAndMatriz(t *testing.T) {
	m := PageRoots([]CTrabRow{row("11111111", "2025-05-01"), {CNPJ: "11111111000299", CNPJRaiz: "11111111", DataHabilitacao: "2025-03-01"}})
	assert.Equal(t, "2025-03-01", m["11111111"].DataHabilitacao)
}

func TestGuardPage_T10(t *testing.T) {
	assert.NoError(t, GuardPage(0, 3))
	assert.NoError(t, GuardPage(163, 82))
	assert.ErrorIs(t, GuardPage(163, 40), ErrTruncatedPage)
	assert.ErrorIs(t, GuardPage(0, 0), ErrEmptyPage)
	assert.ErrorIs(t, GuardPage(163, 0), ErrEmptyPage)
}

func periods(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Period)
	}
	return out
}

func TestCTrabQueue_T11_T15(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	base := CTrabQueueInput{Wayback: true, RetryMaxHours: 168, Now: now, States: map[string]State{}}

	// T11: no live snapshot → captures oldest first, live held back.
	in := base
	in.Captures = []string{"20261125041728", "20250425201308"}
	items, warns := CTrabQueue(in)
	assert.Equal(t, []string{"wb:20250425201308", "wb:20261125041728"}, periods(items))
	assert.Equal(t, ReasonBackfill, items[0].Reason)
	assert.Empty(t, warns)

	// CDX failed → nothing, not even live.
	in = base
	items, _ = CTrabQueue(in)
	assert.Empty(t, items)

	// Captures resolved (done / parse_error) → live.
	in = base
	in.Captures = []string{"20250425201308", "20261125041728"}
	in.States = map[string]State{"wb:20250425201308": {Status: StatusParseError}, "wb:20261125041728": {Status: StatusDone}}
	items, _ = CTrabQueue(in)
	assert.Equal(t, []string{PeriodCurrent}, periods(items))
	assert.Equal(t, ReasonSnapshot, items[0].Reason)

	// A failing capture waits for backoff and holds live back; given up after the cap.
	in.States = map[string]State{"wb:20250425201308": {Status: StatusDone},
		"wb:20261125041728": {Status: StatusError, Attempts: 2, NextAttemptAt: now.Add(time.Hour)}}
	items, _ = CTrabQueue(in)
	assert.Empty(t, items)
	in.States["wb:20261125041728"] = State{Status: StatusError, Attempts: 9, NextAttemptAt: now.Add(time.Hour)}
	items, warns = CTrabQueue(in)
	assert.Equal(t, []string{PeriodCurrent}, periods(items))
	assert.Equal(t, []string{WarnWaybackGivenUp + "20261125041728"}, warns)

	// T15: live exists → no capture, warning.
	in = base
	in.LiveExists = true
	in.Captures = []string{"20250425201308"}
	items, warns = CTrabQueue(in)
	assert.Equal(t, []string{PeriodCurrent}, periods(items))
	assert.Equal(t, []string{WarnWaybackSkipped}, warns)
	assert.False(t, in.CTrabWaybackPending())

	// Backfill off: live only; live in error waits for its backoff (T10).
	in = base
	in.Wayback = false
	items, _ = CTrabQueue(in)
	assert.Equal(t, []string{PeriodCurrent}, periods(items))
	in.States = map[string]State{PeriodCurrent: {Status: StatusError, NextAttemptAt: now.Add(time.Hour)}}
	items, _ = CTrabQueue(in)
	assert.Empty(t, items)
}

func TestSortItems_BackfillFirst(t *testing.T) {
	items := []Item{
		{Source: SourceIFData, Period: "202606", Reason: ReasonNew},
		{Source: SourceCTrab, Period: PeriodCurrent, Reason: ReasonSnapshot},
		{Source: SourceCTrab, Period: "wb:20261125041728", Reason: ReasonBackfill},
		{Source: SourceCTrab, Period: "wb:20250425201308", Reason: ReasonBackfill},
	}
	SortItems(items)
	assert.Equal(t, []string{"wb:20250425201308", "wb:20261125041728", PeriodCurrent, "202606"}, periods(items))
}
