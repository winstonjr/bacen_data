package main

// Sources of the /bko dashboard (docs/specs/bko_painel.md §3.2, P-D1): each one
// reads a feature's existing status port and maps it to a bko_painel Report.
// Features don't import bko_painel and it doesn't import them.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	appinput "bacen/features/bacen_app/port/input"
	cadomain "bacen/features/bacen_cadastro/domain"
	cadinput "bacen/features/bacen_cadastro/port/input"
	doudomain "bacen/features/bacen_dou/domain"
	douinput "bacen/features/bacen_dou/port/input"
	ftinput "bacen/features/bacen_fulltext/port/input"
	refinput "bacen/features/bacen_refined/port/input"
	rssdomain "bacen/features/bacen_rss/domain"
	rssinput "bacen/features/bacen_rss/port/input"
	pd "bacen/features/bko_painel/domain"
	pout "bacen/features/bko_painel/port/output"
)

// Tolerances fixed in code (P-D3); the others come from each source's settings.
const (
	rssLateFactor    = 3
	ftTolerance      = 2 * time.Hour
	derivedTolerance = 30 * time.Minute // refined and the /app index run every 5 min
)

func painelSources(rss rssinput.Status, ft ftinput.Status, cad cadStatus, dou douStatus,
	ref refinput.Status, idx appinput.IndexStatus, now func() time.Time) []pout.Source {
	return []pout.Source{
		source{"feeds", "Feeds RSS", "/bko/feeds", func(ctx context.Context) (pd.Report, error) { return rssReport(ctx, rss, now()) }},
		source{"fulltext", "Texto integral", "/bko/fulltext", func(ctx context.Context) (pd.Report, error) { return ftReport(ctx, ft) }},
		source{"cadastro", "Cadastro", "/bko/cadastro", func(ctx context.Context) (pd.Report, error) { return cadReport(ctx, cad) }},
		source{"dou", "DOU Seção 3", "/bko/dou", func(ctx context.Context) (pd.Report, error) { return douReport(ctx, dou) }},
		source{"refined", "Eventos refinados", "/bko/refined", func(ctx context.Context) (pd.Report, error) { return refReport(ctx, ref) }},
		source{"index", "Índice do /app", "/app/busca", func(ctx context.Context) (pd.Report, error) { return indexReport(ctx, idx) }},
	}
}

type source struct {
	key, title, href string
	read             func(ctx context.Context) (pd.Report, error)
}

func (s source) Key() string                                 { return s.key }
func (s source) Title() string                               { return s.title }
func (s source) Href() string                                { return s.href }
func (s source) Read(ctx context.Context) (pd.Report, error) { return s.read(ctx) }

type cadStatus interface {
	cadinput.Status
	Settings(ctx context.Context) (cadomain.Settings, error)
}

type douStatus interface {
	douinput.Status
	Settings(ctx context.Context) (doudomain.Settings, error)
}

// rssReport: lateness is checked per feed against 3× its own poll interval, so
// the adapter decides it and names the feeds (P4).
func rssReport(ctx context.Context, st rssinput.Status, now time.Time) (pd.Report, error) {
	list, err := st.ListStatus(ctx)
	if err != nil {
		return pd.Report{}, err
	}
	var r pd.Report
	var active, rows int
	var failing, late, loading []string
	for _, f := range list {
		if !f.Feed.Active {
			continue
		}
		active++
		rows += f.CurrentRows
		r.LastCheck = latest(r.LastCheck, f.State.LastSuccessAt)
		r.LastNew = latest(r.LastNew, f.LastNewAt)
		switch f.State.Status {
		case rssdomain.BackfillPending, rssdomain.BackfillInProgress:
			loading = append(loading, f.Feed.Slug)
			continue // a feed in backfill isn't polled yet
		}
		if f.LatestStatus == rssdomain.RunError {
			failing = append(failing, f.Feed.Slug)
		}
		if f.PollEvery > 0 && (f.State.LastPolledAt.IsZero() || now.Sub(f.State.LastPolledAt) > rssLateFactor*f.PollEvery) {
			late = append(late, f.Feed.Slug)
		}
	}
	if len(failing) > 0 {
		r.Error = "Última execução falhou: " + names(failing)
	}
	if len(late) > 0 {
		r.Late = "Sem verificação recente: " + names(late)
	}
	if len(loading) > 0 {
		r.Loading = true
		r.Progress = plural(len(loading), "feed em carga", "feeds em carga") + ": " + names(loading)
	}
	r.Counts = []pd.Count{
		{Label: "Feeds ativos", Value: strconv.Itoa(active)},
		{Label: "Itens atuais", Value: thousands(rows)},
		{Label: "Feeds com falha", Value: strconv.Itoa(len(failing))},
	}
	return r, nil
}

