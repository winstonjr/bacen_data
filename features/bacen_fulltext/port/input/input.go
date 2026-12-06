// Package input declares the use cases of bacen_fulltext, implemented by
// service/ and driven by the scheduler (sync/) and the status page.
package input

import (
	"context"
	"time"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/output"
)

// FullText is the background job.
type FullText interface {
	// Bootstrap seeds sources and settings, creates the per-source tables and
	// checks the bacen_rss table contract (S01).
	Bootstrap(ctx context.Context) error
	// Settings returns the current ft_settings.
	Settings(ctx context.Context) (domain.Settings, error)
	// RunBatch fetches up to batch_size pending documents (S02–S20, S23, S27).
	RunBatch(ctx context.Context) (BatchResult, error)
	// CheckChanges runs the modification-ordered check of every source that is
	// due (S21, S22, S22a–S22e).
	CheckChanges(ctx context.Context) (ChangeResult, error)
}

// BatchResult summarises one RunBatch call.
type BatchResult struct {
	RunID   string // empty when nothing was pending
	Summary domain.RunSummary
}

// ChangeResult summarises one CheckChanges call.
type ChangeResult struct {
	RunID   string // empty when no source was due
	Checked []string
	Changed int
}

// SourceStatus is one row of the status page (S28).
type SourceStatus struct {
	FeedSlug string
	Total    int
	ByStatus map[domain.Status]int
	Pending  int
	Done     int // done + pdf_only
	Percent  float64
}

// Snapshot is the status page model.
type Snapshot struct {
	Sources      []SourceStatus
	TotalPending int
	ETA          time.Duration
	Enabled      bool
	Runs         []output.RunView
}

// Status reads progress for the status page.
type Status interface {
	Snapshot(ctx context.Context, runs int) (Snapshot, error)
}
