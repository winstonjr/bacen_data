package domain

// MatchRun is how many previously seen keys must follow each other, in their
// previous order, to mark the end of the changed block (spec §4.5).
const MatchRun = 3

// WalkStop says why a change-feed walk ended.
type WalkStop string

const (
	StopMatched    WalkStop = "matched"     // found the unchanged block
	StopFirstCheck WalkStop = "first_check" // no previous head: only record it
	StopPageLimit  WalkStop = "page_limit"  // change_max_pages reached
	StopExhausted  WalkStop = "exhausted"   // the listing ended
)

// WalkResult is the outcome of one change check.
type WalkResult struct {
	Changed []string // keys modified since the previous check, in listing order
	NewHead []string // first headSize keys of this listing
	Stop    WalkStop
	Pages   int
}

// Walk reads the search API's modification-ordered listing (newest
// modification first) page by page and finds the documents modified since the
// previous check. The listing carries no timestamps, so the previous check's
// head is the reference.
//
// Model: since the previous check, modified documents moved to the top; the
// others kept their relative order. So the listing is
//
//	[modified documents…] [unmodified previous-head keys, in previous order] [older…]
//
// The boundary is the first position i where the next keys equal, in order,
// the highest-ranked previous-head keys not yet seen above i (the "expected"
// keys). Requiring the *highest-ranked unseen* keys, not just any previous
// keys in order, avoids stopping inside the modified block when a few
// modified documents happen to keep their previous relative order.
//
// The only changes it cannot see are those that leave the listing identical
// to an unmodified one (documents modified in exactly their previous order and
// still in front of every unmodified one); no ordering-based check can.
type Walk struct {
	prev     []string
	inPrev   map[string]bool
	above    map[string]bool // previous-head keys already seen above the cursor
	next     int             // index in prev of the first key not yet above
	headSize int
	maxPages int

	pages   int
	seen    map[string]bool
	queue   []string // keys not decided yet (look-ahead)
	changed []string
	head    []string
	done    bool
	stop    WalkStop
}

// NewWalk starts a walk. prevHead is the head stored by the previous check
// (empty on the first check), headSize the number of keys to keep as the new
// head, maxPages the page limit.
func NewWalk(prevHead []string, headSize, maxPages int) *Walk {
	w := &Walk{
		prev:     append([]string(nil), prevHead...),
		inPrev:   make(map[string]bool, len(prevHead)),
		above:    map[string]bool{},
		headSize: headSize,
		maxPages: maxPages,
		seen:     map[string]bool{},
	}
	for _, k := range prevHead {
		w.inPrev[k] = true
	}
	return w
}

// Feed adds the next page of keys. last says the listing has no more pages.
// It returns true when the walk is complete; further pages are ignored.
func (w *Walk) Feed(keys []string, last bool) bool {
	if w.done {
		return true
	}
	w.pages++
	for _, k := range keys {
		if k == "" || w.seen[k] { // pages can shift while BCB modifies documents
			continue
		}
		w.seen[k] = true
		if len(w.head) < w.headSize {
			w.head = append(w.head, k)
		}
		w.queue = append(w.queue, k)
	}

	if len(w.prev) == 0 { // S22b: first check only records the head
		w.finish(StopFirstCheck, false)
		return true
	}

	w.decide(last)
	switch {
	case w.done:
	case last:
		w.finish(StopExhausted, true)
	case w.maxPages > 0 && w.pages >= w.maxPages: // S22d
		w.finish(StopPageLimit, true)
	}
	return w.done
}

// decide consumes the queue until the boundary is found or more look-ahead
// is needed.
func (w *Walk) decide(final bool) {
	for len(w.queue) > 0 {
		expected := w.expected(MatchRun)
		if len(expected) == 0 || w.queue[0] != expected[0] {
			w.markChanged()
			continue
		}
		// Candidate boundary: need len(expected) keys of look-ahead.
		need := len(expected)
		if len(w.queue) < need {
			if !final {
				return
			}
			need = len(w.queue)
		}
		match := true
		for i := 0; i < need; i++ {
			if w.queue[i] != expected[i] {
				match = false
				break
			}
		}
		if match {
			w.finish(StopMatched, false)
			return
		}
		w.markChanged()
	}
}

// expected returns up to n of the highest-ranked previous-head keys that have
// not been seen above the cursor.
func (w *Walk) expected(n int) []string {
	for w.next < len(w.prev) && w.above[w.prev[w.next]] {
		w.next++
	}
	var out []string
	for i := w.next; i < len(w.prev) && len(out) < n; i++ {
		if !w.above[w.prev[i]] {
			out = append(out, w.prev[i])
		}
	}
	return out
}

// markChanged moves the first queued key to the changed list.
func (w *Walk) markChanged() {
	k := w.queue[0]
	w.queue = w.queue[1:]
	w.changed = append(w.changed, k)
	if w.inPrev[k] {
		w.above[k] = true
	}
}

// finish ends the walk; flush marks every undecided key as changed.
func (w *Walk) finish(stop WalkStop, flush bool) {
	if flush {
		for len(w.queue) > 0 {
			w.markChanged()
		}
	}
	w.queue = nil
	w.done, w.stop = true, stop
}

// Done reports whether the walk is complete.
func (w *Walk) Done() bool { return w.done }

// Result returns the outcome. Only meaningful once Done.
func (w *Walk) Result() WalkResult {
	return WalkResult{
		Changed: append([]string(nil), w.changed...),
		NewHead: append([]string(nil), w.head...),
		Stop:    w.stop,
		Pages:   w.pages,
	}
}
