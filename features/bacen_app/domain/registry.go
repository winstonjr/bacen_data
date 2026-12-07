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
	return strings.TrimRight(strings.TrimSpace(n), " -")
}

var shortForms = [][2]string{
	{"SOCIEDADE DE CRÉDITO DIRETO", "SCD"},
	{"SOCIEDADE DE CREDITO DIRETO", "SCD"},
	{"SOCIEDADE DE CRÉDITO AO MICROEMPREENDEDOR E À EMPRESA DE PEQUENO PORTE", "SCMEPP"},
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
