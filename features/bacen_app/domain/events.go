package domain

import "strings"

// EventoLabels names the evento codes of bacen_refined's ref_eventos (A31–A36).
var EventoLabels = map[string]string{
	"ma":                          "M&A (todos)",
	"liquidacao_extrajudicial":    "Liquidação extrajudicial",
	"intervencao":                 "Intervenção",
	"raet":                        "RAET",
	"liquidante_interventor":      "Liquidante / interventor",
	"indisponibilidade_bens":      "Indisponibilidade de bens",
	"inquerito":                   "Inquérito",
	"processo_sancionador":        "Processo sancionador",
	"penalidade":                  "Penalidade",
	"inabilitacao":                "Inabilitação",
	"termo_compromisso":           "Termo de compromisso",
	"cancelamento_autorizacao":    "Cancelamento de autorização",
	"ma.transferencia_controle":   "Transferência de controle",
	"ma.participacao_qualificada": "Participação qualificada",
	"ma.reorganizacao_societaria": "Incorporação, fusão ou cisão",
	"constituicao":                "Constituição",
	"aumento_capital":             "Aumento de capital",
	"reducao_capital":             "Redução de capital",
	"transformacao":               "Transformação",
	"mudanca_denominacao":         "Mudança de denominação",
	"mudanca_sede":                "Mudança de sede",
	"dependencia_exterior":        "Dependência no exterior",
	"nomeacao_administrador":      "Nomeação de administradores",
	"declaracao_proposito":        "Declaração de propósito",
	"resultado_leilao":            "Resultado de leilão",
	"leilao_swap":                 "Leilão de swap",
	"leilao_cambio":               "Leilão de câmbio",
	"oferta_publica_titulos":      "Oferta pública de títulos",
	"decisao_copom":               "Decisão do Copom",
	"divulgacao_taxa":             "Divulgação de taxa",
	"retificacao":                 "Retificação",
}

// EventoFilterOrder is the order of the event filter chips and the back-office
// checkboxes (the institution-related codes; market codes are left out).
var EventoFilterOrder = []string{"liquidacao_extrajudicial", "intervencao", "raet", "indisponibilidade_bens",
	"inquerito", "cancelamento_autorizacao", "ma", "ma.transferencia_controle", "ma.participacao_qualificada",
	"ma.reorganizacao_societaria", "constituicao", "aumento_capital", "reducao_capital", "transformacao",
	"mudanca_denominacao", "mudanca_sede", "nomeacao_administrador", "liquidante_interventor"}

// NotableEventos feed the home page highlights (A34).
var NotableEventos = []string{"liquidacao_extrajudicial", "intervencao", "raet", "indisponibilidade_bens",
	"inquerito", "cancelamento_autorizacao", "ma.transferencia_controle", "ma.reorganizacao_societaria",
	"constituicao"}

// ValidEvento reports whether a code (or the "ma" parent) is known.
func ValidEvento(code string) bool {
	_, ok := EventoLabels[code]
	return ok
}

// EventoLabel names a code, falling back to the code itself.
func EventoLabel(code string) string {
	if l, ok := EventoLabels[code]; ok {
		return l
	}
	return code
}

// MatchesEvento reports whether an evento code passes a filter code ("ma"
// matches every ma.* code).
func MatchesEvento(code, filter string) bool {
	return code == filter || filter == "ma" && strings.HasPrefix(code, "ma.")
}

// EventTag is a classified event shown on a row.
type EventTag struct {
	Code    string
	Label   string
	Adverse bool
}

// ReasonEvento is the "por que aparece" text of a classified event.
func ReasonEvento(code string) string { return "evento: " + EventoLabel(code) }
