package domain

import "time"

// Month statuses (dou_months.status).
const (
	MonthPending = "pending" // not searched yet
	MonthPartial = "partial" // searched; some candidate pages not stored yet
	MonthDone    = "done"    // every candidate page stored
)

// Candidate statuses (dou_candidates.status).
const (
	CandPending = "pending"
	CandDone    = "done"
	CandError   = "error" // fetch failed; retried after backoff
)

// MonthState is one dou_months row.
type MonthState struct {
	Month         string // yyyy-mm
	Status        string
	Candidates    int
	Fetched       int
	Attempts      int // failed searches
	NextAttemptAt time.Time
	SearchedAt    time.Time
}

// Candidate is a page found by a search that must be fetched.
type Candidate struct {
	Month         string
	Data          time.Time // publication date (BRT)
	Jornal        string    // portal journal code, e.g. "530"
	Pagina        int
	Status        string
	Attempts      int
	NextAttemptAt time.Time
}

// Key identifies a page of one edition.
func (c Candidate) Key() PageKey {
	return PageKey{Data: c.Data.Format("2006-01-02"), Jornal: c.Jornal, Pagina: c.Pagina}
}

// PageKey identifies a DOU page: date (yyyy-mm-dd), journal code, page number.
type PageKey struct {
	Data   string
	Jornal string
	Pagina int
}

// Due reports whether a failed item may be retried now.
func Due(next, now time.Time) bool { return next.IsZero() || !now.Before(next) }

// MonthsToSearch returns the months not searched yet (or whose failed search
// is due again), oldest first (D10).
func MonthsToSearch(months []string, states map[string]MonthState, now time.Time) []string {
	var out []string
	for _, m := range months {
		st, ok := states[m]
		if !ok || (st.Status == MonthPending && Due(st.NextAttemptAt, now)) {
			out = append(out, m)
		}
	}
	return out
}

// BackfillDone reports whether every month has been searched and fully
// fetched; the daily check starts then (D11).
func BackfillDone(months []string, states map[string]MonthState) bool {
	for _, m := range months {
		if states[m].Status != MonthDone {
			return false
		}
	}
	return true
}

// NextAttempt is when a failed item may be retried: 2^(attempts-1) hours,
// capped at maxHours. attempts counts this failure.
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
