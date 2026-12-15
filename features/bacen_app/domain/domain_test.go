package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFoldAndPlainText(t *testing.T) {
	assert.Equal(t, "LIQUIDACAO EXTRAJUDICIAL DO BANCO", Fold("  Liquidação extrajudicial — do Banco! "))
	assert.Equal(t, "Comunicado nº 46.437\nA BMP & cia",
		PlainText(`<p>Comunicado n&ordm; 46.437</p><div>A  <b>BMP</b> &amp; cia</div>`))
	assert.Equal(t, "sem html", PlainText(" sem html "))
	assert.Equal(t, "ç", PlainText("&#231;"))
}

func TestNormalizeRaizAndCNPJ(t *testing.T) {
	r, ok := NormalizeRaiz("34.337.707")
	assert.True(t, ok)
	assert.Equal(t, "34337707", r)
	r, ok = NormalizeRaiz("34.337.707/0001-00")
	assert.True(t, ok)
	assert.Equal(t, "34337707", r)
	_, ok = NormalizeRaiz("34.337.707/0001-01") // bad check digit
	assert.False(t, ok)
	r, ok = QueryRaiz("34.337.707/0001-01") // the search box is lenient
	assert.True(t, ok)
	assert.Equal(t, "34337707", r)
	_, ok = NormalizeRaiz("Resolução 613")
	assert.False(t, ok)
	assert.Equal(t, "34.337.707", FormatRaiz("34337707"))
}

// A19: CNPJ mentions.
func TestFindCNPJRoots(t *testing.T) {
	text := "A BMP SCD (CNPJ 34.337.707) e a Money Plus, CNPJ nº 11581339000145, com capital de R$ 12.345.678,00 " +
		"e R$ 98.765.432. Repetido: 34.337.707/0001-00. Inválido: 11.222.333/0001-00."
	assert.Equal(t, []string{"34337707", "11581339"}, FindCNPJRoots(text))
}

// A19: name mentions, the 3-word rule and ambiguity.
func TestNameMatcher(t *testing.T) {
	m := NewNameMatcher([]NameEntry{
		{Raiz: "34337707", Name: "BMP SOCIEDADE DE CRÉDITO DIRETO S.A", Current: true},
		{Raiz: "34337707", Name: "BMP MONEY PLUS SOCIEDADE DE CRÉDITO DIRETO S.A."},
		{Raiz: "00000000", Name: "BANCO DO BRASIL S.A.", Current: true},
		{Raiz: "11111111", Name: "BANCO"},
		{Raiz: "22222222", Name: "CAIXA DE CREDITO UNIAO", Current: true},
		{Raiz: "33333333", Name: "CAIXA DE CREDITO UNIAO"},
		{Raiz: "44444444", Name: "COOP DE CREDITO NORTE"},
		{Raiz: "55555555", Name: "COOP DE CREDITO NORTE"},
	})
	hits := m.Find(Tokens("Decreta a liquidação da BMP Sociedade de Crédito Direto S.A. e cita o Banco do Brasil; " +
		"ex-BMP Money Plus Sociedade de Crédito Direto. Caixa de Crédito União; Coop de Crédito Norte."))
	assert.Equal(t, []NameHit{
		{Raiz: "34337707", Name: "BMP SOCIEDADE DE CREDITO DIRETO"},
		{Raiz: "00000000", Name: "BANCO DO BRASIL"},
		{Raiz: "22222222", Name: "CAIXA DE CREDITO UNIAO"},
	}, hits)
	assert.Empty(t, m.Find(Tokens("O Banco publicou")))
}

