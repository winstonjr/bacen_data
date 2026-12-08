package domain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func classifier() Classifier {
	return Classifier{
		Names: NewNameMatcher([]NameEntry{
			{Raiz: "34337707", Name: "BMP SOCIEDADE DE CRÉDITO DIRETO S.A", Current: true},
			{Raiz: "34337707", Name: "BMP MONEY PLUS SOCIEDADE DE CRÉDITO DIRETO S.A."},
			{Raiz: "65815966", Name: "TMB SOCIEDADE DE CRÉDITO DIRETO S.A.", Current: true},
			{Raiz: "31818873", Name: "QESH INSTITUIÇÃO DE PAGAMENTO LTDA.", Current: true},
			{Raiz: "60701190", Name: "ITAÚ UNIBANCO S.A.", Current: true},
			{Raiz: "91884981", Name: "BANCO RODOBENS S.A.", Current: true},
			{Raiz: "11111111", Name: "BANCO"},
		}),
		Known: map[string]bool{"34337707": true, "65815966": true, "31818873": true, "60701190": true, "91884981": true, "63409115": true},
	}
}

func label(t *testing.T, r Result, code string) Label {
	t.Helper()
	for _, l := range r.Labels {
		if l.Evento == code {
			return l
		}
	}
	require.Failf(t, "label missing", "%s not in %+v", code, r.Labels)
	return Label{}
}

func codes(r Result) []string {
	var out []string
	for _, l := range r.Labels {
		out = append(out, l.Evento)
	}
	return out
}

func TestFoldAndSpans(t *testing.T) {
	f := Fold("DIVULGA CONDIÇÕES PARA ACOLHIMEN- TO DE PROPOSTAS; Banco - em liquidação")
	assert.Equal(t, "divulga condicoes para acolhimento de propostas banco em liquidacao", f.Text) // R11
	i := len("divulga ")
	_, _, span := f.Span(i, i+len("condicoes"))
	assert.Equal(t, "CONDIÇÕES", span)
	assert.Equal(t, "Comunicado nº 46.437\nA BMP & cia", PlainText(`<p>Comunicado n&ordm; 46.437</p><div>A  <b>BMP</b> &amp; cia</div>`))
}

// R1
func TestLiquidationDecreed(t *testing.T) {
	r := classifier().Classify(Doc{Ementa: "Decreta a liquidação extrajudicial da BMP Sociedade de Crédito Direto S.A. "})
	assert.Equal(t, TemaRegimeEspecial, r.Tema)
	l := label(t, r, "liquidacao_extrajudicial")
	assert.Equal(t, StageAprovado, l.Stage)
	assert.Equal(t, Adverso, l.Polarity)
	assert.Equal(t, "ementa", l.Source)
	assert.Equal(t, ConfEmenta, l.Confidence)
	assert.Equal(t, "Decreta a liquidação extrajudicial", l.Span)
	require.Len(t, r.Mentions, 1)
	assert.Equal(t, Mention{Raiz: "34337707", How: "nome", Source: "ementa"}, r.Mentions[0])
	assert.Empty(t, r.Review)
}

// R2
func TestLiquidationComunicado(t *testing.T) {
	r := classifier().Classify(Doc{
		Ementa: "Comunica a decretação da liquidação extrajudicial da BMP Sociedade de Crédito Direto S.A., a nomeação do liquidante extrajudicial e a indisponibilidade dos bens do controlador e dos ex-administradores da instituição.",
		Texto:  "<p>… foi decretada a liquidação extrajudicial da BMP Sociedade de Crédito Direto S.A., CNPJ 34.337.707/0001-00, com sede em São Paulo/SP …</p>",
	})
	assert.Equal(t, []string{"liquidacao_extrajudicial", "liquidante_interventor", "indisponibilidade_bens"}, codes(r))
	require.Len(t, r.Mentions, 1, "the ementa names the institution: the text's are not added")
	assert.Equal(t, "ementa", r.Mentions[0].Source)
	assert.Equal(t, Adverso, label(t, r, "indisponibilidade_bens").Polarity)
	assert.Equal(t, "34337707", r.Mentions[0].Raiz)
}

