package sync_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	gosync "sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/input"
	csync "bacen/features/bacen_cadastro/sync"
)

type fakeSvc struct {
	mu           gosync.Mutex
	bootErrs     int
	boots, ticks int
	block        chan struct{}
	tickErr      error
}

func (f *fakeSvc) Bootstrap(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.boots++
	if f.bootErrs > 0 {
		f.bootErrs--
		return errors.New("not ready")
	}
	return nil
}

func (f *fakeSvc) Settings(context.Context) (domain.Settings, error) {
	st := domain.DefaultSettings()
	st.Tick = 5 * time.Millisecond
	return st, nil
}

func (f *fakeSvc) Tick(context.Context) (input.TickResult, error) {
	f.mu.Lock()
	f.ticks++
	block, err := f.block, f.tickErr
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	return input.TickResult{Check: &input.CheckResult{RunID: "c"}, Batch: &input.BatchResult{RunID: "b"}}, err
}

func (f *fakeSvc) Check(context.Context) (input.CheckResult, error) { return input.CheckResult{}, nil }
func (f *fakeSvc) RunBatch(context.Context) (input.BatchResult, error) {
	return input.BatchResult{}, nil
}

func (f *fakeSvc) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.boots, f.ticks
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestTick_BootstrapRetriedThenOnce(t *testing.T) {
	f := &fakeSvc{bootErrs: 1}
	s := csync.New(f, csync.Config{Log: quiet()})
	ctx := context.Background()
	s.Tick(ctx)
	boots, ticks := f.counts()
	assert.Equal(t, 1, boots)
	assert.Zero(t, ticks, "no work before bootstrap succeeds")
	s.Tick(ctx)
	s.Tick(ctx)
	boots, ticks = f.counts()
	assert.Equal(t, 2, boots)
	assert.Equal(t, 2, ticks)
}

func TestTick_NeverOverlaps(t *testing.T) {
	f := &fakeSvc{block: make(chan struct{})}
	s := csync.New(f, csync.Config{Log: quiet()})
	ctx := context.Background()
	done := make(chan struct{})
	go func() { s.Tick(ctx); close(done) }()
	require.Eventually(t, func() bool { _, n := f.counts(); return n == 1 }, time.Second, time.Millisecond)
	s.Tick(ctx) // returns at once
	_, n := f.counts()
	assert.Equal(t, 1, n)
	close(f.block)
	<-done
}

func TestTick_ErrorIsLoggedNotFatal(t *testing.T) {
	f := &fakeSvc{tickErr: errors.New("disk full")}
	s := csync.New(f, csync.Config{Log: quiet()})
	s.Tick(context.Background())
	s.Tick(context.Background())
	_, n := f.counts()
	assert.Equal(t, 2, n)
}

func TestRun_TicksUntilCancelled(t *testing.T) {
	f := &fakeSvc{}
	s := csync.New(f, csync.Config{Log: quiet()}) // tick from settings: 5 ms
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = s.Run(ctx) }()
	require.Eventually(t, func() bool { _, n := f.counts(); return n >= 3 }, 2*time.Second, time.Millisecond)
	cancel()
	s.Wait()
	csync.New(f, csync.Config{}).Wait() // never started: no-op
}
