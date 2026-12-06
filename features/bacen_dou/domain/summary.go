package domain

import (
	"encoding/json"
	"sort"
)

// Run kinds and statuses of dou_runs.
const (
	RunKindBackfill = "backfill"
	RunKindDaily    = "daily"
	RunKindReparse  = "reparse"

	RunRunning = "running"
	RunOK      = "ok"
	RunPartial = "partial"
	RunError   = "error"
)

// Warnings recorded in run summaries.
const (
	WarnInterrupted = "interrupted"
	WarnBlocked     = "blocked" // the portal's firewall answered; the tick stopped (D12)
)

// MaxSummaryErrors caps the error list of one summary.
const MaxSummaryErrors = 100

// ItemError is one failed search or page in a run summary.
type ItemError struct {
	Item  string `json:"item"`
	Error string `json:"error"`
}

// RunSummary is the structured record of one dou_runs row.
type RunSummary struct {
	Searches        int            `json:"searches"`
	PagesFetched    int            `json:"pages_fetched"`
	PagesRelevant   int            `json:"pages_relevant"`
	Decisions       int            `json:"decisions"`
	ParseErrors     int            `json:"parse_errors"`
	ByTipo          map[string]int `json:"by_tipo,omitempty"`
	Errors          []ItemError    `json:"errors"`
	ErrorsTruncated int            `json:"errors_truncated,omitempty"`
	Warnings        []string       `json:"warnings"`
}

// Fail records a failed item.
func (s *RunSummary) Fail(item, err string) {
	if len(s.Errors) >= MaxSummaryErrors {
		s.ErrorsTruncated++
		return
	}
	s.Errors = append(s.Errors, ItemError{Item: item, Error: err})
}

// Warn records a warning once.
func (s *RunSummary) Warn(w string) {
	for _, x := range s.Warnings {
		if x == w {
			return
		}
	}
	s.Warnings = append(s.Warnings, w)
}

// AddDecisions counts parsed decisions by type.
func (s *RunSummary) AddDecisions(ds []Decision) {
	if s.ByTipo == nil {
		s.ByTipo = map[string]int{}
	}
	for _, d := range ds {
		s.Decisions++
		if d.HasFlag(FlagParseError) {
			s.ParseErrors++
		}
		for _, a := range d.Assuntos {
			s.ByTipo[a.Tipo]++
		}
	}
}

// Status is ok, or partial when anything failed or the portal blocked us.
func (s RunSummary) Status() string {
	if len(s.Errors) > 0 || s.ErrorsTruncated > 0 {
		return RunPartial
	}
	for _, w := range s.Warnings {
		if w == WarnBlocked || w == WarnInterrupted {
			return RunPartial
		}
	}
	return RunOK
}

// JSON serialises the summary with empty lists as [].
func (s RunSummary) JSON() string {
	out := s
	out.Errors = append(make([]ItemError, 0, len(s.Errors)), s.Errors...)
	out.Warnings = append(make([]string, 0, len(s.Warnings)), s.Warnings...)
	sort.Strings(out.Warnings)
	b, _ := json.Marshal(out)
	return string(b)
}
