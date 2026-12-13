// Package service implements the bacen_rss use cases. It depends only on
// domain and port interfaces; concrete stores and adapters are wired in
// cmd/web/main.go.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/input"
	"bacen/features/bacen_rss/port/output"
)

// Deps are the ports the service needs.
type Deps struct {
	Registry output.RegistryRepo
	Settings output.SettingsRepo
	Tables   output.FeedTables
	Items    output.ItemRepo
	State    output.StateRepo
	Runs     output.RunLog
	Status   output.StatusReader
	Fetcher  output.FeedFetcher
	Index    output.IndexFetcher
	History  map[domain.HistoryStrategy]output.HistorySource
	Clock    output.Clock
	Log      *slog.Logger
}

// Limits bound open-ended loops.
const (
	MaxReconcilePages = 20
)

// Service implements input.Sync and input.Status.
type Service struct {
	d Deps

	mu              sync.Mutex
	reportedInvalid map[string]string // slug -> error already logged, to avoid one run per tick
}

var (
	_ input.Sync   = (*Service)(nil)
	_ input.Status = (*Service)(nil)
)

// New builds a Service.
func New(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.History == nil {
		d.History = map[domain.HistoryStrategy]output.HistorySource{}
	}
	return &Service{d: d, reportedInvalid: map[string]string{}}
}

// historyFor returns the feed's history source, or nil.
func (s *Service) historyFor(f domain.Feed) output.HistorySource {
	if f.HistoryStrategy == domain.HistoryNone {
		return nil
	}
	return s.d.History[f.HistoryStrategy]
}

// fetchDetails extracts HTTP status and raw body from an error chain.
func fetchDetails(err error) (int, []byte) {
	var fe *output.FetchError
	if errors.As(err, &fe) {
		return fe.Status, fe.Body
	}
	return 0, nil
}

// finish records a run result, logging (not returning) bookkeeping failures
// so they never mask the run's own outcome.
func (s *Service) finish(ctx context.Context, r domain.RunResult) {
	r.FinishedAt = s.d.Clock.Now()
	if err := s.d.Runs.Finish(ctx, r); err != nil {
		s.d.Log.Error("finish run", "run", r.ID, "err", err)
	}
}

func summarize(applied []output.Applied, sum *domain.RunSummary) (inserted, versions int) {
	for _, a := range applied {
		switch a.Decision {
		case domain.DecisionInsert:
			inserted++
			sum.AddNew(a.Key, a.Title)
		case domain.DecisionNewVersion, domain.DecisionRestore:
			versions++
			sum.AddVersion(a.Key, a.Title)
		case domain.DecisionCrossSourceMismatch:
			sum.Warn("cross_source_mismatch: " + string(a.Key))
		}
	}
	return inserted, versions
}

func joinWarnings(ws []string) string {
	if len(ws) == 0 {
		return ""
	}
	out := ws[0]
	for _, w := range ws[1:] {
		out += "; " + w
	}
	return out
}

// ListStatus implements input.Status.
func (s *Service) ListStatus(ctx context.Context) ([]domain.FeedStatus, error) {
	list, err := s.d.Status.ListStatus(ctx)
	if err != nil {
		return nil, err
	}
	kv, err := s.d.Settings.All(ctx)
	if err != nil {
		return nil, errf("load settings: %w", err)
	}
	settings, _ := domain.ParseSettings(kv) // invalid values keep defaults, as in SyncRegistry
	for i := range list {
		list[i].PollEvery = settings.EffectivePollInterval(list[i].Feed)
	}
	return list, nil
}

// LatestSummary implements input.Status.
func (s *Service) LatestSummary(ctx context.Context, slug string) (domain.FeedStatus, error) {
	return s.d.Status.LatestSummary(ctx, slug)
}

func errf(format string, a ...any) error { return fmt.Errorf(format, a...) }
