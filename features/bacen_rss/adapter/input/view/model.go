// Package view holds the templ views of the bacen_rss status page.
package view

// FeedRow is one line of the status table.
type FeedRow struct {
	Slug        string
	Name        string
	Category    string
	Active      bool
	Rows        int
	Backfill    string // pending | in_progress | done | unavailable | failed
	Strategy    string
	LastSuccess string // formatted, "" = never
	LastError   string
	LatestRun   string // "poll ok 14:02" etc.
}

// Totals summarises the table header.
type Totals struct {
	Feeds, Active, Rows, Done, Running, Failed, Unavailable int
}

// SummaryItem is an item listed in a run summary.
type SummaryItem struct{ Key, Title string }

// RunSummary is the expandable panel for a feed's latest run.
type RunSummary struct {
	Slug        string
	Name        string
	RunAt       string
	Kind        string
	Status      string
	New         []SummaryItem
	NewVersions []SummaryItem
	Warnings    []string
	Empty       bool // no finished run yet
}

// BadgeClass maps a backfill status to template colours.
func BadgeClass(status string) string {
	switch status {
	case "done":
		return "bg-green-500"
	case "in_progress":
		return "bg-blue-500"
	case "failed":
		return "bg-red-500"
	case "unavailable":
		return "bg-gray-500"
	default:
		return "bg-yellow-500"
	}
}
