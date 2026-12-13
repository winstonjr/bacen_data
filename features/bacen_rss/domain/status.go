package domain

import "time"

// FeedStatus is the read model behind the status page (S32).
type FeedStatus struct {
	Feed          Feed
	State         FeedState
	CurrentRows   int
	LatestRunAt   time.Time
	LatestRunKind RunKind
	LatestStatus  RunStatus
	LatestSummary string // JSON
	// LastNewAt is when the latest run that inserted items or versions ended
	// (the /bko dashboard's "Último dado novo").
	LastNewAt time.Time
	// PollEvery is the feed's effective poll interval, filled by the service.
	PollEvery time.Duration
}
