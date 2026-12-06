// Package input declares the use cases of bacen_dou, implemented by service/
// and driven by the scheduler (sync/) and the /bko/dou page.
package input

import (
	"context"
	"time"

	"bacen/features/bacen_dou/domain"
	"bacen/features/bacen_dou/port/output"
)

// TickResult says what one scheduler step did.
type TickResult struct {
	Disabled bool
	Idle     bool // nothing was due
	RunID    string
	Kind     string
	Status   string
	Summary  domain.RunSummary
}

// Dou is the background job.
type Dou interface {
	// Bootstrap seeds settings and closes runs left running by a previous process.
	Bootstrap(ctx context.Context) error
	Settings(ctx context.Context) (domain.Settings, error)
	// Tick re-parses stored pages under a newer parser, else backfills (search
	// the next month, fetch due pages) or, once the backfill is done, runs the
	// daily check when due; pages are fetched up to batch_pages (D8, D10–D13).
	Tick(ctx context.Context) (TickResult, error)
}

// Snapshot is the /bko/dou page model (D16).
type Snapshot struct {
	Enabled           bool
	Years             []output.YearStatus
	Runs              []output.RunView
	LatestPublication time.Time
}

// LookupResult is the CNPJ lookup on /bko/dou.
type LookupResult struct {
	Query     string
	CNPJRaiz  string // empty when the query is not a CNPJ
	Decisions []output.DecisionView
}

// Status reads the /bko/dou page data.
type Status interface {
	Snapshot(ctx context.Context, runs int) (Snapshot, error)
	Lookup(ctx context.Context, query string) (LookupResult, error)
}
