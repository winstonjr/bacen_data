// Package output declares what bacen_refined needs: the source views (read
// only) and its own ref_* tables.
package output

import (
	"context"
	"time"

	"bacen/features/bacen_refined/domain"
)

// SourceDoc is an ato or comunicado as ft_documentos hands it out.
type SourceDoc struct {
	Key, Feed, ID, Tipo, Numero string
	Titulo, Ementa, Texto       string // HTML
	Data                        string // as stored (RFC 3339 UTC)
	ContentHash                 string
}

// Classified is a document with its classification, ready to store.
type Classified struct {
	SourceDoc
	Day    string // YYYY-MM-DD in Brasília
	Result domain.Result
}

// Hash is a stored document's content hash and rules version.
type Hash struct {
	ContentHash  string
	RulesVersion int
}

// State is the persisted state of the classifier.
type State struct {
	RulesVersion int
	LastRunAt    time.Time
	Docs         int
	Labels       int
	Queued       int
	LastError    string
}

// Repo is the classifier's persistence.
type Repo interface {
	SourcesReady(ctx context.Context) (bool, error)
	State(ctx context.Context) (State, bool, error)
	SaveState(ctx context.Context, st State) error
	SourceHashes(ctx context.Context) (map[string]string, error)
	StoredHashes(ctx context.Context) (map[string]Hash, error)
	SourceDocs(ctx context.Context, keys []string) ([]SourceDoc, error)
	RegistryNames(ctx context.Context) ([]domain.NameEntry, error)
	KnownRoots(ctx context.Context) (map[string]bool, error)
	SaveClassified(ctx context.Context, docs []Classified, now time.Time) error
	DeleteDocs(ctx context.Context, keys []string) error
	Counts(ctx context.Context) (docs, labels, queued int, err error)
}

// LabelCount is a row of the counts table.
type LabelCount struct {
	Evento  string
	Docs    int
	Adverse int
}

// ReasonCount counts the review queue by reason.
type ReasonCount struct {
	Reason string
	Docs   int
}

// DocLabel is a label shown on the status page.
type DocLabel struct {
	DocKey, Tipo, Numero, Data, Evento, Estagio, Polaridade, Source, Span string
	Confianca                                                             float64
	Institutions                                                          []string // "34.337.707 BMP …"
}

// DocDetail is the lookup of one document.
type DocDetail struct {
	DocKey, Feed, ID, Tipo, Numero, Data, Tema string
	RulesVersion                               int
	Labels                                     []DocLabel
	Mentions                                   []MentionRow
	Processos                                  []string
	Review                                     string
}

// MentionRow is an institution of a document, with its registry name.
type MentionRow struct {
	Raiz, Nome, How, Source string
}

// StatusReader serves the back-office page.
type StatusReader interface {
	State(ctx context.Context) (State, bool, error)
	LabelCounts(ctx context.Context) ([]LabelCount, error)
	TemaCounts(ctx context.Context) (map[string]int, error)
	QueueCounts(ctx context.Context) ([]ReasonCount, error)
	Samples(ctx context.Context, evento string, limit int) ([]DocLabel, error)
	Doc(ctx context.Context, key string) (DocDetail, bool, error)
	DocKeyByNumber(ctx context.Context, tipo, numero string) (string, bool, error)
	// LastClassifiedAt is the latest classified_at in ref_documents (zero when empty).
	LastClassifiedAt(ctx context.Context) (time.Time, error)
}

// Clock tells the time.
type Clock interface{ Now() time.Time }
