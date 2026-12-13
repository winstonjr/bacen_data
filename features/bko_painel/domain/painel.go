// Package domain holds the back-office dashboard rules (docs/specs/bko_painel.md
// §3.1–§3.2): the facts of each card, the state they give and the summary line.
package domain

import (
	"fmt"
	"time"
)

// State is a card's sync state (§3.1).
type State string

const (
	Indisponivel State = "indisponivel"
	Pausado      State = "pausado"
	Erro         State = "erro"
	Atrasado     State = "atrasado"
	EmCarga      State = "em_carga"
	EmDia        State = "em_dia"
)

// order is §3.1's check order: the first state is the worst.
var order = []State{Indisponivel, Pausado, Erro, Atrasado, EmCarga, EmDia}

func rank(s State) int {
	for i, o := range order {
		if o == s {
			return i
		}
	}
	return len(order)
}

// Worst returns the state that comes first in §3.1's order.
func Worst(states ...State) State {
	w := EmDia
	for _, s := range states {
		if rank(s) < rank(w) {
			w = s
		}
	}
	return w
}

// Label is the badge text of a state.
func (s State) Label() string {
	switch s {
	case Indisponivel:
		return "Indisponível"
	case Pausado:
		return "Pausado"
	case Erro:
		return "Erro"
	case Atrasado:
		return "Atrasado"
	case EmCarga:
		return "Em carga"
	default:
		return "Em dia"
	}
}

// NeedsAttention reports whether the summary counts the state as attention
// (P-D4: pausado counts; em_carga doesn't).
func (s State) NeedsAttention() bool {
	return s == Indisponivel || s == Pausado || s == Erro || s == Atrasado
}

// Count is one labelled number on a card.
type Count struct {
	Label string
	Value string
}

// Report is what a source tells the dashboard: facts only, no state.
type Report struct {
	Disabled  bool          // the source's enabled setting is 0
	Error     string        // latest run failed or a stored last error
	LastCheck time.Time     // end of the latest successful run
	LastNew   time.Time     // latest moment the source stored something new
	Tolerance time.Duration // LastCheck older than this → atrasado; 0 = no check
	Late      string        // set when the source decides lateness itself (e.g. per feed)
	Loading   bool          // backfill, queue or reprocessing running
	Progress  string        // shown with em_carga, e.g. "98% · ETA 2 h"
	Counts    []Count
	Lines     []Line // Cadastro: one line per source (P-D5)
}

// Line is a sub-source of a card, with its own facts and state.
type Line struct {
	Name   string
	Detail string // e.g. latest period done
	Report Report
	State  State // filled by Evaluate
}

// Evaluate applies §3.1 to the report's own facts, then takes the worst of its
// lines (P9). It fills each line's State.
func Evaluate(r *Report, now time.Time) State {
	s := own(*r, now)
	for i := range r.Lines {
		r.Lines[i].State = Evaluate(&r.Lines[i].Report, now)
		s = Worst(s, r.Lines[i].State)
	}
	return s
}

func own(r Report, now time.Time) State {
	switch {
	case r.Disabled:
		return Pausado
	case r.Error != "":
		return Erro
	case r.Late != "":
		return Atrasado
	case r.Tolerance > 0 && (r.LastCheck.IsZero() || now.Sub(r.LastCheck) > r.Tolerance):
		return Atrasado
	case r.Loading:
		return EmCarga
	}
	return EmDia
}

// Card is one evaluated source on the dashboard.
type Card struct {
	Key, Title, Href string
	State            State
	Report           Report
	Unavailable      string // why the source couldn't be read (indisponivel)
}

// Summary is the line on top of the dashboard (§3.1).
type Summary struct {
	Attention int
	Loading   int
}

// Summarize counts the cards that need attention and those loading.
func Summarize(cards []Card) Summary {
	var s Summary
	for _, c := range cards {
		switch {
		case c.State.NeedsAttention():
			s.Attention++
		case c.State == EmCarga:
			s.Loading++
		}
	}
	return s
}

// Text is the summary sentence: "Tudo em dia" or "N fontes precisam de
// atenção", plus " · M em carga".
func (s Summary) Text() string {
	t := "Tudo em dia"
	switch {
	case s.Attention == 1:
		t = "1 fonte precisa de atenção"
	case s.Attention > 1:
		t = fmt.Sprintf("%d fontes precisam de atenção", s.Attention)
	}
	if s.Loading > 0 {
		t += fmt.Sprintf(" · %d em carga", s.Loading)
	}
	return t
}

// Dashboard is the page model.
type Dashboard struct {
	At      time.Time
	Cards   []Card
	Summary Summary
}

// Truncate cuts an error text to n characters (§3.2: first 200).
func Truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
