package service_test

import (
	"context"
	"sort"
	"sync"
	"time"

	"bacen/features/bacen_dou/domain"
	"bacen/features/bacen_dou/port/output"
)

type clock struct{ t time.Time }

func (c *clock) Now() time.Time { return c.t }

// fakePortal serves search hits by date and page "PDFs" that are plain text.
type fakePortal struct {
	mu        sync.Mutex
	hits      map[string][]output.SearchHit // term → hits
	pages     map[domain.PageKey]string
	blockAll  bool
	blockPage bool
	fail      map[domain.PageKey]bool
	searches  []string
	fetched   []domain.PageKey
	gap       time.Duration
}

func (f *fakePortal) SetGap(d time.Duration) { f.gap = d }

func (f *fakePortal) Search(_ context.Context, term string, r domain.SearchRange, page int) (output.SearchPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searches = append(f.searches, term+" "+r.From.Format("2006-01-02")+".."+r.To.Format("2006-01-02"))
	if f.blockAll {
		return output.SearchPage{}, &output.FetchError{URL: "consulta", Status: 400, Err: output.ErrBlocked}
	}
	var in []output.SearchHit
	for _, h := range f.hits[term] {
		if !h.Data.Before(r.From) && !h.Data.After(r.To) {
			in = append(in, h)
		}
	}
	res := output.SearchPage{Total: len(in)}
	lo := (page - 1) * 10
	for i := lo; i < len(in) && i < lo+10; i++ {
		res.Hits = append(res.Hits, in[i])
	}
	return res, nil
}

func (f *fakePortal) Page(_ context.Context, k domain.PageKey) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fetched = append(f.fetched, k)
	if f.blockPage {
		return nil, &output.FetchError{URL: "pdf", Err: output.ErrBlocked}
	}
	if f.fail[k] {
		return nil, &output.FetchError{URL: "pdf", Status: 503, Err: context.DeadlineExceeded}
	}
	t, ok := f.pages[k]
	if !ok {
		return nil, &output.FetchError{URL: "pdf", Status: 404, Err: context.Canceled}
	}
	return []byte(t), nil
}

type textExtractor struct{}

func (textExtractor) Text(pdf []byte) (string, error) { return string(pdf), nil }

type page struct {
	sha     string
	text    string
	block   domain.Block
	version int
}

// fakeStore is an in-memory version of the store's semantics.
type fakeStore struct {
	mu           sync.Mutex
	settings     map[string]string
	months       map[string]domain.MonthState
	cands        map[domain.PageKey]*domain.Candidate
	pages        map[domain.PageKey]*page
	runs         map[string]output.RunResult
	kinds        map[string]string
	order        []string
	failedSearch []string
	failedPages  []domain.PageKey
}

func newStore() *fakeStore {
	return &fakeStore{settings: map[string]string{}, months: map[string]domain.MonthState{},
		cands: map[domain.PageKey]*domain.Candidate{}, pages: map[domain.PageKey]*page{}, runs: map[string]output.RunResult{},
		kinds: map[string]string{}}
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

func (f *fakeStore) set(k, v string) { f.mu.Lock(); f.settings[k] = v; f.mu.Unlock() }

func (f *fakeStore) MonthStates(context.Context) (map[string]domain.MonthState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]domain.MonthState{}
	for k, v := range f.months {
		out[k] = v
	}
	return out, nil
}

func (f *fakeStore) refresh(month string, now time.Time, searched bool) {
	total, done := 0, 0
	for _, c := range f.cands {
		if c.Key().Data[:7] == month {
			total++
			if c.Status == domain.CandDone {
				done++
			}
		}
	}
	m := f.months[month]
	m.Month, m.Candidates, m.Fetched = month, total, done
	if searched {
		m.SearchedAt, m.Attempts, m.NextAttemptAt = now, 0, time.Time{}
	}
	switch {
	case m.SearchedAt.IsZero():
		m.Status = domain.MonthPending
	case total == done:
		m.Status = domain.MonthDone
	default:
		m.Status = domain.MonthPartial
	}
	if searched || f.monthsHas(month) {
		f.months[month] = m
	}
}

func (f *fakeStore) monthsHas(m string) bool { _, ok := f.months[m]; return ok }

func (f *fakeStore) add(hits []domain.Candidate) int {
	n := 0
	for _, h := range hits {
		if _, ok := f.cands[h.Key()]; !ok {
			c := h
			c.Status = domain.CandPending
			c.Month = h.Key().Data[:7]
			f.cands[h.Key()] = &c
			n++
		}
	}
	return n
}

func (f *fakeStore) SaveSearch(_ context.Context, month string, hits []domain.Candidate, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.add(hits)
	f.refresh(month, now, true)
	return nil
}

func (f *fakeStore) AddCandidates(_ context.Context, hits []domain.Candidate, now time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := f.add(hits)
	for _, h := range hits {
		f.refresh(h.Key().Data[:7], now, false)
	}
	return n, nil
}

