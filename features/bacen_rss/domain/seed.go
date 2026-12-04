package domain

// BCBBaseURL is the origin of every published feed.
const BCBBaseURL = "https://www.bcb.gov.br"

// SeedFeeds returns the 29 feeds listed at /acessoinformacao/rss on
// 2026-12-04 (spec §9). It is inserted into an empty registry only.
func SeedFeeds() []Feed {
	type s struct {
		cat, name, slug string
		kind            FeedKind
		rule            KeyRule
		path            string
		hist            HistoryStrategy
	}
	const (
		cot = "Cotações e indicadores"
		nor = "Normativos"
		not = "Notícias e notas"
		pub = "Publicações"
		P   = KindPublication
		S   = KindSnapshot
		num = KeyNumericSuffix
		sf  = "/api/feed/sitebcb/sitefeeds/"
	)
	rows := []s{
		{cot, "Câmbio", "cambio", S, KeySeriesTimestamp, sf + "cambio", HistoryPTAXOlinda},
		{cot, "Indicadores selecionados", "indicadoresselecionados", S, num, sf + "indicadoresselecionados", HistoryNone},
		{cot, "Taxa SML - Sistema de Pagamentos em Moeda Local", "sml", S, KeyTitlePairDate, sf + "sml", HistorySMLOlinda},
		{nor, "Comunicados do Banco Central", "atosecomunicados", P, num, "/api/feed/app/demaisnormativos/atosecomunicados?ano=2021", HistoryNormativosSearch},
		{nor, "Resoluções e Instruções Normativas", "normativos", P, num, "/api/feed/app/normativos/normativos?ano=2021", HistoryNormativosSearch},
		{not, "Comunicados Copom", "comunicadoscopom", P, num, sf + "comunicadoscopom", HistoryServicoAno},
		{not, "Nota à imprensa", "notasimprensa", P, num, sf + "notasImprensa?ano=2021", HistoryServicoList},
		{not, "Notas técnicas", "notastecnicas", P, num, sf + "notastecnicas", HistoryServicoAno},
		{not, "Notícias", "noticias", P, num, sf + "noticias?ano=2024", HistoryServicoList},
		{pub, "Atas do Comef", "atascomef", P, num, sf + "atascomef", HistoryServicoAno},
		{pub, "Atas do Copom", "atascopom", P, num, sf + "atascopom", HistoryServicoAno},
		{pub, "Atas e pautas do Comitê de Decisão de Processo Administrativo Sancionador (Copas)", "atascopat", P, num, sf + "atascopat", HistoryServicoAno},
		{pub, "Blog do BC", "blogdobc", P, num, sf + "blogdobc", HistoryNone},
		{pub, "Boletim Derop – Crédito Rural e Proagro", "boletimderop", P, num, sf + "boletimderop", HistoryServicoAno},
		{pub, "Boletim regional", "boletimregional", P, num, sf + "boletimregional", HistoryServicoAno},
		{pub, "Diário eletrônico do Processo Administrativo Sancionador", "diarioeletronico", P, num, sf + "diarioeletronico", HistoryNone},
		{pub, "Relatório de estabilidade financeira - REF", "ref", P, num, sf + "ref", HistoryServicoAno},
		{pub, "Nota econômico-financeira - Estatísticas do setor externo", "historicosetorexterno", P, num, sf + "historicosetorexterno", HistoryNone},
		{pub, "Nota econômico-financeira - Estatísticas monetárias e de crédito", "historicomonetariascredito", P, num, sf + "historicomonetariascredito", HistoryNone},
		{pub, "Nota econômico-financeira - Estatísticas fiscais", "historicofiscais", P, num, sf + "historicofiscais", HistoryNone},
		{pub, "Nota econômico-financeira - Estatísticas do mercado aberto", "historicomercadoaberto", P, num, sf + "historicomercadoaberto", HistoryNone},
		{pub, "Relatório anual de atividades de auditoria interna", "raint", P, num, sf + "raint", HistoryServicoAno},
		{pub, "Relatório de economia bancária - REB", "relatorioeconomiabancaria", P, num, sf + "relatorioeconomiabancaria", HistoryServicoAno},
		{pub, "Relatório de investimento direto", "relatorioid", P, num, sf + "relatorioid", HistoryNone},
		{pub, "Relatório de Política Monetária - RPM", "ri", P, num, sf + "ri", HistoryServicoAno},
		{pub, "Relatório de mercado - Focus", "focus", P, num, sf + "focus", HistoryServicoAno},
		{pub, "Relatório de pesquisa em economia e finanças", "relatorioeconofinancas", P, num, sf + "relatorioeconofinancas", HistoryServicoAno},
		{pub, "Relatório de poupança", "relatoriopoupanca", P, num, sf + "relatoriopoupanca", HistoryNone},
		{pub, "Resenha do Mercado Aberto", "resenhamercadoaberto", P, num, sf + "resenhamercadoaberto", HistoryServicoList},
	}
	out := make([]Feed, 0, len(rows))
	for _, r := range rows {
		out = append(out, Feed{
			Slug:            r.slug,
			Name:            r.name,
			Category:        r.cat,
			Kind:            r.kind,
			KeyRule:         r.rule,
			URL:             BCBBaseURL + r.path,
			TableName:       TableNameFor(r.slug),
			HistoryStrategy: r.hist,
			Active:          true,
		})
	}
	return out
}
