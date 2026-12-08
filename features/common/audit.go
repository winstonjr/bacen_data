package common

import "context"

// AuditNote lets a /bko handler name the object its action changed (an
// account id, a feed slug) for the back-office audit log written by the guard
// in cmd/web (docs/specs/bko_acesso.md §3.6). Never put e-mails or secrets in it.
type AuditNote struct {
	Object string
	Skip   bool // a POST that changes nothing (a preview)
}

type auditKey struct{}

// WithAuditNote attaches an empty note to a request context.
func WithAuditNote(ctx context.Context, n *AuditNote) context.Context {
	return context.WithValue(ctx, auditKey{}, n)
}

// SetAuditObject records the affected object, when the request has a note.
func SetAuditObject(ctx context.Context, object string) {
	if n, _ := ctx.Value(auditKey{}).(*AuditNote); n != nil {
		n.Object = object
	}
}

// SkipAudit marks a POST that changes nothing, such as a preview.
func SkipAudit(ctx context.Context) {
	if n, _ := ctx.Value(auditKey{}).(*AuditNote); n != nil {
		n.Skip = true
	}
}
