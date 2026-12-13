package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"bacen/features/bko_painel/domain"
	"bacen/features/bko_painel/port/output"
)

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

type fakeSource struct {
	key   string
	r     domain.Report
	err   error
	delay time.Duration
	block bool // ignores ctx entirely
}

func (f fakeSource) Key() string   { return f.key }
func (f fakeSource) Title() string { return "T " + f.key }
func (f fakeSource) Href() string  { return "/bko/" + f.key }
func (f fakeSource) Read(ctx context.Context) (domain.Report, error) {
	if f.block {
		time.Sleep(f.delay)
		return f.r, f.err
	}
	select {
	case <-time.After(f.delay):
		return f.r, f.err
	case <-ctx.Done():
		return domain.Report{}, ctx.Err()
	}
}

var now = time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)

func TestDashboard_OrderAndStates(t *testing.T) {
	fresh := now.Add(-time.Minute)
	s := New([]output.Source{
		fakeSource{key: "a", r: domain.Report{LastCheck: fresh, Tolerance: time.Hour}},
		fakeSource{key: "b", r: domain.Report{LastCheck: fresh, Loading: true}, delay: 20 * time.Millisecond},
		fakeSource{key: "c", r: domain.Report{Error: "firewall"}},
	}, fixedClock{now}, time.Second, nil)
	d := s.Dashboard(context.Background())
	assert.Equal(t, []string{"a", "b", "c"}, []string{d.Cards[0].Key, d.Cards[1].Key, d.Cards[2].Key})
	assert.Equal(t, []domain.State{domain.EmDia, domain.EmCarga, domain.Erro},
		[]domain.State{d.Cards[0].State, d.Cards[1].State, d.Cards[2].State})
	assert.Equal(t, "/bko/b", d.Cards[1].Href)
	assert.Equal(t, "1 fonte precisa de atenção · 1 em carga", d.Summary.Text())
}

func TestDashboard_P10SlowAndFailingSources(t *testing.T) {
	fresh := now.Add(-time.Minute)
	s := New([]output.Source{
		fakeSource{key: "ok", r: domain.Report{LastCheck: fresh}},
		fakeSource{key: "slow", delay: time.Second},
		fakeSource{key: "stuck", delay: time.Second, block: true},
		fakeSource{key: "bad", err: errors.New("no such table")},
	}, fixedClock{now}, 50*time.Millisecond, nil)
	start := time.Now()
	d := s.Dashboard(context.Background())
	assert.Less(t, time.Since(start), 500*time.Millisecond)
	assert.Equal(t, domain.EmDia, d.Cards[0].State)
	for _, c := range d.Cards[1:] {
		assert.Equal(t, domain.Indisponivel, c.State, c.Key)
		assert.NotEmpty(t, c.Unavailable)
	}
	assert.Contains(t, d.Cards[1].Unavailable, "Sem resposta")
	assert.Equal(t, 3, d.Summary.Attention)
}

func TestDashboard_PanicIsUnavailable(t *testing.T) {
	s := New([]output.Source{panicSource{}}, fixedClock{now}, time.Second, nil)
	d := s.Dashboard(context.Background())
	assert.Equal(t, domain.Indisponivel, d.Cards[0].State)
}

type panicSource struct{ fakeSource }

func (panicSource) Read(context.Context) (domain.Report, error) { panic("boom") }