func (f *fakeStore) FailSearch(_ context.Context, month, _ string, now time.Time, maxHours int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failedSearch = append(f.failedSearch, month)
	m := f.months[month]
	m.Month = month
	m.Attempts++
	m.NextAttemptAt = domain.NextAttempt(m.Attempts, now, maxHours)
	if m.SearchedAt.IsZero() {
		m.Status = domain.MonthPending
	}
	f.months[month] = m
	return nil
}

func (f *fakeStore) DueCandidates(_ context.Context, limit int, now time.Time) ([]domain.Candidate, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.Candidate
	for _, c := range f.cands {
		if c.Status == domain.CandPending || (c.Status == domain.CandError && domain.Due(c.NextAttemptAt, now)) {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Key(), out[j].Key()
		if a.Data != b.Data {
			return a.Data < b.Data
		}
		return a.Pagina < b.Pagina
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeStore) FailCandidate(_ context.Context, k domain.PageKey, _ string, _ int, now time.Time, maxHours int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failedPages = append(f.failedPages, k)
	c, ok := f.cands[k]
	if !ok {
		d, _ := time.ParseInLocation("2006-01-02", k.Data, domain.BRT)
		c = &domain.Candidate{Data: d, Jornal: k.Jornal, Pagina: k.Pagina}
		f.cands[k] = c
	}
	c.Status = domain.CandError
	c.Attempts++
	c.NextAttemptAt = domain.NextAttempt(c.Attempts, now, maxHours)
	return nil
}

func (f *fakeStore) PageSHA(_ context.Context, k domain.PageKey) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.pages[k]; ok {
		return p.sha, nil
	}
	return "", nil
}

func (f *fakeStore) PageText(_ context.Context, k domain.PageKey) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.pages[k]; ok {
		return p.text, nil
	}
	return "", nil
}

func (f *fakeStore) SavePage(_ context.Context, p output.PageSave) (output.PageResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var res output.PageResult
	cur, ok := f.pages[p.Key]
	if !ok || cur.sha != p.SHA256 {
		f.pages[p.Key] = &page{sha: p.SHA256, text: p.Text, block: p.Block, version: p.ParserVersion}
		res.NewVersion, res.Decisions = true, len(p.Block.Decisions)
	}
	c, ok := f.cands[p.Key]
	if !ok {
		d, _ := time.ParseInLocation("2006-01-02", p.Key.Data, domain.BRT)
		c = &domain.Candidate{Data: d, Jornal: p.Key.Jornal, Pagina: p.Key.Pagina}
		f.cands[p.Key] = c
	}
	c.Status = domain.CandDone
	f.refresh(p.Key.Data[:7], p.Now, false)
	return res, nil
}

func (f *fakeStore) ReparseCandidates(_ context.Context, version, limit int) ([]output.StoredPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []output.StoredPage
	for k, p := range f.pages {
		if p.block.Relevant && p.version < version {
			sp := output.StoredPage{Key: k, SHA256: p.sha, Text: p.text}
			if p.block.Cut {
				if n, ok := f.pages[domain.PageKey{Data: k.Data, Jornal: k.Jornal, Pagina: k.Pagina + 1}]; ok {
					sp.NextText = n.text
				}
			}
			out = append(out, sp)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeStore) SaveReparse(_ context.Context, sha string, b domain.Block, version int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.pages {
		if p.sha == sha {
			p.block, p.version = b, version
		}
	}
	return nil
}

func (f *fakeStore) StartRun(_ context.Context, kind string, _ time.Time) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := kind + "-" + string(rune('a'+len(f.order)))
	f.order = append(f.order, id)
	f.kinds[id] = kind
	return id, nil
}

func (f *fakeStore) FinishRun(_ context.Context, r output.RunResult) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs[r.ID] = r
	return nil
}

func (f *fakeStore) CloseStaleRuns(context.Context, time.Time) (int, error) { return 0, nil }

func (f *fakeStore) LastFinished(_ context.Context, kind string) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var last time.Time
	for id, r := range f.runs {
		if f.kinds[id] == kind && r.Finished.After(last) {
			last = r.Finished
		}
	}
	return last, nil
}

func (f *fakeStore) Years(context.Context) ([]output.YearStatus, error) {
	return []output.YearStatus{{Year: 2026, Done: 2}}, nil
}
func (f *fakeStore) LatestRuns(context.Context, int) ([]output.RunView, error) {
	return []output.RunView{{ID: "r1"}}, nil
}
func (f *fakeStore) LatestPublication(context.Context) (time.Time, error) {
	return time.Date(2026, 12, 4, 0, 0, 0, 0, domain.BRT), nil
}
func (f *fakeStore) DecisionsByCNPJ(_ context.Context, raiz string) ([]output.DecisionView, error) {
	if raiz != "92874270" {
		return nil, nil
	}
	return []output.DecisionView{{Processo: "317296"}}, nil
}
