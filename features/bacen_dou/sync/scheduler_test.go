package sync_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"bacen/features/bacen_dou/domain"
	"bacen/features/bacen_dou/port/input"
	dousync "bacen/features/bacen_dou/sync"
)

type fakeSvc struct {
	boots, ticks atomic.Int32
	failBoot     atomic.Bool
	block        chan struct{}
	panicNext    atomic.Bool
}

func (f *fakeSvc) Bootstrap(context.Context) error {
	f.boots.Add(1)
	if f.failBoot.Load() {
		return errors.New("db locked")
	}
	return nil
}
func (f *fakeSvc) Settings(context.Context) (domain.Settings, error) {
	return domain.DefaultSettings(), nil
}
func (f *fakeSvc) Tick(context.Context) (input.TickResult, error) {
	f.ticks.Add(1)
	if f.panicNext.CompareAndSwap(true, false) {
		panic("boom")
	}
	if f.block != nil {
		<-f.block
	}
	return input.TickResult{}, nil
}

func TestBootstrapUntilItSucceeds(t *testing.T) {
	f := &fakeSvc{}
	f.failBoot.Store(true)
	s := dousync.New(f, dousync.Config{Tick: time.Millisecond})
	s.Tick(context.Background())
	assert.Equal(t, int32(0), f.ticks.Load())
	f.failBoot.Store(false)
	s.Tick(context.Background())
	s.Tick(context.Background())
	assert.Equal(t, int32(2), f.boots.Load(), "bootstrap stops once it succeeded")
	assert.Equal(t, int32(2), f.ticks.Load())
}

func TestNoOverlap(t *testing.T) {
	f := &fakeSvc{block: make(chan struct{})}
	s := dousync.New(f, dousync.Config{})
	go s.Tick(context.Background())
	assert.Eventually(t, func() bool { return f.ticks.Load() == 1 }, time.Second, time.Millisecond)
	s.Tick(context.Background()) // returns at once
	close(f.block)
	assert.Equal(t, int32(1), f.ticks.Load())
}

func TestRunStopsOnCancel(t *testing.T) {
	f := &fakeSvc{}
	s := dousync.New(f, dousync.Config{Tick: time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = s.Run(ctx); close(done) }()
	assert.Eventually(t, func() bool { return f.ticks.Load() >= 2 }, time.Second, time.Millisecond)
	cancel()
	<-done
	s.Wait()
}

func TestPanicDoesNotStopTheJob(t *testing.T) {
	f := &fakeSvc{}
	f.panicNext.Store(true)
	s := dousync.New(f, dousync.Config{Tick: time.Millisecond})
	assert.NotPanics(t, func() { s.Tick(context.Background()) })
	s.Tick(context.Background())
	assert.Equal(t, int32(2), f.ticks.Load(), "the next tick runs")
}