// R3
func TestLiquidationCeased(t *testing.T) {
	r := classifier().Classify(Doc{Ementa: "Declara cessada a liquidação extrajudicial da Empresarial DTVM Ltda."})
	l := label(t, r, "liquidacao_extrajudicial")
	assert.Equal(t, StageEncerrado, l.Stage)
	assert.Equal(t, Neutro, l.Polarity)

	r = classifier().Classify(Doc{Ementa: "Dispensa e nomeia liquidante da Cooperativa de Crédito Creditag - em Liquidação Extrajudicial."})
	assert.Equal(t, []string{"liquidante_interventor"}, codes(r), "a name ending in 'em liquidação' is not a new liquidation")
	r = classifier().Classify(Doc{Ementa: "I - dispensar o Sr. FELIPE DA COSTA CAMELO das funcoes de liquidante do CONSORCIO BH MINAS S/C LTDA."})
	assert.Equal(t, []string{"liquidante_interventor"}, codes(r))
}

// R4
func TestChangeOfControl(t *testing.T) {
	r := classifier().Classify(Doc{
		Ementa: "Divulga nomes de pessoas com interesse em assumir a condição de controladores de Sociedade de Crédito Direto, conforme consta do pedido de autorização para alteração de controle societário de 18 de agosto de 2026",
		Texto:  "<p>Divulgamos que as pessoas físicas e jurídica abaixo identificadas pretendem assumir a condição de controladores de sociedade com as características abaixo especificadas&#58; Denominação social&#58; TMB Sociedade de Crédito Direto S.A. CNPJ&#58;&#160;65.815.966/0001-22 Local da sede&#58;&#160;São José dos Campos - SP Controladora Direta&#58; Paketá Holding Financeira Ltda. – CNPJ 63.409.115/0001-54.</p><p>2. Eventuais objeções …</p>",
	})
	l := label(t, r, "ma.transferencia_controle")
	assert.Equal(t, "ma", l.Parent)
	assert.Equal(t, StageConsulta, l.Stage)
	assert.Equal(t, TemaAutorizacao, r.Tema)
	var roots []string
	for _, m := range r.Mentions {
		roots = append(roots, m.Raiz)
	}
	assert.Contains(t, roots, "65815966")
	assert.Contains(t, roots, "63409115")
}

// R5
func TestBoardAppointments(t *testing.T) {
	r := classifier().Classify(Doc{Ementa: "Divulga, para fins de recebimento de eventuais objeções, nomes de pessoas eleitas ou nomeadas para ocupar cargos de administração em instituições autorizadas a funcionar"})
	assert.Equal(t, StageConsulta, label(t, r, "nomeacao_administrador").Stage)
	r = classifier().Classify(Doc{Ementa: "Divulga nome aprovado de pessoas eleitas/nomeadas para cargos de órgãos estatutários ou contratuais de sociedades autorizadas a funcionar pelo Banco Central do Brasil."})
	assert.Equal(t, StageAprovado, label(t, r, "nomeacao_administrador").Stage)
}

// R6
func TestDeclaracaoResolved(t *testing.T) {
	r := classifier().Classify(Doc{
		Ementa: "Divulga Declaração de Propósito de responsabilidade do Banco Rodobens S.A.",
		Texto:  "<p>Divulgamos, abaixo, inteiro teor da Declaração de Propósito …</p><p>DECLARA, nos termos do art. 6º do Regulamento Anexo II à Resolução nº 4.122, sua intenção de exercer cargos de administração no BANCO RODOBENS S.A.</p>",
	})
	assert.Equal(t, []string{"nomeacao_administrador"}, codes(r))
	l := r.Labels[0]
	assert.Equal(t, StageIntencao, l.Stage)
	assert.Equal(t, "texto", l.Source)
	assert.Equal(t, ConfTexto, l.Confidence)
	assert.Empty(t, r.Review)
	assert.Empty(t, r.Mentions, "\"Banco Rodobens\" has only 2 tokens: names need 3")

	r = classifier().Classify(Doc{Ementa: "Divulga declaração de propósito relativa a transferência de controle societário da Theca S.A. Crédito, Financiamento e Investimento."})
	assert.Equal(t, []string{"ma.transferencia_controle"}, codes(r))
	assert.Equal(t, StageIntencao, r.Labels[0].Stage)
}

// R7
func TestDeclaracaoUnresolved(t *testing.T) {
	r := classifier().Classify(Doc{Ementa: "Divulga Declaração de Propósito de responsabilidade do Banco X S.A.", Texto: "<p>Texto sem regra.</p>"})
	assert.Equal(t, []string{"declaracao_proposito"}, codes(r))
	assert.Equal(t, ReasonDeclaracao, r.Review)
}

