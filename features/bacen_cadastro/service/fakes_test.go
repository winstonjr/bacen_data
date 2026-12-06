package service_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// ---------- clock ----------

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// ---------- store ----------

type storedFile struct {
	sha  string
	zip  []byte
	item domain.ListItem
}

type fakeStore struct {
	mu         sync.Mutex
	sources    []domain.Source
	settings   map[string]string
	states     map[string]map[string]domain.State
	files      map[[2]string]storedFile
	saves      []output.FileSave
	quarters   map[string][]domain.IFDataRow
	snapshots  map[string][]domain.SnapshotRow
	failures   []output.Failure
	runs       map[string]*output.RunResult
	runKinds   map[string]string
	runOrder   []string
	stale      int
	saveErr    error
	beforeSave func() // called at the start of SaveFile/SaveQuarter
	lookups    []string
}

func newStore() *fakeStore {
	return &fakeStore{
		settings:  map[string]string{},
		states:    map[string]map[string]domain.State{},
		files:     map[[2]string]storedFile{},
		quarters:  map[string][]domain.IFDataRow{},
		snapshots: map[string][]domain.SnapshotRow{},
		runs:      map[string]*output.RunResult{},
		runKinds:  map[string]string{},
	}
}

func (f *fakeStore) SeedMissingSources(_ context.Context, s []domain.Source) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	have := map[string]bool{}
	for _, x := range f.sources {
		have[x.Name] = true
	}
	n := 0
	for _, x := range s {
		if !have[x.Name] {
			f.sources = append(f.sources, x)
			n++
		}
	}
	return n, nil
}

func (f *fakeStore) ListSources(context.Context) ([]domain.Source, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]domain.Source(nil), f.sources...), nil
}

func (f *fakeStore) SeedSettings(_ context.Context, kv map[string]string, _ time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for k, v := range kv {
		if _, ok := f.settings[k]; !ok {
			f.settings[k] = v
			n++
		}
	}
	return n, nil
}

func (f *fakeStore) LoadSettings(context.Context) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for k, v := range f.settings {
		out[k] = v
	}
	return out, nil
}

func (f *fakeStore) set(k, v string) {
	f.mu.Lock()
	f.settings[k] = v
	f.mu.Unlock()
}

func (f *fakeStore) States(_ context.Context, source string) (map[string]domain.State, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]domain.State{}
	for k, v := range f.states[source] {
		out[k] = v
	}
	return out, nil
}

func (f *fakeStore) putState(st domain.State) {
	if f.states[st.Source] == nil {
		f.states[st.Source] = map[string]domain.State{}
	}
	f.states[st.Source][st.Period] = st
}

func (f *fakeStore) state(source, period string) (domain.State, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st, ok := f.states[source][period]
	return st, ok
}

func (f *fakeStore) MarkFailed(_ context.Context, fl output.Failure) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures = append(f.failures, fl)
	st := f.states[fl.Source][fl.Period]
	st.Source, st.Period, st.Status = fl.Source, fl.Period, domain.StatusError
	st.Attempts++
	st.NextAttemptAt = domain.NextAttempt(st.Attempts, fl.Now, fl.RetryMaxHours)
	f.putState(st)
	return nil
}

func (f *fakeStore) SaveFile(ctx context.Context, fs output.FileSave) (output.FileResult, error) {
	if f.beforeSave != nil {
		f.beforeSave()
	}
	if ctx.Err() != nil { // like database/sql: a cancelled transaction rolls back
		return output.FileResult{}, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return output.FileResult{}, f.saveErr
	}
	f.saves = append(f.saves, fs)
	k := [2]string{fs.Source, fs.Period}
	prev, had := f.files[k]
	res := output.FileResult{NewFile: !had || prev.sha != fs.SHA256, NewVersion: had && prev.sha != fs.SHA256}
	f.files[k] = storedFile{sha: fs.SHA256, zip: fs.Zip, item: fs.Item}
	st := domain.State{Source: fs.Source, Period: fs.Period, Status: domain.StatusDone, PublishedAt: fs.Item.PublishedAt,
		Size: fs.Item.Size, ContentHash: fs.SHA256, ParserVersion: fs.ParserVersion}
	if fs.ParseError != "" {
		st.Status = domain.StatusParseError
	} else {
		res.RowsInserted = len(fs.Sedes) + len(fs.Conglomerados)
	}
	f.putState(st)
	return res, nil
}

