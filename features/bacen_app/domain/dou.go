package domain

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// DOUTipoLabels names the decision tipos of bacen_dou (§4.4, A25).
var DOUTipoLabels = map[string]string{
	"capital":       "Aumento de capital",
	"controle":      "Transferência de controle",
	"autorizacao":   "Autorização",
	"cancelamento":  "Cancelamento",
	"denominacao":   "Mudança de denominação",
	"sede":          "Mudança de sede",
	"incorporacao":  "Incorporação",
	"fusao":         "Fusão",
	"cisao":         "Cisão",
	"transformacao": "Transformação",
	"objeto_social": "Mudança de objeto social",
	"arquivamento":  "Arquivamento",
	"indeferimento": "Indeferimento",
	"outro":         "Outros assuntos",
}

// DOUTipoOrder is the order of tipos in filters and labels.
var DOUTipoOrder = []string{"capital", "controle", "autorizacao", "cancelamento", "incorporacao", "fusao", "cisao",
	"transformacao", "denominacao", "sede", "objeto_social", "arquivamento", "indeferimento", "outro"}

// LabelReducao is the label of a capital decision that lowers the capital.
const LabelReducao = "Redução de capital"

// Deciding bodies.
var orgaoLabels = map[string]string{
	"deorf":               "Deorf",
	"diretor":             "Diretor do BCB",
	"diretoria_colegiada": "Diretoria Colegiada",
}

// DOURow is one row of the dou_eventos view.
type DOURow struct {
	PageID         int64
	Ordem          int
	CNPJRaiz       string
	Tipo           string
	DataDecisao    string
	DataPublicacao string
	CapitalDe      *float64
	CapitalPara    *float64
	Processo       string
	Instituicao    string
	Orgao          string
	Assunto        string
	Link           string
	Flags          string
}

// Decision is one BCB decision with all its tipos.
type Decision struct {
	PageID      int64
	Ordem       int
	CNPJRaiz    string
	Instituicao string
	Orgao       string
	Processo    string
	Publicacao  time.Time
	DataDecisao time.Time
	Tipos       []string
	CapitalDe   *float64
	CapitalPara *float64
	Assuntos    []string
	Link        string
	CNPJUnknown bool
	ParseError  bool
	Aviso       string // reason the capital information may be wrong (A42), empty otherwise
}

// capitalAvisos are the bacen_dou parser v6 flags shown on the card (A42).
var capitalAvisos = []struct{ flag, reason string }{
	{"capital_ajustado", "valor lido com correção dos separadores do DOU; confira a publicação"},
	{"capital_suspeito", "valores do DOU incoerentes; confira a publicação"},
	{"capital_incompleto", "texto do capital incompleto no DOU; confira a publicação"},
}

func aviso(flags string) string {
	for _, a := range capitalAvisos {
		if strings.Contains(flags, a.flag) {
			return "Possível informação equivocada: " + a.reason
		}
	}
	return ""
}

// Key is a stable key of the decision.
func (d Decision) Key() string { return fmt.Sprintf("dou:%d:%d", d.PageID, d.Ordem) }

// GroupDecisions merges the rows of each decision (same page_id and ordem),
// keeping the order of first appearance.
func GroupDecisions(rows []DOURow) []Decision {
	idx := map[[2]int64]int{}
	var out []Decision
	for _, r := range rows {
		k := [2]int64{r.PageID, int64(r.Ordem)}
		i, ok := idx[k]
		if !ok {
			pub, _ := ParseDate(r.DataPublicacao)
			dec, _ := ParseDate(r.DataDecisao)
			out = append(out, Decision{
				PageID: r.PageID, Ordem: r.Ordem, CNPJRaiz: r.CNPJRaiz, Instituicao: r.Instituicao,
				Orgao: r.Orgao, Processo: r.Processo, Publicacao: pub, DataDecisao: dec, Link: r.Link,
				CNPJUnknown: strings.Contains(r.Flags, "cnpj_unknown"),
				ParseError:  strings.Contains(r.Flags, "parse_error"),
				Aviso:       aviso(r.Flags),
			})
			i = len(out) - 1
			idx[k] = i
		}
		d := &out[i]
		t := r.Tipo
		if t == "" {
			t = "outro"
		}
		if !contains(d.Tipos, t) {
			d.Tipos = append(d.Tipos, t)
		}
		if r.Assunto != "" && !contains(d.Assuntos, r.Assunto) {
			d.Assuntos = append(d.Assuntos, r.Assunto)
		}
		if t == "capital" && r.CapitalPara != nil {
			d.CapitalDe, d.CapitalPara = r.CapitalDe, r.CapitalPara
		}
	}
	for i := range out {
		if len(out[i].Tipos) == 0 || out[i].ParseError && len(out[i].Tipos) == 0 {
			out[i].Tipos = []string{"outro"}
		}
		sortTipos(out[i].Tipos)
	}
	return out
}

