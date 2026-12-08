// Package sync runs the bacen_app indexer: one run at start (it builds the
// indexes the first time) and then every Tick. Runs never overlap.
package sync

import (
	"context"
	"log/slog"
	gosync "sync"
	"time"

	"bacen/features/bacen_app/port/input"
)

// DefaultTick is the indexer cadence.
const DefaultTick = 5 * time.Minute

// Config tunes a Scheduler.
type Config struct {
	Tick   time.Duration  // 0 = DefaultTick
	Alerts input.AlertJob // run after every index run; nil = no alerts
	Log    *slog.Logger
}

// Scheduler drives input.Indexer.
type Scheduler struct {
	idx input.Indexer
	cfg Config

	mu       gosync.Mutex
	running  bool
	notReady bool
	done     chan struct{}
}

// New builds a Scheduler.
func New(idx input.Indexer, cfg Config) *Scheduler {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.Tick <= 0 {
		cfg.Tick = DefaultTick
	}
	return &Scheduler{idx: idx, cfg: cfg}
}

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
		case <-time.After(s.wait()):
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

// notReadyRetry is the pause while the raw views are not created yet.
const notReadyRetry = 15 * time.Second

func (s *Scheduler) wait() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.notReady && s.cfg.Tick > notReadyRetry {
		return notReadyRetry
	}
	return s.cfg.Tick
}

// Tick performs one index run (exported for tests); a concurrent call returns
// at once.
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
			s.cfg.Log.Error("bacen_app: index run panicked; it runs again next tick", "panic", r)
		}
	}()
	res, err := s.idx.Index(ctx)
	s.mu.Lock()
	s.notReady = res.NotReady
	s.mu.Unlock()
	if err != nil {
		if ctx.Err() == nil {
			s.cfg.Log.Error("bacen_app: index run failed", "err", err)
		}
		return
	}
	if !res.NotReady {
		if err := s.idx.WarmRegistry(ctx); err != nil && ctx.Err() == nil {
			s.cfg.Log.Warn("bacen_app: registry warm-up failed", "err", err)
		}
	}
	if res.Rebuilt || res.Indexed > 0 || res.Deleted > 0 {
		s.cfg.Log.Info("bacen_app: index run", "rebuilt", res.Rebuilt, "indexed", res.Indexed, "deleted", res.Deleted,
			"docs", res.Docs, "mentions", res.Mentions, "names", res.Names, "took", res.Took.Round(time.Millisecond))
	}
	if s.cfg.Alerts != nil {
		run, err := s.cfg.Alerts.RunAlerts(ctx)
		if err != nil && ctx.Err() == nil {
			s.cfg.Log.Error("bacen_app: alert run failed", "err", err)
		}
		if run.NewHits > 0 || run.Queued > 0 || run.Sent > 0 || run.Failed > 0 {
			s.cfg.Log.Info("bacen_app: alert run", "alerts", run.Alerts, "new_hits", run.NewHits, "queued", run.Queued,
				"sent", run.Sent, "failed", run.Failed)
		}
	}
}