// ftReport: idle batches record no run, so the hourly change check keeps
// "Última verificação" fresh; 2 h tolerance (§3.2).
func ftReport(ctx context.Context, st ftinput.Status) (pd.Report, error) {
	snap, err := st.Snapshot(ctx, 100)
	if err != nil {
		return pd.Report{}, err
	}
	r := pd.Report{Disabled: !snap.Enabled, Tolerance: ftTolerance}
	seen := map[string]bool{}
	for _, run := range snap.Runs { // newest first
		if run.Finished.IsZero() || run.Status == "running" {
			continue
		}
		if !seen[run.Kind] {
			seen[run.Kind] = true
			if run.Status == "error" && r.Error == "" {
				r.Error = "Última execução " + run.Kind + " falhou" + runError(run.Summary)
			}
		}
		if run.Status != "error" {
			r.LastCheck = latest(r.LastCheck, run.Finished)
		}
		if run.DocsInserted+run.VersionsInserted+run.FilesInserted > 0 {
			r.LastNew = latest(r.LastNew, run.Finished)
		}
	}
	var total, done int
	for _, s := range snap.Sources {
		total += s.Total
		done += s.Done
	}
	pct := percent(done, total)
	if snap.TotalPending > 0 {
		r.Loading = true
		r.Progress = pct + " · " + thousands(snap.TotalPending) + " pendentes"
		if snap.ETA > 0 {
			r.Progress += " · ETA " + human(snap.ETA)
		}
	}
	r.Counts = []pd.Count{
		{Label: "Documentos com texto", Value: thousands(done) + " de " + thousands(total) + " (" + pct + ")"},
		{Label: "Pendentes", Value: thousands(snap.TotalPending)},
	}
	return r, nil
}

var cadLines = []struct {
	name    string
	sources []string
}{
	{"Unicad", []string{cadomain.SourceUnicadBancos, cadomain.SourceUnicadSociedades, cadomain.SourceUnicadCooperativas,
		cadomain.SourceUnicadConsorcios, cadomain.SourceUnicadConglomerado}},
	{"IF.data", []string{cadomain.SourceIFData}},
	{"BaaS", []string{cadomain.SourceBaaS}},
	{"Domínios", []string{cadomain.SourceDominios}},
	{"Crédito do Trabalhador", []string{cadomain.SourceCTrab}},
}

// cadReport: one card with a line per source (P-D5, P9).
func cadReport(ctx context.Context, st cadStatus) (pd.Report, error) {
	settings, err := st.Settings(ctx)
	if err != nil {
		return pd.Report{}, err
	}
	snap, err := st.Snapshot(ctx, 20)
	if err != nil {
		return pd.Report{}, err
	}
	r := pd.Report{Disabled: !snap.Enabled, LastCheck: snap.LastCheck, Tolerance: 2 * settings.CheckInterval}
	if snap.Queued > 0 {
		r.Loading = true
		r.Progress = plural(snap.Queued, "item na fila", "itens na fila")
	}
	if len(snap.Runs) > 0 && snap.Runs[0].Status == "error" {
		r.Error = "Última execução " + snap.Runs[0].Kind + " falhou" + runError(snap.Runs[0].Summary)
	}
	byName := map[string]int{}
	for i, s := range snap.Sources {
		byName[s.Source.Name] = i
	}
	rows := 0
	for _, l := range cadLines {
		line := pd.Line{Name: l.name}
		var latestDone string
		var errs, lineRows int
		found := false
		for _, name := range l.sources {
			i, ok := byName[name]
			if !ok || !snap.Sources[i].Source.Active {
				continue
			}
			found = true
			s := snap.Sources[i]
			line.Report.LastNew = latest(line.Report.LastNew, s.LastFetched)
			errs += s.ByStatus["error"] + s.ByStatus["parse_error"]
			lineRows += s.Rows
			if s.LatestDone != "current" && s.LatestDone > latestDone { // snapshots have no period
				latestDone = s.LatestDone
			}
			if s.PageUpdated != "" {
				latestDone = "atualizada em " + s.PageUpdated
			}
		}
		if !found {
			continue
		}
		rows += lineRows
		if errs > 0 {
			line.Report.Error = plural(errs, "período com erro", "períodos com erro")
		}
		line.Detail = strings.TrimSpace(latestDone + " · " + thousands(lineRows) + " linhas")
		line.Detail = strings.TrimPrefix(line.Detail, "· ")
		r.LastNew = latest(r.LastNew, line.Report.LastNew)
		r.Lines = append(r.Lines, line)
	}
	r.Counts = []pd.Count{{Label: "Linhas atuais", Value: thousands(rows)}, {Label: "Fila", Value: strconv.Itoa(snap.Queued)}}
	return r, nil
}

