package domain

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func text(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../testdata/text/" + name)
	require.NoError(t, err)
	return string(b)
}

func byProc(b Block) map[string]Decision {
	m := map[string]Decision{}
	for _, d := range b.Decisions {
		m[d.Processo] = d
	}
	return m
}

func tipos(d Decision) []string {
	var out []string
	for _, a := range d.Assuntos {
		out = append(out, a.Tipo)
	}
	return out
}

func TestParsePage_20261204_D3(t *testing.T) {
	b := ParsePage(text(t, "dou3_20261204_p150.txt"))
	require.True(t, b.Relevant)
	assert.False(t, b.Cut)
	require.Len(t, b.Decisions, 3)
	m := byProc(b)

	dig := m["317296"]
	assert.Equal(t, "Banco Digimais S.A.", dig.Instituicao)
	assert.Equal(t, "92874270", dig.CNPJRaiz)
	assert.Equal(t, OrgaoDeorf, dig.Orgao)
	assert.Equal(t, "2026-12-02", dig.DataDecisao)
	assert.Contains(t, dig.Decisao, "GTSP3")
	require.Len(t, dig.Assuntos, 1)
	assert.Equal(t, TipoCapital, dig.Assuntos[0].Tipo)
	assert.Equal(t, int64(104000000000), dig.Assuntos[0].CapitalDe)
	assert.Equal(t, int64(225426604800), dig.Assuntos[0].CapitalPara)

	porto := m["311827"]
	assert.Equal(t, "Banco Porto Real de Investimentos S.A.", porto.Instituicao)
	assert.Equal(t, "40429946", porto.CNPJRaiz)
	assert.Equal(t, OrgaoDiretoriaColegiada, porto.Orgao)
	assert.Equal(t, "2026-11-11", porto.DataDecisao)
	assert.Equal(t, []string{TipoControle, TipoDenominacao}, tipos(porto))
	assert.Empty(t, porto.Decisao)

	cons := m["314045"]
	assert.Equal(t, OrgaoDeorf, cons.Orgao)
	assert.Equal(t, int64(310000000), cons.Assuntos[0].CapitalDe)
	assert.Equal(t, int64(330000000), cons.Assuntos[0].CapitalPara)
	for _, d := range b.Decisions {
		assert.NotContains(t, d.Texto, "CAROLINA", "the signature is not part of a decision")
		assert.Empty(t, d.Flags)
	}
}

func TestParsePage_2020_D4(t *testing.T) {
	b := ParsePage(text(t, "dou3_20200131_p31.txt"))
	require.True(t, b.Relevant)
	assert.False(t, b.Cut)
	require.Len(t, b.Decisions, 1)
	d := b.Decisions[0]
	assert.Equal(t, "169039", d.Processo)
	assert.Equal(t, "J. P. Morgan Corretora de Câmbio e Valores Mobiliários S.A.", d.Instituicao)
	assert.Equal(t, "32588139", d.CNPJRaiz)
	assert.Equal(t, "2020-01-29", d.DataDecisao)
	assert.Equal(t, []string{TipoCapital}, tipos(d))
	assert.Equal(t, OrgaoDeorf, d.Orgao, `"PROCESSO APROVADO PELO DEPARTAMENTO" heading`)
}

func TestParsePage_DirectorHeadingAndColonCNPJ(t *testing.T) {
	b := ParsePage(text(t, "dou3_20261105_p180_cut.txt"))
	require.True(t, b.Relevant)
	assert.True(t, b.Cut, "D7: the block continues on the next page")
	m := byProc(b)
	nel := m["278003"]
	assert.Equal(t, OrgaoDiretor, nel.Orgao)
	assert.Equal(t, []string{TipoIndeferimento}, tipos(nel)[:1])
	assert.Equal(t, "2026-09-28", nel.DataDecisao)
	sic := m["314629"]
	assert.Equal(t, OrgaoDiretor, sic.Orgao)
	inc := m["315187"]
	assert.Equal(t, "37442605", inc.CNPJRaiz, "(CNPJ: …) with a colon")
	assert.Equal(t, OrgaoDeorf, inc.Orgao)
	assert.True(t, inc.HasFlag(FlagParseError), "cut before its date")
	assert.Equal(t, TipoIncorporacao, inc.Assuntos[0].Tipo)
}

