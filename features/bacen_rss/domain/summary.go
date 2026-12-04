package domain

import "encoding/json"

// SummaryItem is one line of a run summary.
type SummaryItem struct {
	Key   ItemKey `json:"item_key"`
	Title string  `json:"title"`
}

// RunSummary is the structured "what did this run add" record (D6).
type RunSummary struct {
	New         []SummaryItem `json:"new"`
	NewVersions []SummaryItem `json:"new_versions"`
	Warnings    []string      `json:"warnings"`
}

// AddNew records a newly inserted item.
func (s *RunSummary) AddNew(k ItemKey, title string) {
	s.New = append(s.New, SummaryItem{Key: k, Title: title})
}

// AddVersion records a new (or restored) version of a known item.
func (s *RunSummary) AddVersion(k ItemKey, title string) {
	s.NewVersions = append(s.NewVersions, SummaryItem{Key: k, Title: title})
}

// Warn records a warning such as "possible_gap".
func (s *RunSummary) Warn(w string) { s.Warnings = append(s.Warnings, w) }

// JSON encodes the summary with empty lists rather than nulls.
func (s RunSummary) JSON() string {
	if s.New == nil {
		s.New = []SummaryItem{}
	}
	if s.NewVersions == nil {
		s.NewVersions = []SummaryItem{}
	}
	if s.Warnings == nil {
		s.Warnings = []string{}
	}
	b, _ := json.Marshal(s)
	return string(b)
}
