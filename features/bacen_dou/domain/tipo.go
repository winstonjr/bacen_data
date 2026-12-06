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
	{TipoCapital, regexp.MustCompile(`(alteracao|aumento|reducao) d[oe] capital`)},
	{TipoControle, regexp.MustCompile(`(transferencia|alteracao|assuncao|aquisicao) d[oe] controle|controle societario|ingresso .*control`)},
	{TipoIncorporacao, regexp.MustCompile(`incorporacao`)},
	{TipoFusao, regexp.MustCompile(`\bfusao\b`)},
	{TipoCisao, regexp.MustCompile(`\bcisao\b`)},
	{TipoTransformacao, regexp.MustCompile(`transformacao`)},
	{TipoAutorizacao, regexp.MustCompile(`autorizacao para (funcionamento|funcionar|operar)|constituicao`)},
	{TipoDenominacao, regexp.MustCompile(`denominacao`)},
	{TipoObjetoSocial, regexp.MustCompile(`objeto social`)},
	{TipoSede, regexp.MustCompile(`\bsede\b`)},
}

var capitalRx = regexp.MustCompile(`de R\$ ?([\d.]+,\d{2}) para R\$ ?([\d.]+,\d{2})`)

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
			if m := capitalRx.FindStringSubmatch(p); m != nil {
				a.CapitalDe, a.CapitalPara = Reais(m[1]), Reais(m[2])
			}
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
