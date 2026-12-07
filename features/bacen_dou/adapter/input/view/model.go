// Package view holds the templ views of the /bko/dou page (D16).
package view

// Header is the line above the tables.
type Header struct {
	Enabled           bool
	LatestPublication string
}

// YearRow is one year of the backfill.
type YearRow struct {
	Year                      int
	Done, Partial, Pending    int
	PagesRelevant, PagesOther int
	Decisions, ParseErrors    int
	Tipos                     string // "capital 26 · cancelamento 8 · …"
}

// RunRow is one line of the latest-runs table.
type RunRow struct {
	Kind, Status, Started, Duration, Note string
}

// Lookup is the CNPJ search result.
type Lookup struct {
	Query     string
	CNPJRaiz  string
	Invalid   bool
	Decisions []DecisionRow
}

// DecisionRow is one decision as shown.
type DecisionRow struct {
	Publicacao, Processo, Instituicao, Tipos, Capital, Orgao, Decisao, Data, Link, Flags string
}

// StatusBadge maps a run status to template colours.
func StatusBadge(status string) string {
	switch status {
	case "ok":
		return "bg-green-500"
	case "partial":
		return "bg-yellow-500"
	case "error":
		return "bg-red-500"
	default:
		return "bg-blue-500"
	}
}
