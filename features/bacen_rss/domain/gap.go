package domain

// GapInput is what the poller knows when deciding whether items may have
// been missed between two polls.
type GapInput struct {
	Kind        FeedKind
	Backfill    BackfillStatus
	StoredItems int // items in the feed table before this poll
	WindowSize  int // entries in the Atom window
	WindowKnown int // entries of the window already stored (by key)
}

// IsGap reports a possible gap (spec §4.4): a publication feed whose history
// is settled and non-empty, polled with a non-empty window of which no item
// is known. Snapshot feeds bring new observations every poll by design, and
// while a backfill is running the backfill itself covers the newest pages.
func IsGap(in GapInput) bool {
	return in.Kind == KindPublication &&
		in.Backfill.Finished() &&
		in.StoredItems > 0 &&
		in.WindowSize > 0 &&
		in.WindowKnown == 0
}
