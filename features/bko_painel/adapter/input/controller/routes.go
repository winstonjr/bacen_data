// Package controller serves the back-office dashboard at /bko.
package controller

import (
	"log/slog"
	"net/http"

	"bacen/features/bko_painel/adapter/input/view"
	"bacen/features/bko_painel/port/input"
)

// RegisterRoutes mounts the dashboard at GET /bko and /bko/, and the cards
// fragment GET /bko/painel (P1, P11).
func RegisterRoutes(mux *http.ServeMux, d input.Dashboard) {
	page := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := view.Painel(d.Dashboard(r.Context())).Render(r.Context(), w); err != nil {
			slog.Error("bko_painel: render", "err", err)
		}
	}
	mux.HandleFunc("GET /bko", page)
	mux.HandleFunc("GET /bko/{$}", page)
	mux.HandleFunc("GET /bko/painel", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := view.Cards(d.Dashboard(r.Context())).Render(r.Context(), w); err != nil {
			slog.Error("bko_painel: render", "err", err)
		}
	})
}
