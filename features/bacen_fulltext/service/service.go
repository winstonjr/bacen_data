// Package service implements the bacen_fulltext use cases on top of the
// output ports. It depends only on domain and port.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/input"
	"bacen/features/bacen_fulltext/port/output"
)

// Deps are the ports the service needs. Store implements every persistence
// port; the composition root passes it for each of them.
type Deps struct {
	Clock      output.Clock
	Sources    output.SourceRepo
	Settings   output.SettingsRepo
	Queue      output.Queue
	Docs       output.DocRepo
	Changes    output.ChangeStateRepo
	Runs       output.RunLog
	Progress   output.ProgressReader
	Content    output.ContentFetcher
	PDFs       output.PDFFetcher
	ChangeFeed output.ChangeFeed
	Log        *slog.Logger
	// RequestInterval is the time one BCB request takes at the shared rate
	// limit (1 / rate_limit_per_sec), used for the ETA (S28). Optional.
	RequestInterval func() time.Duration
}

// Service implements input.FullText and input.Status.
type Service struct{ d Deps }

var (
	_ input.FullText = (*Service)(nil)
	_ input.Status   = (*Service)(nil)
)

// New validates the dependencies.
func New(d Deps) (*Service, error) {
	if d.Clock == nil || d.Sources == nil || d.Settings == nil || d.Queue == nil || d.Docs == nil ||
		d.Changes == nil || d.Runs == nil || d.Progress == nil || d.Content == nil || d.PDFs == nil || d.ChangeFeed == nil {
		return nil, errors.New("bacen_fulltext service: missing dependency")
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Service{d: d}, nil
}

// Bootstrap implements input.FullText (S01).
func (s *Service) Bootstrap(ctx context.Context) error {
	now := s.d.Clock.Now()
	if _, err := s.d.Sources.SeedSourcesIfEmpty(ctx, domain.SeedSources()); err != nil {
		return fmt.Errorf("seed sources: %w", err)
	}
	if _, err := s.d.Settings.SeedSettingsIfEmpty(ctx, domain.DefaultSettingsMap(), now); err != nil {
		return fmt.Errorf("seed settings: %w", err)
	}
	sources, err := s.sources(ctx)
	if err != nil {
		return err
	}
	for _, src := range sources {
		if err := s.d.Sources.EnsureTables(ctx, src); err != nil {
			return fmt.Errorf("tables for %s: %w", src.FeedSlug, err)
		}
		if err := s.d.Sources.CheckFeedContract(ctx, src); err != nil {
			return fmt.Errorf("bacen_rss contract for %s: %w", src.FeedSlug, err)
		}
	}
	if err := s.d.Sources.RebuildDocumentosView(ctx, sources); err != nil {
		return fmt.Errorf("documentos view: %w", err)
	}
	return nil
}

// Settings implements input.FullText. Invalid values keep their default and
// are logged.
func (s *Service) Settings(ctx context.Context) (domain.Settings, error) {
	kv, err := s.d.Settings.LoadSettings(ctx)
	if err != nil {
		return domain.Settings{}, err
	}
	st, perr := domain.ParseSettings(kv)
	if perr != nil {
		s.d.Log.Warn("bacen_fulltext: settings", "err", perr)
	}
	return st, nil
}

// sources lists the active, valid sources; invalid rows are logged.
func (s *Service) sources(ctx context.Context) ([]domain.Source, error) {
	src, invalid, err := s.d.Sources.ListSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list sources: %w", err)
	}
	for slug, e := range invalid {
		s.d.Log.Warn("bacen_fulltext: invalid source skipped", "source", slug, "err", e)
	}
	return src, nil
}

func queueParams(st domain.Settings, limit int, now time.Time) output.QueueParams {
	return output.QueueParams{Priority: st.PriorityDepartments, Limit: limit, Now: now, RefreshDays: st.RefreshDays}
}

// httpStatus extracts the status of a failed BCB request.
func httpStatus(err error) int {
	var fe *output.FetchError
	if errors.As(err, &fe) {
		return fe.Status
	}
	return 0
}
