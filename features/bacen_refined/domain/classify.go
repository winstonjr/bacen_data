package domain

import (
	"regexp"
	"strings"
)

// TextWindow is how much of the plain full text the rules read (§4.1).
const TextWindow = 4000

// TextLead is how much of the text the main rules read when the ementa gave
// nothing: the opening, which plays the ementa's role in old documents.
// Declarações de propósito are resolved over the whole window.
const TextLead = 600

// Confidences by source (§4.2).
const (
	ConfEmenta = 0.9
	ConfTexto  = 0.7
)

// Review queue reasons.
const (
	ReasonSemRegra   = "sem_regra"
	ReasonDeclaracao = "declaracao_nao_resolvida"
)

// Doc is a document to classify.
type Doc struct {
	Titulo, Ementa, Texto string // as published (HTML)
}

// Label is one evento found in a document.
type Label struct {
	Evento     string
	Parent     string
	Stage      string
	Polarity   string
	Confidence float64
	Source     string // ementa | texto
	Span       string
	SpanStart  int
	SpanEnd    int
	tema       string // the matching rule's tema, when it overrides the evento's
}

// Mention is an institution the document is about.
type Mention struct {
	Raiz   string
	How    string // cnpj | nome
	Source string // ementa | texto
}

// Result is the classification of one document.
type Result struct {
	Tema      string
	Labels    []Label
	Mentions  []Mention
	Processos []string
	Review    string // queue reason, empty when settled
}

// Classifier classifies documents with the lexicon, the registry names and the
// set of known CNPJ raízes.
type Classifier struct {
	Names *NameMatcher
	Known map[string]bool
}

type part struct {
	plain  string
	f      Folded
	source string
	conf   float64
	ementa string // the document's folded ementa: rule exclusions are checked on it
}

var noEntities = map[string]bool{TemaPoliticaMonet: true, TemaMercadoAberto: true, TemaCambio: true, TemaTaxas: true}

// Classify applies the rules to one document (§4.2–§4.4).
func (c Classifier) Classify(d Doc) Result {
	ementaPlain := PlainText(d.Ementa)
	textPlain := PlainText(d.Texto)
	if len(textPlain) > TextWindow {
		textPlain = cutRunes(textPlain, TextWindow)
	}
	em := part{plain: ementaPlain, f: Fold(ementaPlain), source: "ementa", conf: ConfEmenta}
	em.ementa = em.f.Text
	tx := part{plain: textPlain, f: Fold(textPlain), source: "texto", conf: ConfTexto, ementa: em.f.Text}

	var r Result
	labels := matchRules(rules, em)
	declaracao := hasCode(labels, "declaracao_proposito")
	if declaracao {
		resolved := matchRules(declaracaoRules, em)
		if len(resolved) == 0 {
			resolved = matchRules(declaracaoRules, tx)
		}
		if len(resolved) > 0 {
			labels = withoutCode(labels, "declaracao_proposito")
			for _, l := range resolved {
				if !hasCode(labels, l.Evento) {
					if l.Stage == "" {
						l.Stage = StageIntencao
					}
					labels = append(labels, l)
				}
			}
		} else {
			r.Review = ReasonDeclaracao
		}
	}
	if len(labels) == 0 {
		lead := part{plain: cutRunes(textPlain, TextLead), source: "texto", conf: ConfTexto, ementa: em.f.Text}
		lead.f = Fold(lead.plain)
		labels = matchRules(rules, lead)
		if hasCode(labels, "declaracao_proposito") {
			if resolved := matchRules(declaracaoRules, tx); len(resolved) > 0 {
				labels = withoutCode(labels, "declaracao_proposito")
				for _, l := range resolved {
					if !hasCode(labels, l.Evento) {
						if l.Stage == "" {
							l.Stage = StageIntencao
						}
						labels = append(labels, l)
					}
				}
			} else {
				r.Review = ReasonDeclaracao
			}
		}
	}
	doc := em.f.Text + " " + tx.f.Text
	for i := range labels {
		finishLabel(&labels[i], doc)
	}
	r.Labels = labels
	if len(labels) > 0 {
		r.Tema = temaOf(labels[0])
	} else {
		for _, p := range []part{em, tx} {
			for _, t := range temaRules {
				if t.rx.MatchString(p.f.Text) {
					r.Tema = t.tema
					break
				}
			}
			if r.Tema != "" {
				break
			}
		}
	}
	if r.Tema == "" && len(labels) == 0 {
		r.Review = ReasonSemRegra
	}
	if !noEntities[r.Tema] {
		r.Mentions = c.mentions(em, tx)
	}
	r.Processos = FindProcessos(ementaPlain + "\n" + textPlain)
	return r
}

func temaOf(l Label) string {
	if l.tema != "" {
		return l.tema
	}
	if e, ok := EventoByCode(l.Evento); ok {
		return e.Tema
	}
	return ""
}