func TestParseContinued_D7(t *testing.T) {
	first := text(t, "dou3_20261105_p180_cut.txt")
	next := "Documento assinado digitalmente conforme MP nº 2.200-2 de 24/08/2001\n181\nSeção 3 ISSN 1677-7069 Nº 207, quinta-feira, 5 de novembro de 2026\n" +
		"Poupança e Investimento Grandes Rios MT/PA/AM (AGE de 1.10.2026). Decisão: Gerente-Técnico da GTPAR. Data: 3.11.2026.\n" +
		"FULANO DE TAL\nChefe\nÁREA DE POLÍTICA MONETÁRIA\nOutra coisa 999999 - Empresa X (CNPJ 11.111.111). Assunto: nada. Data: 1.1.2026."
	b := ParseContinued(first, next)
	assert.False(t, b.Cut)
	inc := byProc(b)["315187"]
	assert.Empty(t, inc.Flags)
	assert.Equal(t, "2026-11-03", inc.DataDecisao)
	assert.Equal(t, []string{TipoIncorporacao, TipoCancelamento, TipoDenominacao}, tipos(inc))
	_, stray := byProc(b)["999999"]
	assert.False(t, stray, "text after the block end is not read")
}

func TestParsePage_IrrelevantAndOrdinary_D6(t *testing.T) {
	b := ParsePage("EXTRATO DE CONTRATO Objeto: limpeza. Valor: R$ 10,00. Data: 1.1.2026.")
	assert.False(t, b.Relevant)
	assert.Empty(t, b.Decisions)

	b = ParsePage(text(t, "dou3_20261125_p98.txt"))
	require.True(t, b.Relevant)
	m := byProc(b)
	require.Len(t, b.Decisions, 3)
	assert.Equal(t, []string{TipoCancelamento}, tipos(m["310525"]), "cancellation that mentions a new name")
	assert.Equal(t, "Chefe", m["310525"].Decisao)
	assert.Equal(t, []string{TipoAutorizacao}, tipos(m["308121"]))
	assert.Equal(t, int64(43142471375), m["318799"].Assuntos[0].CapitalPara)
}

func TestParsePage_Unparseable_D8(t *testing.T) {
	page := "DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO AVISOS PROCESSOS DECIDIDOS PELO DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO " +
		"123456 - Banco Exemplo S.A. (CNPJ 12.345.678). Assunto: algo sem data. 234567 - Outro S.A. (CNPJ 23.456.789). Assunto: alteração do capital de R$ 1,00 para R$ 2,00. Data: 2.1.2026. FULANO Chefe"
	b := ParsePage(page)
	require.Len(t, b.Decisions, 2)
	assert.True(t, b.Decisions[0].HasFlag(FlagParseError))
	assert.Equal(t, "algo sem data", b.Decisions[0].Assuntos[0].Texto)
	assert.Empty(t, b.Decisions[1].Flags)
	assert.Equal(t, 1, b.Decisions[0].Ordem)
	assert.Equal(t, 2, b.Decisions[1].Ordem)
	assert.False(t, b.Cut)
}

