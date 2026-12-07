// Package sync runs the bacen_dou background job: on every tick, bootstrap
// (until it succeeds), then input.Dou.Tick. Work never overlaps itself.
package sync

import (
	"context"
	"log/slog"
	gosync "sync"
	"time"

	"bacen/features/bacen_dou/port/input"
)

// Config tunes a Scheduler.
type Config struct {
	// Tick overrides dou_settings.tick_seconds when > 0 (tests).
	Tick time.Duration
	Log  *slog.Logger
}

// Scheduler drives input.Dou.
type Scheduler struct {
	svc input.Dou
	cfg Config

	mu           gosync.Mutex
	running      bool
	bootstrapped bool
	done         chan struct{}
}

// New builds a Scheduler.
func New(svc input.Dou, cfg Config) *Scheduler {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Scheduler{svc: svc, cfg: cfg}
}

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

// Tick performs one pass (exported for tests); a concurrent call returns at once.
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
	defer func() {
		if r := recover(); r != nil {
			s.cfg.Log.Error("bacen_dou: tick panicked; the job goes on next tick", "panic", r)
		}
	}()
	if !s.bootstrap(ctx) {
		return
	}
	res, err := s.svc.Tick(ctx)
	if err != nil && ctx.Err() == nil {
		s.cfg.Log.Error("bacen_dou: tick failed", "err", err)
	}
	if res.RunID != "" {
		s.cfg.Log.Info("bacen_dou: run", "run", res.RunID, "kind", res.Kind, "status", res.Status,
			"searches", res.Summary.Searches, "pages", res.Summary.PagesFetched, "decisions", res.Summary.Decisions)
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
			s.cfg.Log.Warn("bacen_dou: bootstrap failed, retrying next tick", "err", err)
		}
		return false
	}
	s.mu.Lock()
	s.bootstrapped = true
	s.mu.Unlock()
	return true
}
