package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// ItemKey identifies one logical item inside a feed (spec §5.3).
type ItemKey string

// Source tells where a stored row came from.
type Source string

const (
	SourceRSS       Source = "rss"
	SourceBackfill  Source = "backfill"
	SourceReconcile Source = "reconcile"
)

// fromHistory reports whether the row came from a history source rather
// than the Atom feed. Backfill and reconcile share the same source API.
func (s Source) fromHistory() bool { return s == SourceBackfill || s == SourceReconcile }

// RawFormat tells how the raw payload is encoded.
type RawFormat string

const (
	RawAtomEntryXML RawFormat = "atom_entry_xml"
	RawJSON         RawFormat = "json"
)

// Candidate is an item produced by a fetcher or history source, before the
// store decides whether it is new, a new version, or already known.
type Candidate struct {
	Key          ItemKey
	EntryID      string // Atom <id>; empty for JSON rows
	Title        string
	Link         string
	PublishedAt  time.Time // any offset; stored as UTC
	PublishedRaw string
	Body         string // HTML or text used for hashing (not stored separately)
	RawFormat    RawFormat
	Raw          string // verbatim entry XML or JSON object
}

// Hash returns the candidate's normalised content hash for a feed kind.
//
// Publication feeds hash (title, body) only: the Atom <updated> is a
// last-modified time that differs from the history APIs' document date, so
// including it would make the same unchanged item hash differently by
// source. Snapshot feeds also hash the timestamp, because an overwritten
// spreadsheet (same title, empty body) only differs by date (S21).
func (c Candidate) Hash(kind FeedKind) ContentHash {
	if kind == KindSnapshot {
		return HashOf(c.Title, c.PublishedAt, c.Body)
	}
	return HashOf(c.Title, time.Time{}, c.Body)
}

// AtomEntry is the subset of an Atom entry needed to derive a key.
type AtomEntry struct {
	ID        string
	Title     string
	Published time.Time
}

var (
	ErrNoKey       = errors.New("cannot derive item key")
	numericSuffix  = regexp.MustCompile(`_(\d+)$`)
	cambioSeriesRe = regexp.MustCompile(`INDICADOR_CAMBIO_([A-Z_]+)$`)
	smlPairRe      = regexp.MustCompile(`([A-Z]{3}/[A-Z]{3})`)
)

// DeriveKey applies the feed's key rule to an Atom entry.
func DeriveKey(rule KeyRule, e AtomEntry) (ItemKey, error) {
	switch rule {
	case KeyNumericSuffix:
		return NumericKey(e.ID)
	case KeySeriesTimestamp:
		m := cambioSeriesRe.FindStringSubmatch(e.ID)
		if m == nil {
			return "", fmt.Errorf("%w: no series in id %q", ErrNoKey, e.ID)
		}
		return SeriesTimestampKey(m[1], e.Published)
	case KeyTitlePairDate:
		m := smlPairRe.FindStringSubmatch(e.Title)
		if m == nil {
			return "", fmt.Errorf("%w: no currency pair in title %q", ErrNoKey, e.Title)
		}
		return PairDateKey(m[1], e.Published)
	default:
		return "", fmt.Errorf("%w: unknown key rule %q", ErrNoKey, rule)
	}
}

// NumericKey extracts the numeric suffix of an id ("normativos_53066" -> "53066").
// A bare number is accepted too, so JSON ids ("21337") map to the same key.
func NumericKey(id string) (ItemKey, error) {
	id = strings.TrimSpace(id)
	if id != "" && strings.Trim(id, "0123456789") == "" {
		return ItemKey(id), nil
	}
	m := numericSuffix.FindStringSubmatch(id)
	if m == nil {
		return "", fmt.Errorf("%w: no numeric suffix in %q", ErrNoKey, id)
	}
	return ItemKey(m[1]), nil
}

// SeriesTimestampKey builds "<series>@<RFC3339 UTC>".
func SeriesTimestampKey(series string, t time.Time) (ItemKey, error) {
	if series == "" || t.IsZero() {
		return "", fmt.Errorf("%w: empty series or time", ErrNoKey)
	}
	return ItemKey(series + "@" + t.UTC().Format(time.RFC3339)), nil
}

// PairDateKey builds "<pair>@<YYYY-MM-DD>" using the date in t's own offset,
// i.e. the business date BCB published.
func PairDateKey(pair string, t time.Time) (ItemKey, error) {
	if pair == "" || t.IsZero() {
		return "", fmt.Errorf("%w: empty pair or time", ErrNoKey)
	}
	return ItemKey(pair + "@" + t.Format(time.DateOnly)), nil
}