func TestSplitAssuntos_D5(t *testing.T) {
	as := SplitAssuntos("autorização para funcionamento; sede em Eusébio - CE; capital social de R$ 1.000.000,00; controladores: Fulano e Beltrano")
	assert.Equal(t, []string{TipoAutorizacao, TipoSede, TipoOutro, TipoOutro}, []string{as[0].Tipo, as[1].Tipo, as[2].Tipo, as[3].Tipo})
	assert.Equal(t, "controladores: Fulano e Beltrano", as[3].Texto)
	for _, c := range []struct{ in, tipo string }{
		{"alteração do controle societário com ingresso de novos controladores", TipoControle},
		{"transferência do controle societário para X", TipoControle},
		{"mudança da denominação social para Y", TipoDenominacao},
		{"mudança do objeto social", TipoObjetoSocial},
		{"transformação societária em sociedade anônima", TipoTransformacao},
		{"arquivamento do pedido de autorização", TipoArquivamento},
		{"redução do capital de R$ 10,00 para R$ 5,00", TipoCapital},
		{"mudança de categoria para cooperativa de crédito plena", TipoOutro},
		{"autorização para representação no País", TipoAutorizacao},
		{"autorização para prestar de serviços de pagamento relativos à modalidade emissor de moeda eletrônica", TipoAutorizacao},
		{"cancelamento da autorização para funcionamento", TipoCancelamento},
		{"arquivamento do pedido de autorização para funcionar", TipoArquivamento},
	} {
		assert.Equal(t, c.tipo, ClassifyAssunto(c.in), c.in)
	}
	assert.Equal(t, int64(9247368800), SplitAssuntos("alteração do capital de R$ 9.000.000,00 para R$ 92.473.688,00")[0].CapitalPara)
	assert.Zero(t, Reais("1.000"))
}

func TestParsePage_ForeignWithoutCNPJ(t *testing.T) {
	b := ParsePage(text(t, "dou3_20200731_p51_foreign.txt"))
	require.True(t, b.Relevant)
	assert.False(t, b.Cut)
	require.Len(t, b.Decisions, 5, "the foreign representation does not swallow the next decision")
	m := byProc(b)
	mir := m["156691"]
	assert.Equal(t, "Mirabaud SCA", mir.Instituicao)
	assert.Empty(t, mir.CNPJRaiz)
	assert.Equal(t, OrgaoDiretor, mir.Orgao)
	assert.Equal(t, "2020-06-25", mir.DataDecisao)
	our := m["176611"]
	assert.Equal(t, "Banco Ourinvest S.A.", our.Instituicao)
	assert.Equal(t, "78632767", our.CNPJRaiz)
	assert.Equal(t, OrgaoDeorf, our.Orgao)
	assert.Equal(t, int64(50000000), m["176407"].Assuntos[0].CapitalPara, `"alteração do capital social de"`)
	for _, d := range b.Decisions {
		assert.Empty(t, d.Flags, d.Processo)
	}
}

func TestParsePage_NeverPanics(t *testing.T) {
	// Truncations of real pages at every length must not panic.
	for _, name := range []string{"dou3_20200731_p51_foreign.txt", "dou3_20261204_p150.txt"} {
		full := text(t, name)
		for n := 0; n < len(full); n += 97 {
			assert.NotPanics(t, func() { ParsePage(full[:n]) })
		}
	}
}

func TestParsePage_OrdinalFirstDay(t *testing.T) {
	page := "DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO AVISOS PROCESSOS APROVADOS PELO DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO " +
		"169957 - Banco Arbi S.A. (CNPJ 54.403.563). Assunto: alteração do capital de R$64.633.173,87 para R$62.633.173,87 (AGE de 13.1.2020). " +
		"Decisão: Gerente-Técnico da GTRJA. Data: 1º.6.2020. FULANO Chefe"
	b := ParsePage(page)
	require.Len(t, b.Decisions, 1)
	d := b.Decisions[0]
	assert.Empty(t, d.Flags)
	assert.Equal(t, "2020-06-01", d.DataDecisao)
	assert.Equal(t, "Gerente-Técnico da GTRJA", d.Decisao)
	assert.Equal(t, int64(6263317387), d.Assuntos[0].CapitalPara)
}

