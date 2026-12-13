// Package input is the dashboard's use case.
package input

import (
	"context"

	"bacen/features/bko_painel/domain"
)

// Dashboard builds the /bko page model.
type Dashboard interface {
	Dashboard(ctx context.Context) domain.Dashboard
}
