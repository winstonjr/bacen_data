// Package output declares the interfaces the bacen_rss services depend on.
// They are implemented by store/ (SQLite) and adapter/output/ (HTTP).
package output

import (
	"context"
	"fmt"
	"time"

	"bacen/features/bacen_rss/domain"
)

// Clock abstracts time for deterministic tests.
type Clock interface{ Now() time.Time }

// ---------- persistence ----------

// RegistryRepo persists the feed registry (`feeds`).
type RegistryRepo interface {
	// SeedIfEmpty inserts feeds only when the table has no rows (S01, S02).
	SeedIfEmpty(ctx context.Context, feeds []domain.Feed, now time.Time) (seeded bool, err error)
	// List returns every registry row, active or not. Rows that fail to load
	// are returned in invalid, keyed by slug, rather than aborting the list.
	List(ctx context.Context) (feeds []domain.Feed, invalid map[string]error, err error)
}

// SettingsRepo persists runtime settings (`settings`).
type SettingsRepo interface {
	SeedDefaults(ctx context.Context, kv map[string]string, now time.Time) error
	All(ctx context.Context) (map[string]string, error)
}

// FeedTables manages the per-feed `rss_<slug>` tables.
type FeedTables interface {
	// EnsureFeedTable validates the table name and creates table + indexes if missing.
	EnsureFeedTable(ctx context.Context, f domain.Feed) error
}

// Applied is the outcome of applying one candidate.
type Applied struct {
	Key      domain.ItemKey
	Title    string
	Decision domain.Decision
}

// ItemRepo stores items with append-only versioning.
type ItemRepo interface {
	// ApplyBatch decides (domain.Decide) and writes every candidate in a single
	// transaction, so a page is committed atomically and concurrent writers
	// for the same feed cannot both make a version current.
	ApplyBatch(ctx context.Context, f domain.Feed, src domain.Source, runID string,
		hashCompatible bool, now time.Time, items []domain.Candidate) ([]Applied, error)
	// KnownKeys reports which keys already have at least one stored row.
	KnownKeys(ctx context.Context, f domain.Feed, keys []domain.ItemKey) (map[domain.ItemKey]bool, error)
	// CountCurrent returns the number of current rows (= distinct items).
	CountCurrent(ctx context.Context, f domain.Feed) (int, error)
}

// StateRepo persists `feed_state`.
type StateRepo interface {
	EnsureState(ctx context.Context, slug string) error // creates a pending row if missing
	Get(ctx context.Context, slug string) (domain.FeedState, error)
	SaveBackfill(ctx context.Context, st domain.FeedState) error // status, cursor, started/finished, last_error
	MarkPolled(ctx context.Context, slug string, at time.Time, pollErr string) error
}

// RunLog persists `sync_runs`.
type RunLog interface {
	Start(ctx context.Context, slug string, kind domain.RunKind, at time.Time) (runID string, err error)
	Finish(ctx context.Context, r domain.RunResult) error
}

// FeedStatus is the read model behind the status page (S32).
type FeedStatus struct {
	Feed          domain.Feed
	State         domain.FeedState
	CurrentRows   int
	LatestRunAt   time.Time
	LatestRunKind domain.RunKind
	LatestStatus  domain.RunStatus
	LatestSummary string // JSON
}

// StatusReader serves the status page.
type StatusReader interface {
	ListStatus(ctx context.Context) ([]FeedStatus, error)
	LatestSummary(ctx context.Context, slug string) (FeedStatus, error)
}

// ---------- outbound HTTP ----------

// FetchError carries the HTTP status and raw body of a failed request so the
// run log can keep the body (S28).
type FetchError struct {
	URL    string
	Status int
	Body   []byte
	Err    error
}

func (e *FetchError) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("fetch %s: HTTP %d: %v", e.URL, e.Status, e.Err)
	}
	return fmt.Sprintf("fetch %s: %v", e.URL, e.Err)
}

func (e *FetchError) Unwrap() error { return e.Err }

// AtomEntry is one parsed Atom entry with its verbatim XML.
type AtomEntry struct {
	ID          string
	Title       string
	Updated     time.Time
	UpdatedRaw  string
	Link        string
	ContentHTML string
	RawXML      string
}

// FeedFetcher downloads and parses a feed's Atom window.
type FeedFetcher interface {
	FetchAtom(ctx context.Context, url string) (entries []AtomEntry, httpStatus int, err error)
}

// HistoryPage is one page or window of a history source, newest first.
type HistoryPage struct {
	Items []domain.Candidate // keys already derived by the source
	Next  string             // cursor for the next (older) page
	Done  bool               // source exhausted
}

// HistorySource backfills one strategy. The cursor is opaque JSON owned by
// the source; "" means "start from the newest".
type HistorySource interface {
	Page(ctx context.Context, f domain.Feed, cursor string) (HistoryPage, error)
	// HashCompatible reports whether this source's candidates hash the same
	// as the feed's Atom entries (spec §4.5).
	HashCompatible() bool
}

// IndexFeed is one feed listed on BCB's RSS index page.
type IndexFeed struct {
	Category string
	Name     string
	URL      string // absolute
}

// IndexFetcher reads BCB's RSS index page (discovery).
type IndexFetcher interface {
	FetchIndex(ctx context.Context) ([]IndexFeed, error)
}
