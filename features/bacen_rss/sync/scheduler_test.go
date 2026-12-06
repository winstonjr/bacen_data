package sync_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"sort"
	gosync "sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/input"
	bsync "bacen/features/bacen_rss/sync"
)

type fakeSync struct {
	mu         gosync.Mutex
	snap       input.Snapshot
	polls      []string
	backfills  []string
	discovers  int
	pollErr    map[string]error
	block      chan struct{} // when set, backfills wait on it
	configured int
}

func (f *fakeSync) Bootstrap(context.Context) error { return nil }
func (f *fakeSync) SyncRegistry(context.Context) (input.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	// Return a copy of States, like the real service, which builds a new
	// snapshot from the database on every call: the scheduler reads it while
	// BackfillFeed (below) updates f.snap.States from other goroutines.
	snap := f.snap
	snap.States = maps.Clone(f.snap.States)
	return snap, nil
}
func (f *fakeSync) PollFeed(_ context.Context, fd domain.Feed) error {
	f.mu.Lock()
	f.polls = append(f.polls, fd.Slug)
	err := f.pollErr[fd.Slug]
	f.mu.Unlock()
	return err
}
func (f *fakeSync) BackfillFeed(_ context.Context, fd domain.Feed) error {
	f.mu.Lock()
	f.backfills = append(f.backfills, fd.Slug)
	block := f.block
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	f.mu.Lock()
	st := f.snap.States[fd.Slug]
	if st.Status != domain.BackfillFailed {
		st.Status = domain.BackfillDone
		f.snap.States[fd.Slug] = st
	}
	f.mu.Unlock()
	return nil
}
func (f *fakeSync) DiscoverFeeds(context.Context) error {
	f.mu.Lock()
	f.discovers++
	f.mu.Unlock()
	return nil
}

func (f *fakeSync) setState(slug string, st domain.BackfillStatus, lastPolled time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.snap.States[slug]
	s.Slug, s.Status, s.LastPolledAt = slug, st, lastPolled
	f.snap.States[slug] = s
}

var now = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

func newFake(slugs ...string) *fakeSync {
	f := &fakeSync{snap: input.Snapshot{Settings: domain.DefaultSettings(), States: map[string]domain.FeedState{}}, pollErr: map[string]error{}}
	for _, s := range slugs {
		f.snap.Feeds = append(f.snap.Feeds, domain.Feed{Slug: s})
		f.snap.States[s] = domain.FeedState{Slug: s, Status: domain.BackfillDone, LastPolledAt: now}
	}
	return f
}

func newSched(f *fakeSync, clock *time.Time) *bsync.Scheduler {
	return bsync.New(f, bsync.Config{
		Now:       func() time.Time { return *clock },
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Configure: func(domain.Settings) { f.configured++ },
	})
}

func sorted(s []string) []string { out := append([]string(nil), s...); sort.Strings(out); return out }

func TestPollsOnlyDueFeedsWithOverride(t *testing.T) { // S06
	f := newFake("noticias", "focus")
	f.snap.Feeds[0].PollInterval = 300 * time.Second
	clock := now.Add(600 * time.Second)
	s := newSched(f, &clock)
	s.Tick(context.Background())
	s.Wait()
	assert.Equal(t, []string{"noticias"}, f.polls)
	assert.Equal(t, 1, f.configured, "settings applied to the HTTP client each tick")
}

func TestFinishedFeedsAreNotBackfilled(t *testing.T) { // S12
	f := newFake("a", "b")
	f.setState("b", domain.BackfillUnavailable, now)
	clock := now
	s := newSched(f, &clock)
	s.Tick(context.Background())
	s.Wait()
	assert.Empty(t, f.backfills)
}

func TestBackfillAndPollRunTogether(t *testing.T) { // S07, S13
	f := newFake("normativos")
	f.setState("normativos", domain.BackfillPending, time.Time{})
	f.block = make(chan struct{})
	clock := now
	s := newSched(f, &clock)

	s.Tick(context.Background())
	require.Eventually(t, func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.polls) == 1 && len(f.backfills) == 1 },
		time.Second, 5*time.Millisecond, "poll does not wait for the backfill")

	s.Tick(context.Background()) // backfill still running: not started twice
	close(f.block)
	s.Wait()
	assert.Equal(t, []string{"normativos"}, f.backfills)
}

func TestFailedBackfillRetriedOncePerStart(t *testing.T) { // S11
	f := newFake("noticias")
	f.setState("noticias", domain.BackfillFailed, now)
	clock := now
	s := newSched(f, &clock)
	for range 3 {
		s.Tick(context.Background())
		s.Wait()
	}
	assert.Equal(t, []string{"noticias"}, f.backfills)

	s2 := newSched(f, &clock) // restart
	s2.Tick(context.Background())
	s2.Wait()
	assert.Len(t, f.backfills, 2)
}

func TestMaxConcurrentBackfills(t *testing.T) {
	slugs := []string{"a", "b", "c", "d", "e", "f"}
	f := newFake(slugs...)
	for _, sl := range slugs {
		f.setState(sl, domain.BackfillPending, now)
	}
	f.block = make(chan struct{})
	clock := now
	s := newSched(f, &clock)
	s.Tick(context.Background())
	require.Eventually(t, func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.backfills) == bsync.DefaultMaxBackfills },
		time.Second, 5*time.Millisecond)
	close(f.block)
	s.Wait()
	s.Tick(context.Background())
	s.Wait()
	assert.Len(t, f.backfills, 6, "the rest start on the next tick")
}

func TestOneFailingPollDoesNotBlockOthers(t *testing.T) { // S27
	f := newFake("focus", "ref", "ri")
	for _, sl := range []string{"focus", "ref", "ri"} {
		f.setState(sl, domain.BackfillDone, time.Time{})
	}
	f.pollErr["focus"] = errors.New("HTTP 500")
	clock := now
	s := newSched(f, &clock)
	s.Tick(context.Background())
	s.Wait()
	assert.Equal(t, []string{"focus", "ref", "ri"}, sorted(f.polls))
}

func TestDiscoveryRunsOnIntervalOnly(t *testing.T) { // S30
	f := newFake("a")
	clock := now
	s := newSched(f, &clock)
	s.Tick(context.Background())
	s.Wait()
	clock = now.Add(time.Hour)
	s.Tick(context.Background())
	s.Wait()
	assert.Equal(t, 1, f.discovers)
	clock = now.Add(25 * time.Hour)
	s.Tick(context.Background())
	s.Wait()
	assert.Equal(t, 2, f.discovers)
}

func TestRunStopsOnCancel(t *testing.T) {
	f := newFake("a")
	clock := now
	s := bsync.New(f, bsync.Config{Tick: 10 * time.Millisecond, Now: func() time.Time { return clock },
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- s.Run(ctx) }()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler did not stop")
	}
}
