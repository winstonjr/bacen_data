package domain

import "time"

// BackfillStatus is the lifecycle of a feed's one-time history load.
type BackfillStatus string

const (
	BackfillPending     BackfillStatus = "pending"
	BackfillInProgress  BackfillStatus = "in_progress"
	BackfillDone        BackfillStatus = "done"
	BackfillUnavailable BackfillStatus = "unavailable"
	BackfillFailed      BackfillStatus = "failed"
)

// NeedsBackfill reports whether the scheduler should (re)start a backfill.
// Failed backfills resume from their cursor on the next start (S11).
func (s BackfillStatus) NeedsBackfill() bool {
	return s == BackfillPending || s == BackfillInProgress || s == BackfillFailed
}

// Finished reports whether the history load is over (successfully or not applicable).
func (s BackfillStatus) Finished() bool {
	return s == BackfillDone || s == BackfillUnavailable
}

// WindowWalk is the stop rule for date-window history sources (PTAX, SML):
// walk backwards one window at a time and stop after MaxEmptyAfterData
// consecutive empty windows once data has been seen. If no data is ever
// seen, stop after MaxEmptyBeforeData windows so a dead series terminates.
type WindowWalk struct {
	SeenData    bool `json:"seen_data"`
	EmptyStreak int  `json:"empty_streak"`
}

const (
	MaxEmptyAfterData  = 2
	MaxEmptyBeforeData = 5
)

// Observe records a window's row count and reports whether the walk is done.
func (w *WindowWalk) Observe(rows int) (done bool) {
	if rows > 0 {
		w.SeenData = true
		w.EmptyStreak = 0
		return false
	}
	w.EmptyStreak++
	if w.SeenData {
		return w.EmptyStreak >= MaxEmptyAfterData
	}
	return w.EmptyStreak >= MaxEmptyBeforeData
}

// FeedState is the per-feed bookkeeping row (`feed_state`).
type FeedState struct {
	Slug          string
	Status        BackfillStatus
	Cursor        string // strategy-specific JSON; "" = start from the newest
	StartedAt     time.Time
	FinishedAt    time.Time
	LastPolledAt  time.Time
	LastSuccessAt time.Time
	LastError     string
}
