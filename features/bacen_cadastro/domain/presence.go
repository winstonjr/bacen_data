package domain

import (
	"errors"
	"sort"
	"time"
)

// Presence log changes (cad_presence_log.change, spec §4.5).
const (
	ChangeAppeared    = "appeared"
	ChangeDisappeared = "disappeared"
	ChangeReappeared  = "reappeared"
	ChangeDateChanged = "date_changed"
)

// PresencePrev is what the previous snapshots of the source say, read in the
// same transaction as the write.
type PresencePrev struct {
	Present        map[string]bool   // roots of the previous snapshot (current, not removed rows)
	EverSeen       map[string]bool   // roots with any presence log row
	LastDate       map[string]string // latest known data_habilitacao per root
	PrevObservedAt time.Time         // time of the previous snapshot; zero when none
}

// PresenceChange is one cad_presence_log row to append.
type PresenceChange struct {
	CNPJRaiz       string
	Change         string
	ObservedAt     time.Time
	PrevObservedAt time.Time // zero for "appeared"
	Detail         map[string]string
}

// ErrTruncatedPage rejects a page listing far fewer institutions than the
// previous snapshot: a broken render must not drop everyone (T10).
var ErrTruncatedPage = errors.New("page lists less than half of the current institutions")

// ErrEmptyPage rejects a page with no institution (never "empty" for this source).
var ErrEmptyPage = errors.New("page lists no institution")

// PageRoots returns the rows of a page by CNPJ raiz, skipping rows without a
// root. When two rows share a root (matriz and branch) the earliest
// data_habilitacao wins.
func PageRoots(rows []CTrabRow) map[string]CTrabRow {
	out := make(map[string]CTrabRow, len(rows))
	for _, r := range rows {
		if r.CNPJRaiz == "" {
			continue
		}
		if prev, ok := out[r.CNPJRaiz]; ok && (r.DataHabilitacao == "" ||
			prev.DataHabilitacao != "" && prev.DataHabilitacao <= r.DataHabilitacao) {
			continue
		}
		out[r.CNPJRaiz] = r
	}
	return out
}

// GuardPage rejects an empty or truncated page before anything is written.
func GuardPage(prevPresent, newRoots int) error {
	switch {
	case newRoots == 0:
		return ErrEmptyPage
	case newRoots*2 < prevPresent:
		return ErrTruncatedPage
	}
	return nil
}

// Diff compares a page with the previous snapshots (T4–T9, T13). Changes are
// sorted by root, then change, so the log is deterministic.
func Diff(prev PresencePrev, rows []CTrabRow, now time.Time) []PresenceChange {
	cur := PageRoots(rows)
	var out []PresenceChange
	for root, r := range cur {
		detail := map[string]string{}
		if r.CNPJ != "" {
			detail["cnpj"] = r.CNPJ
		}
		if r.DataHabilitacao != "" {
			detail["data_habilitacao"] = r.DataHabilitacao
		}
		old := prev.LastDate[root]
		dateChanged := r.DataHabilitacao != "" && old != "" && old != r.DataHabilitacao
		if dateChanged {
			detail["old"], detail["new"] = old, r.DataHabilitacao
		}
		switch {
		case !prev.EverSeen[root]:
			out = append(out, PresenceChange{CNPJRaiz: root, Change: ChangeAppeared, ObservedAt: now, Detail: detail})
		case !prev.Present[root]:
			out = append(out, PresenceChange{CNPJRaiz: root, Change: ChangeReappeared, ObservedAt: now,
				PrevObservedAt: prev.PrevObservedAt, Detail: detail})
		case dateChanged:
			out = append(out, PresenceChange{CNPJRaiz: root, Change: ChangeDateChanged, ObservedAt: now,
				PrevObservedAt: prev.PrevObservedAt, Detail: detail})
		}
	}
	for root := range prev.Present {
		if _, ok := cur[root]; ok {
			continue
		}
		detail := map[string]string{}
		if d := prev.LastDate[root]; d != "" {
			detail["data_habilitacao"] = d
		}
		out = append(out, PresenceChange{CNPJRaiz: root, Change: ChangeDisappeared, ObservedAt: now,
			PrevObservedAt: prev.PrevObservedAt, Detail: detail})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CNPJRaiz != out[j].CNPJRaiz {
			return out[i].CNPJRaiz < out[j].CNPJRaiz
		}
		return out[i].Change < out[j].Change
	})
	return out
}
