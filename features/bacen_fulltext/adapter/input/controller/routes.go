// Package controller exposes the bacen_fulltext status page over HTTP (S28).
package controller

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"

	"bacen/features/bacen_fulltext/adapter/input/view"
	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/input"
	"bacen/features/bacen_fulltext/port/output"
)

var brt = time.FixedZone("BRT", -3*3600)

// LatestRuns is how many runs the page lists.
const LatestRuns = 15

var sourceNames = map[string]string{
	"atosecomunicados": "Atos e comunicados",
	"normativos":       "Normativos",
}

// RegisterRoutes mounts /bko/fulltext and its auto-refreshing fragment.
func RegisterRoutes(mux *http.ServeMux, status input.Status) {
	h := &handler{status: status}
	mux.HandleFunc("GET /bko/fulltext", h.page)
	mux.HandleFunc("GET /bko/fulltext/table", h.table)
}

type handler struct{ status input.Status }

func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	rows, totals, runs, err := h.model(r)
	if err != nil {
		fail(w, err)
		return
	}
	render(w, r, view.FullTextPage(rows, totals, runs))
}

func (h *handler) table(w http.ResponseWriter, r *http.Request) {
	rows, totals, runs, err := h.model(r)
	if err != nil {
		fail(w, err)
		return
	}
	render(w, r, view.FullTextTable(rows, totals, runs)) // fragment only
}

func (h *handler) model(r *http.Request) ([]view.SourceRow, view.Totals, []view.RunRow, error) {
	snap, err := h.status.Snapshot(r.Context(), LatestRuns)
	if err != nil {
		return nil, view.Totals{}, nil, err
	}
	t := view.Totals{Pending: snap.TotalPending, Enabled: snap.Enabled, ETA: FormatETA(snap.ETA)}
	rows := make([]view.SourceRow, 0, len(snap.Sources))
	for _, s := range snap.Sources {
		name := sourceNames[s.FeedSlug]
		if name == "" {
			name = s.FeedSlug
		}
		bar := int(s.Percent)
		if bar > 100 {
			bar = 100
		}
		rows = append(rows, view.SourceRow{
			Slug: s.FeedSlug, Name: name, Total: s.Total, Done: s.Done, Pending: s.Pending,
			PDFOnly: s.ByStatus[domain.StatusPDFOnly], Changed: s.ByStatus[domain.StatusChanged],
			NotFound: s.ByStatus[domain.StatusNotFound],
			Errors:   s.ByStatus[domain.StatusError] + s.ByStatus[domain.StatusIDMismatch],
			Percent:  fmt.Sprintf("%.1f%%", s.Percent), Bar: bar,
		})
		t.Total += s.Total
		t.Done += s.Done
	}
	runs := make([]view.RunRow, 0, len(snap.Runs))
	for _, rv := range snap.Runs {
		runs = append(runs, toRun(rv))
	}
	return rows, t, runs, nil
}

// FormatETA renders a duration as "≈ 14 h 05 min" / "≈ 3 min" / "".
func FormatETA(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	d = d.Round(time.Minute)
	if d < time.Minute {
		return "< 1 min"
	}
	h, m := int(d.Hours()), int(d.Minutes())%60
	if h == 0 {
		return fmt.Sprintf("≈ %d min", m)
	}
	return fmt.Sprintf("≈ %d h %02d min", h, m)
}

func toRun(rv output.RunView) view.RunRow {
	r := view.RunRow{Kind: rv.Kind, Status: rv.Status, Started: fmtTime(rv.Started), Seen: rv.DocsSeen,
		Inserted: rv.DocsInserted, Versions: rv.VersionsInserted, Files: rv.FilesInserted}
	if !rv.Finished.IsZero() && !rv.Started.IsZero() {
		r.Duration = rv.Finished.Sub(rv.Started).Round(time.Second).String()
	}
	var s domain.RunSummary
	if err := json.Unmarshal([]byte(rv.Summary), &s); err == nil {
		r.Note = note(s)
	}
	return r
}

// note is a one-line digest of a run summary.
func note(s domain.RunSummary) string {
	var parts []string
	for _, st := range []domain.Status{domain.StatusPDFOnly, domain.StatusNotFound, domain.StatusIDMismatch, domain.StatusError} {
		if n := s.Counts[st]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s: %d", st, n))
		}
	}
	if s.Changed > 0 {
		parts = append(parts, fmt.Sprintf("alterados: %d", s.Changed))
	}
	parts = append(parts, s.Warnings...)
	if len(s.Errors) > 0 && s.Errors[0].Error != "" {
		e := s.Errors[0]
		msg := e.Error
		if len(msg) > 80 {
			msg = msg[:80] + "…"
		}
		parts = append(parts, fmt.Sprintf("ex.: %s %s: %s", e.FeedSlug, e.ItemKey, msg))
	}
	return strings.Join(parts, " · ")
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(brt).Format("02/01/2006 15:04:05")
}

func fail(w http.ResponseWriter, err error) {
	slog.Error("fulltext status page", "err", err)
	http.Error(w, "erro ao carregar o status", http.StatusInternalServerError)
}

func render(w http.ResponseWriter, r *http.Request, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := c.Render(r.Context(), w); err != nil {
		slog.Error("render", "err", err)
	}
}