func (f *fakeStore) ReparseCandidates(_ context.Context, v int) ([]output.StoredFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []output.StoredFile
	for src, m := range f.states {
		for p, st := range m {
			if st.Status != domain.StatusParseError || st.ParserVersion >= v {
				continue
			}
			sf := f.files[[2]string{src, p}]
			out = append(out, output.StoredFile{Source: src, Period: p, Item: sf.item, SHA256: sf.sha, Zip: sf.zip})
		}
	}
	return out, nil
}

func (f *fakeStore) SaveQuarter(ctx context.Context, period string, rows []domain.IFDataRow, _ string, _ time.Time) (output.QuarterResult, error) {
	if f.beforeSave != nil {
		f.beforeSave()
	}
	if ctx.Err() != nil {
		return output.QuarterResult{}, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.quarters[period] = rows
	st := domain.State{Source: domain.SourceIFData, Period: period, Status: domain.StatusDone}
	if len(rows) == 0 {
		st.Status = domain.StatusEmpty
	}
	f.putState(st)
	return output.QuarterResult{Inserted: len(rows)}, nil
}

func (f *fakeStore) SaveSnapshot(_ context.Context, source string, rows []domain.SnapshotRow, _ time.Time) (output.SnapshotResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snapshots[source] = rows
	f.putState(domain.State{Source: source, Period: domain.PeriodCurrent, Status: domain.StatusDone})
	return output.SnapshotResult{Inserted: len(rows)}, nil
}

func (f *fakeStore) StartRun(_ context.Context, kind string, _ time.Time) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := "run-" + strconv.Itoa(len(f.runOrder)+1)
	f.runOrder = append(f.runOrder, id)
	f.runKinds[id] = kind
	return id, nil
}

func (f *fakeStore) FinishRun(_ context.Context, r output.RunResult) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.runKinds[r.ID]; !ok {
		return fmt.Errorf("unknown run %s", r.ID)
	}
	rr := r
	f.runs[r.ID] = &rr
	return nil
}

func (f *fakeStore) CloseStaleRuns(context.Context, time.Time) (int, error) { return f.stale, nil }

func (f *fakeStore) lastRun(kind string) *output.RunResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.runOrder) - 1; i >= 0; i-- {
		if id := f.runOrder[i]; f.runKinds[id] == kind {
			return f.runs[id]
		}
	}
	return nil
}

func (f *fakeStore) countRuns(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, k := range f.runKinds {
		if k == kind {
			n++
		}
	}
	return n
}

func (f *fakeStore) SourceStatuses(context.Context) ([]output.SourceStatus, error) {
	return []output.SourceStatus{{Source: f.sources[0], ByStatus: map[string]int{"done": 1}}}, nil
}

func (f *fakeStore) LatestRuns(context.Context, int) ([]output.RunView, error) {
	return []output.RunView{{ID: "run-1"}}, nil
}

func (f *fakeStore) LastCheckFinished(context.Context) (time.Time, error) { return time.Time{}, nil }

func (f *fakeStore) Lookup(_ context.Context, raiz string) (*output.Institution, []output.NameHistory, error) {
	f.mu.Lock()
	f.lookups = append(f.lookups, raiz)
	f.mu.Unlock()
	if raiz != "65815966" {
		return nil, nil, nil
	}
	return &output.Institution{CNPJRaiz: raiz, Nome: "TMB"}, []output.NameHistory{{Nome: "TMB"}}, nil
}

func (f *fakeStore) CTrab(_ context.Context, raiz string) ([]output.CTrabCurrent, []output.Event, error) {
	if raiz != "65815966" {
		return nil, nil, nil
	}
	return []output.CTrabCurrent{{CNPJ: "65815966000156"}}, []output.Event{{Evento: "credito_trabalhador.habilitacao"}}, nil
}

// ---------- BCB ----------

