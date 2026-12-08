package domain

import "regexp"

// RulesVersion is the version of the lexicon. Raise it whenever a change
// alters the output: the next run re-classifies every document (§4.5).
const RulesVersion = 1

// ExtractorVersion is stored with every label.
func ExtractorVersion() string { return "rules-" + itoa(RulesVersion) }

// Temas (§4.2).
const (
	TemaAutorizacao    = "autorizacao"
	TemaRegimeEspecial = "regime_especial"
	TemaSupervisao     = "supervisao_sancao"
	TemaPoliticaMonet  = "politica_monetaria"
	TemaMercadoAberto  = "mercado_aberto"
	TemaCambio         = "cambio"
	TemaTaxas          = "taxas_referencia"
	TemaRegulacao      = "regulacao"
	TemaInstitucional  = "institucional"
)

// Estágios (§4.2).
const (
	StageIntencao   = "intencao_pedido"
	StageConsulta   = "consulta_publica"
	StageAprovado   = "aprovado_decretado"
	StageProrrogado = "prorrogado"
	StageEncerrado  = "encerrado_cessado"
	StageArquivado  = "arquivado"
	StageIndeferido = "indeferido"
	StageRetificado = "retificacao"
)

// Polaridades (§4.2).
const (
	Adverso  = "adverso"
	Neutro   = "neutro"
	Expansao = "expansao"
)

// Evento describes one evento code.
type Evento struct {
	Code     string
	Label    string // Portuguese label for pages
	Tema     string
	Polarity string // default polarity
}

// Parent is "ma" for every ma.* code, empty otherwise.
func Parent(code string) string {
	if len(code) > 3 && code[:3] == "ma." {
		return "ma"
	}
	return ""
}

// Eventos lists every evento code, in display order.
var Eventos = []Evento{
	{"liquidacao_extrajudicial", "Liquidação extrajudicial", TemaRegimeEspecial, Adverso},
	{"intervencao", "Intervenção", TemaRegimeEspecial, Adverso},
	{"raet", "RAET", TemaRegimeEspecial, Adverso},
	{"liquidante_interventor", "Liquidante / interventor", TemaRegimeEspecial, Neutro},
	{"indisponibilidade_bens", "Indisponibilidade de bens", TemaRegimeEspecial, Adverso},
	{"inquerito", "Inquérito", TemaSupervisao, Adverso},
	{"processo_sancionador", "Processo sancionador", TemaSupervisao, Adverso},
	{"penalidade", "Penalidade", TemaSupervisao, Adverso},
	{"inabilitacao", "Inabilitação", TemaSupervisao, Adverso},
	{"termo_compromisso", "Termo de compromisso", TemaSupervisao, Neutro},
	{"cancelamento_autorizacao", "Cancelamento de autorização", TemaAutorizacao, Adverso},
	{"ma.transferencia_controle", "Transferência de controle", TemaAutorizacao, Neutro},
	{"ma.participacao_qualificada", "Participação qualificada", TemaAutorizacao, Neutro},
	{"ma.reorganizacao_societaria", "Incorporação, fusão ou cisão", TemaAutorizacao, Neutro},
	{"constituicao", "Constituição", TemaAutorizacao, Expansao},
	{"aumento_capital", "Aumento de capital", TemaAutorizacao, Expansao},
	{"reducao_capital", "Redução de capital", TemaAutorizacao, Neutro},
	{"transformacao", "Transformação", TemaAutorizacao, Neutro},
	{"mudanca_denominacao", "Mudança de denominação", TemaAutorizacao, Neutro},
	{"mudanca_sede", "Mudança de sede", TemaAutorizacao, Neutro},
	{"dependencia_exterior", "Dependência no exterior", TemaAutorizacao, Expansao},
	{"nomeacao_administrador", "Nomeação de administradores", TemaAutorizacao, Neutro},
	{"declaracao_proposito", "Declaração de propósito", TemaAutorizacao, Neutro},
	{"resultado_leilao", "Resultado de leilão", TemaMercadoAberto, Neutro},
	{"leilao_swap", "Leilão de swap", TemaCambio, Neutro},
	{"leilao_cambio", "Leilão de câmbio", TemaCambio, Neutro},
	{"oferta_publica_titulos", "Oferta pública de títulos", TemaMercadoAberto, Neutro},
	{"decisao_copom", "Decisão do Copom", TemaPoliticaMonet, Neutro},
	{"divulgacao_taxa", "Divulgação de taxa", TemaTaxas, Neutro},
	{"retificacao", "Retificação", TemaRegulacao, Neutro},
}

// EventoByCode looks an evento up.
func EventoByCode(code string) (Evento, bool) {
	for _, e := range Eventos {
		if e.Code == code {
			return e, true
		}
	}
	return Evento{}, false
}

