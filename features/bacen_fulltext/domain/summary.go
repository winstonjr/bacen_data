package domain

import (
	"encoding/json"
	"sort"
)

// Run kinds of ft_runs.
const (
	RunKindBatch       = "batch"
	RunKindChangeCheck = "change_check"
	RunKindRefresh     = "refresh"
)

// Run statuses of ft_runs.
const (
	RunRunning = "running"
	RunOK      = "ok"
	RunPartial = "partial"
	RunError   = "error"
)

// Warnings recorded in run summaries.
const (
	WarnUnknownTypePrefix    = "unknown_type:"
	WarnChangeCheckPageLimit = "change_check_page_limit"
	WarnInterrupted          = "interrupted"
)

// MaxSummaryErrors caps the per-document error list of one summary.
const MaxSummaryErrors = 100

// DocError is one failed document in a run summary.
type DocError struct {
	FeedSlug string `json:"feed"`
	ItemKey  string `json:"item_key"`
	Status   Status `json:"status"`
	Error    string `json:"error,omitempty"`
}

// RunSummary is the structured record of one ft_runs row (S27).
type RunSummary struct {
	Counts          map[Status]int `json:"counts"`
	Errors          []DocError     `json:"errors"`
	ErrorsTruncated int            `json:"errors_truncated,omitempty"`
	Warnings        []string       `json:"warnings"`
	Changed         int            `json:"changed,omitempty"`
	IgnoredKeys     []string       `json:"ignored_keys,omitempty"`
}

// Count records the outcome of one document; failures also go to Errors.
func (s *RunSummary) Count(ref DocRef, st Status, errMsg string) {
	if s.Counts == nil {
		s.Counts = map[Status]int{}
	}
	s.Counts[st]++
	if st == StatusDone || st == StatusPDFOnly {
		return
	}
	if len(s.Errors) >= MaxSummaryErrors {
		s.ErrorsTruncated++
		return
	}
	s.Errors = append(s.Errors, DocError{FeedSlug: ref.FeedSlug, ItemKey: ref.ItemKey, Status: st, Error: errMsg})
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

// Seen is the number of documents counted.
func (s RunSummary) Seen() int {
	n := 0
	for _, c := range s.Counts {
		n += c
	}
	return n
}

// Failed is the number of documents that did not end done or pdf_only.
func (s RunSummary) Failed() int {
	return s.Seen() - s.Counts[StatusDone] - s.Counts[StatusPDFOnly]
}

// RunStatus derives ok / partial / error from the counts.
func (s RunSummary) RunStatus() string {
	switch f := s.Failed(); {
	case f == 0:
		return RunOK
	case f < s.Seen():
		return RunPartial
	default:
		return RunError
	}
}

// JSON serialises the summary with empty lists as [] and sorted warnings.
func (s RunSummary) JSON() string {
	if s.Counts == nil {
		s.Counts = map[Status]int{}
	}
	if s.Errors == nil {
		s.Errors = []DocError{}
	}
	w := make([]string, len(s.Warnings)) // copy: never sort the caller's slice
	copy(w, s.Warnings)
	sort.Strings(w)
	s.Warnings = w
	b, _ := json.Marshal(s)
	return string(b)
}
