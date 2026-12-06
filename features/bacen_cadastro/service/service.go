// Package service implements the bacen_cadastro use cases on top of the
// output ports. It depends only on domain and port.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/input"
	"bacen/features/bacen_cadastro/port/output"
)

// Deps are the ports the service needs. The store implements every
// persistence port; the composition root passes it for each of them.
type Deps struct {
	Clock     output.Clock
	Sources   output.SourceRepo
	Settings  output.SettingsRepo
	State     output.StateRepo
	Files     output.FileRepo
	IFData    output.IFDataRepo
	Snapshots output.SnapshotRepo
	Runs      output.RunLog
	Status    output.StatusReader

	Lister     output.UnicadLister
	Downloader output.Downloader
	Quarters   output.IFDataFetcher
	Fetcher    output.SnapshotFetcher
	Parser     output.Parser

	// Crédito do Trabalhador (spec cadastro_credito_trabalhador).
	CTrab       output.CTrabRepo
	CTrabPage   output.PageFetcher
	Wayback     output.WaybackClient
	CTrabParser output.CTrabParser

	Log *slog.Logger
}

// job is one queued item. stored is set when a kept ZIP is re-parsed (K16).
type job struct {
	item   domain.Item
	stored *output.StoredFile
}

// Service implements input.Cadastro and input.Status.
type Service struct {
	d Deps

	mu        sync.Mutex
	queue     []job
	lastCheck time.Time // finished check in this process; zero → check on next tick
}

var (
	_ input.Cadastro = (*Service)(nil)
	_ input.Status   = (*Service)(nil)
)

// New validates the dependencies.
func New(d Deps) (*Service, error) {
	if d.Clock == nil || d.Sources == nil || d.Settings == nil || d.State == nil || d.Files == nil ||
		d.IFData == nil || d.Snapshots == nil || d.Runs == nil || d.Status == nil || d.Lister == nil ||
		d.Downloader == nil || d.Quarters == nil || d.Fetcher == nil || d.Parser == nil ||
		d.CTrab == nil || d.CTrabPage == nil || d.Wayback == nil || d.CTrabParser == nil {
		return nil, errors.New("bacen_cadastro service: missing dependency")
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Service{d: d}, nil
}

// Bootstrap implements input.Cadastro (K01, K25).
func (s *Service) Bootstrap(ctx context.Context) error {
	now := s.d.Clock.Now()
	if _, err := s.d.Sources.SeedMissingSources(ctx, domain.SeedSources()); err != nil {
		return fmt.Errorf("seed sources: %w", err)
	}
	if _, err := s.d.Settings.SeedSettings(ctx, domain.DefaultSettingsMap(), now); err != nil {
		return fmt.Errorf("seed settings: %w", err)
	}
	n, err := s.d.Runs.CloseStaleRuns(ctx, now)
	if err != nil {
		return fmt.Errorf("close stale runs: %w", err)
	}
	if n > 0 {
		s.d.Log.Warn("bacen_cadastro: closed runs interrupted by a previous shutdown", "runs", n)
	}
	return nil
}

// Settings implements input.Cadastro. Invalid values keep their default and are logged.
func (s *Service) Settings(ctx context.Context) (domain.Settings, error) {
	kv, err := s.d.Settings.LoadSettings(ctx)
	if err != nil {
		return domain.Settings{}, err
	}
	st, perr := domain.ParseSettings(kv)
	if perr != nil {
		s.d.Log.Warn("bacen_cadastro: settings", "err", perr)
	}
	return st, nil
}

// parserVersion is the effective version: the code's, or a higher operator
// setting that forces a re-parse of parse_error files (K16).
func (s *Service) parserVersion(st domain.Settings) int {
	return max(s.d.Parser.Version(), st.ParserVersion)
}

// Tick implements input.Cadastro (K02, K07).
func (s *Service) Tick(ctx context.Context) (input.TickResult, error) {
	var res input.TickResult
	st, err := s.Settings(ctx)
	if err != nil {
		return res, err
	}
	if !st.Enabled {
		res.Disabled = true
		return res, nil
	}
	s.mu.Lock()
	due := st.CheckDue(s.lastCheck, s.d.Clock.Now())
	s.mu.Unlock()
	if due {
		c, err := s.Check(ctx)
		res.Check = &c
		if err != nil {
			return res, err
		}
	}
	b, err := s.RunBatch(ctx)
	if b.RunID != "" {
		res.Batch = &b
	}
	return res, err
}

// activeSources returns the active sources by kind.
func (s *Service) activeSources(ctx context.Context) ([]domain.Source, error) {
	all, err := s.d.Sources.ListSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list sources: %w", err)
	}
	var out []domain.Source
	for _, src := range all {
		if src.Active {
			out = append(out, src)
		}
	}
	return out, nil
}

// httpStatus extracts the status of a failed BCB request.
func httpStatus(err error) int {
	var fe *output.FetchError
	if errors.As(err, &fe) {
		return fe.Status
	}
	return 0
}

// finish records a run even when ctx was cancelled.
func (s *Service) finish(ctx context.Context, r output.RunResult) error {
	r.Finished = s.d.Clock.Now()
	return s.d.Runs.FinishRun(context.WithoutCancel(ctx), r)
}