func sortTipos(t []string) {
	pos := map[string]int{}
	for i, k := range DOUTipoOrder {
		pos[k] = i
	}
	sort.SliceStable(t, func(i, j int) bool { return pos[t[i]] < pos[t[j]] })
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// Reducao reports whether a capital decision lowers the capital.
func (d Decision) Reducao() bool {
	return d.CapitalDe != nil && d.CapitalPara != nil && *d.CapitalPara < *d.CapitalDe
}

// Labels are the decision's tipo labels, "Redução de capital" for a decrease.
func (d Decision) Labels() []string {
	out := make([]string, 0, len(d.Tipos))
	for _, t := range d.Tipos {
		l := DOUTipoLabels[t]
		if t == "capital" && d.Reducao() {
			l = LabelReducao
		}
		if l == "" {
			l = DOUTipoLabels["outro"]
		}
		out = append(out, l)
	}
	return out
}

// CapitalText is "de R$ 1.000.000,00 para R$ 7.000.000,00 · +R$ 6.000.000,00
// (+600,00%)", or empty (§12).
func (d Decision) CapitalText() string {
	if d.CapitalPara == nil {
		return ""
	}
	if d.CapitalDe == nil {
		return "para " + FormatBRL(*d.CapitalPara)
	}
	t := "de " + FormatBRL(*d.CapitalDe) + " para " + FormatBRL(*d.CapitalPara)
	if c, _ := d.CapitalChange(); c != "" {
		t += " · " + c
	}
	return t
}

// CapitalChange is the change and its percentage of the previous capital,
// "+R$ 6.000.000,00 (+600,00%)" or "−R$ 6.000.000,00 (−60,00%)" (§12, C-D1–C-D3).
// It is empty when an amount is missing or both are equal (A40). highlight is
// true for increases above 100,00% (C-D6, A41).
func (d Decision) CapitalChange() (text string, highlight bool) {
	if d.CapitalDe == nil || d.CapitalPara == nil {
		return "", false
	}
	de, para := *d.CapitalDe, *d.CapitalPara
	delta := para - de
	if math.Round(delta*100) == 0 {
		return "", false
	}
	sign := "+"
	if delta < 0 {
		sign = "−" // U+2212
	}
	text = sign + FormatBRL(math.Abs(delta))
	if de <= 0 {
		return text, false
	}
	p := math.Abs(delta) / de * 100
	text += " (" + sign + FormatPercent(p) + ")"
	return text, delta > 0 && math.Round(p*100) > 10000
}

// FormatPercent prints a non-negative percentage with two decimals and
// thousands separators, "92.500,00%"; a non-zero value under 0,005 is "<0,01%".
func FormatPercent(p float64) string {
	hundredths := int64(math.Round(p * 100))
	if hundredths == 0 && p > 0 {
		return "<0,01%"
	}
	return Thousands(fmt.Sprint(hundredths/100)) + fmt.Sprintf(",%02d%%", hundredths%100)
}

// OrgaoLabel names the deciding body.
func (d Decision) OrgaoLabel() string {
	if l, ok := orgaoLabels[d.Orgao]; ok {
		return l
	}
	return d.Orgao
}

// Item turns the decision into a feed row.
func (d Decision) Item(inst InstRef) Item {
	labels := d.Labels()
	change, highlight := d.CapitalChange()
	if d.Aviso != "" {
		highlight = false // A42: a possibly wrong change is never highlighted
	}
	detail := d.CapitalText()
	if o := d.OrgaoLabel(); o != "" {
		if detail != "" {
			detail += " · "
		}
		detail += "decidido por " + o
	}
	return Item{
		Kind: KindDOU, Key: d.Key(), Date: d.Publicacao, Label: strings.Join(labels, " · "), Labels: labels,
		Title: strings.Join(d.Assuntos, "; "), Detail: detail, Change: change, ChangeHighlight: highlight,
		Warning: d.Aviso,
		Link:    d.Link, External: true,
		Institutions: []InstRef{inst},
	}
}

// FormatBRL prints reais as "R$ 1.040.000.000,00".
func FormatBRL(v float64) string {
	cents := int64(v*100 + 0.5)
	if v < 0 {
		cents = int64(v*100 - 0.5)
	}
	neg := cents < 0
	if neg {
		cents = -cents
	}
	s := "R$ " + Thousands(fmt.Sprint(cents/100)) + fmt.Sprintf(",%02d", cents%100)
	if neg {
		s = "-" + s
	}
	return s
}
