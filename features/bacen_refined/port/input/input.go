// Package input declares the bacen_refined use cases.
package input

import (
	"context"
	"time"

	"bacen/features/bacen_refined/port/output"
)

// RunResult summarises a classification run.
type RunResult struct {
	NotReady   bool
	Rebuilt    bool // the rules version changed
	Classified int
	Deleted    int
	Docs       int
	Labels     int
	Queued     int
	Took       time.Duration
}

// Classifier keeps ref_* current (§4.5).
type Classifier interface {
	Run(ctx context.Context) (RunResult, error)
}

// Snapshot is the status page.
type Snapshot struct {
	State     output.State
	Found     bool
	Labels    []LabelRow
	Temas     map[string]int
	Queue     []output.ReasonCount
	QueueSize int
}

// LabelRow is a count row with the evento label.
type LabelRow struct {
	output.LabelCount
	Label string
}

// Status serves /bko/refined (§4.7).
type Status interface {
	Snapshot(ctx context.Context) (Snapshot, error)
	Samples(ctx context.Context, evento string) ([]output.DocLabel, error)
	Lookup(ctx context.Context, q string) (output.DocDetail, bool, error)
}
