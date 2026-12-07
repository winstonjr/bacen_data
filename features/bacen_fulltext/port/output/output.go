// Package output declares the driven ports of bacen_fulltext: persistence
// (implemented by store/) and BCB access (implemented by adapter/output/).
package output

import (
	"context"
	"fmt"
	"time"

	"bacen/features/bacen_fulltext/domain"
)

// Clock abstracts time for tests.
type Clock interface{ Now() time.Time }

// Getter is the shared BCB HTTP client (the same *bcbhttp.Client instance
// bacen_rss uses, wired in cmd/web; spec §4.6, S24).
type Getter interface {
	Get(ctx context.Context, rawURL, accept string) ([]byte, int, error)
}

// FetchError is a failed HTTP exchange with BCB.
type FetchError struct {
	URL    string
	Status int
	Body   []byte
	Err    error
}

func (e *FetchError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("GET %s: %v", e.URL, e.Err)
	}
	return fmt.Sprintf("GET %s: HTTP %d", e.URL, e.Status)
}

func (e *FetchError) Unwrap() error { return e.Err }

// ---------- persistence ----------

// SourceRepo manages ft_sources and the per-source tables.
type SourceRepo interface {
	// SeedSourcesIfEmpty inserts the seed only into an empty ft_sources (S01).
	SeedSourcesIfEmpty(ctx context.Context, sources []domain.Source) (bool, error)
	// ListSources returns active, valid sources; invalid rows are reported per slug.
	ListSources(ctx context.Context) ([]domain.Source, map[string]error, error)
	// EnsureTables creates ft_<slug> and ft_<slug>_files if missing (S01).
	EnsureTables(ctx context.Context, src domain.Source) error
	// CheckFeedContract verifies the bacen_rss table has the columns this
	// feature reads (spec §5 contract).
	CheckFeedContract(ctx context.Context, src domain.Source) error
	// RebuildDocumentosView recreates the ft_documentos view (the contract
	// read by bacen_app) over the given sources when its definition changed.
	RebuildDocumentosView(ctx context.Context, sources []domain.Source) error
}

// SettingsRepo manages ft_settings.
type SettingsRepo interface {
	SeedSettingsIfEmpty(ctx context.Context, kv map[string]string, now time.Time) (bool, error)
	LoadSettings(ctx context.Context) (map[string]string, error)
}

// QueueParams select the next documents to fetch.
type QueueParams struct {
	Priority    []string  // priority departments (tier 1)
	Limit       int       // batch size
	Now         time.Time // backoff cut-off
	RefreshDays int       // > 0 enables the blind safety-net refresh (tier 4)
}

// QueueItem is a pending document with its queue position.
type QueueItem struct {
	Row     domain.FeedRow
	Tier    int
	Changed bool // already stored and changed (tier 0)
}

// Queue reads the work queue, derived from the feed tables and ft_state (spec §4.1).
type Queue interface {
	// Pending returns up to Limit documents of one source, ordered by
	// (tier, published_at desc).
	Pending(ctx context.Context, src domain.Source, p QueueParams) ([]QueueItem, error)
	// PendingCount counts every pending document of one source.
	PendingCount(ctx context.Context, src domain.Source, p QueueParams) (int, error)
}

// DocVersion is one fetched document to store.
type DocVersion struct {
	Endpoint domain.Endpoint
	Content  *domain.Content
	Hash     string
	HasText  bool
	RunID    string
	Now      time.Time
}

// FileVersion is one downloaded PDF to store.
type FileVersion struct {
	File  domain.PDFFile
	URL   string
	Bytes []byte
	Hash  string
	RunID string
	Now   time.Time
}

// SaveResult says what a save inserted.
type SaveResult struct {
	Inserted   bool // a row was written (new item or new version)
	NewVersion bool // an older current version was deprecated
}

// DocRepo stores documents and files, versioned, and keeps ft_state.
// Each call is one transaction (spec §6).
type DocRepo interface {
	// SaveDocument stores the document version. With finalize, ft_state is
	// set to done in the same transaction (S13, S14, S15).
	SaveDocument(ctx context.Context, src domain.Source, ref domain.DocRef, v DocVersion, finalize bool) (SaveResult, error)
	// SaveFile stores the PDF version and sets ft_state to pdf_only in the
	// same transaction (S17).
	SaveFile(ctx context.Context, src domain.Source, ref domain.DocRef, endpoint domain.Endpoint, v FileVersion) (SaveResult, error)
	// MarkFailed records a failure and schedules the retry (S11, S12, S20, S23).
	MarkFailed(ctx context.Context, ref domain.DocRef, f Failure) error
}

// Failure describes why a document could not be stored.
type Failure struct {
	Status        domain.Status
	Error         string
	HTTPStatus    int
	Endpoint      domain.Endpoint
	Now           time.Time
	RetryMaxHours int
}

// ChangeStateRepo keeps the change-feed head and flags changed documents.
type ChangeStateRepo interface {
	// Head returns the stored head; ok is false before the first check (S22b).
	Head(ctx context.Context, feedSlug string) (head []string, lastChecked time.Time, ok bool, err error)
	PutHead(ctx context.Context, feedSlug string, head []string, changed int, now time.Time) error
	// MarkChanged flags stored documents as changed and due now. Keys without
	// an ft_state row are returned as ignored (S22c).
	MarkChanged(ctx context.Context, feedSlug string, keys []string, now time.Time) (marked, ignored []string, err error)
}

// RunResult is a finished ft_runs row.
type RunResult struct {
	ID               string
	Status           string
	DocsInserted     int
	VersionsInserted int
	FilesInserted    int
	Summary          domain.RunSummary
	Finished         time.Time
}

// RunLog writes ft_runs (S27).
type RunLog interface {
	StartRun(ctx context.Context, kind string, now time.Time) (string, error)
	FinishRun(ctx context.Context, r RunResult) error
}

// SourceProgress is the status-page view of one source (S28).
type SourceProgress struct {
	FeedSlug string
	Total    int                   // current rows in the feed table
	ByStatus map[domain.Status]int // ft_state counts
	Pending  int
}

// RunView is one ft_runs row for the status page.
type RunView struct {
	ID               string
	Kind             string
	Status           string
	Started          time.Time
	Finished         time.Time
	DocsSeen         int
	DocsInserted     int
	VersionsInserted int
	FilesInserted    int
	Summary          string
}

// ProgressReader feeds the status page.
type ProgressReader interface {
	Progress(ctx context.Context, src domain.Source, p QueueParams) (SourceProgress, error)
	LatestRuns(ctx context.Context, n int) ([]RunView, error)
}

// ---------- BCB ----------

// ContentFetcher calls a full-text endpoint. A nil Content with nil error
// means an empty conteudo (S10, S12).
type ContentFetcher interface {
	Fetch(ctx context.Context, ep domain.Endpoint, tipo, numero string) (*domain.Content, error)
}

// PDFFetcher downloads an attachment of a normativo (spec F6).
type PDFFetcher interface {
	Fetch(ctx context.Context, itemKey, fileName string) (body []byte, url string, err error)
}

// ChangeFeed lists one source's documents by most recent modification (F12).
type ChangeFeed interface {
	Page(ctx context.Context, feedSlug string, start, size int) (keys []string, err error)
}