// A2–A4: search queries.
func TestParseQuery(t *testing.T) {
	q := ParseQuery("34.337.707/0001-00")
	assert.Equal(t, "34337707", q.Raiz)

	q = ParseQuery("Resolução BCB 613")
	assert.Equal(t, "Resolução BCB", q.Tipo)
	assert.Equal(t, "613", q.Numero)

	q = ParseQuery("comunicado nº 46.437")
	assert.Equal(t, "Comunicado", q.Tipo)
	assert.Equal(t, "46437", q.Numero)

	q = ParseQuery("Ato do Presidente 1.396")
	assert.Equal(t, "Ato do Presidente", q.Tipo)
	assert.Equal(t, "1396", q.Numero)

	q = ParseQuery(`money "plus"`)
	assert.Empty(t, q.Tipo)
	assert.Equal(t, `"money" "plus"*`, q.FTSMatch())
	assert.Equal(t, `"liquidacao extrajudicial" OR "falencia"`, FTSMatchAny([]string{"liquidação extrajudicial", " falência ", ""}))
}

// A9–A11: groups.
func TestRulesAdmits(t *testing.T) {
	r := Rules{Institutions: []InstRule{{Raiz: "34337707"}, {Raiz: "32402502", Conglomerado: true}}}
	assert.True(t, r.FiltersInstitutions())
	assert.True(t, r.Admits(InstFacts{Raiz: "34337707"}))
	assert.True(t, r.Admits(InstFacts{Raiz: "99999999", Via: "32402502"}))
	assert.False(t, r.Admits(InstFacts{Raiz: "99999999"}))

	ct := Rules{Attrs: Attrs{CreditoTrabalhador: true, Sizes: []string{"S1"}}}
	assert.True(t, ct.Admits(InstFacts{CreditoTrabalhador: true, Size: "S5"}))
	assert.True(t, ct.Admits(InstFacts{Size: "S1"}))
	assert.False(t, ct.Admits(InstFacts{Size: "S5"}))

	both := Rules{Institutions: []InstRule{{Raiz: "34337707"}}, Attrs: Attrs{CreditoTrabalhador: true}}
	assert.False(t, both.Admits(InstFacts{Raiz: "34337707"}))
	assert.True(t, both.Admits(InstFacts{Raiz: "34337707", CreditoTrabalhador: true}))

	assert.True(t, Rules{}.Admits(InstFacts{}))
	in := Include{DOU: true, DOUTipos: []string{"capital"}}
	assert.True(t, in.AdmitsDOUTipo([]string{"outro", "capital"}))
	assert.False(t, in.AdmitsDOUTipo([]string{"controle"}))
	assert.False(t, Include{}.AdmitsDOUTipo([]string{"capital"}))
}

// A14: validation.
func TestValidate(t *testing.T) {
	ok := CustomFeed{Name: "Parceiros", Slug: "parceiros", Status: StatusPublicado, Rules: Rules{Include: Include{Mentions: true}}}
	assert.Empty(t, Validate(ok, func(string) bool { return false }))

	bad := ok
	bad.Slug = "Todos!"
	assert.Contains(t, Validate(bad, nil), "slug")
	bad.Slug = "todos"
	assert.Contains(t, Validate(bad, nil), "slug")
	assert.Contains(t, Validate(ok, func(s string) bool { return s == "parceiros" }), "slug")

	none := ok
	none.Rules.Include = Include{}
	assert.Contains(t, Validate(none, nil), "include")
	none.Rules.Include = Include{DOU: true, DOUTipos: []string{"xyz"}}
	assert.Contains(t, Validate(none, nil), "dou_tipos")
}

// A6: day grouping in Brasília.
func TestGroupByDay(t *testing.T) {
	a, _ := ParseDate("2026-12-04T02:30:00Z") // 03/12 23:30 in Brasília
	b, _ := ParseDate("2026-12-04")
	c, _ := ParseDate("2026-12-04 15:00:00")
	items := []Item{{Key: "a", Date: a}, {Key: "b", Date: b}, {Key: "c", Date: c}}
	SortItems(items)
	days := GroupByDay(items)
	require.Len(t, days, 2)
	assert.Equal(t, "04/12/2026", FormatDate(days[0].Date))
	assert.Len(t, days[0].Items, 2)
	assert.Equal(t, "c", days[0].Items[0].Key)
	assert.Equal(t, "03/12/2026", FormatDate(days[1].Date))
	assert.Equal(t, time.December, days[1].Date.Month())
	assert.Equal(t, "Comunicado nº 46.437", DocLabel("Comunicado", "46437"))
	assert.Equal(t, KindAtoPresident, DocKind("atosecomunicados", "Ato do Presidente"))
	assert.Equal(t, KindNorma, DocKind("normativos", "Resolução BCB"))
	assert.Equal(t, "dou", FilterByKey("dou").Key)
	assert.Equal(t, "", FilterByKey("nope").Key)
}

