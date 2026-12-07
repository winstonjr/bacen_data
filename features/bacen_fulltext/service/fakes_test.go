package service_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/output"
	"bacen/features/bacen_fulltext/service"
)

var t0 = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

// ---------- clock ----------

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *fakeClock) Add(d time.Duration) { c.mu.Lock(); c.now = c.now.Add(d); c.mu.Unlock() }

// ---------- store ----------

type saveCall struct {
	Src      string
	Ref      domain.DocRef
	V        output.DocVersion
	Finalize bool
}

type fileCall struct {
	Ref domain.DocRef
	Ep  domain.Endpoint
	V   output.FileVersion
}

type failCall struct {
	Ref domain.DocRef
	F   output.Failure
}

type headRec struct {
	keys []string
	last time.Time
}

type fakeStore struct {
	sources     []domain.Source
	invalid     map[string]error
	settings    map[string]string
	contractErr error
	viewSources int

	pending      map[string][]output.QueueItem
	pendingCalls []output.QueueParams

	docHash   map[string]string // item -> current hash (for SaveResult)
	saves     []saveCall
	files     []fileCall
	failures  []failCall
	saveErr   error
	ensured   []string
	contracts []string

	heads   map[string]headRec
	stored  map[string]bool // slug|item with an ft_state row
	marked  []string
	putHead map[string][]string

	runs    map[string]output.RunResult
	started []string

	progress map[string]output.SourceProgress
	latest   []output.RunView
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		sources: domain.SeedSources(), settings: domain.DefaultSettingsMap(),
		pending: map[string][]output.QueueItem{}, docHash: map[string]string{},
		heads: map[string]headRec{}, stored: map[string]bool{}, putHead: map[string][]string{},
		runs: map[string]output.RunResult{}, progress: map[string]output.SourceProgress{},
	}
}

func (f *fakeStore) SeedSourcesIfEmpty(context.Context, []domain.Source) (bool, error) {
	return false, nil
}
func (f *fakeStore) ListSources(context.Context) ([]domain.Source, map[string]error, error) {
	return f.sources, f.invalid, nil
}
func (f *fakeStore) RebuildDocumentosView(_ context.Context, sources []domain.Source) error {
	f.viewSources = len(sources)
	return nil
}

func (f *fakeStore) EnsureTables(_ context.Context, s domain.Source) error {
	f.ensured = append(f.ensured, s.FeedSlug)
	return nil
}
func (f *fakeStore) CheckFeedContract(_ context.Context, s domain.Source) error {
	f.contracts = append(f.contracts, s.FeedSlug)
	return f.contractErr
}
func (f *fakeStore) SeedSettingsIfEmpty(context.Context, map[string]string, time.Time) (bool, error) {
	return false, nil
}
func (f *fakeStore) LoadSettings(context.Context) (map[string]string, error) { return f.settings, nil }

func (f *fakeStore) Pending(_ context.Context, s domain.Source, p output.QueueParams) ([]output.QueueItem, error) {
	f.pendingCalls = append(f.pendingCalls, p)
	items := f.pending[s.FeedSlug]
	if len(items) > p.Limit {
		items = items[:p.Limit]
	}
	return items, nil
}
func (f *fakeStore) PendingCount(_ context.Context, s domain.Source, _ output.QueueParams) (int, error) {
	return len(f.pending[s.FeedSlug]), nil
}

func (f *fakeStore) SaveDocument(_ context.Context, s domain.Source, ref domain.DocRef, v output.DocVersion, fin bool) (output.SaveResult, error) {
	if f.saveErr != nil {
		return output.SaveResult{}, f.saveErr
	}
	f.saves = append(f.saves, saveCall{Src: s.FeedSlug, Ref: ref, V: v, Finalize: fin})
	if fin {
		f.stored[s.FeedSlug+"|"+ref.ItemKey] = true
	}
	return f.version(ref.ItemKey, v.Hash), nil
}
func (f *fakeStore) SaveFile(_ context.Context, s domain.Source, ref domain.DocRef, ep domain.Endpoint, v output.FileVersion) (output.SaveResult, error) {
	f.files = append(f.files, fileCall{Ref: ref, Ep: ep, V: v})
	f.stored[s.FeedSlug+"|"+ref.ItemKey] = true
	return f.version("file:"+ref.ItemKey, v.Hash), nil
}
func (f *fakeStore) version(key, hash string) output.SaveResult {
	cur, ok := f.docHash[key]
	f.docHash[key] = hash
	switch {
	case !ok:
		return output.SaveResult{Inserted: true}
	case cur == hash:
		return output.SaveResult{}
	default:
		return output.SaveResult{Inserted: true, NewVersion: true}
	}
}
func (f *fakeStore) MarkFailed(_ context.Context, ref domain.DocRef, fl output.Failure) error {
	f.failures = append(f.failures, failCall{Ref: ref, F: fl})
	return nil
}

func (f *fakeStore) Head(_ context.Context, slug string) ([]string, time.Time, bool, error) {
	h, ok := f.heads[slug]
	return h.keys, h.last, ok, nil
}
func (f *fakeStore) PutHead(_ context.Context, slug string, head []string, _ int, now time.Time) error {
	f.putHead[slug] = head
	f.heads[slug] = headRec{keys: head, last: now}
	return nil
}
func (f *fakeStore) MarkChanged(_ context.Context, slug string, keys []string, _ time.Time) ([]string, []string, error) {
	var marked, ignored []string
	for _, k := range keys {
		if f.stored[slug+"|"+k] {
			marked = append(marked, k)
			f.marked = append(f.marked, slug+"|"+k)
		} else {
			ignored = append(ignored, k)
		}
	}
	return marked, ignored, nil
}