// rule is one lexicon entry, matched on folded text.
type rule struct {
	code  string
	rx    *regexp.Regexp
	not   *regexp.Regexp // skip the rule when this matches the folded text
	stage string         // fixed stage; empty = detect from the words around the match
	tema  string         // overrides the evento's tema
	group string         // only the first matching rule of a group applies
}

func rx(s string) *regexp.Regexp { return regexp.MustCompile(s) }

// bcbInternal marks texts about the BCB's own departments (renamed or merged
// units), which are not institution events.
var bcbInternal = rx(`\b(?:departamentos?|estrutura administrativa|unidades? vinculadas?|jurisdicao|diretor de|areas? de regulacao|deres|deliq)\b`)

const (
	verbsRegime = `\b(decret\w*|cessad\w*|cessacao|encerr\w*|prorrog\w*|convert\w*|levant\w*)\b(?: \S+){0,8}? `
)

// rules are tried in this order; the tema of a document is the tema of its
// first label.
var rules = []rule{
	{code: "liquidacao_extrajudicial", rx: rx(verbsRegime + `liquidacao(?: extrajudicial)?\b`)},
	{code: "intervencao", rx: rx(verbsRegime + `(?:a |o |de )?intervencao\b`)},
	{code: "raet", rx: rx(verbsRegime + `(?:regime de administracao especial temporaria|raet)\b`)},
	{code: "liquidante_interventor", rx: rx(`\b(nome\w*|dispens\w*|design\w*|substitu\w*|destitu\w*)\b(?: \S+){0,10}? (liquidante|interventor|conselho diretor)\b`)},
	{code: "indisponibilidade_bens", rx: rx(`\bindisponibilidade (?:d[aeo]s? |sobre (?:os |o )?)?(?:bens|patrimonio)`)},
	{code: "inquerito", rx: rx(`\binquerito\b`)},
	{code: "processo_sancionador", rx: rx(`\bprocesso (?:administrativo )?sancionador`)},
	{code: "inabilitacao", rx: rx(`\binabilit\w*`)},
	{code: "penalidade", rx: rx(`\b(?:aplicacao de penalidade|penalidade de (?:multa|advertencia|inabilitacao)|advertencia publica)\b`)},
	{code: "termo_compromisso", rx: rx(`\btermo de compromisso\b`)},
	{code: "cancelamento_autorizacao", rx: rx(`\b(?:intencao de cancelar|pedido de cancelamento|cancelamento d[ae] autorizac\w*|cancela(?:r)? a autorizac\w*|cancelamento da autorizac\w*)`)},
	{code: "ma.transferencia_controle", rx: rx(`\b(?:interesse em assumir (?:a condicao de controlador\w*|o controle)|(?:transferencia|alteracao|aquisicao|assuncao|mudanca) d[eo] controle|assumir o controle|condicao de controlador\w*)`)},
	{code: "ma.participacao_qualificada", rx: rx(`\b(?:adquirir|aquisicao de|assumir|aumentar|aumento de|passar a deter)(?: \S+){0,3}? participacao (?:qualificada|societaria)\b`)},
	{code: "ma.reorganizacao_societaria", not: bcbInternal, rx: rx(`\b(?:incorporacao|fusao|cisao(?: parcial| total)?) (?:d[aeo]s?|com|pel[ao])\b`)},
	{code: "constituicao", rx: rx(`\b(?:em constituicao|em organizacao|constituir (?:um|uma|o|a)?\s?(?:banco|sociedade|cooperativa|instituicao|companhia|administradora|distribuidora|corretora|agencia)|constituicao d[ae] (?:banco|sociedade|cooperativa|instituicao|companhia|administradora|distribuidora|corretora))`)},
	{code: "aumento_capital", rx: rx(`\b(?:aumento d[eo] capital|aumentar o capital)`)},
	{code: "reducao_capital", rx: rx(`\b(?:reducao d[eo] capital|reduzir o capital)`)},
	{code: "transformacao", rx: rx(`\b(?:em transformacao|transformacao (?:em|para)|transformar se em|transformar em|mudanca de (?:tipo|objeto) social)`)},
	{code: "mudanca_denominacao", not: bcbInternal, rx: rx(`\b(?:mudanca|alteracao|retificar a|retificacao da) (?:da |de )?denominacao`)},
	{code: "mudanca_sede", rx: rx(`\b(?:mudanca|transferencia|alteracao) (?:da |de )?sede\b`)},
	{code: "dependencia_exterior", rx: rx(`\b(?:dependencia|agencia|subsidiaria|representacao)s? no exterior`)},
	{code: "nomeacao_administrador", rx: rx(`\b(?:eleit[oa]s?(?: ou | )nomead[oa]s?|eleit[oa]s? nomead[oa]s?|nomead[oa]s? para (?:ocupar |os |o )?cargos?|cargos? (?:de|na|no|em) (?:administracao|direcao|diretoria|orgaos? estatutarios?)|pretendentes? a (?:cargos?|ocupar)|intencao de exercer (?:o |os )?cargos?|orgaos estatutarios|nomes? aprovados? de pessoas?)`)},
	{code: "declaracao_proposito", rx: rx(`\bdeclarac\w* de proposito\b`)},
	{code: "resultado_leilao", group: "mercado", rx: rx(`\bresultados? (?:do |dos |de |da |das |conjunto d[ao]s? )?(?:leilao|leiloes|oferta|ofertas)\b`)},
	{code: "leilao_swap", group: "mercado", rx: rx(`\bswap\b`)},
	{code: "leilao_cambio", group: "mercado", rx: rx(`\b(?:leil\w*(?: \S+){0,10}? (?:moeda estrangeira|cambio|dolar\w*)|venda de moeda estrangeira|compra de moeda estrangeira|linhas? de credito em moeda estrangeira|atuacao do banco central no mercado de cambio)`)},
	{code: "oferta_publica_titulos", group: "mercado", rx: rx(`\b(?:oferta publica|operacoes compromissadas|ofpub|titulos publicos federais|oferta de venda|oferta de compra|leil\w* (?:de )?(?:venda|compra) de titulos|\bltn\b|\bntn|\blft\b)`)},
	{code: "decisao_copom", rx: rx(`\b(?:meta para a taxa selic|copom|comite de politica monetaria)\b`)},
	{code: "divulgacao_taxa", tema: TemaTaxas, rx: rx(`\b(?:taxas? basicas? financeiras?|tbf|taxas? referencia\w*|trd?|redutor\w*|unidade padrao de capital|upc|poupanca|indices? de (?:atualizacao|remuneracao)|fatore?s? (?:diarios?|de remuneracao|de inflacao|de atualizacao)|taxa legal|tjlp|taxas? de juros|componentes prefixados|percentual e o)\b`)},
	{code: "divulgacao_taxa", tema: TemaCambio, rx: rx(`\b(?:ptax|taxas? de cambio|paridade)\b`)},
	{code: "retificacao", stage: StageRetificado, rx: rx(`\bretific\w*`)},
}