func f(v float64) *float64 { return &v }

// A25, A26: one row per decision, labels, capital text.
func TestGroupDecisions(t *testing.T) {
	rows := []DOURow{
		{PageID: 1, Ordem: 2, CNPJRaiz: "32402502", Tipo: "capital", DataPublicacao: "2024-10-21",
			CapitalDe: f(50000000), CapitalPara: f(100000000), Instituicao: "QI Sociedade de Crédito Direto S.A.",
			Orgao: "deorf", Assunto: "aumento de capital", Link: "https://dou"},
		{PageID: 1, Ordem: 2, CNPJRaiz: "32402502", Tipo: "outro", DataPublicacao: "2024-10-21", Assunto: "reforma estatutária"},
		{PageID: 1, Ordem: 3, CNPJRaiz: "12345678", Tipo: "capital", DataPublicacao: "2024-10-21",
			CapitalDe: f(10), CapitalPara: f(5), Flags: "cnpj_unknown"},
		{PageID: 1, Ordem: 4, Tipo: "outro", DataPublicacao: "2024-10-21", Flags: "parse_error"},
	}
	ds := GroupDecisions(rows)
	require.Len(t, ds, 3)
	assert.Equal(t, []string{"Aumento de capital", "Outros assuntos"}, ds[0].Labels())
	assert.Equal(t, "de R$ 50.000.000,00 para R$ 100.000.000,00 · +R$ 50.000.000,00 (+100,00%)", ds[0].CapitalText())
	it := ds[0].Item(InstRef{Raiz: "32402502"})
	assert.Equal(t, "dou:1:2", it.Key)
	assert.Equal(t, "21/10/2024", FormatDate(it.Date))
	assert.Contains(t, it.Detail, "decidido por Deorf")
	assert.Equal(t, []string{LabelReducao}, ds[1].Labels())
	assert.True(t, ds[1].CNPJUnknown)
	assert.True(t, ds[2].ParseError)
	assert.Equal(t, []string{"Outros assuntos"}, ds[2].Labels())
	assert.Equal(t, "R$ 1.040.000.000,00", FormatBRL(1040000000))
	assert.Equal(t, "R$ 0,50", FormatBRL(0.5))
}