// R8
func TestMarketAndRates(t *testing.T) {
	r := classifier().Classify(Doc{Ementa: `Divulga a Taxa Básica Financeira (TBF), o Redutor &quot;R&quot; e a Taxa Referencial (TR) relativos a 4 de dezembro de 2026. Banco Rodobens S.A.`})
	assert.Equal(t, TemaTaxas, r.Tema)
	assert.Equal(t, []string{"divulgacao_taxa"}, codes(r))
	assert.Empty(t, r.Mentions)

	r = classifier().Classify(Doc{Ementa: "Divulga o resultado de leilões de swap"})
	assert.Equal(t, []string{"resultado_leilao"}, codes(r))
	r = classifier().Classify(Doc{Ementa: "Divulga a realização de leilão de Swap Cambial Tradicional para fins de rolagem"})
	assert.Equal(t, []string{"leilao_swap"}, codes(r))
	assert.Equal(t, TemaCambio, r.Tema)
	r = classifier().Classify(Doc{Ementa: "Divulga as condições de oferta pública para a realização de operações compromissadas com instituições financeiras participantes do módulo Oferta Pública (Ofpub)."})
	assert.Equal(t, []string{"oferta_publica_titulos"}, codes(r))
	assert.Equal(t, TemaMercadoAberto, r.Tema)
	r = classifier().Classify(Doc{Ementa: "Divulga a meta para a taxa Selic, a partir de 23 de maio de 2002."})
	assert.Equal(t, []string{"decisao_copom"}, codes(r))
}

// R9
func TestInquiryAndCancellation(t *testing.T) {
	r := classifier().Classify(Doc{Ementa: "Designa servidores para compor a Comissão que procederá a inquérito na Frente Corretora de Câmbio S.A."})
	l := label(t, r, "inquerito")
	assert.Equal(t, Adverso, l.Polarity)
	assert.Equal(t, TemaSupervisao, r.Tema)
	r = classifier().Classify(Doc{Ementa: "Prorroga o prazo para conclusão de inquérito"})
	assert.Equal(t, StageProrrogado, label(t, r, "inquerito").Stage)

	r = classifier().Classify(Doc{Ementa: "Divulga intenção de cancelar a autorização para funcionamento da Qesh Instituição de Pagamento Ltda."})
	l = label(t, r, "cancelamento_autorizacao")
	assert.Equal(t, StageIntencao, l.Stage)
	assert.Equal(t, Adverso, l.Polarity)
	assert.Equal(t, "31818873", r.Mentions[0].Raiz)
	r = classifier().Classify(Doc{Ementa: "Divulga pedido de cancelamento da autorização para funcionamento da Qesh Instituição de Pagamento Ltda."})
	assert.Equal(t, Neutro, label(t, r, "cancelamento_autorizacao").Polarity)
	r = classifier().Classify(Doc{Ementa: "Divulga Declaração de Propósito de cancelamento da autorização para funcionamento da SK DTVM Ltda."})
	assert.Equal(t, Neutro, label(t, r, "cancelamento_autorizacao").Polarity, "voluntary")
}

// Template fields and procedural texts do not make M&A events.
func TestNoFalseMA(t *testing.T) {
	r := classifier().Classify(Doc{Ementa: "Divulga Declaração de Propósito de responsabilidade da X DTVM S.A.",
		Texto: "<p>DECLARA sua intenção de exercer cargos de administração. Outros acionistas detentores de participação qualificada: N/A.</p>"})
	assert.Equal(t, []string{"nomeacao_administrador"}, codes(r))
	r = classifier().Classify(Doc{Ementa: "Comunica procedimentos e prazos para a versão 4.06 do Catálogo de Serviços do SFN.",
		Texto: "<p>" + strings.Repeat("Texto procedimental. ", 40) + "O serviço incorporado ao catálogo e a incorporação dos arquivos.</p>"})
	assert.NotContains(t, codes(r), "ma.reorganizacao_societaria")
	r = classifier().Classify(Doc{Ementa: "Divulga declaração de propósito de aquisição de participação qualificada no Banco X S.A."})
	assert.Equal(t, []string{"ma.participacao_qualificada"}, codes(r))
}

// R10
func TestCNPJAndProcess(t *testing.T) {
	assert.True(t, ValidCNPJ("65815966000122"))
	r := classifier().Classify(Doc{
		Ementa: "Divulga nome aprovado de pessoas eleitas/nomeadas para cargos de órgãos estatutários.",
		Texto:  "<p>Processo&#58; 274618. Data do despacho&#58; 7.10.2025. Instituição&#58; X (CNPJ: 65.815.966/0001-22). Também CNPJ 11.222.333/0001-00 (inválido) e CGC 60.701.190/0001-04.</p>",
	})
	assert.Equal(t, []string{"274618"}, r.Processos)
	assert.Equal(t, []Mention{{Raiz: "65815966", How: "cnpj", Source: "texto"}, {Raiz: "60701190", How: "cnpj", Source: "texto"}}, r.Mentions)
	assert.Equal(t, []string{"65815966"}, FindRoots("Instituição: TMB (CNPJ 65.815.966)"))
}

