package service_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strconv"
	"sync"
	"time"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
)

// ---------- clock ----------

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { c.t = c.t.Add(time.Second); return c.t }

// ---------- store ----------

type row struct {
	domain.Candidate
	Hash       domain.ContentHash
	Source     domain.Source
	RunID      string
	Current    bool
	Superseded domain.ContentHash
}

type memStore struct {
	mu           sync.Mutex
	feeds        []domain.Feed
	invalid      map[string]error
	settings     map[string]string
	tables       map[string]bool
	items        map[string][]*row // table -> rows
	state        map[string]domain.FeedState
	runs         map[string]*domain.RunResult
	runMeta      map[string]runMeta
	runSeq       int
	viewRebuilds int
}

type runMeta struct {
	Slug string
	Kind domain.RunKind
}

func newMemStore() *memStore {
	return &memStore{
		invalid: map[string]error{}, settings: map[string]string{}, tables: map[string]bool{},
		items: map[string][]*row{}, state: map[string]domain.FeedState{},
		runs: map[string]*domain.RunResult{}, runMeta: map[string]runMeta{},
	}
}

func (m *memStore) SeedIfEmpty(_ context.Context, feeds []domain.Feed, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.feeds) > 0 {
		return false, nil
	}
	m.feeds = append([]domain.Feed(nil), feeds...)
	return true, nil
}

func (m *memStore) List(context.Context) ([]domain.Feed, map[string]error, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv := map[string]error{}
	for k, v := range m.invalid {
		inv[k] = v
	}
	return append([]domain.Feed(nil), m.feeds...), inv, nil
}

func (m *memStore) SeedDefaults(_ context.Context, kv map[string]string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range kv {
		if _, ok := m.settings[k]; !ok {
			m.settings[k] = v
		}
	}
	return nil
}

func (m *memStore) All(context.Context) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]string{}
	for k, v := range m.settings {
		out[k] = v
	}
	return out, nil
}

func (m *memStore) EnsureFeedTable(_ context.Context, f domain.Feed) error {
	if err := domain.ValidateTableName(f.TableName); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tables[f.TableName] = true
	return nil
}

func (m *memStore) RebuildPublicacoesView(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.viewRebuilds++
	return nil
}

func (m *memStore) ApplyBatch(_ context.Context, f domain.Feed, src domain.Source, runID string, compat bool,
	_ time.Time, items []domain.Candidate) ([]output.Applied, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.tables[f.TableName] {
		return nil, fmt.Errorf("no table %s", f.TableName)
	}
	var out []output.Applied
	for _, c := range items {
		h := c.Hash(f.Kind)
		var cur, same *row
		for _, r := range m.items[f.TableName] {
			if r.Key != c.Key {
				continue
			}
			if r.Current {
				cur = r
			}
			if r.Hash == h {
				same = r
			}
		}
		var sv *domain.StoredVersion
		if cur != nil {
			sv = &domain.StoredVersion{Hash: cur.Hash, Source: cur.Source}
		}
		dec := domain.Decide(src, h, sv, same != nil, compat)
		switch dec {
		case domain.DecisionInsert:
			m.items[f.TableName] = append(m.items[f.TableName], &row{Candidate: c, Hash: h, Source: src, RunID: runID, Current: true})
		case domain.DecisionNewVersion:
			cur.Current, cur.Superseded = false, h
			m.items[f.TableName] = append(m.items[f.TableName], &row{Candidate: c, Hash: h, Source: src, RunID: runID, Current: true})
		case domain.DecisionRestore:
			if cur != nil {
				cur.Current, cur.Superseded = false, h
			}
			same.Current, same.Superseded = true, ""
		}
		out = append(out, output.Applied{Key: c.Key, Title: c.Title, Decision: dec})
	}
	return out, nil
}

func (m *memStore) KnownKeys(_ context.Context, f domain.Feed, keys []domain.ItemKey) (map[domain.ItemKey]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := map[domain.ItemKey]bool{}
	for _, k := range keys {
		want[k] = true
	}
	out := map[domain.ItemKey]bool{}
	for _, r := range m.items[f.TableName] {
		if want[r.Key] {
			out[r.Key] = true
		}
	}
	return out, nil
}

