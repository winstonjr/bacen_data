// Package service implements the bacen_dou use cases on top of the output
// ports. It depends only on domain and port.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"bacen/features/bacen_dou/domain"
	"bacen/features/bacen_dou/port/input"
	"bacen/features/bacen_dou/port/output"
)

// Deps are the ports the service needs; the store implements every repo.
type Deps struct {
	Clock     output.Clock
	Settings  output.SettingsRepo
	Months    output.MonthRepo
	Pages     output.PageRepo
	Runs      output.RunLog
	Status    output.StatusReader
	Portal    output.Portal
	Extractor output.TextExtractor
	Log       *slog.Logger
}

// Service implements input.Dou and input.Status.
type Service struct {
	d Deps

	mu           sync.Mutex
	blockedUntil time.Time // after a firewall answer the whole job pauses (block_cooldown_minutes)
}

var (
	_ input.Dou    = (*Service)(nil)
	_ input.Status = (*Service)(nil)
)

// New validates the dependencies.
func New(d Deps) (*Service, error) {
	if d.Clock == nil || d.Settings == nil || d.Months == nil || d.Pages == nil || d.Runs == nil || d.Status == nil ||
		d.Portal == nil || d.Extractor == nil {
		return nil, errors.New("bacen_dou service: missing dependency")
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Service{d: d}, nil
}

// Bootstrap implements input.Dou (D1).
func (s *Service) Bootstrap(ctx context.Context) error {
	now := s.d.Clock.Now()
	if _, err := s.d.Settings.SeedSettings(ctx, domain.DefaultSettingsMap(), now); err != nil {
		return fmt.Errorf("seed settings: %w", err)
	}
	n, err := s.d.Runs.CloseStaleRuns(ctx, now)
	if err != nil {
		return fmt.Errorf("close stale runs: %w", err)
	}
	if n > 0 {
		s.d.Log.Warn("bacen_dou: closed runs interrupted by a previous shutdown", "runs", n)
	}
	return nil
}

// Settings implements input.Dou.
func (s *Service) Settings(ctx context.Context) (domain.Settings, error) {
	kv, err := s.d.Settings.LoadSettings(ctx)
	if err != nil {
		return domain.Settings{}, err
	}
	st, perr := domain.ParseSettings(kv)
	if perr != nil {
		s.d.Log.Warn("bacen_dou: settings", "err", perr)
	}
	return st, nil
}

// Snapshot implements input.Status (D16).
func (s *Service) Snapshot(ctx context.Context, runs int) (input.Snapshot, error) {
	var snap input.Snapshot
	st, err := s.Settings(ctx)
	if err != nil {
		return snap, err
	}
	snap.Enabled = st.Enabled
	if snap.Years, err = s.d.Status.Years(ctx); err != nil {
		return snap, err
	}
	if snap.Runs, err = s.d.Status.LatestRuns(ctx, runs); err != nil {
		return snap, err
	}
	snap.LatestPublication, err = s.d.Status.LatestPublication(ctx)
	return snap, err
}

// Lookup implements input.Status.
func (s *Service) Lookup(ctx context.Context, query string) (input.LookupResult, error) {
	res := input.LookupResult{Query: strings.TrimSpace(query)}
	raiz, ok := domain.CNPJRaiz(res.Query)
	if !ok {
		return res, nil
	}
	res.CNPJRaiz = raiz
	var err error
	res.Decisions, err = s.d.Status.DecisionsByCNPJ(ctx, raiz)
	return res, err
}

// httpStatus extracts the status of a failed portal request.
func httpStatus(err error) int {
	var fe *output.FetchError
	if errors.As(err, &fe) {
		return fe.Status
	}
	return 0
}
