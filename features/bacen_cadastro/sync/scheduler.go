// Package sync runs the bacen_cadastro background job. One goroutine does,
// on every tick: bootstrap (until it succeeds), then input.Cadastro.Tick,
// which checks when due and runs one batch. Work never overlaps itself (plan G1).
package sync

import (
	"context"
	"log/slog"
	gosync "sync"
	"time"

	"bacen/features/bacen_cadastro/port/input"
)

// Config tunes a Scheduler.
type Config struct {
	// Tick overrides cad_settings.tick_seconds when > 0 (tests).
	Tick time.Duration
	Log  *slog.Logger
}

// Scheduler drives input.Cadastro.
type Scheduler struct {
	svc input.Cadastro
	cfg Config

	mu           gosync.Mutex
	running      bool
	bootstrapped bool
	done         chan struct{}
}

// New builds a Scheduler.
func New(svc input.Cadastro, cfg Config) *Scheduler {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Scheduler{svc: svc, cfg: cfg}
}

// fallbackTick is used when settings cannot be read.
const fallbackTick = 60 * time.Second

// Run ticks until ctx is cancelled.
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

// Tick performs one pass (exported for tests). A concurrent call while a pass
// is running returns immediately.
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
	res, err := s.svc.Tick(ctx)
	if err != nil && ctx.Err() == nil {
		s.cfg.Log.Error("bacen_cadastro: tick failed", "err", err)
	}
	if res.Check != nil {
		s.cfg.Log.Info("bacen_cadastro: check", "run", res.Check.RunID, "due", res.Check.Due, "status", res.Check.Summary.RunStatus())
	}
	if res.Batch != nil {
		s.cfg.Log.Info("bacen_cadastro: batch", "run", res.Batch.RunID, "processed", res.Batch.Processed,
			"remaining", res.Batch.Remaining, "status", res.Batch.Summary.RunStatus())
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
			s.cfg.Log.Warn("bacen_cadastro: bootstrap failed, retrying next tick", "err", err)
		}
		return false
	}
	s.mu.Lock()
	s.bootstrapped = true
	s.mu.Unlock()
	return true
}
