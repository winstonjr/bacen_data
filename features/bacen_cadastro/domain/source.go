// Package domain holds the pure rules of bacen_cadastro: sources, settings,
// periods, normalisation, row hashing and what is due (spec §4).
package domain

// Kind is how a source is fetched (spec §4.1).
type Kind string

// Source kinds.
const (
	KindOlindaQuarter  Kind = "olinda_quarter"
	KindUnicadFile     Kind = "unicad_file"
	KindOlindaSnapshot Kind = "olinda_snapshot"
	KindHTMLSnapshot   Kind = "html_snapshot" // a gov.br HTML table (Crédito do Trabalhador)
)

// Source names (cad_sources.source).
const (
	SourceIFData             = "ifdata_cadastro"
	SourceUnicadBancos       = "unicad_bancos"
	SourceUnicadSociedades   = "unicad_sociedades"
	SourceUnicadCooperativas = "unicad_cooperativas"
	SourceUnicadConsorcios   = "unicad_consorcios"
	SourceUnicadConglomerado = "unicad_conglomerados"
	SourceBaaS               = "olinda_baas"
	SourceDominios           = "olinda_dominios"
	SourceCTrab              = "mte_credito_trabalhador"
)

// CTrabURL is the MTE page listing the institutions enabled for Crédito do
// Trabalhador (spec cadastro_credito_trabalhador F1).
const CTrabURL = "https://www.gov.br/trabalho-e-emprego/pt-br/assuntos/credito-do-trabalhador/instituicoes-financeiras-habilitadas/instituicoes-habilitadas"

// PeriodCurrent is the period of snapshot sources, which have no history.
const PeriodCurrent = "current"

// Source is one cad_sources row.
type Source struct {
	Name   string
	Kind   Kind
	Pasta  string // Unicad folder; empty for Olinda sources
	Active bool
}

// IsConglomerados reports whether the source's files hold conglomerados rows.
func (s Source) IsConglomerados() bool { return s.Name == SourceUnicadConglomerado }

// SeedSources returns the 8 sources of spec §4.1 plus Crédito do Trabalhador.
func SeedSources() []Source {
	return []Source{
		{SourceIFData, KindOlindaQuarter, "", true},
		{SourceUnicadBancos, KindUnicadFile, "Bancos_comerciais-multiplos-caixa", true},
		{SourceUnicadSociedades, KindUnicadFile, "Bancos-investimentos-desenvolvimento-sociedade-corretoras", true},
		{SourceUnicadCooperativas, KindUnicadFile, "Cooperativas-de-credito", true},
		{SourceUnicadConsorcios, KindUnicadFile, "Consorcios-adm", true},
		{SourceUnicadConglomerado, KindUnicadFile, "Conglomerados", true},
		{SourceBaaS, KindOlindaSnapshot, "", true},
		{SourceDominios, KindOlindaSnapshot, "", true},
		{SourceCTrab, KindHTMLSnapshot, "", true},
	}
}