// douReport: lateness counts only once the backfill is over (§3.2).
func douReport(ctx context.Context, st douStatus) (pd.Report, error) {
	settings, err := st.Settings(ctx)
	if err != nil {
		return pd.Report{}, err
	}
	snap, err := st.Snapshot(ctx, 20)
	if err != nil {
		return pd.Report{}, err
	}
	r := pd.Report{Disabled: !snap.Enabled, LastNew: snap.LatestPublication}
	first := true
	for _, run := range snap.Runs { // newest first
		if run.Finished.IsZero() || run.Status == "running" {
			continue
		}
		if first && run.Status == "error" {
			r.Error = "Última execução " + run.Kind + " falhou" + runError(run.Summary)
		}
		first = false
		if run.Status != "error" {
			r.LastCheck = latest(r.LastCheck, run.Finished)
		}
	}
	var done, partial, pending, decisions int
	for _, y := range snap.Years {
		done += y.Done
		partial += y.Partial
		pending += y.Pending
		decisions += y.Decisions
	}
	months := done + partial + pending
	if partial+pending > 0 {
		r.Loading = true
		r.Progress = percent(done, months) + " dos meses · " + strconv.Itoa(partial+pending) + " a carregar"
	} else {
		r.Tolerance = 2 * settings.CheckEvery
	}
	r.Counts = []pd.Count{
		{Label: "Decisões", Value: thousands(decisions)},
		{Label: "Meses concluídos", Value: strconv.Itoa(done) + " de " + strconv.Itoa(months)},
	}
	return r, nil
}

func refReport(ctx context.Context, st refinput.Status) (pd.Report, error) {
	h, err := st.Health(ctx)
	if err != nil {
		return pd.Report{}, err
	}
	r := pd.Report{Error: h.State.LastError, LastCheck: h.State.LastRunAt, LastNew: h.LastClassifiedAt,
		Tolerance: derivedTolerance}
	if h.Found && h.State.RulesVersion < h.CodeVersion {
		r.Loading = true
		r.Progress = fmt.Sprintf("Reprocessando: regras v%d → v%d", h.State.RulesVersion, h.CodeVersion)
	}
	r.Counts = []pd.Count{
		{Label: "Documentos", Value: thousands(h.State.Docs)},
		{Label: "Rótulos de evento", Value: thousands(h.State.Labels)},
		{Label: "Fila de revisão", Value: thousands(h.State.Queued)},
	}
	return r, nil
}

func indexReport(ctx context.Context, st appinput.IndexStatus) (pd.Report, error) {
	h, err := st.IndexHealth(ctx)
	if err != nil {
		return pd.Report{}, err
	}
	r := pd.Report{Error: h.State.LastError, LastCheck: h.State.LastRunAt, LastNew: h.LastIndexedAt,
		Tolerance: derivedTolerance}
	if h.Found && h.State.Version < h.CodeVersion {
		r.Loading = true
		r.Progress = fmt.Sprintf("Reconstruindo: índice v%d → v%d", h.State.Version, h.CodeVersion)
	}
	r.Counts = []pd.Count{
		{Label: "Documentos", Value: thousands(h.State.Docs)},
		{Label: "Menções a instituições", Value: thousands(h.State.Mentions)},
	}
	return r, nil
}

// runError is ": <first error>" from a run's JSON summary, or "".
func runError(summary string) string {
	var s struct {
		Error  string `json:"error"`
		Errors []struct {
			Error string `json:"error"`
		} `json:"errors"`
	}
	if json.Unmarshal([]byte(summary), &s) != nil {
		return ""
	}
	if s.Error != "" {
		return ": " + s.Error
	}
	if len(s.Errors) > 0 && s.Errors[0].Error != "" {
		return ": " + s.Errors[0].Error
	}
	return ""
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// names lists up to 3 slugs, then "+N".
func names(s []string) string {
	sort.Strings(s)
	if len(s) <= 3 {
		return strings.Join(s, ", ")
	}
	return strings.Join(s[:3], ", ") + fmt.Sprintf(" +%d", len(s)-3)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func percent(n, total int) string {
	if total == 0 {
		return "0%"
	}
	return strconv.Itoa(n*100/total) + "%"
}

func human(d time.Duration) string {
	switch {
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())+1) + " min"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + " h"
	default:
		return strconv.Itoa(int(d.Hours()/24)) + " dias"
	}
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	return b.String()
}
