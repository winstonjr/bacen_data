// Package output holds what the dashboard needs from the outside: one Source
// per card, wired in cmd/web from each feature's status port (P-D1).
package output

import (
	"context"
	"time"

	"bacen/features/bko_painel/domain"
)

// Source is one card's data source.
type Source interface {
	Key() string   // stable id, used in element ids
	Title() string // card title
	Href() string  // the source's own page (P12)
	Read(ctx context.Context) (domain.Report, error)
}

// Clock tells the time.
type Clock interface{ Now() time.Time }
