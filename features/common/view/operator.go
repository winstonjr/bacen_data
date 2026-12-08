package view

import (
	"context"
	"encoding/json"
)

// Operator is the signed-in back-office operator of a /bko request, set by the
// guard in cmd/web (docs/specs/bko_acesso.md §3.2). Features read it through
// the context so they don't import bacen_app.
type Operator struct {
	AccountID int64
	Name      string
	CSRF      string
}

type operatorKey struct{}

// WithOperator attaches the operator to a request context.
func WithOperator(ctx context.Context, op *Operator) context.Context {
	return context.WithValue(ctx, operatorKey{}, op)
}

// OperatorFrom returns the operator of the context, or nil.
func OperatorFrom(ctx context.Context) *Operator {
	op, _ := ctx.Value(operatorKey{}).(*Operator)
	return op
}

// csrfToken is the operator's CSRF token, or "" outside /bko.
func csrfToken(ctx context.Context) string {
	if op := OperatorFrom(ctx); op != nil {
		return op.CSRF
	}
	return ""
}

// csrfHeaders is the hx-headers value that sends the token with every HTMX
// request of a /bko page (§3.4).
func csrfHeaders(ctx context.Context) string {
	b, _ := json.Marshal(map[string]string{"X-CSRF-Token": csrfToken(ctx)})
	return string(b)
}
