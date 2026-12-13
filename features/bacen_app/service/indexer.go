package service

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
	"bacen/features/bacen_app/port/output"
)

// IndexVersion is the version of the search and mention rules. Raising it
// rebuilds both indexes from scratch (§4.8).
const IndexVersion = 1

// IndexHealth implements input.IndexStatus.
func (s *Service) IndexHealth(ctx context.Context) (input.IndexHealth, error) {
	h := input.IndexHealth{CodeVersion: IndexVersion}
	var err error
	if h.State, h.Found, err = s.d.Index.IndexState(ctx); err != nil {
		return h, err
	}
	if s.d.IndexHealth != nil {
		h.LastIndexedAt, err = s.d.IndexHealth.LastIndexedAt(ctx)
	}
	return h, err
}

// IndexBatch is how many documents are written per transaction.
const IndexBatch = 500

// Index implements input.Indexer: indexes new or changed documents, drops the
// ones no longer current, and rebuilds everything on a version bump (A19, A20).
func (s *Service) Index(ctx context.Context) (input.IndexResult, error) {
	start := s.d.Clock.Now()
	var res input.IndexResult
	if ready, err := s.d.Index.SourcesReady(ctx); err != nil || !ready {
		res.NotReady = true
		return res, err
	}
	st, found, err := s.d.Index.IndexState(ctx)
	if err != nil {
		return res, err
	}
	if !found || st.Version != IndexVersion {
		if err := s.d.Index.ResetIndex(ctx); err != nil {
			return res, err
		}
		res.Rebuilt = true
	}
	src, err := s.d.Index.SourceHashes(ctx)
	if err != nil {
		return res, err
	}
	have, err := s.d.Index.IndexedHashes(ctx)
	if err != nil {
		return res, err
	}
	var todo, gone []string
	for k, h := range src {
		if hv, ok := have[k]; !ok || hv != h {
			todo = append(todo, k)
		}
	}
	for k := range have {
		if _, ok := src[k]; !ok {
			gone = append(gone, k)
		}
	}
	sort.Strings(todo)
	if len(gone) > 0 {
		if err := s.d.Index.DeleteDocs(ctx, gone); err != nil {
			return res, err
		}
		res.Deleted = len(gone)
	}
	var matcher *domain.NameMatcher
	var known map[string]bool
	if len(todo) > 0 {
		names, err := s.d.Index.RegistryNames(ctx)
		if err != nil {
			return res, err
		}
		matcher = domain.NewNameMatcher(names)
		res.Names = matcher.Len()
		if known, err = s.d.Index.KnownRoots(ctx); err != nil {
			return res, err
		}
	}
	for i := 0; i < len(todo); i += IndexBatch {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		keys := todo[i:min(len(todo), i+IndexBatch)]
		docs, err := s.d.Index.SourceDocs(ctx, keys)
		if err != nil {
			return res, err
		}
		batch := make([]output.IndexedDoc, 0, len(docs))
		for _, d := range docs {
			batch = append(batch, buildIndexedDoc(d, matcher, known))
		}
		if err := s.d.Index.SaveDocs(ctx, batch, s.d.Clock.Now()); err != nil {
			return res, fmt.Errorf("index batch at %d: %w", i, err)
		}
		res.Indexed += len(batch)
	}
	res.Docs, res.Mentions, err = s.d.Index.CountIndex(ctx)
	if err != nil {
		return res, err
	}
	if res.Names == 0 {
		res.Names = st.Names
	}
	res.Took = s.d.Clock.Now().Sub(start)
	err = s.d.Index.SaveIndexState(ctx, output.IndexState{Version: IndexVersion, LastRunAt: s.d.Clock.Now(),
		Docs: res.Docs, Mentions: res.Mentions, Names: res.Names})
	if res.Indexed > 0 || res.Deleted > 0 {
		s.InvalidateRegistry()
	}
	return res, err
}

// buildIndexedDoc turns a source row into index rows: plain text, kind and
// mentions (CNPJ first, then names).
func buildIndexedDoc(d output.SourceDoc, m *domain.NameMatcher, known map[string]bool) output.IndexedDoc {
	kind := domain.KindRSS
	if !d.RSS {
		kind = domain.DocKind(d.Feed, d.Tipo)
	}
	pub, _ := domain.ParseDate(d.Data)
	out := output.IndexedDoc{
		Key: d.Key, Kind: kind, Feed: d.Feed, ID: d.ID, Tipo: d.Tipo, Numero: d.Numero,
		Titulo: domain.PlainText(d.Titulo), Ementa: domain.PlainText(d.Assunto), Texto: domain.PlainText(d.Texto),
		Link: d.Link, ContentHash: d.ContentHash, PublishedAt: pub, Revogado: d.Revogado, Cancelado: d.Cancelado,
		HasPDF: d.HasPDF, PDFURL: d.PDFURL,
	}
	if d.RSS {
		return out
	}
	all := strings.Join([]string{out.Titulo, out.Ementa, out.Texto}, "\n")
	seen := map[string]bool{}
	for _, r := range domain.FindCNPJRoots(all) {
		if known[r] && !seen[r] {
			seen[r] = true
			out.Mentions = append(out.Mentions, output.Mention{Raiz: r, How: "cnpj"})
		}
	}
	if m != nil {
		for _, h := range m.Find(domain.Tokens(all)) {
			if known[h.Raiz] && !seen[h.Raiz] {
				seen[h.Raiz] = true
				out.Mentions = append(out.Mentions, output.Mention{Raiz: h.Raiz, How: "nome"})
			}
		}
	}
	return out
}
