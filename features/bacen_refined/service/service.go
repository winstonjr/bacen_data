// Package service implements the bacen_refined use cases: the incremental
// classifier and the status page read model.
package service

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"bacen/features/bacen_refined/domain"
	"bacen/features/bacen_refined/port/input"
	"bacen/features/bacen_refined/port/output"
)

// Batch is how many documents are classified per transaction.
const Batch = 500

// Deps are the service's collaborators.
type Deps struct {
	Repo   output.Repo
	Status output.StatusReader
	Clock  output.Clock
	Log    *slog.Logger
}

// Service implements input.Classifier and input.Status.
type Service struct{ d Deps }

var (
	_ input.Classifier = (*Service)(nil)
	_ input.Status     = (*Service)(nil)
)

// New builds the service.
func New(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Service{d: d}
}

var brt = func() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("BRT", -3*3600)
}()

// day turns the stored UTC timestamp into its Brasília date.
func day(s string) string {
	for _, l := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(l, s); err == nil {
			return t.In(brt).Format("2006-01-02")
		}
	}
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

// Run implements input.Classifier (§4.5, R13).
func (s *Service) Run(ctx context.Context) (input.RunResult, error) {
	start := s.d.Clock.Now()
	var res input.RunResult
	if ready, err := s.d.Repo.SourcesReady(ctx); err != nil || !ready {
		res.NotReady = true
		return res, err
	}
	st, found, err := s.d.Repo.State(ctx)
	if err != nil {
		return res, err
	}
	res.Rebuilt = !found || st.RulesVersion != domain.RulesVersion
	src, err := s.d.Repo.SourceHashes(ctx)
	if err != nil {
		return res, err
	}
	have, err := s.d.Repo.StoredHashes(ctx)
	if err != nil {
		return res, err
	}
	var todo, gone []string
	for k, h := range src {
		if hv, ok := have[k]; !ok || hv.ContentHash != h || hv.RulesVersion != domain.RulesVersion {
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
		if err := s.d.Repo.DeleteDocs(ctx, gone); err != nil {
			return res, err
		}
		res.Deleted = len(gone)
	}
	if len(todo) > 0 {
		names, err := s.d.Repo.RegistryNames(ctx)
		if err != nil {
			return res, err
		}
		known, err := s.d.Repo.KnownRoots(ctx)
		if err != nil {
			return res, err
		}
		c := domain.Classifier{Names: domain.NewNameMatcher(names), Known: known}
		for i := 0; i < len(todo); i += Batch {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			docs, err := s.d.Repo.SourceDocs(ctx, todo[i:min(len(todo), i+Batch)])
			if err != nil {
				return res, err
			}
			batch := make([]output.Classified, 0, len(docs))
			for _, d := range docs {
				batch = append(batch, output.Classified{SourceDoc: d, Day: day(d.Data),
					Result: c.Classify(domain.Doc{Titulo: d.Titulo, Ementa: d.Ementa, Texto: d.Texto})})
			}
			if err := s.d.Repo.SaveClassified(ctx, batch, s.d.Clock.Now()); err != nil {
				return res, fmt.Errorf("classify batch at %d: %w", i, err)
			}
			res.Classified += len(batch)
		}
	}
	if res.Docs, res.Labels, res.Queued, err = s.d.Repo.Counts(ctx); err != nil {
		return res, err
	}
	res.Took = s.d.Clock.Now().Sub(start)
	err = s.d.Repo.SaveState(ctx, output.State{RulesVersion: domain.RulesVersion, LastRunAt: s.d.Clock.Now(),
		Docs: res.Docs, Labels: res.Labels, Queued: res.Queued})
	return res, err
}

// Snapshot implements input.Status.
func (s *Service) Snapshot(ctx context.Context) (input.Snapshot, error) {
	var snap input.Snapshot
	var err error
	if snap.State, snap.Found, err = s.d.Status.State(ctx); err != nil {
		return snap, err
	}
	counts, err := s.d.Status.LabelCounts(ctx)
	if err != nil {
		return snap, err
	}
	for _, c := range counts {
		e, _ := domain.EventoByCode(c.Evento)
		snap.Labels = append(snap.Labels, input.LabelRow{LabelCount: c, Label: e.Label})
	}
	if snap.Temas, err = s.d.Status.TemaCounts(ctx); err != nil {
		return snap, err
	}
	if snap.Queue, err = s.d.Status.QueueCounts(ctx); err != nil {
		return snap, err
	}
	for _, q := range snap.Queue {
		snap.QueueSize += q.Docs
	}
	return snap, nil
}

// Health implements input.Status.
func (s *Service) Health(ctx context.Context) (input.Health, error) {
	h := input.Health{CodeVersion: domain.RulesVersion}
	var err error
	if h.State, h.Found, err = s.d.Status.State(ctx); err != nil {
		return h, err
	}
	h.LastClassifiedAt, err = s.d.Status.LastClassifiedAt(ctx)
	return h, err
}

// Samples implements input.Status (the latest 20 documents of a label).
func (s *Service) Samples(ctx context.Context, evento string) ([]output.DocLabel, error) {
	if _, ok := domain.EventoByCode(evento); !ok {
		return nil, nil
	}
	return s.d.Status.Samples(ctx, evento, 20)
}

// Lookup implements input.Status: "<feed>:<id>" or "<Tipo> <número>".
func (s *Service) Lookup(ctx context.Context, q string) (output.DocDetail, bool, error) {
	q = strings.TrimSpace(q)
	if strings.Contains(q, ":") && !strings.Contains(q, " ") {
		return s.d.Status.Doc(ctx, q)
	}
	i := strings.LastIndex(q, " ")
	if i < 0 {
		return output.DocDetail{}, false, nil
	}
	tipo := strings.TrimSpace(q[:i])
	tipo = strings.TrimSuffix(strings.TrimSuffix(tipo, " nº"), " n°")
	numero := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, q[i+1:])
	key, ok, err := s.d.Status.DocKeyByNumber(ctx, tipo, numero)
	if err != nil || !ok {
		return output.DocDetail{}, false, err
	}
	return s.d.Status.Doc(ctx, key)
}
