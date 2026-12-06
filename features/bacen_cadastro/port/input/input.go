// Package input declares the use cases of bacen_cadastro, implemented by
// service/ and driven by the scheduler (sync/) and the /bko/cadastro page.
package input

import (
	"context"
	"time"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// Cadastro is the background job.
type Cadastro interface {
	// Bootstrap seeds sources and settings and closes runs left running by a
	// previous process (K01, K25).
	Bootstrap(ctx context.Context) error
	// Settings returns the current cad_settings.
	Settings(ctx context.Context) (domain.Settings, error)
	// Tick is one scheduler step: nothing when disabled (K02); a check when
	// none ran in this process yet or check_minutes elapsed; then one batch.
	Tick(ctx context.Context) (TickResult, error)
	// Check lists every source and replaces the queue of due items (K03–K06, K16–K19).
	Check(ctx context.Context) (CheckResult, error)
	// RunBatch processes up to batch_size queued items (K07, K25).
	RunBatch(ctx context.Context) (BatchResult, error)
}

// CheckResult summarises one check.
type CheckResult struct {
	RunID   string
	Status  string // cad_runs.status
	Due     int    // items queued
	Summary domain.RunSummary
}

// BatchResult summarises one batch.
type BatchResult struct {
	RunID     string // empty when nothing was queued
	Status    string // cad_runs.status
	Processed int
	Remaining int
	Summary   domain.RunSummary
}

// TickResult says what a tick did.
type TickResult struct {
	Disabled bool
	Check    *CheckResult
	Batch    *BatchResult
}

// Snapshot is the /bko/cadastro page model (K29).
type Snapshot struct {
	Enabled   bool
	Sources   []output.SourceStatus
	Queued    int
	LastCheck time.Time
	Runs      []output.RunView
}

// LookupResult is the CNPJ search on /bko/cadastro (K26, K27, K29).
type LookupResult struct {
	Query       string
	CNPJRaiz    string // normalised query; empty when the query is not a CNPJ
	Institution *output.Institution
	Names       []output.NameHistory
	CTrab       []output.CTrabCurrent // Crédito do Trabalhador, one per enabled CNPJ
	Events      []output.Event
}

// Status reads the /bko/cadastro page data.
type Status interface {
	Snapshot(ctx context.Context, runs int) (Snapshot, error)
	// Lookup accepts a CNPJ raiz or a full CNPJ, with or without punctuation.
	Lookup(ctx context.Context, query string) (LookupResult, error)
}