// declaracaoRules resolve a declaração de propósito from its text (§4.3).
var declaracaoRules = []rule{
	{code: "ma.transferencia_controle", rx: rx(`\b(?:transferencia|alteracao|aquisicao|assuncao|mudanca) d[eo] controle|assumir o controle|controle societario|condicao de controlador\w*|controlador\w* (?:direto|indireto|final)`)},
	{code: "ma.participacao_qualificada", rx: rx(`\b(?:adquirir|aquisicao de|assumir|aumentar|aumento de|passar a deter)(?: \S+){0,3}? participacao (?:qualificada|societaria)\b`)},
	{code: "ma.reorganizacao_societaria", not: bcbInternal, rx: rx(`\b(?:incorporacao|fusao|cisao(?: parcial| total)?) (?:d[aeo]s?|com|pel[ao])\b`)},
	{code: "constituicao", rx: rx(`\b(?:constituir|constituicao d[ae]|em constituicao|em organizacao)\b`)},
	{code: "cancelamento_autorizacao", rx: rx(`\bcancelamento d[ae] autorizac\w*`)},
	{code: "nomeacao_administrador", rx: rx(`\b(?:intencao de exercer|exercer (?:o |os )?cargos?|pretendentes? a cargos?|cargos? de (?:administracao|direcao|diretoria|conselheir\w*))`)},
}

// temaRules give a tema to documents with no evento.
var temaRules = []struct {
	tema string
	rx   *regexp.Regexp
}{
	{TemaPoliticaMonet, rx(`\b(?:compulsori\w*|recolhimento compulsorio|politica monetaria|selic)\b`)},
	{TemaCambio, rx(`\b(?:cambio|moeda estrangeira|dolar\w*)\b`)},
	{TemaMercadoAberto, rx(`\b(?:titulos publicos|tesouro nacional|leil\w*|mercado aberto)\b`)},
	{TemaRegulacao, rx(`\b(?:nova versao|procediment\w*|instruc\w*|codigos|regulament\w*|leiaute|layout|manual|normativ\w*|circular|resolucao)\b`)},
	{TemaInstitucional, rx(`\b(?:certificad\w*|calendario|horario|feriado|expediente|atendimento|proagro|impediment\w*|desimpediment\w*|mensage\w*|sistema|cadoc|siscoaf|endereco|telefone|concurso|publicacao)\b`)},
	{TemaAutorizacao, rx(`\b(?:autorizac\w*|funcionamento|administradora de consorcio|cooperativa)\b`)},
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
