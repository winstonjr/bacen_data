package domain

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func keys(s string) []string { return strings.Split(s, ",") }

// walkPages feeds listing in pages of size until done.
func walkPages(prev, listing []string, headSize, pageSize, maxPages int) WalkResult {
	w := NewWalk(prev, headSize, maxPages)
	for i := 0; ; i += pageSize {
		end := min(i+pageSize, len(listing))
		last := end >= len(listing)
		if w.Feed(listing[i:end], last) || last {
			break
		}
	}
	return w.Result()
}

func TestWalk_S22a_StopNeedsHighestRankedUnseenKeys(t *testing.T) {
	r := walkPages(keys("A,B,C,D,E"), keys("X,A,Y,B,C,D,E"), 5, 50, 20)
	assert.Equal(t, keys("X,A,Y"), r.Changed)
	assert.Equal(t, StopMatched, r.Stop)
	assert.Equal(t, keys("X,A,Y,B,C"), r.NewHead)
}

func TestWalk_NoChanges(t *testing.T) { // S22
	r := walkPages(keys("A,B,C,D,E"), keys("A,B,C,D,E,F,G"), 5, 50, 20)
	assert.Empty(t, r.Changed)
	assert.Equal(t, StopMatched, r.Stop)
}

func TestWalk_S21_AmendedOldDocumentMovesToTop(t *testing.T) {
	// Res. BCB 229 (51805) amended: it jumps above the previous head.
	r := walkPages(keys("53066,53065,53034,53056"), keys("51805,53066,53065,53034,53056"), 4, 50, 20)
	assert.Equal(t, keys("51805"), r.Changed)
}

func TestWalk_ModifiedHeadKeysKeepingTheirOrderAreStillFound(t *testing.T) {
	// B, C, D modified (D first, then C, then B): they keep their previous
	// relative order on top, but A (unmodified, ranked higher) is below them.
	r := walkPages(keys("A,B,C,D,E,F"), keys("B,C,D,A,E,F,G"), 6, 50, 20)
	assert.Equal(t, keys("B,C,D"), r.Changed)
	assert.Equal(t, StopMatched, r.Stop)
}

func TestWalk_PreviousHeadKeyModifiedAgain(t *testing.T) {
	// A was on top and was modified again: a single matching key is not a boundary.
	r := walkPages(keys("A,B,C,D"), keys("X,A,B,C,D"), 4, 50, 20)
	assert.Equal(t, keys("X"), r.Changed)
	r = walkPages(keys("A,B,C,D"), keys("C,X,A,B,D"), 4, 50, 20)
	assert.Equal(t, keys("C,X"), r.Changed)
}

func TestWalk_S22b_FirstCheckOnlyRecordsHead(t *testing.T) {
	r := walkPages(nil, keys("A,B,C,D,E,F"), 4, 3, 20)
	assert.Empty(t, r.Changed)
	assert.Equal(t, StopFirstCheck, r.Stop)
	assert.Equal(t, keys("A,B,C"), r.NewHead, "head comes from the first page only")
	assert.Equal(t, 1, r.Pages)
}

func TestWalk_S22d_PageLimitMarksEverythingListed(t *testing.T) {
	var listing []string
	for i := 0; i < 100; i++ {
		listing = append(listing, fmt.Sprintf("N%d", i))
	}
	r := walkPages(keys("A,B,C"), listing, 3, 10, 2)
	assert.Equal(t, StopPageLimit, r.Stop)
	assert.Equal(t, listing[:20], r.Changed)
	assert.Equal(t, 2, r.Pages)
}

func TestWalk_BoundaryAcrossPageEdge(t *testing.T) {
	// The run B,C,D straddles the first page boundary.
	r := walkPages(keys("B,C,D,E"), keys("X,Y,B,C,D,E"), 4, 3, 20)
	assert.Equal(t, keys("X,Y"), r.Changed)
	assert.Equal(t, StopMatched, r.Stop)
	assert.Equal(t, 2, r.Pages)
}

