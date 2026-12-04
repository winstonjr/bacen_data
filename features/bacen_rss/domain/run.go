package domain

import "time"

// RunKind is the type of work a sync run performed.
type RunKind string

const (
	RunPoll      RunKind = "poll"
	RunBackfill  RunKind = "backfill"
	RunReconcile RunKind = "reconcile"
	RunDiscovery RunKind = "discovery"
	RunRegistry  RunKind = "registry"
)

// RunStatus is the outcome of a sync run.
type RunStatus string

const (
	RunRunning RunStatus = "running"
	RunOK      RunStatus = "ok"
	RunPartial RunStatus = "partial"
	RunError   RunStatus = "error"
)

// RunResult is what a finished run records in `sync_runs`.
type RunResult struct {
	ID               string
	Status           RunStatus
	HTTPStatus       int
	ItemsSeen        int
	ItemsInserted    int
	VersionsInserted int
	Summary          RunSummary
	Warning          string
	Error            string
	RawErrorBody     []byte
	FinishedAt       time.Time
}
