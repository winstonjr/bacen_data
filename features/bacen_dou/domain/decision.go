package domain

import (
	"regexp"
	"strings"
	"time"
)

// ParserVersion is the version of the decision parser. Raise it when a change
// should re-parse stored pages (D8).
const ParserVersion = 6 // v6: tolerant capital amounts and their flags (§12)

// Deciding bodies (the heading above a group of decisions).
const (
	OrgaoDeorf              = "deorf"
	OrgaoDiretor            = "diretor"
	OrgaoDiretoriaColegiada = "diretoria_colegiada"
)

// Decision flags.
const (
	FlagParseError  = "parse_error"  // no "Data: d.m.aaaa." nor "Em d de mês de aaaa" in the decision
	FlagCNPJUnknown = "cnpj_unknown" // CNPJ raiz not in cad_instituicao (set by the store)

	// Capital amounts that may be wrong (§12, C-D2–C-D6).
	FlagCapitalAjustado   = "capital_ajustado"   // read with the ambiguous-separator or three-decimal rule
	FlagCapitalSuspeito   = "capital_suspeito"   // corrected amounts differ by more than 1,000×: left empty
	FlagCapitalIncompleto = "capital_incompleto" // "de R$"/"para R$" present but an amount couldn't be read
)

// Decision is one BCB decision published in the DOU Seção 3 (spec §4.3).
type Decision struct {
	Ordem       int // position on the page, from 1
	Processo    string
	Instituicao string
	CNPJRaiz    string // 8 digits
	Orgao       string
	Assuntos    []Assunto
	Decisao     string // who decided, when stated
	DataDecisao string // yyyy-mm-dd; empty on parse_error
	Texto       string // the whole decision as printed (whitespace collapsed)
	Flags       []string
}

// HasFlag reports whether the decision carries flag f.
func (d Decision) HasFlag(f string) bool {
	for _, x := range d.Flags {
		if x == f {
			return true
		}
	}
	return false
}

// Block is what a page (or a page plus its continuation) holds.
type Block struct {
	Relevant  bool // a BCB DEORF block was found
	Cut       bool // the page's own block runs to its end: the next page continues it
	Decisions []Decision
}

var (
	// boilerplate lines of every DOU page (certificate footer, header).
	boilerplate = regexp.MustCompile(`(?m)^.*(Documento assinado digitalmente|MP nº 2\.200-2|Infraestrutura de Chaves Públicas|Este documento pode ser verificado|autenticidade\.html|pelo código \d+|ISSN 1677-7069).*$|^\s*\d{1,4}\s*$`)
	spaces      = regexp.MustCompile(`\s+`)
	blockStart  = regexp.MustCompile(`DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO A ?V ?I ?S ?O ?S?`)
	heading     = regexp.MustCompile(`PROCESSOS? (?:DECIDIDOS?|APROVADOS?) PEL[OA] (DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO|DIRETORIA COLEGIADA|DIRETOR[A-ZÀ-Ý ]*?) ?:?(?: |$)`)
	decMarker   = regexp.MustCompile(`(?:^| )(\d{5,6}) - [A-ZÀ-Ý0-9]`)
	decHead     = regexp.MustCompile(`^(\d{5,6}) - `)
	assuntoRx   = regexp.MustCompile(`Assuntos?: ?`)
	cnpjRx      = regexp.MustCompile(`\(CNPJ:? ?(\d{2}\.\d{3}\.\d{3})\)`)
	signature   = regexp.MustCompile(`[A-ZÀ-Ý][A-ZÀ-Ý.' -]{3,80} Chefe(?: Substitut[oa])?\b`)
	nextArea    = regexp.MustCompile(`ÁREA DE [A-ZÀ-Ý]`)
	dataRx      = regexp.MustCompile(`Data: ?(\d{1,2})[ºo°]?\.(\d{1,2})\.(\d{4})\.?`)
	decisaoRx   = regexp.MustCompile(`Decisão: ?`)
	// emRx is the long-form date some decisions end with ("Em 23 de dezembro
	// de 2022."); the month is matched by its first three letters, which
	// tolerates typos such as "agosoto".
	emRx = regexp.MustCompile(`Em (\d{1,2})[ºo°]? de ([A-Za-zçÇ]{3,12}) de (\d{4})\.?`)
	// ctrlInWord is a control character printed in place of a hyphen
	// ("Gerente\x02Técnico").
	ctrlInWord = regexp.MustCompile(`(\pL)[\x00-\x08\x0e-\x1f](\pL)`)
)