// mentions resolves the institutions: when the ementa names any, those are the
// document's subject and the text's are not added (the text often cites
// related institutions too).
func (c Classifier) mentions(parts ...part) []Mention {
	var out []Mention
	seen := map[string]bool{}
	for _, p := range parts {
		if len(out) > 0 {
			break
		}
		for _, raiz := range FindRoots(p.plain) {
			if c.Known[raiz] && !seen[raiz] {
				seen[raiz] = true
				out = append(out, Mention{Raiz: raiz, How: "cnpj", Source: p.source})
			}
		}
		for _, raiz := range c.Names.Find(p.f.Text) {
			if c.Known[raiz] && !seen[raiz] {
				seen[raiz] = true
				out = append(out, Mention{Raiz: raiz, How: "nome", Source: p.source})
			}
		}
	}
	return out
}

func matchRules(rs []rule, p part) []Label {
	var out []Label
	groups := map[string]bool{}
	for _, ru := range rs {
		if ru.group != "" && groups[ru.group] {
			continue
		}
		// Exclusions read the ementa (or, without one, the text): signatures
		// deep in the text name BCB departments in every document.
		excl := p.ementa
		if excl == "" {
			excl = p.f.Text
		}
		if ru.not != nil && ru.not.MatchString(excl) {
			continue
		}
		loc := ru.rx.FindStringIndex(p.f.Text)
		if loc == nil || hasCode(out, ru.code) {
			continue
		}
		if ru.group != "" {
			groups[ru.group] = true
		}
		start, end, span := p.f.Span(loc[0], loc[1])
		l := Label{Evento: ru.code, Parent: Parent(ru.code), Stage: ru.stage, Confidence: p.conf, Source: p.source,
			Span: span, SpanStart: start, SpanEnd: end}
		if ru.stage == "" {
			l.Stage = stageNear(p.f.Text, loc[0], loc[1])
		}
		l.tema = ru.tema
		out = append(out, l)
	}
	return out
}

var stageVerbs = []struct {
	stage string
	rx    *regexp.Regexp
}{
	{StageEncerrado, rx(`\b(?:cessad\w*|cessacao|cessar|encerr\w*|levantament\w*|levant\w*)\b`)},
	{StageProrrogado, rx(`\bprorrog\w*`)},
	{StageArquivado, rx(`\barquiv\w*`)},
	{StageIndeferido, rx(`\bindefer\w*`)},
	{StageConsulta, rx(`\beventuais objecoes\b|\bobjecoes\b`)},
	{StageIntencao, rx(`\b(?:intencao|pedido|pretend\w*|interesse em|declarac\w* de proposito)\b`)},
	{StageAprovado, rx(`\b(?:decret\w*|nomei\w*|nomear|nomeacao|design\w*|aprovad\w*|aprova|autoriz\w*|instaur\w*|determin\w*|cancela)\b`)},
}

// stageNear reads the words around a match (90 bytes before, 40 after).
func stageNear(text string, i, j int) string {
	from := max(0, i-90)
	to := min(len(text), j+40)
	w := text[from:to]
	for _, s := range stageVerbs {
		if s.rx.MatchString(w) {
			return s.stage
		}
	}
	return ""
}

var (
	objecoesRx = rx(`\beventuais objecoes\b`)
	aprovadoRx = rx(`\bnomes? aprovados?\b`)
	pedidoCanc = rx(`\bpedido de cancelamento\b`)
	declProp   = rx(`\bdeclarac\w* de proposito\b`)
)

// finishLabel applies the document-level stage cues and the polarity.
func finishLabel(l *Label, doc string) {
	switch l.Evento {
	case "nomeacao_administrador", "ma.transferencia_controle", "ma.participacao_qualificada", "constituicao":
		switch {
		case objecoesRx.MatchString(doc):
			l.Stage = StageConsulta
		case aprovadoRx.MatchString(doc):
			l.Stage = StageAprovado
		case l.Stage == "" || l.Stage == StageAprovado && strings.Contains(doc, "interesse em assumir"):
			l.Stage = StageIntencao
		}
	case "cancelamento_autorizacao":
		if pedidoCanc.MatchString(doc) || strings.Contains(doc, "intencao de cancelar") {
			l.Stage = StageIntencao
		}
	}
	e, _ := EventoByCode(l.Evento)
	l.Polarity = e.Polarity
	switch l.Evento {
	case "liquidacao_extrajudicial", "intervencao", "raet", "indisponibilidade_bens", "inquerito":
		if l.Stage == StageEncerrado || l.Stage == StageArquivado {
			l.Polarity = Neutro
		}
	case "cancelamento_autorizacao":
		// A request or a declaração de propósito to cancel is voluntary.
		if pedidoCanc.MatchString(doc) || declProp.MatchString(doc) {
			l.Polarity = Neutro
		}
	}
}

func hasCode(ls []Label, code string) bool {
	for _, l := range ls {
		if l.Evento == code {
			return true
		}
	}
	return false
}

func withoutCode(ls []Label, code string) []Label {
	out := ls[:0:0]
	for _, l := range ls {
		if l.Evento != code {
			out = append(out, l)
		}
	}
	return out
}

func cutRunes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n]
}