func TestParsePage_LongFormDate(t *testing.T) {
	page := "DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO AVISOS PROCESSOS DECIDIDOS PELO DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO " +
		"219320 - Sorocred Instituição de Pagamento S.A. (CNPJ 60.114.865). Assunto: mudança da denominação social para Afinz Instituição de Pagamento S.A. (AGE de 21.10.2022). " +
		"Decisão: Gerente-Técnico da GTSP1. Em 23 de dezembro de 2022. " +
		"219102 - Banco Digimais S.A. (CNPJ 92.874.270). Assunto: alteração do capital de R$240.000.000,00 para R$440.000.000,00 (AGE de 24.10.2022). " +
		"Decisão: Gerente\x02Técnico da GTSP3. Em 28 de dezembro de 2022 " +
		"312723 - Banco Brasileiro de Crédito Sociedade Anônima (CNPJ 01.852.137). Assunto: alteração do capital de R$311.500.000,00 para R$336.500.000,00 (AGE de 4.8.2026). " +
		"Decisão: Gerente-Técnico da GTSP2. Em 12 de agosoto de 2026. FULANO Chefe"
	b := ParsePage(page)
	require.Len(t, b.Decisions, 3)
	for i, want := range []struct{ date, dec string }{
		{"2022-12-23", "Gerente-Técnico da GTSP1"},
		{"2022-12-28", "Gerente-Técnico da GTSP3"},
		{"2026-08-12", "Gerente-Técnico da GTSP2"},
	} {
		d := b.Decisions[i]
		assert.Empty(t, d.Flags, d.Processo)
		assert.Equal(t, want.date, d.DataDecisao, d.Processo)
		assert.Equal(t, want.dec, d.Decisao, d.Processo)
	}
	assert.Equal(t, int64(44000000000), b.Decisions[1].Assuntos[0].CapitalPara)
}

// A joined parse keeps Cut, so a later re-parse still brings the next page
// (a stored cut=0 used to make the following re-parse drop the continuation).
func TestParseWithNext_KeepsCut(t *testing.T) {
	first := "DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO AVISOS PROCESSOS DECIDIDOS PELO DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO " +
		"181952 - Banco Agibank S.A. (CNPJ 10.664.513). Assuntos: incorporação de parcela cindida do patrimônio da Nuova Holding S.A. (CNPJ 29.780.677);"
	next := "alteração do capital de R$1,00 para R$2,00 (AGE de 18.12.2020). Decisão: Chefe. Data: 3.3.2021. FULANO DE TAL Chefe"

	alone := ParseWithNext(first, "")
	require.Len(t, alone.Decisions, 1)
	assert.True(t, alone.Cut)
	assert.True(t, alone.Decisions[0].HasFlag(FlagParseError))

	joined := ParseWithNext(first, next)
	require.Len(t, joined.Decisions, 1)
	assert.True(t, joined.Cut, "Cut describes the first page on its own")
	assert.Empty(t, joined.Decisions[0].Flags)
	assert.Equal(t, "2021-03-03", joined.Decisions[0].DataDecisao)

	notCut := ParseWithNext(first+" alteração. Data: 3.3.2021. FULANO DE TAL Chefe", next)
	assert.False(t, notCut.Cut)
}

