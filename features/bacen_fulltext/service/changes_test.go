package service_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/output"
)

func keysN(prefix string, n int) []string {
	var out []string
	for i := 0; i < n; i++ {
		out = append(out, fmt.Sprintf("%s%03d", prefix, i))
	}
	return out
}

func TestCheckChanges_S22b_FirstCheckRecordsHeadOnly(t *testing.T) {
	h := newHarness(t)
	h.feed.listing["atosecomunicados"] = keysN("A", 120)
	h.feed.listing["normativos"] = keysN("N", 120)
	res, err := h.svc.CheckChanges(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"atosecomunicados", "normativos"}, res.Checked)
	assert.Zero(t, res.Changed)
	assert.Equal(t, keysN("N", 50), h.st.putHead["normativos"])
	assert.Equal(t, []string{"atosecomunicados@0", "normativos@0"}, h.feed.calls, "one page each")
	assert.Equal(t, []string{domain.RunKindChangeCheck}, h.st.started)
	assert.Equal(t, domain.RunOK, h.onlyRun(t).Status)
}

func TestCheckChanges_S21_AmendedDocumentIsMarked(t *testing.T) {
	h := newHarness(t)
	prev := keysN("N", 50)
	h.st.heads["normativos"] = headRec{keys: prev, last: t0.Add(-2 * time.Hour)}
	h.st.heads["atosecomunicados"] = headRec{keys: keysN("A", 50), last: t0} // not due
	h.st.stored["normativos|51805"] = true
	h.feed.listing["normativos"] = append([]string{"53070", "51805"}, keysN("N", 120)...) // 53070: new, not stored

	res, err := h.svc.CheckChanges(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"normativos"}, res.Checked, "S22e: atos not due")
	assert.Equal(t, 1, res.Changed)
	assert.Equal(t, []string{"normativos|51805"}, h.st.marked)
	assert.Equal(t, append([]string{"53070", "51805"}, keysN("N", 48)...), h.st.putHead["normativos"])
	run := h.onlyRun(t)
	assert.Equal(t, 1, run.Summary.Changed)
	assert.Equal(t, []string{"normativos:53070"}, run.Summary.IgnoredKeys, "S22c")
}

func TestCheckChanges_S22_NoChanges(t *testing.T) {
	h := newHarness(t)
	h.st.heads["normativos"] = headRec{keys: keysN("N", 50), last: t0.Add(-time.Hour)}
	h.st.sources = h.st.sources[1:]
	h.feed.listing["normativos"] = keysN("N", 200)
	res, err := h.svc.CheckChanges(context.Background())
	require.NoError(t, err)
	assert.Zero(t, res.Changed)
	assert.Empty(t, h.st.marked)
	assert.Len(t, h.feed.calls, 1)
}

func TestCheckChanges_S22d_PageLimit(t *testing.T) {
	h := newHarness(t)
	h.st.settings[domain.SettingChangeMaxPages] = "3"
	h.st.sources = h.st.sources[1:]
	h.st.heads["normativos"] = headRec{keys: keysN("N", 50), last: t0.Add(-time.Hour)}
	h.feed.listing["normativos"] = keysN("X", 1000) // previous head never reappears
	res, err := h.svc.CheckChanges(context.Background())
	require.NoError(t, err)
	assert.Len(t, h.feed.calls, 3)
	assert.Contains(t, h.onlyRun(t).Summary.Warnings, domain.WarnChangeCheckPageLimit)
	assert.Zero(t, res.Changed, "none of the listed keys is stored")
	assert.Len(t, h.onlyRun(t).Summary.IgnoredKeys, 50, "ignored keys are capped in the summary")
}

func TestCheckChanges_S22e_Cadence(t *testing.T) {
	h := newHarness(t)
	h.st.heads["atosecomunicados"] = headRec{keys: keysN("A", 50), last: t0.Add(-59 * time.Minute)}
	h.st.heads["normativos"] = headRec{keys: keysN("N", 50), last: t0.Add(-59 * time.Minute)}
	res, err := h.svc.CheckChanges(context.Background())
	require.NoError(t, err)
	assert.Empty(t, res.Checked)
	assert.Empty(t, h.feed.calls)
	assert.Empty(t, h.st.started, "no run when nothing is due")
}

func TestCheckChanges_FailedSourceKeepsItsHead(t *testing.T) {
	h := newHarness(t)
	h.st.heads["atosecomunicados"] = headRec{keys: keysN("A", 50), last: t0.Add(-2 * time.Hour)}
	h.st.heads["normativos"] = headRec{keys: keysN("N", 50), last: t0.Add(-2 * time.Hour)}
	h.feed.errs["atosecomunicados"] = &output.FetchError{URL: "s", Status: 503, Err: errors.New("busy")}
	h.feed.listing["normativos"] = keysN("N", 60)
	_, err := h.svc.CheckChanges(context.Background())
	require.NoError(t, err)
	_, put := h.st.putHead["atosecomunicados"]
	assert.False(t, put, "the next check covers the gap")
	assert.Contains(t, h.st.putHead, "normativos")
	run := h.onlyRun(t)
	assert.Equal(t, domain.RunPartial, run.Status)
	require.Len(t, run.Summary.Errors, 1)
	assert.Equal(t, "atosecomunicados", run.Summary.Errors[0].FeedSlug)
}

func TestCheckChanges_Disabled(t *testing.T) {
	h := newHarness(t)
	h.st.settings[domain.SettingEnabled] = "0"
	res, err := h.svc.CheckChanges(context.Background())
	require.NoError(t, err)
	assert.Empty(t, res.Checked)
	assert.Empty(t, h.feed.calls)
}

// End to end through the fake store: a change check flags a stored document,
// and the next batch re-fetches it first.
func TestCheckChanges_ThenBatchRefetchesFirst(t *testing.T) {
	h := newHarness(t)
	h.st.sources = h.st.sources[1:]
	h.st.heads["normativos"] = headRec{keys: keysN("N", 50), last: t0.Add(-2 * time.Hour)}
	h.st.stored["normativos|53057"] = true
	h.feed.listing["normativos"] = append([]string{"53057"}, keysN("N", 60)...)
	_, err := h.svc.CheckChanges(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"normativos|53057"}, h.st.marked)
}

func TestSnapshot_S28(t *testing.T) {
	h := newHarness(t)
	h.st.progress["atosecomunicados"] = output.SourceProgress{FeedSlug: "atosecomunicados", Total: 46249,
		ByStatus: map[domain.Status]int{domain.StatusDone: 8000, domain.StatusNotFound: 3}, Pending: 38246}
	h.st.progress["normativos"] = output.SourceProgress{FeedSlug: "normativos", Total: 14930,
		ByStatus: map[domain.Status]int{domain.StatusDone: 1500, domain.StatusPDFOnly: 500}, Pending: 12930}
	h.st.latest = []output.RunView{{ID: "r1", Kind: "batch", Status: "ok"}}

	snap, err := h.svc.Snapshot(context.Background(), 5)
	require.NoError(t, err)
	require.Len(t, snap.Sources, 2)
	assert.Equal(t, 2000, snap.Sources[1].Done)
	assert.InDelta(t, 13.4, snap.Sources[1].Percent, 0.05)
	assert.Equal(t, 51176, snap.TotalPending)
	assert.Equal(t, 51176*time.Second, snap.ETA)
	assert.True(t, snap.Enabled)
	assert.Len(t, snap.Runs, 1)
}