// R12
func TestNoRule(t *testing.T) {
	r := classifier().Classify(Doc{Ementa: "Esclarece dúvidas gerais.", Texto: "<p>Nada.</p>"})
	assert.Empty(t, r.Labels)
	assert.Empty(t, r.Tema)
	assert.Equal(t, ReasonSemRegra, r.Review)
	r = classifier().Classify(Doc{Ementa: "Comunica a ativação dos certificados digitais do Banco Central do Brasil."})
	assert.Equal(t, TemaInstitucional, r.Tema)
	assert.Empty(t, r.Review)
}

func TestOtherEvents(t *testing.T) {
	for ementa, want := range map[string]string{
		"Decreta, por extensão, regime de administração especial temporária na Cruzeiro do Sul S.A.":                       "raet",
		"I - decretar a intervenção no Banco X S.A.":                                                                       "intervencao",
		"Divulga declaração de propósito de pretendentes a cargos de direção na Invixx DTVM S.A., em constituição.":        "constituicao",
		"Divulga declaração de propósito dos administradores da Cooperativa X, em transformação para cooperativa de livre": "transformacao",
		"Retifica erro material no Comunicado nº 46.415 de 2 de dezembro de 2026.":                                         "retificacao",
	} {
		r := classifier().Classify(Doc{Ementa: ementa})
		assert.Contains(t, codes(r), want, ementa)
	}
	assert.Equal(t, "ma", Parent("ma.reorganizacao_societaria"))
	assert.Equal(t, "", Parent("aumento_capital"))
	assert.Equal(t, "rules-1", ExtractorVersion())
}

// A declaração found only in the text, resolved to a code its own rules also
// matched, gives that label once.
func TestDeclaracaoInTextNoDuplicate(t *testing.T) {
	r := classifier().Classify(Doc{Texto: "<p>Divulga declaração de propósito. Pessoas eleitas ou nomeadas para cargos de administração; DECLARA sua intenção de exercer cargos de administração.</p>"})
	seen := map[string]int{}
	for _, l := range r.Labels {
		seen[l.Evento]++
	}
	for k, n := range seen {
		assert.Equal(t, 1, n, k)
	}
	assert.Contains(t, codes(r), "nomeacao_administrador")
}

func TestBCBInternalIsNotAnEvent(t *testing.T) {
	for _, e := range []string{"Comunica mudança de denominação do Deres para Deliq.",
		"Divulga a alteração de denominação de departamentos vinculados ao Diretor de Fiscalização.",
		"Comunica a estrutura administrativa do Departamento de Capitais Estrangeiros após a fusão dos departamentos."} {
		r := classifier().Classify(Doc{Ementa: e})
		assert.NotContains(t, codes(r), "mudanca_denominacao", e)
		assert.NotContains(t, codes(r), "ma.reorganizacao_societaria", e)
	}
	r := classifier().Classify(Doc{Ementa: "Retificar a denominação social da ADCOM Administradora de Consórcio Ltda. para Consórcio Mineiro Ltda."})
	assert.Contains(t, codes(r), "mudanca_denominacao")
}

func TestSignatureDoesNotExclude(t *testing.T) {
	r := classifier().Classify(Doc{Ementa: "Divulga Declaração de Propósito dos administradores da Cooperativa de Crédito X.",
		Texto: "<p>DECLARAM a intenção de exercer cargos de administração na cooperativa resultante da incorporação da Cooperativa Y. Departamento de Organização do Sistema Financeiro.</p>"})
	assert.Contains(t, codes(r), "ma.reorganizacao_societaria")
}

func TestAssetFreezeWording(t *testing.T) {
	r := classifier().Classify(Doc{Ementa: "Comunica às instituições financeiras a incidência da indisponibilidade sobre os bens de conselheiros de administração da BMP Sociedade de Crédito Direto S.A. – Em liquidação extrajudicial."})
	assert.Equal(t, []string{"indisponibilidade_bens"}, codes(r))
	assert.Equal(t, "34337707", r.Mentions[0].Raiz)
}
