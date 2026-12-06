// Package view holds the templ views of the /bko/cadastro page (K29).
package view

// SourceRow is one source in the status table.
type SourceRow struct {
	Name        string // cad_sources.source
	Label       string
	Done        int
	Empty       int
	ParseError  int
	Error       int
	LatestDone  string // formatted period
	Rows        int
	LastFetched string
}

// Header is the line above the table.
type Header struct {
	Enabled   bool
	Queued    int
	LastCheck string
}

// RunRow is one line of the latest-runs table.
type RunRow struct {
	Kind     string
	Status   string
	Started  string
	Duration string
	Seen     int
	Changed  int
	Rows     int
	Note     string
}

// Lookup is the CNPJ search result.
type Lookup struct {
	Query    string
	CNPJRaiz string
	Invalid  bool // the query is not a CNPJ
	NotFound bool
	Found    *Institution
	Names    []Name
}

// Institution is the cad_instituicao row as shown.
type Institution struct {
	CNPJRaiz        string
	Nome            string
	Segmento        string
	FonteNome       string
	UnicadSource    string
	EmFuncionamento bool
	SituacaoIFData  string
	SR              string
	TC              string
	Unicad          string // "2007-09 – 2026-10"
	IFData          string
}

// Name is one cad_nome_historico row as shown.
type Name struct {
	Nome, Fonte, Periodo string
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
