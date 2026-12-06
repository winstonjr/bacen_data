// Package view holds the templ views of the /bko/fulltext status page.
package view

// SourceRow is one source in the progress table.
type SourceRow struct {
	Slug     string
	Name     string
	Total    int
	Done     int // done + pdf_only
	PDFOnly  int
	Pending  int
	Changed  int
	NotFound int
	Errors   int // error + id_mismatch
	Percent  string
	Bar      int // 0–100, for the progress bar width
}

// Totals is the header line of the page.
type Totals struct {
	Total   int
	Done    int
	Pending int
	ETA     string
	Enabled bool
}

// RunRow is one line of the latest-runs table.
type RunRow struct {
	Kind     string
	Status   string
	Started  string
	Duration string
	Seen     int
	Inserted int
	Versions int
	Files    int
	Note     string
}

// StatusBadge maps a run status to template colours.
func StatusBadge(status string) string {
	switch status {
	case "ok":
		return "bg-green-500"
	case "partial":
		return "bg-yellow-500"
	case "error":
		return "bg-red-500"
	default:
		return "bg-blue-500"
	}
}