// A37–A41: change and percentage of a capital decision (§12).
func TestCapitalChange(t *testing.T) {
	cases := []struct {
		name      string
		de, para  *float64
		text      string
		highlight bool
	}{
		{"A37 increase", f(1000000), f(7000000),
			"de R$ 1.000.000,00 para R$ 7.000.000,00 · +R$ 6.000.000,00 (+600,00%)", true},
		{"A37 exactly 100% is not highlighted", f(50000000), f(100000000),
			"de R$ 50.000.000,00 para R$ 100.000.000,00 · +R$ 50.000.000,00 (+100,00%)", false},
		{"A41 just above 100%", f(10000), f(20001),
			"de R$ 10.000,00 para R$ 20.001,00 · +R$ 10.001,00 (+100,01%)", true},
		{"A37 cents and two decimals", f(1523489590.81), f(2673489590.81),
			"de R$ 1.523.489.590,81 para R$ 2.673.489.590,81 · +R$ 1.150.000.000,00 (+75,48%)", false},
		{"A38 reduction", f(10000000), f(4000000),
			"de R$ 10.000.000,00 para R$ 4.000.000,00 · −R$ 6.000.000,00 (−60,00%)", false},
		{"A38 big reduction is never highlighted", f(10000000), f(1000000),
			"de R$ 10.000.000,00 para R$ 1.000.000,00 · −R$ 9.000.000,00 (−90,00%)", false},
		{"A39 small", f(3000000), f(3010000),
			"de R$ 3.000.000,00 para R$ 3.010.000,00 · +R$ 10.000,00 (+0,33%)", false},
		{"A39 thousands", f(4000000), f(3704000000),
			"de R$ 4.000.000,00 para R$ 3.704.000.000,00 · +R$ 3.700.000.000,00 (+92.500,00%)", true},
		{"A39 under 0,01%", f(1000000000), f(1000000050),
			"de R$ 1.000.000.000,00 para R$ 1.000.000.050,00 · +R$ 50,00 (+<0,01%)", false},
		{"A40 only para", nil, f(7000000), "para R$ 7.000.000,00", false},
		{"A40 none", nil, nil, "", false},
		{"A40 equal", f(5000000), f(5000000), "de R$ 5.000.000,00 para R$ 5.000.000,00", false},
		{"previous capital 0: no percentage", f(0), f(1000), "de R$ 0,00 para R$ 1.000,00 · +R$ 1.000,00", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := Decision{Tipos: []string{"capital"}, CapitalDe: c.de, CapitalPara: c.para, Orgao: "deorf"}
			assert.Equal(t, c.text, d.CapitalText())
			change, hl := d.CapitalChange()
			assert.Equal(t, c.highlight, hl)
			it := d.Item(InstRef{})
			assert.Equal(t, change, it.Change)
			assert.Equal(t, hl, it.ChangeHighlight)
			if change != "" {
				assert.Contains(t, it.Detail, change+" · decidido por Deorf")
			}
		})
	}
	assert.Equal(t, "0,00%", FormatPercent(0))
	assert.Equal(t, "1.234.567,89%", FormatPercent(1234567.891))
}

// A42: bacen_dou v6 flags become a warning on the card.
func TestCapitalAviso(t *testing.T) {
	row := func(de, para *float64, flags string) Decision {
		return GroupDecisions([]DOURow{{PageID: 1, Ordem: 1, Tipo: "capital", DataPublicacao: "2024-02-19",
			CapitalDe: de, CapitalPara: para, Orgao: "deorf", Assunto: "alteração do capital", Flags: flags}})[0]
	}
	aj := row(f(1305000000), f(1421450000), "capital_ajustado").Item(InstRef{})
	assert.Equal(t, "Possível informação equivocada: valor lido com correção dos separadores do DOU; confira a publicação", aj.Warning)
	assert.Equal(t, "+R$ 116.450.000,00 (+8,92%)", aj.Change)

	big := row(f(1000000), f(5000000), "capital_ajustado").Item(InstRef{})
	assert.Equal(t, "+R$ 4.000.000,00 (+400,00%)", big.Change)
	assert.False(t, big.ChangeHighlight, "a possibly wrong change is never highlighted")

	sus := row(nil, nil, "capital_suspeito").Item(InstRef{})
	assert.Contains(t, sus.Warning, "valores do DOU incoerentes")
	assert.Empty(t, sus.Change)
	inc := row(nil, nil, "cnpj_unknown,capital_incompleto").Item(InstRef{})
	assert.Contains(t, inc.Warning, "texto do capital incompleto")
	assert.Empty(t, row(f(1), f(2), "cnpj_unknown").Item(InstRef{}).Warning)
}

func TestRegistryTextsAndShortName(t *testing.T) {
	assert.Equal(t, "Banco Pine voltou à lista do Crédito do Trabalhador",
		RegistryEventText("credito_trabalhador.rehabilitacao", "Banco Pine", ""))
	assert.Equal(t, "BMP: data de habilitação no Crédito do Trabalhador alterada de 21/03/2025 para 01/04/2025",
		RegistryEventText("credito_trabalhador.data_alterada", "BMP", `{"old":"2025-03-21","new":"2025-04-01"}`))
	assert.Equal(t, "BMP SCD", ShortName("BMP SOCIEDADE DE CRÉDITO DIRETO S.A"))
	assert.Equal(t, "Money Plus SCMEPP", ShortName("Money Plus Sociedade de Crédito ao Microempreendedor e à Empresa de Pequeno Porte Ltda."))
	assert.Equal(t, "BMP SCMEPP", ShortName("BMP SOCIEDADE DE CRÉDITO AO MICROEMPREENDEDOR E A EMPRESA DE PEQUENO PORTE LTDA"))
	assert.Equal(t, "Banco Pine", ShortName("BANCO PINE S.A."))
	assert.Equal(t, "BMP Sociedade de Crédito Direto S.A", DisplayCase("BMP SOCIEDADE DE CRÉDITO DIRETO S.A"))
	assert.Equal(t, "Cooperativa de Crédito ao Associado", DisplayCase("COOPERATIVA DE CRÉDITO AO ASSOCIADO"))
}