var meses = map[string]string{
	"jan": "1", "fev": "2", "mar": "3", "abr": "4", "mai": "5", "jun": "6",
	"jul": "7", "ago": "8", "set": "9", "out": "10", "nov": "11", "dez": "12",
}

// Normalize removes the page boilerplate and collapses whitespace, so a block
// can be read across line breaks and joined with its continuation.
func Normalize(text string) string {
	t := ctrlInWord.ReplaceAllString(text, "$1-$2")
	t = boilerplate.ReplaceAllString(t, " ")
	return strings.TrimSpace(spaces.ReplaceAllString(t, " "))
}

// ParsePage reads the BCB decisions of one page's text.
func ParsePage(text string) Block { return parse(Normalize(text), -1) }

// ParseContinued reads a block that starts on first and continues on next
// (D7). Decisions are numbered as if they were all on the first page.
func ParseContinued(first, next string) Block {
	a := Normalize(first)
	return parse(a+" "+Normalize(next), len(a))
}

// ParseWithNext reads one page, completing a cut block with the next page's
// text when there is one (D7). Cut always describes the page on its own, so it
// stays true after the join: storing the joined value would make the next
// re-parse skip the continuation.
func ParseWithNext(text, next string) Block {
	b := ParsePage(text)
	if !b.Cut || next == "" {
		return b
	}
	c := ParseContinued(text, next)
	c.Cut = true
	return c
}

func parse(t string, firstLen int) Block {
	var b Block
	starts := blockStart.FindAllStringIndex(t, -1)
	if firstLen >= 0 {
		// Only blocks that start on the first page belong to it.
		var keep [][]int
		for _, s := range starts {
			if s[0] < firstLen {
				keep = append(keep, s)
			}
		}
		starts = keep
	}
	for i, s := range starts {
		b.Relevant = true
		limit := len(t)
		if i+1 < len(starts) {
			limit = starts[i+1][0]
		}
		body := t[s[1]:limit]
		decs, cut := parseBlock(body)
		if i+1 == len(starts) && cut {
			b.Cut = true
		}
		for _, d := range decs {
			d.Ordem = len(b.Decisions) + 1
			b.Decisions = append(b.Decisions, d)
		}
	}
	return b
}

// parseBlock splits a block body into decisions and tells whether it is cut.
// Decisions start at "NNNNNN - <Name>"; each piece runs to the next start,
// the next heading or the block end, so a decision without CNPJ (a foreign
// institution's representation) never swallows the next one.
func parseBlock(body string) ([]Decision, bool) {
	marks := decMarker.FindAllStringSubmatchIndex(body, -1)
	end, found := -1, false
	searchFrom := 0
	if len(marks) > 0 {
		searchFrom = marks[0][2]
	}
	for _, rx := range []*regexp.Regexp{signature, nextArea} {
		if loc := rx.FindStringIndex(body[searchFrom:]); loc != nil {
			if p := searchFrom + loc[0]; !found || p < end {
				end, found = p, true
			}
		}
	}
	if !found {
		end = len(body)
	}
	heads := heading.FindAllStringSubmatchIndex(body, -1)
	var out []Decision
	for i, m := range marks {
		start := m[2] // the process number
		if start >= end {
			break
		}
		stop := end
		if i+1 < len(marks) && marks[i+1][2] < end {
			stop = marks[i+1][2]
		}
		for _, h := range heads {
			if h[0] > start && h[0] < stop {
				stop = h[0]
				break
			}
		}
		d, ok := parseDecision(strings.TrimSpace(body[start:stop]))
		if !ok {
			continue // a number followed by a name but no subject: not a decision
		}
		d.Orgao = orgaoAt(body, heads, start)
		out = append(out, d)
	}
	// Cut: no end marker after the decisions.
	return out, !found
}

