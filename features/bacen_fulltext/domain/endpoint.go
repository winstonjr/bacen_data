package domain

// Endpoint is one of the two full-text endpoints (spec F1, F2).
type Endpoint string

const (
	EndpointOutrasNormas Endpoint = "exibeoutrasnormas"
	EndpointNormativo    Endpoint = "exibenormativo"
)

// endpointByType maps every document type seen in the feeds to the endpoint
// that serves it (spec F2). Decisão Conjunta sits in the normativos feed but is
// served by exibeoutrasnormas.
var endpointByType = map[string]Endpoint{
	"Comunicado":             EndpointOutrasNormas,
	"Comunicado Conjunto":    EndpointOutrasNormas,
	"Ato do Presidente":      EndpointOutrasNormas,
	"Ato de Diretor":         EndpointOutrasNormas,
	"Ato Normativo Conjunto": EndpointOutrasNormas,
	"Decisão Conjunta":       EndpointOutrasNormas,

	"Resolução":                    EndpointNormativo,
	"Resolução CMN":                EndpointNormativo,
	"Resolução BCB":                EndpointNormativo,
	"Resolução Conjunta":           EndpointNormativo,
	"Resolução Coremec":            EndpointNormativo,
	"Resolução Coseg":              EndpointNormativo,
	"Circular":                     EndpointNormativo,
	"Carta Circular":               EndpointNormativo,
	"Instrução Normativa BCB":      EndpointNormativo,
	"Instrução Normativa Conjunta": EndpointNormativo,
	"Portaria Conjunta":            EndpointNormativo,
}

// EndpointFor returns the endpoint for a document type. For an unknown type
// it returns exibenormativo with known=false; the caller then tries both
// endpoints and records a warning (S10).
func EndpointFor(tipo string) (ep Endpoint, known bool) {
	if ep, ok := endpointByType[tipo]; ok {
		return ep, true
	}
	return EndpointNormativo, false
}

// Other returns the other endpoint, used as the fallback when the first one
// answers with an empty conteudo.
func (e Endpoint) Other() Endpoint {
	if e == EndpointOutrasNormas {
		return EndpointNormativo
	}
	return EndpointOutrasNormas
}

// KnownTypes lists the mapped types (for tests and docs).
func KnownTypes() []string {
	out := make([]string, 0, len(endpointByType))
	for t := range endpointByType {
		out = append(out, t)
	}
	return out
}
