package domain

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
	"unicode"
)

// Decision types (spec §4.3).
const (
	TipoCapital       = "capital"
	TipoControle      = "controle"
	TipoDenominacao   = "denominacao"
	TipoAutorizacao   = "autorizacao"
	TipoCancelamento  = "cancelamento"
	TipoIncorporacao  = "incorporacao"
	TipoFusao         = "fusao"
	TipoCisao         = "cisao"
	TipoTransformacao = "transformacao"
	TipoObjetoSocial  = "objeto_social"
	TipoSede          = "sede"
	TipoArquivamento  = "arquivamento"
	TipoIndeferimento = "indeferimento"
	TipoOutro         = "outro"
)

// Assunto is one subject of a decision with its type and, for capital
// changes, the amounts in cents (0 when not stated).
type Assunto struct {
	Texto       string
	Tipo        string
	CapitalDe   int64
	CapitalPara int64
	Flag        string // FlagCapital* when the amounts may be wrong (§12)
}

// tipoRules are tried in order; the first match wins, so a cancellation that
// mentions a new name stays a cancellation.
var tipoRules = []struct {
	tipo string
	rx   *regexp.Regexp
}{
	{TipoCancelamento, regexp.MustCompile(`cancelamento d[ae] autorizacao`)},
	{TipoArquivamento, regexp.MustCompile(`arquivamento`)},
	{TipoIndeferimento, regexp.MustCompile(`indeferimento`)},
	// A subject that starts with a control change is controle even when it
	// cites a capital change (C-D5: C6 2025).
	{TipoControle, regexp.MustCompile(`^(transferencia|alteracao|assuncao|aquisicao) d[oe] controle`)},
	{TipoCapital, regexp.MustCompile(`(alteracao|aumento|reducao) d[oe] capital`)},
	{TipoControle, regexp.MustCompile(`(transferencia|alteracao|assuncao|aquisicao) d[oe] controle|controle societario|ingresso .*control`)},
	{TipoIncorporacao, regexp.MustCompile(`incorporacao`)},
	{TipoFusao, regexp.MustCompile(`\bfusao\b`)},
	{TipoCisao, regexp.MustCompile(`\bcisao\b`)},
	{TipoTransformacao, regexp.MustCompile(`transformacao`)},
	{TipoAutorizacao, regexp.MustCompile(`autorizacao|constituicao`)},
	{TipoDenominacao, regexp.MustCompile(`denominacao`)},
	{TipoObjetoSocial, regexp.MustCompile(`objeto social`)},
	{TipoSede, regexp.MustCompile(`\bsede\b`)},
}

// strictCapitalRx is the well-formed "de R$ X para R$ Y" (parser v5).
var strictCapitalRx = regexp.MustCompile(`de R\$ ?([\d.]+,\d{2}) para R\$ ?([\d.]+,\d{2})`)

// Tolerant forms (§12): any run of "R$", "$" and spaces as the sign, "para"
// glued to the first amount, separators typed in the wrong place.
const (
	sign   = `(?:R?\$\s*)+`
	amount = `(\d[\d.,]*\d(?:,\s\d\d)?)`
)

var (
	deParaRx   = regexp.MustCompile(`de\s*` + sign + amount + `\s*para\s*` + sign + amount)
	paraRx     = regexp.MustCompile(`para\s*` + sign + amount)
	deSignRx   = regexp.MustCompile(`\bde\s*` + sign)
	mentionsRx = regexp.MustCompile(`\b(?:de|para)\s*` + sign)
)

// capitalAmounts reads the amounts of a capital subject (§12). de is 0 when
// only the new capital is stated.
func capitalAmounts(p string) (de, para int64, flag string) {
	if m := strictCapitalRx.FindStringSubmatch(p); m != nil {
		if de, para = Reais(m[1]), Reais(m[2]); para != 0 {
			return de, para, ""
		}
	}
	if m := deParaRx.FindStringSubmatch(p); m != nil {
		d, adjD, okD := ReaisTolerant(m[1])
		v, adjP, okP := ReaisTolerant(m[2])
		if okD && okP {
			if implausible(d, v) {
				return 0, 0, FlagCapitalSuspeito
			}
			if adjD || adjP {
				flag = FlagCapitalAjustado
			}
			return d, v, flag
		}
		return 0, 0, FlagCapitalIncompleto
	}
	if !deSignRx.MatchString(p) {
		if m := paraRx.FindStringSubmatch(p); m != nil {
			if v, adj, ok := ReaisTolerant(m[1]); ok {
				if adj {
					flag = FlagCapitalAjustado
				}
				return 0, v, flag
			}
		}
	}
	if mentionsRx.MatchString(p) {
		return 0, 0, FlagCapitalIncompleto
	}
	return 0, 0, ""
}

// implausible reports whether two corrected amounts differ by more than
// 1,000× (C-D4).
func implausible(a, b int64) bool {
	if a <= 0 || b <= 0 {
		return false
	}
	return a > 1000*b || b > 1000*a
}

// ReaisTolerant parses an amount typed with mistakes into cents (§12): the
// last separator followed by two digits is the decimal one (comma or point),
// every other separator is a thousands one; ",000" is read as ",00". adjusted
// is true when the reading relied on one of the ambiguous rules (a comma used
// as thousands separator, or three decimals): the card then warns (C-D2, C-D3).
func ReaisTolerant(s string) (cents int64, adjusted, ok bool) {
	s = strings.ReplaceAll(s, " ", "")
	last := strings.LastIndexAny(s, ".,")
	if last < 0 {
		return 0, false, false
	}
	intPart, dec := s[:last], s[last+1:]
	switch {
	case len(dec) == 2:
	case len(dec) == 3 && s[last] == ',' && dec[2] == '0':
		dec, adjusted = dec[:2], true
	default:
		return 0, false, false
	}
	groups := strings.FieldsFunc(intPart, func(r rune) bool { return r == '.' || r == ',' })
	if len(groups) == 0 || len(groups[0]) > 3 && len(groups) > 1 {
		return 0, false, false
	}
	for _, g := range groups[1:] {
		if len(g) != 3 {
			return 0, false, false
		}
	}
	if strings.Contains(intPart, ",") {
		adjusted = true
	}
	n, err := strconv.ParseInt(strings.Join(groups, "")+dec, 10, 64)
	if err != nil {
		return 0, false, false
	}
	return n, adjusted, true
}

// SplitAssuntos splits the subjects of a decision on ";" and types each one.
func SplitAssuntos(s string) []Assunto {
	var out []Assunto
	for _, part := range strings.Split(s, ";") {
		p := strings.TrimRight(strings.TrimSpace(part), ". ")
		if p == "" {
			continue
		}
		a := Assunto{Texto: p, Tipo: ClassifyAssunto(p)}
		if a.Tipo == TipoCapital {
			a.CapitalDe, a.CapitalPara, a.Flag = capitalAmounts(p)
		}
		out = append(out, a)
	}
	return out
}

// ClassifyAssunto returns the type of one subject.
func ClassifyAssunto(s string) string {
	k := fold(s)
	for _, r := range tipoRules {
		if r.rx.MatchString(k) {
			return r.tipo
		}
	}
	return TipoOutro
}

// Reais parses "1.040.000.000,00" into cents; 0 when malformed.
func Reais(s string) int64 {
	s = strings.ReplaceAll(s, ".", "")
	parts := strings.Split(s, ",")
	if len(parts) != 2 || len(parts[1]) != 2 {
		return 0
	}
	n, err := strconv.ParseInt(parts[0]+parts[1], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// fold lower-cases and strips accents.
func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(strings.ToLower(s)) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