type fakeBCB struct {
	mu         sync.Mutex
	lists      map[string][]domain.ListItem
	listErr    map[string]error
	files      map[string][]byte
	fileErr    map[string]error
	quarters   map[string][]domain.IFDataRow
	quarterErr map[string]error
	snaps      map[string][]domain.SnapshotRow
	snapErr    map[string]error
	onDownload func(url string)

	listed     []string
	downloaded []string
	asked      []string
	snapped    []string
}

func newBCB() *fakeBCB {
	return &fakeBCB{lists: map[string][]domain.ListItem{}, listErr: map[string]error{}, files: map[string][]byte{},
		fileErr: map[string]error{}, quarters: map[string][]domain.IFDataRow{}, quarterErr: map[string]error{},
		snaps: map[string][]domain.SnapshotRow{}, snapErr: map[string]error{}}
}

func (b *fakeBCB) List(_ context.Context, pasta string) ([]domain.ListItem, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.listed = append(b.listed, pasta)
	if err := b.listErr[pasta]; err != nil {
		return nil, err
	}
	return append([]domain.ListItem(nil), b.lists[pasta]...), nil
}

func (b *fakeBCB) Download(ctx context.Context, url string) ([]byte, error) {
	b.mu.Lock()
	b.downloaded = append(b.downloaded, url)
	hook := b.onDownload
	z, ok := b.files[url]
	err := b.fileErr[url]
	b.mu.Unlock()
	if hook != nil {
		hook(url)
	}
	if ctx.Err() != nil {
		return nil, &output.FetchError{URL: url, Err: ctx.Err()}
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, &output.FetchError{URL: url, Status: 404, Err: errors.New("not found")}
	}
	return z, nil
}

func (b *fakeBCB) Quarter(_ context.Context, period string) ([]domain.IFDataRow, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked = append(b.asked, period)
	if err := b.quarterErr[period]; err != nil {
		return nil, err
	}
	return b.quarters[period], nil
}

func (b *fakeBCB) Snapshot(_ context.Context, source string) ([]domain.SnapshotRow, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.snapped = append(b.snapped, source)
	if err := b.snapErr[source]; err != nil {
		return nil, err
	}
	return b.snaps[source], nil
}

func (b *fakeBCB) calls() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.listed) + len(b.downloaded) + len(b.asked) + len(b.snapped)
}

// ---------- parser ----------

// fakeParser reads synthetic ZIPs: "rows:N" → N rows, "invalid:N" → N rows
// with cnpj_invalid, "extra" → one row and two ignored entries, anything else
// → parse error.
type fakeParser struct {
	version int
	parsed  []string
}

func (p *fakeParser) Version() int { return p.version }

func (p *fakeParser) meta(zip []byte) (int, output.ParseMeta, error) {
	p.parsed = append(p.parsed, string(zip))
	s := string(zip)
	m := output.ParseMeta{Entry: "x.xlsx"}
	switch {
	case strings.HasPrefix(s, "rows:"):
		n, _ := strconv.Atoi(strings.TrimPrefix(s, "rows:"))
		return n, m, nil
	case strings.HasPrefix(s, "invalid:"):
		n, _ := strconv.Atoi(strings.TrimPrefix(s, "invalid:"))
		m.CNPJInvalid = n
		return n, m, nil
	case s == "extra":
		m.ExtraEntries = 2
		return 1, m, nil
	}
	return 0, m, errors.New("zip must contain exactly one .xls or .xlsx")
}

func (p *fakeParser) Sedes(zip []byte) ([]domain.Sede, output.ParseMeta, error) {
	n, m, err := p.meta(zip)
	if err != nil {
		return nil, m, err
	}
	return make([]domain.Sede, n), m, nil
}

func (p *fakeParser) Conglomerados(zip []byte, period string) ([]domain.Conglomerado, output.ParseMeta, error) {
	n, m, err := p.meta(zip)
	if err != nil {
		return nil, m, err
	}
	rows := make([]domain.Conglomerado, n)
	for i := range rows {
		rows[i].TipoConglomerado = domain.ConglomeradoType(period)
	}
	return rows, m, nil
}