// parseDecision reads one decision: "NNNNNN - <name> [(CNPJ 00.000.000)]
// [. Sede: …]. Assunto(s): … [Decisão: ….] Data: d.m.aaaa."
func parseDecision(text string) (Decision, bool) {
	m := decHead.FindStringSubmatch(text)
	if m == nil {
		return Decision{}, false
	}
	al := assuntoRx.FindStringIndex(text)
	if al == nil {
		return Decision{}, false
	}
	d := Decision{Processo: m[1], Texto: text}
	head := text[len(m[0]):al[0]]
	if c := cnpjRx.FindStringSubmatchIndex(head); c != nil {
		d.CNPJRaiz = strings.ReplaceAll(head[c[2]:c[3]], ".", "")
		d.Instituicao = strings.TrimSpace(head[:c[0]])
	} else {
		// No CNPJ (a foreign institution): the name ends at ". Sede:" or before "Assunto".
		if i := strings.Index(head, ". Sede:"); i >= 0 {
			head = head[:i]
		}
		d.Instituicao = strings.TrimSuffix(strings.TrimSpace(head), ".")
	}
	rest := text[al[1]:]
	dm := lastMatch(dataRx, rest)
	if dm != nil {
		d.DataDecisao = isoDate(rest[dm[2]:dm[3]], rest[dm[4]:dm[5]], rest[dm[6]:dm[7]])
	} else if dm = lastMatch(emRx, rest); dm != nil {
		if mes, ok := meses[strings.ToLower(rest[dm[4]:dm[4]+3])]; ok {
			d.DataDecisao = isoDate(rest[dm[2]:dm[3]], mes, rest[dm[6]:dm[7]])
		}
		if d.DataDecisao == "" {
			dm = nil
		}
	}
	if dm != nil {
		subj := rest[:dm[0]]
		if dl := decisaoRx.FindStringIndex(subj); dl != nil {
			d.Decisao = strings.TrimRight(strings.TrimSpace(subj[dl[1]:]), ". ")
			subj = subj[:dl[0]]
		}
		d.Assuntos = SplitAssuntos(subj)
	} else {
		d.Assuntos = SplitAssuntos(rest)
		d.Flags = append(d.Flags, FlagParseError)
	}
	for _, a := range d.Assuntos {
		if a.Flag != "" && !d.HasFlag(a.Flag) {
			d.Flags = append(d.Flags, a.Flag)
		}
	}
	return d, true
}

func orgaoAt(body string, heads [][]int, pos int) string {
	org := OrgaoDeorf
	for _, h := range heads {
		if h[0] > pos {
			break
		}
		name := body[h[2]:h[3]]
		switch {
		case strings.Contains(name, "COLEGIADA"):
			org = OrgaoDiretoriaColegiada
		case strings.HasPrefix(name, "DIRETOR"):
			org = OrgaoDiretor
		default:
			org = OrgaoDeorf
		}
	}
	return org
}

func lastMatch(rx *regexp.Regexp, s string) []int {
	all := rx.FindAllStringSubmatchIndex(s, -1)
	if len(all) == 0 {
		return nil
	}
	return all[len(all)-1]
}

func isoDate(d, m, y string) string {
	t, err := time.Parse("2.1.2006", d+"."+m+"."+y)
	if err != nil {
		return ""
	}
	return t.Format("2006-01-02")
}

// SearchTerm finds the pages with BCB/DEORF decisions (spec §4.1). The portal
// matches all words (accent-sensitive), so this term finds every page the
// longer heading "processos decididos pelo departamento de organização do
// sistema financeiro" would, plus the 2020 pages whose heading differs; a
// second, stricter search would only repeat requests. Never double quotes (F6).
const SearchTerm = "departamento de organização do sistema financeiro"

var edicaoRx = regexp.MustCompile(`ISSN 1677-7069 Nº (\d+)`)

// Edicao reads the edition number from a page's header ("" if absent).
func Edicao(text string) string {
	if m := edicaoRx.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

// CNPJRaiz turns a lookup query (8 or 14 digits, any punctuation) into a
// CNPJ raiz; ok is false otherwise.
func CNPJRaiz(q string) (string, bool) {
	var b strings.Builder
	for _, r := range q {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case strings.ContainsRune("./- ", r):
		default:
			return "", false
		}
	}
	d := b.String()
	switch len(d) {
	case 8:
		return d, true
	case 14:
		return d[:8], true
	}
	return "", false
}
