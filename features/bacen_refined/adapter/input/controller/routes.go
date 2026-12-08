// Package controller serves /bko/refined.
package controller

import (
	"log/slog"
	"net/http"

	"bacen/features/bacen_refined/adapter/input/view"
	"bacen/features/bacen_refined/port/input"
)

// RegisterRoutes mounts GET /bko/refined.
func RegisterRoutes(mux *http.ServeMux, status input.Status) {
	mux.HandleFunc("GET /bko/refined", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		snap, err := status.Snapshot(ctx)
		if err != nil {
			fail(w, r, err)
			return
		}
		p := view.Page{Snap: snap, Evento: r.URL.Query().Get("evento"), Q: r.URL.Query().Get("doc")}
		if p.Evento != "" {
			if p.Samples, err = status.Samples(ctx, p.Evento); err != nil {
				fail(w, r, err)
				return
			}
		}
		if p.Q != "" {
			d, ok, err := status.Lookup(ctx, p.Q)
			if err != nil {
				fail(w, r, err)
				return
			}
			if ok {
				p.Doc = &d
			} else {
				p.NotFound = true
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := view.Refined(p).Render(ctx, w); err != nil {
			slog.Error("bacen_refined: render", "err", err)
		}
	})
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("bacen_refined: page failed", "path", r.URL.Path, "err", err)
	http.Error(w, "erro interno", http.StatusInternalServerError)
}
