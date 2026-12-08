package domain

import (
	"encoding/json"
	"strings"
)

// RegistryEventText is the feed text of a cad_eventos row (A8).
func RegistryEventText(evento, name, detailJSON string) string {
	switch evento {
	case "credito_trabalhador.habilitacao":
		return name + " foi habilitada no Crédito do Trabalhador"
	case "credito_trabalhador.rehabilitacao":
		return name + " voltou à lista do Crédito do Trabalhador"
	case "credito_trabalhador.descredenciamento":
		return name + " saiu da lista do Crédito do Trabalhador"
	case "credito_trabalhador.data_alterada":
		var d struct{ Old, New string }
		_ = json.Unmarshal([]byte(detailJSON), &d)
		if o, okO := ParseDate(d.Old); okO {
			if n, okN := ParseDate(d.New); okN {
				return name + ": data de habilitação no Crédito do Trabalhador alterada de " + FormatDate(o) + " para " + FormatDate(n)
			}
		}
		return name + ": data de habilitação no Crédito do Trabalhador alterada"
	}
	return name + ": " + strings.ReplaceAll(evento, "_", " ")
}

// RegistryEventLabel is the kind label of a registry event.
func RegistryEventLabel(evento string) string {
	if strings.HasPrefix(evento, "credito_trabalhador.") {
		return "Crédito do Trabalhador"
	}
	return "Cadastro"
}

// ShortName shortens a registry name for compact lists: legal forms such as
// "Sociedade de Crédito Direto" become their acronym and "S.A." is dropped.
func ShortName(name string) string {
	n := strings.TrimSpace(name)
	for _, r := range shortForms {
		n = replaceFold(n, r[0], r[1])
	}
	for _, suf := range []string{" S.A.", " S.A", " S/A", " LTDA.", " LTDA", " Ltda.", " Ltda"} {
		n = strings.TrimSuffix(n, suf)
	}
	return DisplayCase(strings.TrimRight(strings.TrimSpace(n), " -"))
}

// DisplayCase turns an all-caps registry name into title case for display
// ("BANCO PINE" → "Banco Pine"), keeping words of up to 3 letters (BMP, QI,
// SCD) and acronyms in capitals and Portuguese particles in lower case.
// Names already in mixed case are returned unchanged.
func DisplayCase(n string) string {
	if strings.ToUpper(n) != n {
		return n
	}
	words := strings.Fields(n)
	for i, w := range words {
		lw := strings.ToLower(w)
		switch {
		case i > 0 && particles[lw]:
			words[i] = lw
		case len([]rune(w)) <= 3 || acronyms[w] || strings.ContainsAny(w, ".0123456789/&"):
			// keep
		default:
			r := []rune(lw)
			words[i] = strings.ToUpper(string(r[0])) + string(r[1:])
		}
	}
	return strings.Join(words, " ")
}

var particles = map[string]bool{"de": true, "da": true, "do": true, "das": true, "dos": true, "e": true, "à": true,
	"a": true, "ao": true, "aos": true, "em": true, "na": true, "no": true, "para": true}

var acronyms = map[string]bool{"SCMEPP": true, "SCFI": true, "DTVM": true, "CTVM": true, "BNDES": true, "BRDE": true}

var shortForms = [][2]string{
	{"SOCIEDADE DE CRÉDITO DIRETO", "SCD"},
	{"SOCIEDADE DE CREDITO DIRETO", "SCD"},
	{"SOCIEDADE DE CRÉDITO AO MICROEMPREENDEDOR E À EMPRESA DE PEQUENO PORTE", "SCMEPP"},
	{"SOCIEDADE DE CRÉDITO AO MICROEMPREENDEDOR E A EMPRESA DE PEQUENO PORTE", "SCMEPP"},
	{"SOCIEDADE DE CREDITO AO MICROEMPREENDEDOR E A EMPRESA DE PEQUENO PORTE", "SCMEPP"},
	{"SOCIEDADE DE CRÉDITO AO MICROEMPREENDEDOR", "SCM"},
	{"SOCIEDADE DE EMPRÉSTIMO ENTRE PESSOAS", "SEP"},
	{"SOCIEDADE DE CRÉDITO, FINANCIAMENTO E INVESTIMENTO", "SCFI"},
	{"DISTRIBUIDORA DE TÍTULOS E VALORES MOBILIÁRIOS", "DTVM"},
	{"CORRETORA DE TÍTULOS E VALORES MOBILIÁRIOS", "CTVM"},
	{"INSTITUIÇÃO DE PAGAMENTO", "IP"},
}

// replaceFold replaces old with new ignoring case (ASCII and Latin-1 letters).
func replaceFold(s, old, repl string) string {
	ls, lo := strings.ToUpper(s), strings.ToUpper(old)
	i := strings.Index(ls, lo)
	if i < 0 || len(ls) != len(s) {
		return s
	}
	return s[:i] + repl + s[i+len(old):]
}
