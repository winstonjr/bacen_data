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
}
