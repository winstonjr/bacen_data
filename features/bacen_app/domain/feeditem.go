package domain

import (
	"sort"
	"strings"
	"time"
)

// BRT is Brasília time; every /app date is shown in it.
var BRT = func() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("BRT", -3*3600)
}()

// Item kinds.
const (
	KindNorma        = "norma"
	KindComunicado   = "comunicado"
	KindAtoPresident = "ato-presidente"
	KindAtoDiretor   = "ato-diretor"
	KindRSS          = "rss"
	KindCadastro     = "cadastro"
	KindDOU          = "dou"
)

// FeedFilter is a value of the Feed's kind filter (`?tipo=`).
type FeedFilter struct {
	Key   string
	Label string
	Kinds []string
}

// FeedFilters are the Feed kind filters, in menu order (§4.4).
var FeedFilters = []FeedFilter{
	{"", "Todas", nil},
	{"normas", "Normas", []string{KindNorma}},
	{"comunicados", "Comunicados", []string{KindComunicado}},
	{"atos-presidente", "Atos do Presidente", []string{KindAtoPresident}},
	{"atos-diretor", "Atos de Diretor", []string{KindAtoDiretor}},
	{"dou", "Decisões do BCB", []string{KindDOU}},
	{"cadastro", "Cadastro", []string{KindCadastro}},
	{"notas", "Notas e relatórios", []string{KindRSS}},
}

// FilterByKey returns the filter for a `tipo` value; unknown values mean Todas.
func FilterByKey(k string) FeedFilter {
	for _, f := range FeedFilters {
		if f.Key == k {
			return f
		}
	}
	return FeedFilters[0]
}

// DocKind maps a full-text document (feed, tipo) to its item kind.
func DocKind(feed, tipo string) string {
	if feed == "normativos" {
		return KindNorma
	}
	switch {
	case strings.HasPrefix(tipo, "Ato do Presidente"):
		return KindAtoPresident
	case strings.HasPrefix(tipo, "Ato de Diretor"):
		return KindAtoDiretor
	case strings.HasPrefix(tipo, "Comunicado"):
		return KindComunicado
	case strings.HasPrefix(tipo, "Ato"):
		return KindNorma
	}
	return KindComunicado
}

// InstRef is an institution shown on an item.
type InstRef struct {
	Raiz  string // empty when the institution is not in the registry
	Name  string
	Short string
}

// Item is one row of a feed: a document, an RSS item, a registry event or a
// BCB decision.
type Item struct {
	Kind            string
	Key             string    // doc_key, or a stable key for events and decisions
	Date            time.Time // in BRT
	Label           string    // "Comunicado nº 46.437", "Aumento de capital"…
	Labels          []string  // decision tipos (DOU)
	Title           string    // ementa, title or event text
	Detail          string    // capital change, deciding body…
	Change          string    // DOU capital change inside Detail, "+R$ 6.000.000,00 (+600,00%)" (§12)
	ChangeHighlight bool      // increase above 100% (A41)
	Warning         string    // possibly wrong information (A42)
	Link            string    // reader link for documents, BCB/DOU link otherwise
	External        bool      // Link leaves the app
	Institutions    []InstRef
	Reasons         []string   // custom feeds only
	Events          []EventTag // classified events (bacen_refined)
}

// Day groups a day's items.
type Day struct {
	Date  time.Time
	Items []Item
}

// SortItems orders items newest first, then by key for stability.
func SortItems(items []Item) {
	sort.SliceStable(items, func(i, j int) bool {
		if !items[i].Date.Equal(items[j].Date) {
			return items[i].Date.After(items[j].Date)
		}
		return items[i].Key < items[j].Key
	})
}

// GroupByDay groups sorted items under their Brasília day.
func GroupByDay(items []Item) []Day {
	var out []Day
	for _, it := range items {
		d := it.Date.In(BRT)
		day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, BRT)
		if n := len(out); n > 0 && out[n-1].Date.Equal(day) {
			out[n-1].Items = append(out[n-1].Items, it)
			continue
		}
		out = append(out, Day{Date: day, Items: []Item{it}})
	}
	return out
}

// ParseDate reads the dates the views hand out: "2026-12-04", RFC 3339
// ("2026-12-04T03:00:00Z") or SQLite's "2026-12-04 03:00:00". Date-only values
// are Brasília days; timestamps are converted to Brasília.
func ParseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) == 10 {
		t, err := time.ParseInLocation("2006-01-02", s, BRT)
		return t, err == nil
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02 15:04:05Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.In(BRT), true
		}
	}
	return time.Time{}, false
}

// DocLabel is "Comunicado nº 46.437" for a document type and number.
func DocLabel(tipo, numero string) string {
	if numero == "" {
		return tipo
	}
	return tipo + " nº " + Thousands(numero)
}

// Thousands prints a bare number with dot separators ("46437" → "46.437").
func Thousands(n string) string {
	if Digits(n) != n || len(n) <= 3 {
		return n
	}
	var b strings.Builder
	pre := len(n) % 3
	if pre > 0 {
		b.WriteString(n[:pre])
	}
	for i := pre; i < len(n); i += 3 {
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(n[i : i+3])
	}
	return b.String()
}

// FormatDate prints dd/mm/aaaa in Brasília.
func FormatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(BRT).Format("02/01/2006")
}