// D17–D22: tolerant capital amounts and their flags (§12, parser v6).
func TestCapitalAmounts_V6(t *testing.T) {
	cases := []struct {
		name, assunto string
		tipo          string
		de, para      int64
		flag          string
	}{
		{"D17 R$ R$", "alteração do capital de R$ R$5.100.000,00 para R$7.834.214,25 (AGE de 15.6.2026)", TipoCapital, 510000000, 783421425, ""},
		{"D17 R$R$", "alteração do capital de R$R$8.002.691.441,85 para R$10.111.406.901,19 (AGE de 24.5.2024)", TipoCapital, 800269144185, 1011140690119, ""},
		{"D17 R$$", "alteração do capital de R$$4.610.000,00 para R$6.410.000,00", TipoCapital, 461000000, 641000000, ""},
		{"D17 R$$ space", "alteração do capital de R$$ 4.705.820.880,35 para R$4.812.907.342,28, dentro dos limites", TipoCapital, 470582088035, 481290734228, ""},
		{"D17 para R$ R$", "alteração do capital de R$1.900.000,00 para R$ R$4.725.000,00", TipoCapital, 190000000, 472500000, ""},
		{"D17 $ only", "alteração do capital de R$3.810.000,00 para $6.770.000,00 (AC de 17.12.2024)", TipoCapital, 381000000, 677000000, ""},
		{"D18 glued para", "alteração do capital de R$25.714.222,51para R$32.514.222,51 (AGE de 15.9.2026)", TipoCapital, 2571422251, 3251422251, ""},
		{"D19 point for comma", "alteração do capital de R$3.000.000,00 para R$8.000.000.00 (AGE de 9.7.2025)", TipoCapital, 300000000, 800000000, ""},
		{"D19 point for comma, de", "alteração do capital de R$1.557.409.574.27 para R$2.087.259.570,92", TipoCapital, 155740957427, 208725957092, ""},
		{"D19 comma as thousands", "alteração do capital de R$1.305.000,000,00 para R$1.421.450.000,00", TipoCapital, 130500000000, 142145000000, FlagCapitalAjustado},
		{"D19 comma as thousands 2", "alteração do capital de R$ 11.627,290,00 para R$ 81.627.297,16", TipoCapital, 1162729000, 8162729716, FlagCapitalAjustado},
		{"D19 space after comma", "alteração do capital social de R$1.067.294,279,00 para R$1.069.967.757, 00 (AGE de 19.8.2025)", TipoCapital, 106729427900, 106996775700, FlagCapitalAjustado},
		{"D19 three decimals", "alteração do capital de R$84.056.072,000 para R$87.426.572,000 (AGE de 4.2.2021)", TipoCapital, 8405607200, 8742657200, FlagCapitalAjustado},
		{"D20 only para", "alteração do capital para R$3.950.000,00", TipoCapital, 0, 395000000, ""},
		{"D20 aumento para", "aumento de capital para R$4.500.468,90 (AGEs de 29.8", TipoCapital, 0, 450046890, ""},
		{"D21 cut text", "alteração do capital de R$40.102.774,00 para", TipoCapital, 0, 0, FlagCapitalIncompleto},
		{"D21 unreadable", "alteração do capital de R$ 1.0000,0 para R$ 2.000,00", TipoCapital, 0, 0, FlagCapitalIncompleto},
		{"D21b implausible", "alteração do capital de R$ R$1.000,00 para R$ 5.000.000,00", TipoCapital, 0, 0, FlagCapitalSuspeito},
		{"D21b plausible when well-formed", "alteração do capital de R$4.000.000,00 para R$3.704.000.000,00", TipoCapital, 400000000, 370400000000, ""},
		{"D22 control citing capital", "alteração do controle direto para a N7 Holding S.A. (CNPJ 41.667.329), decorrente da redução de capital do Banco C6 S.A.", TipoControle, 0, 0, ""},
		{"D22 capital then control", "alteração do capital e transferência do controle", TipoCapital, 0, 0, ""},
		{"no amounts at all", "aumento de capital", TipoCapital, 0, 0, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			as := SplitAssuntos(c.assunto)
			require.Len(t, as, 1)
			assert.Equal(t, c.tipo, as[0].Tipo)
			assert.Equal(t, c.de, as[0].CapitalDe, "de")
			assert.Equal(t, c.para, as[0].CapitalPara, "para")
			assert.Equal(t, c.flag, as[0].Flag)
		})
	}
}

// The assunto flags reach the decision once.
func TestCapitalFlagsOnDecision(t *testing.T) {
	b := ParsePage("DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO AVISOS PROCESSOS DECIDIDOS PELO DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO " +
		"123456 - Banco Exemplo S.A. (CNPJ 12.345.678). Assunto: alteração do capital de R$1.305.000,000,00 para R$1.421.450.000,00 (AGE de 11.12.2023). Data: 2.1.2024. FULANO Chefe")
	require.Len(t, b.Decisions, 1)
	assert.Equal(t, []string{FlagCapitalAjustado}, b.Decisions[0].Flags)
}