func TestAccountRules(t *testing.T) {
	assert.Equal(t, "ana@example.com", NormalizeEmail("  Ana@Example.COM "))
	assert.True(t, ValidEmail("ana@example.com"))
	assert.False(t, ValidEmail("ana@example"))
	assert.False(t, ValidEmail("Ana <ana@example.com>"))
	assert.NotEmpty(t, PasswordProblem("curta"))
	assert.Empty(t, PasswordProblem("uma senha longa"))
	assert.Len(t, HashToken("x"), 64)
	assert.Equal(t, "a***@example.com", MaskEmail("ana@example.com"))

	ok := Alert{Name: "Minha empresa", Frequency: FreqImediato, Rules: Rules{Include: Include{Mentions: true}}}
	assert.Empty(t, ValidateAlert(ok))
	bad := Alert{Frequency: "x"}
	errs := ValidateAlert(bad)
	assert.Contains(t, errs, "name")
	assert.Contains(t, errs, "frequency")
	assert.Contains(t, errs, "include")
	assert.NotContains(t, errs, "slug")
}

// L15: digest windows.
func TestDigestSince(t *testing.T) {
	at := func(s string) time.Time { v, _ := time.ParseInLocation("2006-01-02 15:04", s, BRT); return v }
	since, due := DigestSince(FreqDiario, at("2026-12-08 08:05"), time.Time{})
	assert.True(t, due)
	assert.Equal(t, at("2026-12-07 08:00"), since)
	_, due = DigestSince(FreqDiario, at("2026-12-08 09:00"), at("2026-12-08 08:05"))
	assert.False(t, due, "already sent today")
	_, due = DigestSince(FreqDiario, at("2026-12-08 07:59"), at("2026-12-07 08:01"))
	assert.False(t, due, "before 08:00, yesterday's was sent")
	since, due = DigestSince(FreqSemanal, at("2026-12-09 10:00"), at("2026-12-01 08:00")) // Wednesday; last Monday 07/12 not sent
	assert.True(t, due)
	assert.Equal(t, at("2026-11-30 08:00"), since)
	_, due = DigestSince(FreqSemanal, at("2026-12-09 10:00"), at("2026-12-07 08:01"))
	assert.False(t, due)
	_, due = DigestSince(FreqImediato, at("2026-12-09 10:00"), time.Time{})
	assert.False(t, due)
}

// §12, L-D8: duplicate detection ignores order and nil versus empty lists.
func TestSameRules(t *testing.T) {
	a := Rules{Institutions: []InstRule{{Raiz: "2"}, {Raiz: "1", Conglomerado: true}},
		Include: Include{Mentions: true, DOUTipos: []string{"b", "a"}}, Keywords: []string{}}
	b := Rules{Institutions: []InstRule{{Raiz: "1", Conglomerado: true}, {Raiz: "2"}},
		Include: Include{Mentions: true, DOUTipos: []string{"a", "b"}}}
	assert.True(t, SameRules(a, b))
	b.Institutions[0].Conglomerado = false
	assert.False(t, SameRules(a, b))
	assert.False(t, SameRules(Rules{Include: Include{Mentions: true}}, Rules{Include: Include{DOU: true}}))
	assert.False(t, SameRules(Rules{Keywords: []string{"x"}}, Rules{}))
}
