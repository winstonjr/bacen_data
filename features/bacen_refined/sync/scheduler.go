// Package sync runs the bacen_refined classifier: once at start and then every
// Tick; runs never overlap.
package sync

import (
	"context"
	"log/slog"
	gosync "sync"
	"time"

	"bacen/features/bacen_refined/port/input"
)

// DefaultTick is the classifier cadence.
const DefaultTick = 5 * time.Minute

const notReadyRetry = 15 * time.Second

// Config tunes a Scheduler.
type Config struct {
	Tick time.Duration
	Log  *slog.Logger
}

// Scheduler drives input.Classifier.
type Scheduler struct {
	c   input.Classifier
	cfg Config

	mu       gosync.Mutex
	running  bool
	notReady bool
	done     chan struct{}
}

// New builds a Scheduler.
func New(c input.Classifier, cfg Config) *Scheduler {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.Tick <= 0 {
		cfg.Tick = DefaultTick
	}
	return &Scheduler{c: c, cfg: cfg}
}

// Run ticks until ctx is cancelled.
func (s *Scheduler) Run(ctx context.Context) error {
	s.mu.Lock()
	s.done = make(chan struct{})
	s.mu.Unlock()
	defer close(s.done)
	for {
		s.Tick(ctx)
		s.mu.Lock()
		wait := s.cfg.Tick
		if s.notReady && wait > notReadyRetry {
			wait = notReadyRetry
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
	}
}

// Wait blocks until Run has returned.
func (s *Scheduler) Wait() {
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done != nil {
		<-done
	}
}

// Tick performs one run (exported for tests); a concurrent call returns at once.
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
			s.cfg.Log.Error("bacen_refined: run panicked; it runs again next tick", "panic", r)
		}
	}()
	res, err := s.c.Run(ctx)
	s.mu.Lock()
	s.notReady = res.NotReady
	s.mu.Unlock()
	if err != nil {
		if ctx.Err() == nil {
			s.cfg.Log.Error("bacen_refined: run failed", "err", err)
		}
		return
	}
	if res.Classified > 0 || res.Deleted > 0 {
		s.cfg.Log.Info("bacen_refined: run", "rebuilt", res.Rebuilt, "classified", res.Classified, "deleted", res.Deleted,
			"docs", res.Docs, "labels", res.Labels, "queued", res.Queued, "took", res.Took.Round(time.Millisecond))
	}
}
