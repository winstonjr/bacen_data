package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

var now = time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)

func TestEvaluate(t *testing.T) {
	fresh := now.Add(-5 * time.Minute)
	cases := []struct {
		name string
		r    Report
		want State
	}{
		{"P3 in sync", Report{LastCheck: fresh, Tolerance: time.Hour}, EmDia},
		{"P4 late by tolerance", Report{LastCheck: now.Add(-45 * time.Minute), Tolerance: 30 * time.Minute}, Atrasado},
		{"P4 late decided by the source", Report{LastCheck: fresh, Late: "normativos"}, Atrasado},
		{"never checked is late", Report{Tolerance: time.Hour}, Atrasado},
		{"no tolerance never late", Report{}, EmDia},
		{"P5 error", Report{LastCheck: fresh, Tolerance: time.Hour, Error: "firewall"}, Erro},
		{"P6 loading", Report{LastCheck: fresh, Tolerance: time.Hour, Loading: true}, EmCarga},
		{"P7 paused wins over error", Report{Disabled: true, Error: "x"}, Pausado},
		{"error wins over late", Report{Error: "x", Tolerance: time.Hour}, Erro},
		{"late wins over loading", Report{Loading: true, Tolerance: time.Minute, LastCheck: now.Add(-time.Hour)}, Atrasado},
		{"P8 reprocessing", Report{LastCheck: fresh, Tolerance: 30 * time.Minute, Loading: true}, EmCarga},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := c.r
			assert.Equal(t, c.want, Evaluate(&r, now))
		})
	}
}

func TestEvaluate_P9WorstLine(t *testing.T) {
	fresh := now.Add(-time.Hour)
	r := Report{LastCheck: fresh, Tolerance: 48 * time.Hour, Lines: []Line{
		{Name: "Unicad", Report: Report{LastCheck: fresh}},
		{Name: "IF.data", Report: Report{LastCheck: fresh, Loading: true}},
		{Name: "Crédito do Trabalhador", Report: Report{Error: "1 período com erro"}},
	}}
	assert.Equal(t, Erro, Evaluate(&r, now))
	assert.Equal(t, []State{EmDia, EmCarga, Erro}, []State{r.Lines[0].State, r.Lines[1].State, r.Lines[2].State})
}

func TestSummary(t *testing.T) {
	card := func(s State) Card { return Card{State: s} }
	assert.Equal(t, "Tudo em dia", Summarize([]Card{card(EmDia), card(EmDia)}).Text())
	assert.Equal(t, "1 fonte precisa de atenção", Summarize([]Card{card(EmDia), card(Atrasado)}).Text())
	assert.Equal(t, "Tudo em dia · 1 em carga", Summarize([]Card{card(EmDia), card(EmCarga)}).Text())
	assert.Equal(t, "3 fontes precisam de atenção · 1 em carga",
		Summarize([]Card{card(Pausado), card(Erro), card(Indisponivel), card(EmCarga)}).Text())
}

func TestWorstAndLabels(t *testing.T) {
	assert.Equal(t, EmDia, Worst())
	assert.Equal(t, Indisponivel, Worst(EmDia, Erro, Indisponivel))
	assert.Equal(t, "Em carga", EmCarga.Label())
	assert.Equal(t, "Indisponível", Indisponivel.Label())
	assert.Equal(t, "abc…", Truncate("abcdef", 3))
	assert.Equal(t, "abc", Truncate("abc", 3))
}
