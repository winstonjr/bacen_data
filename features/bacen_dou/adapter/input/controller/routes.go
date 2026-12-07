// Package controller exposes the /bko/dou page over HTTP (D16).
package controller

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/a-h/templ"

	"bacen/features/bacen_dou/adapter/input/view"
	"bacen/features/bacen_dou/domain"
	"bacen/features/bacen_dou/port/input"
	"bacen/features/bacen_dou/port/output"
)

// LatestRuns is how many runs the page lists.
const LatestRuns = 15

// RegisterRoutes mounts /bko/dou, its refreshing fragment and the lookup.
func RegisterRoutes(mux *http.ServeMux, status input.Status) {
	h := &handler{status: status}
	mux.HandleFunc("GET /bko/dou", h.page)
	mux.HandleFunc("GET /bko/dou/table", h.table)
	mux.HandleFunc("GET /bko/dou/lookup", h.lookup)
}

type handler struct{ status input.Status }

func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	hd, years, runs, err := h.model(r)
	if err != nil {
		fail(w, err)
		return
	}
	l, err := h.find(r)
	if err != nil {
		fail(w, err)
		return
	}
	render(w, r, view.DouPage(hd, years, runs, l))
}

func (h *handler) table(w http.ResponseWriter, r *http.Request) {
	hd, years, runs, err := h.model(r)
	if err != nil {
		fail(w, err)
		return
	}
	render(w, r, view.DouTable(hd, years, runs))
}

func (h *handler) lookup(w http.ResponseWriter, r *http.Request) {
	l, err := h.find(r)
	if err != nil {
		fail(w, err)
		return
	}
	render(w, r, view.DouLookup(l))
}

func (h *handler) find(r *http.Request) (view.Lookup, error) {
	q := r.URL.Query().Get("cnpj")
	if len(q) > 64 {
		q = q[:64]
	}
	res, err := h.status.Lookup(r.Context(), q)
	if err != nil {
		return view.Lookup{}, err
	}
	l := view.Lookup{Query: res.Query, CNPJRaiz: res.CNPJRaiz, Invalid: res.Query != "" && res.CNPJRaiz == ""}
	for _, d := range res.Decisions {
		l.Decisions = append(l.Decisions, toDecision(d))
	}
	return l, nil
}

var orgaoLabels = map[string]string{
	domain.OrgaoDeorf: "Deorf", domain.OrgaoDiretor: "Diretor", domain.OrgaoDiretoriaColegiada: "Diretoria Colegiada",
}

func toDecision(d output.DecisionView) view.DecisionRow {
	row := view.DecisionRow{Publicacao: day(d.DataPublicacao), Processo: d.Processo, Instituicao: d.Instituicao,
		Tipos: strings.Join(d.Tipos, ", "), Orgao: orgaoLabels[d.Orgao], Decisao: d.Decisao, Data: day(d.DataDecisao),
		Link: d.Link, Flags: strings.Join(d.Flags, ", ")}
	if d.CapitalPara > 0 {
		row.Capital = reais(d.CapitalDe) + " → " + reais(d.CapitalPara)
	}
	return row
}

// reais formats cents as "R$ 2.254.266.048,00".
func reais(cents int64) string {
	s := fmt.Sprintf("%d", cents/100)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	return fmt.Sprintf("R$ %s,%02d", b.String(), cents%100)
}

func day(d string) string {
	if len(d) != 10 {
		return d
	}
	return d[8:] + "/" + d[5:7] + "/" + d[:4]
}

func (h *handler) model(r *http.Request) (view.Header, []view.YearRow, []view.RunRow, error) {
	snap, err := h.status.Snapshot(r.Context(), LatestRuns)
	if err != nil {
		return view.Header{}, nil, nil, err
	}
	hd := view.Header{Enabled: snap.Enabled}
	if !snap.LatestPublication.IsZero() {
		hd.LatestPublication = snap.LatestPublication.Format("02/01/2006")
	}
	var years []view.YearRow
	for _, y := range snap.Years {
		years = append(years, view.YearRow{Year: y.Year, Done: y.Done, Partial: y.Partial, Pending: y.Pending,
			PagesRelevant: y.PagesRelevant, PagesOther: y.PagesOther, Decisions: y.Decisions, ParseErrors: y.ParseErrors,
			Tipos: tipos(y.ByTipo)})
	}
	var runs []view.RunRow
	for _, rv := range snap.Runs {
		runs = append(runs, toRun(rv))
	}
	return hd, years, runs, nil
}

func tipos(m map[string]int) string {
	type kv struct {
		k string
		v int
	}
	var all []kv
	for k, v := range m {
		all = append(all, kv{k, v})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].v > all[j].v || (all[i].v == all[j].v && all[i].k < all[j].k) })
	var parts []string
	for _, x := range all {
		parts = append(parts, fmt.Sprintf("%s %d", x.k, x.v))
	}
	return strings.Join(parts, " · ")
}

func toRun(rv output.RunView) view.RunRow {
	r := view.RunRow{Kind: rv.Kind, Status: rv.Status, Started: fmtTime(rv.Started)}
	if !rv.Finished.IsZero() && !rv.Started.IsZero() {
		r.Duration = rv.Finished.Sub(rv.Started).Round(time.Second).String()
	}
	var s domain.RunSummary
	if json.Unmarshal([]byte(rv.Summary), &s) == nil {
		parts := []string{fmt.Sprintf("buscas %d · páginas %d (%d com decisões) · decisões %d", s.Searches, s.PagesFetched,
			s.PagesRelevant, s.Decisions)}
		if s.ParseErrors > 0 {
			parts = append(parts, fmt.Sprintf("erros de leitura %d", s.ParseErrors))
		}
		parts = append(parts, s.Warnings...)
		if len(s.Errors) > 0 {
			parts = append(parts, fmt.Sprintf("%d falhas, ex.: %s: %s", len(s.Errors), s.Errors[0].Item, trim(s.Errors[0].Error, 100)))
		}
		r.Note = strings.Join(parts, " · ")
	}
	return r
}

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(domain.BRT).Format("02/01/2006 15:04:05")
}

func fail(w http.ResponseWriter, err error) {
	slog.Error("dou page", "err", err)
	http.Error(w, "erro ao carregar o DOU", http.StatusInternalServerError)
}

func render(w http.ResponseWriter, r *http.Request, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := c.Render(r.Context(), w); err != nil {
		slog.Error("render", "err", err)
	}
}
