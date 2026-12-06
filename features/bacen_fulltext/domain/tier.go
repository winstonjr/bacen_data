package domain

import "time"

// Tier returns the queue tier of a pending document (spec §4.1):
// 0 already-stored documents that changed, 1 priority departments,
// 2 sources with a fixed tier (normativos), 3 everything else.
// The store orders the queue by (tier, published_at desc).
func Tier(src Source, ref DocRef, priority map[string]bool) int {
	if ref.Changed {
		return TierChanged
	}
	if t, err := src.fixedTier(); err == nil && t >= 0 {
		return t
	}
	if priority[ref.Dept] {
		return TierPriority
	}
	return TierRest
}

// NextAttempt is when a failed document may be tried again:
// now + min(2^attempts hours, retryMaxHours) (spec §4.5, S23).
// attempts is the number of failures so far, including this one.
func NextAttempt(attempts int, now time.Time, retryMaxHours int) time.Time {
	if retryMaxHours < 1 {
		retryMaxHours = 1
	}
	hours := retryMaxHours
	if attempts < 1 {
		attempts = 1
	}
	if attempts < 31 { // avoid overflow; 2^30 h is far beyond any cap
		if h := 1 << (attempts - 1); h < hours {
			hours = h
		}
	}
	return now.Add(time.Duration(hours) * time.Hour)
}
