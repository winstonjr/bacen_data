// Package controller exposes the /bko/cadastro page over HTTP (K29).
package controller

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"bacen/features/bacen_cadastro/adapter/input/view"
	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/input"
	"bacen/features/bacen_cadastro/port/output"
)

// LatestRuns is how many runs the page lists.
const LatestRuns = 15

var labels = map[string]string{
	domain.SourceIFData:             "IF.data cadastro (trimestral)",
	domain.SourceUnicadBancos:       "Bancos comerciais, múltiplos e caixas",
	domain.SourceUnicadSociedades:   "Bancos de investimento, desenvolvimento e sociedades",
	domain.SourceUnicadCooperativas: "Cooperativas de crédito",
	domain.SourceUnicadConsorcios:   "Administradoras de consórcio",
	domain.SourceUnicadConglomerado: "Conglomerados",
	domain.SourceBaaS:               "Tomadores de serviços BaaS",
	domain.SourceDominios:           "Domínios verificados",
	domain.SourceCTrab:              "Crédito do Trabalhador (MTE)",
}

// eventLabels spell out the cad_eventos codes.
var eventLabels = map[string]string{
	"credito_trabalhador.habilitacao":       "Habilitação no Crédito do Trabalhador",
	"credito_trabalhador.descredenciamento": "Saiu da lista do Crédito do Trabalhador",
	"credito_trabalhador.rehabilitacao":     "Voltou à lista do Crédito do Trabalhador",
	"credito_trabalhador.data_alterada":     "Data de habilitação alterada",
}

// RegisterRoutes mounts /bko/cadastro, its auto-refreshing fragment and the lookup.
func RegisterRoutes(mux *http.ServeMux, status input.Status) {
	h := &handler{status: status}
	mux.HandleFunc("GET /bko/cadastro", h.page)
	mux.HandleFunc("GET /bko/cadastro/table", h.table)
	mux.HandleFunc("GET /bko/cadastro/lookup", h.lookup)
}

type handler struct{ status input.Status }

func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	hd, rows, runs, err := h.model(r)
	if err != nil {
		fail(w, err)
		return
	}
	l, err := h.find(r)
	if err != nil {
		fail(w, err)
		return
	}
	render(w, r, view.CadastroPage(hd, rows, runs, l))
}

func (h *handler) table(w http.ResponseWriter, r *http.Request) {
	hd, rows, runs, err := h.model(r)
	if err != nil {
		fail(w, err)
		return
	}
	render(w, r, view.CadastroTable(hd, rows, runs))
}

func (h *handler) lookup(w http.ResponseWriter, r *http.Request) {
	l, err := h.find(r)
	if err != nil {
		fail(w, err)
		return
	}
	render(w, r, view.CadastroLookup(l))
}

// find runs the lookup of ?cnpj= (empty query → empty result).
func (h *handler) find(r *http.Request) (view.Lookup, error) {
	q := r.URL.Query().Get("cnpj")
	if len(q) > 64 {
		q = q[:64]
	}
	res, err := h.status.Lookup(r.Context(), q)
	if err != nil {
		return view.Lookup{}, err
	}
	l := view.Lookup{Query: res.Query, CNPJRaiz: res.CNPJRaiz}
	switch {
	case res.Query == "":
	case res.CNPJRaiz == "":
		l.Invalid = true
	case res.Institution == nil:
		l.NotFound = true
	default:
		l.Found = toInstitution(res.Institution)
		for _, n := range res.Names {
			l.Names = append(l.Names, view.Name{Nome: n.Nome, Fonte: n.Fonte, Periodo: span(n.First, n.Last)})
		}
		for _, c := range res.CTrab {
			l.CTrab = append(l.CTrab, view.CTrabRow{CNPJ: fmtCNPJ(c.CNPJ), Nome: c.Nome, Desde: day(c.DataHabilitacao),
				Canal: c.Canal, Site: c.Site})
		}
		for _, e := range res.Events {
			l.Events = append(l.Events, toEvent(e))
		}
	}
	return l, nil
}

func toInstitution(in *output.Institution) *view.Institution {
	v := &view.Institution{
		CNPJRaiz: in.CNPJRaiz, Nome: in.Nome, Segmento: in.Segmento, FonteNome: in.FonteNome,
		UnicadSource: labels[in.UnicadSource], EmFuncionamento: in.EmFuncionamento,
		SituacaoIFData: situacao(in.SituacaoIFData), SR: in.SR,
		Unicad: span(in.UnicadFirst, in.UnicadLast), IFData: span(in.IFDataFirst, in.IFDataLast),
	}
	if in.TC != 0 {
		v.TC = strconv.Itoa(in.TC)
	}
	v.CreditoTrab = "não habilitada"
	if in.CreditoTrabalhador {
		v.CreditoTrab = "habilitada"
		if in.CreditoTrabalhadorDesde != "" {
			v.CreditoTrab += " desde " + day(in.CreditoTrabalhadorDesde)
		}
	}
	return v
}

