// Package sync runs the bacen_fulltext background job. One goroutine does,
// on every tick: bootstrap (until it succeeds), the change check when due,
// then one batch. Work never overlaps itself (plan F1).
package sync

import (
	"context"
	"log/slog"
	gosync "sync"
	"time"

	"bacen/features/bacen_fulltext/port/input"
)

// Config tunes a Scheduler.
type Config struct {
	// Tick overrides ft_settings.tick_sec when > 0 (tests).
	Tick time.Duration
	Log  *slog.Logger
}

// Scheduler drives input.FullText.
type Scheduler struct {
	svc input.FullText
	cfg Config

	mu           gosync.Mutex
	running      bool
	bootstrapped bool
	done         chan struct{}
}

// New builds a Scheduler.
func New(svc input.FullText, cfg Config) *Scheduler {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Scheduler{svc: svc, cfg: cfg}
}

// fallbackTick is used when settings cannot be read.
const fallbackTick = 30 * time.Second

// Run ticks until ctx is cancelled. Bootstrap failures (for example the
// bacen_rss tables not created yet on a fresh database) are retried on the
// next tick instead of stopping the app.
func (s *Scheduler) Run(ctx context.Context) error {
	s.mu.Lock()
	s.done = make(chan struct{})
	s.mu.Unlock()
	defer close(s.done)

	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(s.interval(ctx)):
		}
	}
}

// Wait blocks until Run has returned (no-op if Run never started).
func (s *Scheduler) Wait() {
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (s *Scheduler) interval(ctx context.Context) time.Duration {
	if s.cfg.Tick > 0 {
		return s.cfg.Tick
	}
	st, err := s.svc.Settings(ctx)
	if err != nil || st.Tick <= 0 {
		return fallbackTick
	}
	return st.Tick
}

// Tick performs one pass (exported for tests). A concurrent call while a
// pass is running returns immediately.
func (s *Scheduler) Tick(ctx context.Context) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	if !s.bootstrap(ctx) {
		return
	}
	st, err := s.svc.Settings(ctx)
	if err != nil {
		s.cfg.Log.Error("bacen_fulltext: settings", "err", err)
		return
	}
	if !st.Enabled { // S02
		return
	}
	if res, err := s.svc.CheckChanges(ctx); err != nil && ctx.Err() == nil {
		s.cfg.Log.Warn("bacen_fulltext: change check failed", "err", err)
	} else if res.Changed > 0 {
		s.cfg.Log.Info("bacen_fulltext: changed documents", "count", res.Changed, "sources", res.Checked)
	}
	if ctx.Err() != nil {
		return
	}
	res, err := s.svc.RunBatch(ctx)
	if err != nil && ctx.Err() == nil {
		s.cfg.Log.Error("bacen_fulltext: batch failed", "err", err)
		return
	}
	if res.RunID != "" {
		s.cfg.Log.Debug("bacen_fulltext: batch", "run", res.RunID, "seen", res.Summary.Seen(), "status", res.Summary.RunStatus())
	}
}

func (s *Scheduler) bootstrap(ctx context.Context) bool {
	s.mu.Lock()
	ok := s.bootstrapped
	s.mu.Unlock()
	if ok {
		return true
	}
	if err := s.svc.Bootstrap(ctx); err != nil {
		if ctx.Err() == nil {
			s.cfg.Log.Warn("bacen_fulltext: bootstrap not ready, retrying next tick", "err", err)
		}
		return false
	}
	s.mu.Lock()
	s.bootstrapped = true
	s.mu.Unlock()
	return true
}
