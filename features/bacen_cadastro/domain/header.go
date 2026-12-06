package domain

import (
	"fmt"
	"strings"
)

// Layout is the kind of Unicad spreadsheet a header row belongs to.
type Layout string

// Layouts.
const (
	LayoutSedes         Layout = "sedes"
	LayoutConglomerados Layout = "conglomerados"
)

// Canonical columns. Sedes and conglomerados share CNPJ and UF.
const (
	ColCNPJ               = "cnpj"
	ColNome               = "nome"
	ColSegmento           = "segmento"
	ColEndereco           = "endereco"
	ColComplemento        = "complemento"
	ColBairro             = "bairro"
	ColCEP                = "cep"
	ColMunicipio          = "municipio"
	ColUF                 = "uf"
	ColDDD                = "ddd"
	ColTelefone           = "telefone"
	ColEmail              = "email"
	ColSite               = "site"
	ColMunicipioIBGE      = "municipio_ibge"
	ColCarteiraComercial  = "carteira_comercial"
	ColCodCompensacao     = "cod_compensacao"
	ColTipoCooperativa    = "tipo_cooperativa"
	ColClasse             = "classe"
	ColCriterioAssociacao = "criterio_associacao"
	ColCategoriaCoop      = "categoria_coop"
	ColFiliacao           = "filiacao"

	ColConglomerado     = "conglomerado"
	ColParticipante     = "participante"
	ColTipoParticipacao = "tipo_participacao"
	ColDataInicio       = "data_inicio"
)

// colEnderecoEletronico is resolved by context: e-mail or website (plan §6).
const colEnderecoEletronico = "?endereco_eletronico"

// Aliases are keyed by NormalizeHeader output (plan §6 lists the spellings seen 2007–2026).
var sedesAliases = map[string]string{
	"CNPJ":                 ColCNPJ,
	"NOME":                 ColNome,
	"NOMEINSTITUICAO":      ColNome,
	"NOMEDAINSTITUICAO":    ColNome,
	"SEGMENTO":             ColSegmento,
	"SEGMENTOS":            ColSegmento,
	"ENDERECO":             ColEndereco,
	"COMPLEMENTO":          ColComplemento,
	"BAIRRO":               ColBairro,
	"CEP":                  ColCEP,
	"CIDADE":               ColMunicipio,
	"MUNICIPIO":            ColMunicipio,
	"UF":                   ColUF,
	"ESTADO":               ColUF,
	"DDD":                  ColDDD,
	"FONE":                 ColTelefone,
	"TELEFONE":             ColTelefone,
	"EMAIL":                ColEmail,
	"SITIONAINTERNET":      ColSite,
	"ENDPAGINAINTERNET":    ColSite,
	"ENDERECOELETRONICO":   colEnderecoEletronico,
	"MUNICIPIOIBGE":        ColMunicipioIBGE,
	"CARTCOMERCIAL":        ColCarteiraComercial,
	"CARTEIRACOMERCIAL":    ColCarteiraComercial,
	"CODCOMPENSACAO":       ColCodCompensacao,
	"CODCOMPEBCO":          ColCodCompensacao,
	"TIPOCOOPERATIVA":      ColTipoCooperativa,
	"CLASSE":               ColClasse,
	"CLASSECOOPER":         ColClasse,
	"CLASSECOOPERATIVA":    ColClasse,
	"CRITERIODEASSOCIACAO": ColCriterioAssociacao,
	"CATEGCOOPSING":        ColCategoriaCoop,
	"FILIACAO":             ColFiliacao,
}

var conglomeradoAliases = map[string]string{
	"NOMEDOCONGLOMERADO":          ColConglomerado,
	"NOMECONGLOMERADO":            ColConglomerado,
	"CLASSEDOCONGLOMERADO":        ColClasse,
	"CLASSE":                      ColClasse,
	"CNPJ":                        ColCNPJ,
	"CNPJPARTIC":                  ColCNPJ,
	"CNPJPARTICIPANTE":            ColCNPJ,
	"NOMEDOPARTICIPANTE":          ColParticipante,
	"NOMEPARTICIPANTE":            ColParticipante,
	"NOMEINSTITUICAOPARTICIPANTE": ColParticipante,
	"TIPOPARTICIPACAO":            ColTipoParticipacao,
	"DATAINICIO":                  ColDataInicio,
	"DTINICIO":                    ColDataInicio,
	"UF":                          ColUF,
	"ESTADO":                      ColUF,
}

var accents = strings.NewReplacer(
	"Á", "A", "À", "A", "Â", "A", "Ã", "A", "Ä", "A",
	"É", "E", "È", "E", "Ê", "E", "Ë", "E",
	"Í", "I", "Ì", "I", "Î", "I", "Ï", "I",
	"Ó", "O", "Ò", "O", "Ô", "O", "Õ", "O", "Ö", "O",
	"Ú", "U", "Ù", "U", "Û", "U", "Ü", "U",
	"Ç", "C", "Ñ", "N",
)

// NormalizeHeader upper-cases, removes accents and keeps only A–Z and 0–9, so
// "Nome Instituição ", "NOMEINSTITUIÇÃO" and "NOME  INSTITUICAO" all match.
func NormalizeHeader(s string) string {
	s = accents.Replace(strings.ToUpper(s))
	var b strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// DetectHeader reports whether a row is a header row and of which layout: the
// first non-empty cell is CNPJ (sedes) or the conglomerado name (conglomerados).
func DetectHeader(cells []string) (Layout, bool) {
	for _, c := range cells {
		n := NormalizeHeader(c)
		if n == "" {
			continue
		}
		switch {
		case n == "CNPJ":
			return LayoutSedes, true
		case n == "NOMEDOCONGLOMERADO" || n == "NOMECONGLOMERADO":
			return LayoutConglomerados, true
		}
		return "", false
	}
	return "", false
}

// Column is one header cell mapped to a canonical column ("" = unknown, kept in extra_json).
type Column struct {
	Index int
	Name  string
	Raw   string // trimmed header text
}

// MapHeader maps a header row to canonical columns. Empty header cells are
// skipped. It fails when a required column (CNPJ and name) is missing or a
// canonical column appears twice.
func MapHeader(layout Layout, cells []string) ([]Column, error) {
	aliases, required := sedesAliases, []string{ColCNPJ, ColNome}
	if layout == LayoutConglomerados {
		aliases, required = conglomeradoAliases, []string{ColCNPJ, ColParticipante, ColConglomerado}
	}
	var cols []Column
	has := map[string]bool{}
	for i, c := range cells {
		raw := strings.Join(strings.Fields(c), " ")
		if raw == "" {
			continue
		}
		name := aliases[NormalizeHeader(raw)]
		has[name] = true
		cols = append(cols, Column{Index: i, Name: name, Raw: raw})
	}
	// ENDEREÇO ELETRÔNICO is the website next to EMAIL, the e-mail otherwise.
	for i := range cols {
		if cols[i].Name == colEnderecoEletronico {
			cols[i].Name = ColEmail
			if has[ColEmail] {
				cols[i].Name = ColSite
			}
		}
	}
	seen := map[string]bool{}
	for _, c := range cols {
		if c.Name == "" {
			continue
		}
		if seen[c.Name] {
			return nil, fmt.Errorf("column %s appears twice in header", c.Name)
		}
		seen[c.Name] = true
	}
	for _, r := range required {
		if !seen[r] {
			return nil, fmt.Errorf("required column %s missing from %s header", r, layout)
		}
	}
	return cols, nil
}
