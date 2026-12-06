// Package controller exposes the bacen_rss status page over HTTP.
package controller

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"bacen/features/bacen_rss/adapter/input/view"
	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/input"
)

var brt = time.FixedZone("BRT", -3*3600)

// MaxSummaryItems caps how many items the summary panel lists per section
// (a backfill page can add hundreds).
const MaxSummaryItems = 50

// RegisterRoutes mounts /bko/feeds, its table fragment and the run summary.
func RegisterRoutes(mux *http.ServeMux, status input.Status) {
	h := &handler{status: status}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/bko/feeds", http.StatusFound)
	})
	mux.HandleFunc("GET /bko/feeds", h.page)
	mux.HandleFunc("GET /bko/feeds/table", h.table)
	mux.HandleFunc("GET /bko/feeds/{slug}/runs/latest", h.latest)
}

type handler struct{ status input.Status }

func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	rows, totals, err := h.rows(r)
	if err != nil {
		h.fail(w, err)
		return
	}
	render(w, r, view.FeedsPage(rows, totals))
}

func (h *handler) table(w http.ResponseWriter, r *http.Request) {
	rows, totals, err := h.rows(r)
	if err != nil {
		h.fail(w, err)
		return
	}
	render(w, r, view.FeedsTable(rows, totals)) // fragment only, no layout
}

func (h *handler) latest(w http.ResponseWriter, r *http.Request) {
	fs, err := h.status.LatestSummary(r.Context(), r.PathValue("slug"))
	if err != nil {
		http.Error(w, "feed não encontrado", http.StatusNotFound)
		return
	}
	render(w, r, view.RunSummaryPanel(toSummary(fs)))
}

func (h *handler) rows(r *http.Request) ([]view.FeedRow, view.Totals, error) {
	all, err := h.status.ListStatus(r.Context())
	if err != nil {
		return nil, view.Totals{}, err
	}
	rows := make([]view.FeedRow, 0, len(all))
	var t view.Totals
	for _, fs := range all {
		row := toRow(fs)
		rows = append(rows, row)
		t.Feeds++
		t.Rows += row.Rows
		if row.Active {
			t.Active++
		}
		switch fs.State.Status {
		case domain.BackfillDone:
			t.Done++
		case domain.BackfillInProgress, domain.BackfillPending:
			t.Running++
		case domain.BackfillFailed:
			t.Failed++
		case domain.BackfillUnavailable:
			t.Unavailable++
		}
	}
	return rows, t, nil
}

func (h *handler) fail(w http.ResponseWriter, err error) {
	slog.Error("status page", "err", err)
	http.Error(w, "erro ao carregar o status", http.StatusInternalServerError)
}

func render(w http.ResponseWriter, r *http.Request, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := c.Render(r.Context(), w); err != nil {
		slog.Error("render", "err", err)
	}
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(brt).Format("02/01/2006 15:04")
}

func toRow(fs domain.FeedStatus) view.FeedRow {
	row := view.FeedRow{
		Slug: fs.Feed.Slug, Name: fs.Feed.Name, Category: fs.Feed.Category, Active: fs.Feed.Active,
		Rows: fs.CurrentRows, Backfill: string(fs.State.Status), Strategy: string(fs.Feed.HistoryStrategy),
		LastSuccess: fmtTime(fs.State.LastSuccessAt), LastError: fs.State.LastError,
	}
	if !fs.LatestRunAt.IsZero() {
		row.LatestRun = string(fs.LatestRunKind) + " " + string(fs.LatestStatus) + " " + fmtTime(fs.LatestRunAt)
	}
	return row
}

func toSummary(fs domain.FeedStatus) view.RunSummary {
	s := view.RunSummary{Slug: fs.Feed.Slug, Name: fs.Feed.Name}
	if fs.LatestRunAt.IsZero() {
		s.Empty = true
		return s
	}
	s.RunAt, s.Kind, s.Status = fmtTime(fs.LatestRunAt), string(fs.LatestRunKind), string(fs.LatestStatus)
	var rs domain.RunSummary
	if err := json.Unmarshal([]byte(fs.LatestSummary), &rs); err == nil {
		s.New = items(rs.New)
		s.NewVersions = items(rs.NewVersions)
		s.Warnings = rs.Warnings
	}
	return s
}

func items(in []domain.SummaryItem) []view.SummaryItem {
	out := make([]view.SummaryItem, 0, min(len(in), MaxSummaryItems+1))
	for i, it := range in {
		if i == MaxSummaryItems {
			out = append(out, view.SummaryItem{Key: "…", Title: "e mais " + strconv.Itoa(len(in)-MaxSummaryItems)})
			break
		}
		out = append(out, view.SummaryItem{Key: string(it.Key), Title: it.Title})
	}
	return out
}