func (m *memStore) CountCurrent(_ context.Context, f domain.Feed) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, r := range m.items[f.TableName] {
		if r.Current {
			n++
		}
	}
	return n, nil
}

func (m *memStore) EnsureState(_ context.Context, slug string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.state[slug]; !ok {
		m.state[slug] = domain.FeedState{Slug: slug, Status: domain.BackfillPending}
	}
	return nil
}

func (m *memStore) Get(_ context.Context, slug string) (domain.FeedState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.state[slug]
	if !ok {
		return st, fmt.Errorf("no state %s", slug)
	}
	return st, nil
}

func (m *memStore) SaveBackfill(_ context.Context, st domain.FeedState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur := m.state[st.Slug]
	cur.Status, cur.Cursor, cur.StartedAt, cur.FinishedAt, cur.LastError = st.Status, st.Cursor, st.StartedAt, st.FinishedAt, st.LastError
	m.state[st.Slug] = cur
	return nil
}

func (m *memStore) MarkPolled(_ context.Context, slug string, at time.Time, perr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.state[slug]
	st.LastPolledAt, st.LastError = at, perr
	if perr == "" {
		st.LastSuccessAt = at
	}
	m.state[slug] = st
	return nil
}

func (m *memStore) Start(_ context.Context, slug string, kind domain.RunKind, _ time.Time) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runSeq++
	id := "run-" + strconv.Itoa(m.runSeq)
	m.runs[id] = &domain.RunResult{ID: id, Status: domain.RunRunning}
	m.runMeta[id] = runMeta{Slug: slug, Kind: kind}
	return id, nil
}

func (m *memStore) Finish(_ context.Context, r domain.RunResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := r
	m.runs[r.ID] = &cp
	return nil
}

func (m *memStore) ListStatus(context.Context) ([]domain.FeedStatus, error) { return nil, nil }
func (m *memStore) LatestSummary(context.Context, string) (domain.FeedStatus, error) {
	return domain.FeedStatus{}, nil
}

// helpers for assertions

func (m *memStore) rowsOf(table string) []*row {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]*row(nil), m.items[table]...)
}

func (m *memStore) runsOf(slug string, kind domain.RunKind) []domain.RunResult {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []int
	for id, meta := range m.runMeta {
		if meta.Slug == slug && meta.Kind == kind {
			n, _ := strconv.Atoi(id[len("run-"):])
			ids = append(ids, n)
		}
	}
	sort.Ints(ids)
	var out []domain.RunResult
	for _, n := range ids {
		out = append(out, *m.runs["run-"+strconv.Itoa(n)])
	}
	return out
}

// ---------- outbound fakes ----------

type fakeFetcher struct {
	mu      sync.Mutex
	entries map[string][]output.AtomEntry
	errs    map[string]error
	calls   []string
}

func (f *fakeFetcher) FetchAtom(_ context.Context, url string) ([]output.AtomEntry, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, url)
	if err := f.errs[url]; err != nil {
		var status int
		if fe, ok := err.(*output.FetchError); ok {
			status = fe.Status
		}
		return nil, status, err
	}
	return f.entries[url], 200, nil
}

// fakeHistory serves pages keyed by cursor; "" is the newest page.
type fakeHistory struct {
	mu         sync.Mutex
	pages      map[string]output.HistoryPage
	errAt      map[string]error
	calls      []string
	compatible bool
}

func (h *fakeHistory) Page(_ context.Context, _ domain.Feed, cursor string) (output.HistoryPage, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, cursor)
	if err := h.errAt[cursor]; err != nil {
		return output.HistoryPage{}, err
	}
	p, ok := h.pages[cursor]
	if !ok {
		return output.HistoryPage{Done: true}, nil
	}
	return p, nil
}

func (h *fakeHistory) HashCompatible(domain.Feed) bool { return h.compatible }

type fakeIndex struct {
	feeds []output.IndexFeed
	err   error
}

func (i *fakeIndex) FetchIndex(context.Context) ([]output.IndexFeed, error) { return i.feeds, i.err }

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