// toEvent renders one cad_eventos row (T16). A removal only known between two
// snapshots is shown as a window.
func toEvent(e output.Event) view.EventRow {
	r := view.EventRow{Evento: eventLabels[e.Evento], Data: day(e.EventDate)}
	if r.Evento == "" {
		r.Evento = e.Evento
	}
	switch {
	case e.EventDate == "" && e.DateFrom != "":
		r.Data = "entre " + day(e.DateFrom) + " e " + day(e.DateTo)
	case e.DateKind == "observado" && e.EventDate != "":
		r.Data = day(e.EventDate) + " (observado)"
	}
	var d map[string]string
	if json.Unmarshal([]byte(e.Detail), &d) == nil {
		switch {
		case d["old"] != "" && d["new"] != "":
			r.Detalhe = "de " + day(d["old"]) + " para " + day(d["new"])
		case d["cnpj"] != "":
			r.Detalhe = "CNPJ " + fmtCNPJ(d["cnpj"])
		}
	}
	r.Origem = "página do MTE"
	if e.Origin == domain.OriginWayback {
		r.Origem = "Wayback Machine"
	}
	return r
}

// day renders "2025-03-20" as "20/03/2025".
func day(d string) string {
	if len(d) != 10 || d[4] != '-' || d[7] != '-' {
		return d
	}
	return d[8:] + "/" + d[5:7] + "/" + d[:4]
}

// fmtCNPJ renders 14 digits as 00.000.000/0000-00.
func fmtCNPJ(c string) string {
	if len(c) != 14 {
		return c
	}
	return c[:2] + "." + c[2:5] + "." + c[5:8] + "/" + c[8:12] + "-" + c[12:]
}

// situacao spells out the IF.data Situacao codes (spec C2).
func situacao(code string) string {
	names := map[string]string{"A": "ativa", "I": "inativa", "F": "falida", "LO": "liquidação ordinária", "LE": "liquidação extrajudicial"}
	if n, ok := names[code]; ok {
		return code + " (" + n + ")"
	}
	return code
}

// period renders "202610" as "10/2026".
func period(p string) string {
	if len(p) != 6 {
		return p
	}
	return p[4:] + "/" + p[:4]
}

func span(first, last string) string {
	switch {
	case first == "" && last == "":
		return ""
	case first == last || first == "":
		return period(last)
	}
	return period(first) + " – " + period(last)
}

func (h *handler) model(r *http.Request) (view.Header, []view.SourceRow, []view.RunRow, error) {
	snap, err := h.status.Snapshot(r.Context(), LatestRuns)
	if err != nil {
		return view.Header{}, nil, nil, err
	}
	hd := view.Header{Enabled: snap.Enabled, Queued: snap.Queued, LastCheck: fmtTime(snap.LastCheck)}
	rows := make([]view.SourceRow, 0, len(snap.Sources))
	for _, s := range snap.Sources {
		label := labels[s.Source.Name]
		if label == "" {
			label = s.Source.Name
		}
		if !s.Source.Active {
			label += " (inativa)"
		}
		latest := s.LatestDone
		switch {
		case s.Source.Kind == domain.KindHTMLSnapshot:
			latest = day(s.PageUpdated)
		case latest != domain.PeriodCurrent:
			latest = period(latest)
		}
		note := ""
		if s.Unresolved > 0 {
			note = fmt.Sprintf("%d nomes da captura de 2025 sem CNPJ raiz", s.Unresolved)
		}
		rows = append(rows, view.SourceRow{
			Name: s.Source.Name, Label: label, Done: s.ByStatus[domain.StatusDone], Empty: s.ByStatus[domain.StatusEmpty],
			ParseError: s.ByStatus[domain.StatusParseError], Error: s.ByStatus[domain.StatusError],
			LatestDone: latest, Rows: s.Rows, LastFetched: fmtTime(s.LastFetched), Note: note,
		})
	}
	runs := make([]view.RunRow, 0, len(snap.Runs))
	for _, rv := range snap.Runs {
		runs = append(runs, toRun(rv))
	}
	return hd, rows, runs, nil
}

func toRun(rv output.RunView) view.RunRow {
	r := view.RunRow{Kind: rv.Kind, Status: rv.Status, Started: fmtTime(rv.Started), Seen: rv.ItemsSeen,
		Changed: rv.ItemsChanged, Rows: rv.RowsInserted}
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
	for _, st := range []string{domain.StatusEmpty, domain.StatusParseError, domain.StatusError} {
		if n := s.Counts[st]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s: %d", st, n))
		}
	}
	parts = append(parts, s.Warnings...)
	if len(s.Errors) > 0 && s.Errors[0].Error != "" {
		e := s.Errors[0]
		msg := e.Error
		if len(msg) > 100 {
			msg = msg[:100] + "…"
		}
		parts = append(parts, strings.TrimSpace(fmt.Sprintf("ex.: %s %s: %s", e.Source, e.Period, msg)))
	}
	return strings.Join(parts, " · ")
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(domain.BRT).Format("02/01/2006 15:04:05")
}

func fail(w http.ResponseWriter, err error) {
	slog.Error("cadastro page", "err", err)
	http.Error(w, "erro ao carregar o cadastro", http.StatusInternalServerError)
}

func render(w http.ResponseWriter, r *http.Request, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := c.Render(r.Context(), w); err != nil {
		slog.Error("render", "err", err)
	}
}
