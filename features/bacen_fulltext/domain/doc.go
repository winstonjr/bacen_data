package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Status is the state of one document in ft_state.
type Status string

const (
	StatusDone       Status = "done"
	StatusPDFOnly    Status = "pdf_only"
	StatusChanged    Status = "changed"
	StatusNotFound   Status = "not_found"
	StatusIDMismatch Status = "id_mismatch"
	StatusError      Status = "error"
)

// Retryable reports whether the status is retried with backoff (S12, S23).
func (s Status) Retryable() bool {
	return s == StatusNotFound || s == StatusError || s == StatusIDMismatch
}

// Feed row formats (the bacen_rss raw_format column).
const (
	RawFormatJSON = "json"
	RawFormatAtom = "atom_entry_xml"
)

// ErrNoReference means a feed row carries neither type/number fields nor a
// link with tipo/numero, so its full text cannot be requested.
var ErrNoReference = errors.New("feed row has no document type/number")

// FeedRow is the subset of a bacen_rss row this feature reads (spec §5 contract).
type FeedRow struct {
	ItemKey     string
	ContentHash string
	RawFormat   string
	Raw         string
	Link        string
	PublishedAt time.Time
}

// DocRef identifies one document to fetch.
type DocRef struct {
	FeedSlug    string
	ItemKey     string
	SourceHash  string // feed row content_hash this fetch answers
	Tipo        string
	Numero      string // p2: digits only
	Dept        string // ResponsavelOWSText, upper case; empty for Atom rows
	PublishedAt time.Time
	Changed     bool // already stored and flagged changed / new feed version (tier 0)
}

// searchRow is the part of the search-API JSON stored by bacen_rss.
type searchRow struct {
	Tipo   string `json:"TipodoNormativoOWSCHCS"`
	Numero string `json:"NumeroOWSNMBR"`
	Dept   string `json:"ResponsavelOWSText"`
}

// RefFromFeedRow derives the type, number and department of a feed row:
// from the JSON fields for search-API rows, from the link for Atom rows (F4).
func RefFromFeedRow(feedSlug string, r FeedRow) (DocRef, error) {
	ref := DocRef{FeedSlug: feedSlug, ItemKey: r.ItemKey, SourceHash: r.ContentHash, PublishedAt: r.PublishedAt}
	if r.RawFormat == RawFormatJSON {
		var s searchRow
		if err := json.Unmarshal([]byte(r.Raw), &s); err != nil {
			return ref, fmt.Errorf("item %s: %w", r.ItemKey, err)
		}
		if s.Tipo != "" && s.Numero != "" {
			n, err := NumeroFromOWS(s.Numero)
			if err != nil {
				return ref, fmt.Errorf("item %s: %w", r.ItemKey, err)
			}
			ref.Tipo, ref.Numero = strings.TrimSpace(s.Tipo), n
			ref.Dept = strings.ToUpper(strings.TrimSpace(s.Dept))
			return ref, nil
		}
	}
	tipo, numero, err := FromAtomLink(r.Link)
	if err != nil {
		return ref, fmt.Errorf("item %s: %w", r.ItemKey, err)
	}
	ref.Tipo, ref.Numero = tipo, numero
	return ref, nil
}

// NumeroFromOWS turns the search API's "46335.0000000000" into "46335" (S08).
// The "." is a decimal point here; a non-zero fraction is rejected.
func NumeroFromOWS(s string) (string, error) {
	s = strings.TrimSpace(s)
	intPart, frac, _ := strings.Cut(s, ".")
	if strings.Trim(frac, "0") != "" {
		return "", fmt.Errorf("numero %q is not an integer", s)
	}
	return digits(intPart, s)
}

// FromAtomLink extracts (tipo, numero) from an Atom entry link such as
// https://www.bcb.gov.br//estabilidadefinanceira/exibenormativo?tipo=Resolu%C3%A7%C3%A3o%20BCB&numero=613 (S09).
func FromAtomLink(link string) (tipo, numero string, err error) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || link == "" {
		return "", "", ErrNoReference
	}
	q := u.Query()
	tipo = strings.TrimSpace(q.Get("tipo"))
	if tipo == "" || q.Get("numero") == "" {
		return "", "", ErrNoReference
	}
	numero, err = digits(strings.ReplaceAll(q.Get("numero"), ".", ""), q.Get("numero"))
	if err != nil {
		return "", "", err
	}
	return tipo, numero, nil
}

// digits validates an unsigned integer (ignoring "." separators) and strips
// leading zeros ("000604" → "604").
func digits(s, orig string) (string, error) {
	s = strings.ReplaceAll(s, ".", "")
	if s == "" {
		return "", fmt.Errorf("numero %q is empty", orig)
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return "", fmt.Errorf("numero %q is not a number", orig)
		}
	}
	if t := strings.TrimLeft(s, "0"); t != "" {
		return t, nil
	}
	return "0", nil
}
