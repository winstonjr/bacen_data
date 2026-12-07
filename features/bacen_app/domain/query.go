package domain

import (
	"regexp"
	"strings"
)

// Query is a parsed global search (§4.2).
type Query struct {
	Raw    string
	Raiz   string // set when the query is a CNPJ
	Tipo   string // document type as stored ("Resolução BCB"), when the query names one
	Numero string // its number, digits only
	Words  []string
}

// DocTipos are the document types a query may name, longest first so
// "Resolução BCB" wins over "Resolução". Keys are folded.
var DocTipos = []struct{ Folded, Tipo string }{
	{"INSTRUCAO NORMATIVA CONJUNTA", "Instrução Normativa Conjunta"},
	{"INSTRUCAO NORMATIVA BCB", "Instrução Normativa BCB"},
	{"ATO NORMATIVO CONJUNTO", "Ato Normativo Conjunto"},
	{"COMUNICADO CONJUNTO", "Comunicado Conjunto"},
	{"RESOLUCAO CONJUNTA", "Resolução Conjunta"},
	{"DECISAO CONJUNTA", "Decisão Conjunta"},
	{"PORTARIA CONJUNTA", "Portaria Conjunta"},
	{"ATO DO PRESIDENTE", "Ato do Presidente"},
	{"ATO DE DIRETOR", "Ato de Diretor"},
	{"RESOLUCAO COREMEC", "Resolução Coremec"},
	{"RESOLUCAO COSEG", "Resolução Coseg"},
	{"CARTA CIRCULAR", "Carta Circular"},
	{"RESOLUCAO BCB", "Resolução BCB"},
	{"RESOLUCAO CMN", "Resolução CMN"},
	{"IN BCB", "Instrução Normativa BCB"},
	{"COMUNICADO", "Comunicado"},
	{"RESOLUCAO", "Resolução"},
	{"CIRCULAR", "Circular"},
}

var numeroRx = regexp.MustCompile(`^(?:N|NO|NUMERO)?\s*(\d[\d.]*)$`)

// ParseQuery reads a search box value.
func ParseQuery(raw string) Query {
	q := Query{Raw: strings.TrimSpace(raw)}
	if q.Raw == "" {
		return q
	}
	if r, ok := NormalizeRaiz(q.Raw); ok {
		q.Raiz = r
		return q
	}
	f := Fold(strings.ReplaceAll(q.Raw, ".", ""))
	for _, t := range DocTipos {
		if rest, ok := strings.CutPrefix(f, t.Folded+" "); ok {
			rest = strings.TrimPrefix(rest, "N ")
			rest = strings.TrimPrefix(rest, "NO ")
			if m := numeroRx.FindStringSubmatch(strings.TrimSpace(rest)); m != nil {
				q.Tipo, q.Numero = t.Tipo, strings.TrimLeft(Digits(m[1]), "0")
			}
			break
		}
	}
	q.Words = Tokens(q.Raw)
	return q
}

// FTSMatch is the FTS5 MATCH expression for the query words: every word must
// appear, the last one as a prefix. Empty when there are no words.
func (q Query) FTSMatch() string {
	if len(q.Words) == 0 {
		return ""
	}
	parts := make([]string, len(q.Words))
	for i, w := range q.Words {
		parts[i] = `"` + strings.ToLower(w) + `"`
		if i == len(q.Words)-1 {
			parts[i] += "*"
		}
	}
	return strings.Join(parts, " ")
}

// FTSMatchAny is the FTS5 expression matching any of the keywords (custom
// feed group 4), each keyword as a phrase.
func FTSMatchAny(keywords []string) string {
	var parts []string
	for _, k := range keywords {
		t := Tokens(k)
		if len(t) == 0 {
			continue
		}
		parts = append(parts, `"`+strings.ToLower(strings.Join(t, " "))+`"`)
	}
	return strings.Join(parts, " OR ")
}
