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

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/input"
	fsync "bacen/features/bacen_fulltext/sync"
)

type fakeSvc struct {
	mu           gosync.Mutex
	bootErrs     int // fail this many bootstraps first
	enabled      bool
	calls        []string
	batchStarted chan struct{}
	batchRelease chan struct{}
}

func (f *fakeSvc) rec(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }
func (f *fakeSvc) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeSvc) Bootstrap(context.Context) error {
	f.rec("bootstrap")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bootErrs > 0 {
		f.bootErrs--
		return errors.New("rss tables not ready")
	}
	return nil
}
func (f *fakeSvc) Settings(context.Context) (domain.Settings, error) {
	st := domain.DefaultSettings()
	st.Enabled = f.enabled
	return st, nil
}
func (f *fakeSvc) RunBatch(context.Context) (input.BatchResult, error) {
	f.rec("batch")
	if f.batchStarted != nil {
		f.batchStarted <- struct{}{}
		<-f.batchRelease
	}
	return input.BatchResult{}, nil
}
func (f *fakeSvc) CheckChanges(context.Context) (input.ChangeResult, error) {
	f.rec("changes")
	return input.ChangeResult{}, nil
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestTick_ChangeCheckThenBatch(t *testing.T) {
	svc := &fakeSvc{enabled: true}
	s := fsync.New(svc, fsync.Config{Log: quiet()})
	s.Tick(context.Background())
	s.Tick(context.Background())
	assert.Equal(t, []string{"bootstrap", "changes", "batch", "changes", "batch"}, svc.Calls(), "bootstrap once")
}

func TestTick_S02_Disabled(t *testing.T) {
	svc := &fakeSvc{enabled: false}
	fsync.New(svc, fsync.Config{Log: quiet()}).Tick(context.Background())
	assert.Equal(t, []string{"bootstrap"}, svc.Calls())
}

func TestTick_BootstrapRetriedUntilReady(t *testing.T) {
	svc := &fakeSvc{enabled: true, bootErrs: 2}
	s := fsync.New(svc, fsync.Config{Log: quiet()})
	for i := 0; i < 3; i++ {
		s.Tick(context.Background())
	}
	assert.Equal(t, []string{"bootstrap", "bootstrap", "bootstrap", "changes", "batch"}, svc.Calls())
}

func TestTick_NeverOverlaps(t *testing.T) {
	svc := &fakeSvc{enabled: true, batchStarted: make(chan struct{}), batchRelease: make(chan struct{})}
	s := fsync.New(svc, fsync.Config{Log: quiet()})
	done := make(chan struct{})
	go func() { s.Tick(context.Background()); close(done) }()
	<-svc.batchStarted
	s.Tick(context.Background()) // returns immediately: a pass is running
	close(svc.batchRelease)
	<-done
	assert.Equal(t, []string{"bootstrap", "changes", "batch"}, svc.Calls())
}

func TestRun_StopsOnCancel(t *testing.T) {
	svc := &fakeSvc{enabled: true}
	s := fsync.New(svc, fsync.Config{Tick: 5 * time.Millisecond, Log: quiet()})
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- s.Run(ctx) }()
	require.Eventually(t, func() bool { return len(svc.Calls()) >= 5 }, time.Second, time.Millisecond)
	cancel()
	require.NoError(t, <-errc)
	s.Wait()
}
