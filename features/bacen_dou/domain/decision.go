package domain

import (
	"regexp"
	"strings"
	"time"
)

// ParserVersion is the version of the decision parser. Raise it when a change
// should re-parse stored pages (D8).
const ParserVersion = 1

// Deciding bodies (the heading above a group of decisions).
const (
	OrgaoDeorf              = "deorf"
	OrgaoDiretor            = "diretor"
	OrgaoDiretoriaColegiada = "diretoria_colegiada"
)

// Decision flags.
const (
	FlagParseError  = "parse_error"  // no "Data: d.m.aaaa." in the decision
	FlagCNPJUnknown = "cnpj_unknown" // CNPJ raiz not in cad_instituicao (set by the store)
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
	Cut       bool // the block runs to the end of the text: the next page continues it
	Decisions []Decision
}

var (
	// boilerplate lines of every DOU page (certificate footer, header).
	boilerplate = regexp.MustCompile(`(?m)^.*(Documento assinado digitalmente|MP nº 2\.200-2|Infraestrutura de Chaves Públicas|Este documento pode ser verificado|autenticidade\.html|pelo código \d+|ISSN 1677-7069).*$|^\s*\d{1,4}\s*$`)
	spaces      = regexp.MustCompile(`\s+`)
	blockStart  = regexp.MustCompile(`DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO A ?V ?I ?S ?O ?S?`)
	heading     = regexp.MustCompile(`PROCESSOS? (?:DECIDIDOS?|APROVADOS?) PEL[OA] (DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO|DIRETORIA COLEGIADA|DIRETOR[A-ZÀ-Ý ]*?) ?:?(?: |$)`)
	decStart    = regexp.MustCompile(`(\d{5,6}) - (.{2,300}?) ?\(CNPJ:? ?(\d{2}\.\d{3}\.\d{3})\)\.? ?Assuntos?: ?`)
	signature   = regexp.MustCompile(`[A-ZÀ-Ý][A-ZÀ-Ý.' -]{3,80} Chefe(?: Substitut[oa])?\b`)
	nextArea    = regexp.MustCompile(`ÁREA DE [A-ZÀ-Ý]`)
	dataRx      = regexp.MustCompile(`Data: ?(\d{1,2})\.(\d{1,2})\.(\d{4})\.?`)
	decisaoRx   = regexp.MustCompile(`Decisão: ?`)
)

// Normalize removes the page boilerplate and collapses whitespace, so a block
// can be read across line breaks and joined with its continuation.
func Normalize(text string) string {
	t := boilerplate.ReplaceAllString(text, " ")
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
func parseBlock(body string) ([]Decision, bool) {
	ds := decStart.FindAllStringSubmatchIndex(body, -1)
	end, found := -1, false
	searchFrom := 0
	if len(ds) > 0 {
		searchFrom = ds[0][0]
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
	for i, m := range ds {
		if m[0] >= end {
			break
		}
		stop := end
		if i+1 < len(ds) && ds[i+1][0] < end {
			stop = ds[i+1][0]
		}
		text := strings.TrimSpace(body[m[0]:stop])
		// A heading for the next group sits between two decisions: cut it off.
		for _, h := range heads {
			if h[0] > m[0] && h[0] < stop {
				text = strings.TrimSpace(body[m[0]:h[0]])
				break
			}
		}
		d := Decision{
			Processo:    body[m[2]:m[3]],
			Instituicao: strings.TrimSpace(body[m[4]:m[5]]),
			CNPJRaiz:    strings.ReplaceAll(body[m[6]:m[7]], ".", ""),
			Orgao:       orgaoAt(body, heads, m[0]),
			Texto:       text,
		}
		rest := text[m[1]-m[0]:]
		if dm := lastMatch(dataRx, rest); dm != nil {
			d.DataDecisao = isoDate(rest[dm[2]:dm[3]], rest[dm[4]:dm[5]], rest[dm[6]:dm[7]])
			head := rest[:dm[0]]
			if dl := decisaoRx.FindStringIndex(head); dl != nil {
				d.Decisao = strings.TrimRight(strings.TrimSpace(head[dl[1]:]), ". ")
				head = head[:dl[0]]
			}
			d.Assuntos = SplitAssuntos(head)
		} else {
			d.Assuntos = SplitAssuntos(rest)
			d.Flags = append(d.Flags, FlagParseError)
		}
		out = append(out, d)
	}
	// Cut: no end marker, or the last decision is incomplete at the end of the text.
	cut := !found
	if n := len(out); n > 0 && out[n-1].HasFlag(FlagParseError) && !found {
		cut = true
	}
	return out, cut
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

// Search terms (spec §4.1). The portal matches all words, accent-sensitive;
// they never contain double quotes (F6).
const (
	TermStrict = "processos decididos pelo departamento de organização do sistema financeiro"
	TermLoose  = "departamento de organização do sistema financeiro"
)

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