func (f *fakeStore) StartRun(_ context.Context, kind string, _ time.Time) (string, error) {
	id := fmt.Sprintf("run-%d", len(f.started)+1)
	f.started = append(f.started, kind)
	f.runs[id] = output.RunResult{ID: id, Status: domain.RunRunning}
	return id, nil
}
func (f *fakeStore) FinishRun(_ context.Context, r output.RunResult) error {
	if _, ok := f.runs[r.ID]; !ok {
		return errors.New("unknown run")
	}
	f.runs[r.ID] = r
	return nil
}
func (f *fakeStore) Progress(_ context.Context, s domain.Source, _ output.QueueParams) (output.SourceProgress, error) {
	return f.progress[s.FeedSlug], nil
}
func (f *fakeStore) LatestRuns(_ context.Context, n int) ([]output.RunView, error) {
	return f.latest, nil
}

// ---------- BCB ----------

type fakeContent struct {
	docs  map[string]*domain.Content // ep|tipo|numero
	errs  map[string]error
	calls []string
	// cancel is called after the n-th call when set (S06).
	cancelAfter int
	cancel      context.CancelFunc
}

func (c *fakeContent) Fetch(_ context.Context, ep domain.Endpoint, tipo, numero string) (*domain.Content, error) {
	key := string(ep) + "|" + tipo + "|" + numero
	c.calls = append(c.calls, key)
	if c.cancel != nil && len(c.calls) == c.cancelAfter {
		c.cancel()
	}
	if err := c.errs[key]; err != nil {
		return nil, err
	}
	return c.docs[key], nil
}

type fakePDF struct {
	files map[string][]byte // item|name
	err   error
	calls []string
}

func (p *fakePDF) Fetch(_ context.Context, item, name string) ([]byte, string, error) {
	p.calls = append(p.calls, item+"|"+name)
	u := "https://normativos.example/" + item + "/" + name
	if p.err != nil {
		return nil, u, p.err
	}
	b, ok := p.files[item+"|"+name]
	if !ok {
		return nil, u, &output.FetchError{URL: u, Status: 404}
	}
	return b, u, nil
}

type fakeFeed struct {
	listing map[string][]string
	errs    map[string]error
	calls   []string
}

func (f *fakeFeed) Page(_ context.Context, slug string, start, size int) ([]string, error) {
	f.calls = append(f.calls, fmt.Sprintf("%s@%d", slug, start))
	if err := f.errs[slug]; err != nil {
		return nil, err
	}
	l := f.listing[slug]
	if start >= len(l) {
		return []string{}, nil
	}
	return l[start:min(start+size, len(l))], nil
}

// ---------- harness ----------

type harness struct {
	st      *fakeStore
	content *fakeContent
	pdf     *fakePDF
	feed    *fakeFeed
	clock   *fakeClock
	svc     *service.Service
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		st:      newFakeStore(),
		content: &fakeContent{docs: map[string]*domain.Content{}, errs: map[string]error{}},
		pdf:     &fakePDF{files: map[string][]byte{}},
		feed:    &fakeFeed{listing: map[string][]string{}, errs: map[string]error{}},
		clock:   &fakeClock{now: t0},
	}
	svc, err := service.New(service.Deps{
		Clock: h.clock, Sources: h.st, Settings: h.st, Queue: h.st, Docs: h.st, Changes: h.st,
		Runs: h.st, Progress: h.st, Content: h.content, PDFs: h.pdf, ChangeFeed: h.feed,
		Log:             slog.New(slog.NewTextHandler(io.Discard, nil)),
		RequestInterval: func() time.Duration { return time.Second },
	})
	require.NoError(t, err)
	h.svc = svc
	return h
}

// fixture loads a captured document.
func fixture(t *testing.T, file string) *domain.Content {
	t.Helper()
	b, err := os.ReadFile("../adapter/output/testdata/content/" + file)
	require.NoError(t, err)
	c, err := domain.DecodeContent(b)
	require.NoError(t, err)
	return c
}

// serve registers a document under its endpoint.
func (h *harness) serve(ep domain.Endpoint, tipo, numero string, c *domain.Content) {
	h.content.docs[string(ep)+"|"+tipo+"|"+numero] = c
}

// queue adds a pending JSON feed row.
func (h *harness) queue(slug, key, tipo, numero, dept string, tier int, published time.Time) {
	raw := fmt.Sprintf(`{"TipodoNormativoOWSCHCS":%q,"NumeroOWSNMBR":"%s.0000000000","ResponsavelOWSText":%q}`, tipo, numero, dept)
	h.st.pending[slug] = append(h.st.pending[slug], output.QueueItem{
		Row:  domain.FeedRow{ItemKey: key, ContentHash: "src-" + key, RawFormat: domain.RawFormatJSON, Raw: raw, PublishedAt: published},
		Tier: tier, Changed: tier == domain.TierChanged,
	})
	sort.SliceStable(h.st.pending[slug], func(a, b int) bool { return h.st.pending[slug][a].Tier < h.st.pending[slug][b].Tier })
}

func (h *harness) onlyRun(t *testing.T) output.RunResult {
	t.Helper()
	require.Len(t, h.st.runs, 1)
	for _, r := range h.st.runs {
		return r
	}
	return output.RunResult{}
}
