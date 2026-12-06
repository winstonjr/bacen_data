package domain

import (
	"sort"
	"time"
)

// Item statuses of cad_state.
const (
	StatusDone       = "done"
	StatusEmpty      = "empty"       // IF.data quarter not published yet
	StatusParseError = "parse_error" // file stored, spreadsheet not parsed
	StatusError      = "error"       // fetch failed, retried with backoff
)

// Reason says why an item is due.
type Reason string

// Reasons.
const (
	ReasonNew      Reason = "new"      // never stored
	ReasonChanged  Reason = "changed"  // Unicad file republished (date or size)
	ReasonReparse  Reason = "reparse"  // parse_error under an older parser version: no download
	ReasonRetry    Reason = "retry"    // error after backoff, or an empty quarter
	ReasonRecheck  Reason = "recheck"  // one of the latest done IF.data quarters
	ReasonSnapshot Reason = "snapshot" // snapshot sources, once per check
)

// State is one cad_state row.
type State struct {
	Source, Period string
	Status         string
	PublishedAt    time.Time
	Size           int64
	ContentHash    string
	ParserVersion  int
	Attempts       int
	NextAttemptAt  time.Time
}

// ListItem is one file of a Unicad folder listing (C5).
type ListItem struct {
	URL, Name   string
	Size        int64
	PublishedAt time.Time
	Period      string // from DataDocumento
}

// Item is one unit of work of a batch.
type Item struct {
	Source, Period string
	Reason         Reason
	File           *ListItem // Unicad only
}

// backoffElapsed reports whether an error state may be retried now.
func backoffElapsed(st State, now time.Time) bool {
	return st.NextAttemptAt.IsZero() || !now.Before(st.NextAttemptAt)
}

// UnicadDue decides whether a listed file is due (K03, K04, K06, K16, K24).
// An item in error waits for its backoff whatever the listing says (a file
// that never downloaded has no stored date, so it would otherwise look
// changed on every check); a parse_error is re-parsed from the stored ZIP only
// when the parser version increased.
func UnicadDue(source string, it ListItem, st *State, parserVersion int, now time.Time) (Item, bool) {
	item := Item{Source: source, Period: it.Period, File: &it}
	switch {
	case st == nil:
		item.Reason = ReasonNew
	case st.Status == StatusError:
		if !backoffElapsed(*st, now) {
			return Item{}, false
		}
		item.Reason = ReasonRetry
	case !st.PublishedAt.Equal(it.PublishedAt) || st.Size != it.Size:
		item.Reason = ReasonChanged
	case st.Status == StatusParseError && st.ParserVersion < parserVersion:
		item.Reason = ReasonReparse
	default:
		return Item{}, false
	}
	return item, true
}

// IFDataDue lists the due IF.data quarters (K17, K18, K19, K24): quarters
// never stored, empty quarters (every check), errors after backoff, and the
// latest `recheck` done quarters.
func IFDataDue(quarters []string, states map[string]State, recheck int, now time.Time) []Item {
	var items []Item
	var done []string
	for _, q := range quarters {
		st, ok := states[q]
		switch {
		case !ok:
			items = append(items, Item{Source: SourceIFData, Period: q, Reason: ReasonNew})
		case st.Status == StatusEmpty:
			items = append(items, Item{Source: SourceIFData, Period: q, Reason: ReasonRetry})
		case st.Status == StatusError:
			if backoffElapsed(st, now) {
				items = append(items, Item{Source: SourceIFData, Period: q, Reason: ReasonRetry})
			}
		case st.Status == StatusDone:
			done = append(done, q)
		}
	}
	sort.Strings(done)
	if recheck > len(done) {
		recheck = len(done)
	}
	for _, q := range done[len(done)-recheck:] {
		items = append(items, Item{Source: SourceIFData, Period: q, Reason: ReasonRecheck})
	}
	return items
}

// SortItems orders a batch: snapshots first, then newest period first, then
// source name for a stable order.
func SortItems(items []Item) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if sa, sb := a.Reason == ReasonSnapshot, b.Reason == ReasonSnapshot; sa != sb {
			return sa
		}
		if a.Period != b.Period {
			return a.Period > b.Period
		}
		return a.Source < b.Source
	})
}

// NextAttempt is when a failed item may be retried: 2^(attempts-1) hours,
// capped at maxHours (K24). attempts counts this failure.
func NextAttempt(attempts int, now time.Time, maxHours int) time.Time {
	h := maxHours
	if attempts < 1 {
		attempts = 1
	}
	if attempts-1 < 31 && 1<<(attempts-1) < maxHours {
		h = 1 << (attempts - 1)
	}
	return now.Add(time.Duration(h) * time.Hour)
}
