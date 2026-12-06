package domain

import (
	"encoding/json"
	"sort"
)

// Run kinds and statuses of cad_runs.
const (
	RunKindCheck = "check"
	RunKindBatch = "batch"

	RunRunning = "running"
	RunOK      = "ok"
	RunPartial = "partial"
	RunError   = "error"
)

// Warnings recorded in run summaries.
const (
	WarnInterrupted           = "interrupted"
	WarnCNPJInvalidPrefix     = "cnpj_invalid:"      // + source/period
	WarnZipExtraEntriesPrefix = "zip_extra_entries:" // + source/period
)

// MaxSummaryErrors caps the per-item error list of one summary.
const MaxSummaryErrors = 100

// ItemError is one failed item in a run summary.
type ItemError struct {
	Source string `json:"source"`
	Period string `json:"period"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// RunSummary is the structured record of one cad_runs row.
type RunSummary struct {
	Counts          map[string]int `json:"counts"`
	Errors          []ItemError    `json:"errors"`
	ErrorsTruncated int            `json:"errors_truncated,omitempty"`
	Warnings        []string       `json:"warnings"`
	ItemsChanged    int            `json:"items_changed,omitempty"`
	RowsInserted    int            `json:"rows_inserted,omitempty"`
}

// Count records the outcome of one item; parse_error and error also go to Errors.
func (s *RunSummary) Count(source, period, status, errMsg string) {
	if s.Counts == nil {
		s.Counts = map[string]int{}
	}
	s.Counts[status]++
	if !isFailure(status) {
		return
	}
	if len(s.Errors) >= MaxSummaryErrors {
		s.ErrorsTruncated++
		return
	}
	s.Errors = append(s.Errors, ItemError{Source: source, Period: period, Status: status, Error: errMsg})
}

// Fail records an error that is not tied to one item (e.g. a folder listing).
func (s *RunSummary) Fail(source, errMsg string) { s.Count(source, "", StatusError, errMsg) }

func isFailure(status string) bool { return status == StatusError || status == StatusParseError }

// Warn records a warning once.
func (s *RunSummary) Warn(w string) {
	for _, x := range s.Warnings {
		if x == w {
			return
		}
	}
	s.Warnings = append(s.Warnings, w)
}

// Seen is the number of items counted.
func (s RunSummary) Seen() int {
	n := 0
	for _, c := range s.Counts {
		n += c
	}
	return n
}

// Failed is the number of items that ended parse_error or error.
func (s RunSummary) Failed() int { return s.Counts[StatusError] + s.Counts[StatusParseError] }

// RunStatus derives ok or partial from the counts: any failed item makes the
// run partial (K15, K23). A run with nothing counted is ok (nothing was due).
// error is reserved for runs aborted by a persistence failure, which the
// service sets itself.
func (s RunSummary) RunStatus() string {
	if s.Failed() > 0 {
		return RunPartial
	}
	return RunOK
}

// JSON serialises the summary with empty lists as [] and sorted warnings.
func (s RunSummary) JSON() string {
	out := s
	if out.Counts == nil {
		out.Counts = map[string]int{}
	}
	out.Errors = append(make([]ItemError, 0, len(s.Errors)), s.Errors...)
	out.Warnings = append(make([]string, 0, len(s.Warnings)), s.Warnings...)
	sort.Strings(out.Warnings)
	b, _ := json.Marshal(out)
	return string(b)
}
