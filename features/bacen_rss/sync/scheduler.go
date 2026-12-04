// Package sync runs the bacen_rss_sync background job: on every tick it
// reloads the registry, starts backfills that are pending, polls feeds whose
// interval has elapsed and periodically checks BCB's index for drift.
package sync

import (
	"context"
	"log/slog"
	gosync "sync"
	"time"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/input"
)

// DefaultTick is how often the scheduler re-evaluates the registry.
const DefaultTick = 30 * time.Second

// DefaultMaxBackfills bounds concurrent backfills. Requests are rate
// limited per host anyway; this only keeps goroutines and runs tidy.
const DefaultMaxBackfills = 4

// Config tunes a Scheduler.
type Config struct {
	Tick         time.Duration
	MaxBackfills int
	Now          func() time.Time
	// Configure is called with the settings loaded on every tick (e.g. to
	// update the HTTP client's rate limit and retries).
	Configure func(domain.Settings)
	Log       *slog.Logger
}

// Scheduler drives input.Sync.
type Scheduler struct {
	svc input.Sync
	cfg Config

	mu            gosync.Mutex
	wg            gosync.WaitGroup
	backfilling   map[string]bool
	polling       map[string]bool
	retriedFailed map[string]bool
	discovering   bool
	lastDiscovery time.Time
}

// New builds a Scheduler.
func New(svc input.Sync, cfg Config) *Scheduler {
	if cfg.Tick <= 0 {
		cfg.Tick = DefaultTick
	}
	if cfg.MaxBackfills <= 0 {
		cfg.MaxBackfills = DefaultMaxBackfills
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Scheduler{
		svc: svc, cfg: cfg,
		backfilling: map[string]bool{}, polling: map[string]bool{}, retriedFailed: map[string]bool{},
	}
}

// Run ticks until ctx is cancelled, then waits for in-flight work. Work
// interrupted by cancellation resumes from its saved cursor next start.
func (s *Scheduler) Run(ctx context.Context) error {
	if err := s.svc.Bootstrap(ctx); err != nil {
		return err
	}
	t := time.NewTicker(s.cfg.Tick)
	defer t.Stop()
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			s.Wait()
			return nil
		case <-t.C:
		}
	}
}

// Wait blocks until all work started by Tick has finished.
func (s *Scheduler) Wait() { s.wg.Wait() }

// Tick performs one scheduling pass (exported for tests).
func (s *Scheduler) Tick(ctx context.Context) {
	snap, err := s.svc.SyncRegistry(ctx)
	if err != nil {
		s.cfg.Log.Error("registry sync failed", "err", err)
		return
	}
	if s.cfg.Configure != nil {
		s.cfg.Configure(snap.Settings)
	}
	now := s.cfg.Now()

	for _, f := range snap.Feeds {
		st := snap.States[f.Slug]
		if s.shouldBackfill(f.Slug, st.Status) {
			s.start(ctx, f, "backfill", s.backfilling, s.svc.BackfillFeed)
		}
		if snap.Settings.PollDue(f, st.LastPolledAt, now) { // S06, S13
			s.start(ctx, f, "poll", s.polling, s.svc.PollFeed)
		}
	}

	s.mu.Lock()
	due := !s.discovering && (s.lastDiscovery.IsZero() || !now.Before(s.lastDiscovery.Add(snap.Settings.DiscoveryInterval)))
	if due {
		s.discovering, s.lastDiscovery = true, now
	}
	s.mu.Unlock()
	if due {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			if err := s.svc.DiscoverFeeds(ctx); err != nil && ctx.Err() == nil {
				s.cfg.Log.Warn("discovery failed", "err", err)
			}
			s.mu.Lock()
			s.discovering = false
			s.mu.Unlock()
		}()
	}
}

// shouldBackfill applies the spec rules: pending/in_progress run (S07, S10);
// failed runs once per process start (S11), not on every tick; done and
// unavailable never run again (S12). It also enforces MaxBackfills.
func (s *Scheduler) shouldBackfill(slug string, st domain.BackfillStatus) bool {
	if !st.NeedsBackfill() {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.backfilling[slug] || len(s.backfilling) >= s.cfg.MaxBackfills {
		return false
	}
	if st == domain.BackfillFailed {
		if s.retriedFailed[slug] {
			return false
		}
		s.retriedFailed[slug] = true
	}
	return true
}

// start runs fn for f in a goroutine unless one is already in flight for
// that feed in the given set. A failure is logged and never stops others (S27).
func (s *Scheduler) start(ctx context.Context, f domain.Feed, what string, set map[string]bool,
	fn func(context.Context, domain.Feed) error) {
	s.mu.Lock()
	if what == "poll" && set[f.Slug] {
		s.mu.Unlock()
		return
	}
	set[f.Slug] = true
	s.mu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			delete(set, f.Slug)
			s.mu.Unlock()
		}()
		if err := fn(ctx, f); err != nil && ctx.Err() == nil {
			s.cfg.Log.Warn(what+" failed", "feed", f.Slug, "err", err)
		}
	}()
}