func TestWalk_ShortPreviousHead(t *testing.T) {
	r := walkPages(keys("A"), keys("X,A,B"), 1, 50, 20)
	assert.Equal(t, keys("X"), r.Changed)
	assert.Equal(t, StopMatched, r.Stop)
}

func TestWalk_ListingEndsInsideTheRun(t *testing.T) {
	r := walkPages(keys("A,B,C,D"), keys("X,A,B"), 4, 50, 20)
	assert.Equal(t, keys("X"), r.Changed)
	assert.Equal(t, StopMatched, r.Stop)
}

func TestWalk_ExhaustedWithoutBoundary(t *testing.T) {
	r := walkPages(keys("A,B,C"), keys("X,Y"), 3, 50, 20)
	assert.Equal(t, keys("X,Y"), r.Changed)
	assert.Equal(t, StopExhausted, r.Stop)
}

func TestWalk_DuplicateKeysAcrossPagesAreIgnored(t *testing.T) {
	w := NewWalk(keys("A,B,C,D"), 4, 20)
	require.False(t, w.Feed(keys("X,Y"), false))
	require.True(t, w.Feed(keys("Y,A,B,C"), false))
	assert.Equal(t, keys("X,Y"), w.Result().Changed)
}

func TestWalk_FeedAfterDoneIsIgnored(t *testing.T) {
	w := NewWalk(keys("A,B,C"), 3, 20)
	require.True(t, w.Feed(keys("A,B,C"), false))
	assert.True(t, w.Feed(keys("Z"), false))
	assert.Empty(t, w.Result().Changed)
	assert.Equal(t, 1, w.Result().Pages)
}

// TestWalk_Property simulates BCB: a global order (previous listing), some
// documents modified in random order and moved to the top.
// Properties:
//  1. Changed never contains an unmodified document.
//  2. Every modified document is found, except a tail of the modified block
//     that is indistinguishable from "no change": exactly the next
//     highest-ranked previous-head keys, in their previous order.
func TestWalk_Property(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	for iter := 0; iter < 5000; iter++ {
		universe := 60 + rng.Intn(60)
		order := make([]string, universe)
		for i := range order {
			order[i] = fmt.Sprintf("K%03d", i)
		}
		headSize := 5 + rng.Intn(30)
		prev := order[:headSize]

		// Modify k documents; up to headSize-1 of them may come from the head.
		k := rng.Intn(headSize)
		modified := map[string]bool{}
		var mods []string
		for len(mods) < k {
			c := order[rng.Intn(universe)]
			if !modified[c] {
				modified[c] = true
				mods = append(mods, c)
			}
		}
		listing := append([]string(nil), mods...) // newest modification first
		for _, x := range order {
			if !modified[x] {
				listing = append(listing, x)
			}
		}

		pageSize := 3 + rng.Intn(10)
		r := walkPages(prev, listing, headSize, pageSize, 1000)
		require.Equal(t, StopMatched, r.Stop, "iter %d", iter)

		for _, c := range r.Changed {
			require.True(t, modified[c], "iter %d: %s reported but not modified", iter, c)
		}
		require.LessOrEqual(t, len(r.Changed), len(mods), "iter %d", iter)
		for i, c := range r.Changed {
			require.Equal(t, mods[i], c, "iter %d: changed must be a prefix of the modified block", iter)
		}

		// Missed tail must equal the next unseen previous-head keys in order.
		missed := mods[len(r.Changed):]
		if len(missed) > 0 {
			above := map[string]bool{}
			for _, c := range r.Changed {
				above[c] = true
			}
			var unseen []string
			for _, p := range prev {
				if !above[p] {
					unseen = append(unseen, p)
				}
			}
			require.LessOrEqual(t, len(missed), len(unseen), "iter %d", iter)
			require.Equal(t, unseen[:len(missed)], missed, "iter %d: missed changes must be indistinguishable", iter)
		}
	}
}
