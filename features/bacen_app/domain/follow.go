package domain

import "errors"

// Follow kinds: the "Acompanhar" choices on an institution's page
// (docs/specs/bacen_app_alertas.md §12).
const (
	FollowInstituicao  = "instituicao"
	FollowConglomerado = "conglomerado"
	FollowSegmento     = "segmento"
)

// ErrCannotFollow means the institution doesn't exist or doesn't support the
// kind asked for (no conglomerado, no segment).
var ErrCannotFollow = errors.New("não é possível acompanhar desta forma")
