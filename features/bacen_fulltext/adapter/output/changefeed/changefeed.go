// Package changefeed lists a source's documents by most recent modification
// through BCB's normativos search API (spec F12, §4.5).
package changefeed

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"bacen/features/bacen_fulltext/port/output"
)

// SearchURL is the search endpoint (also used by bacen_rss for the backfill).
const SearchURL = "https://www.bcb.gov.br/api/search/app/normativos/buscanormativos"

// atosTypes splits the search index between the two feeds. It deliberately
// duplicates the bacen_rss filter to keep the slices independent; a test in
// cmd/web asserts both produce the same strings.
const atosTypes = `"Comunicado","Comunicado Conjunto","Ato do Presidente","Ato de Diretor","Ato Normativo Conjunto"`

var filters = map[string]string{
	"atosecomunicados": `TipodoNormativoOWSCHCS:or(` + atosTypes + `)`,
	"normativos":       `TipodoNormativoOWSCHCS:not(or(` + atosTypes + `))`,
}

// Filter returns the refinement filter of a source.
func Filter(feedSlug string) (string, bool) {
	f, ok := filters[feedSlug]
	return f, ok
}

// Feed implements output.ChangeFeed.
type Feed struct {
	http output.Getter
	base string
}

// New returns a change feed on the production search URL.
func New(g output.Getter) *Feed { return NewWithBase(g, SearchURL) }

// NewWithBase is for tests.
func NewWithBase(g output.Getter, base string) *Feed { return &Feed{http: g, base: base} }

var _ output.ChangeFeed = (*Feed)(nil)

// URL builds one page request.
func (f *Feed) URL(feedSlug string, start, size int) (string, error) {
	filter, ok := filters[feedSlug]
	if !ok {
		return "", fmt.Errorf("changefeed: no filter for source %q", feedSlug)
	}
	if start < 0 || size <= 0 {
		return "", fmt.Errorf("changefeed: invalid page start=%d size=%d", start, size)
	}
	q := url.Values{}
	q.Set("querytext", "ContentType:normativo")
	q.Set("rowlimit", strconv.Itoa(size))
	q.Set("startrow", strconv.Itoa(start))
	q.Set("sortlist", "LastModifiedTime:descending")
	q.Set("refinementfilters", filter)
	return f.base + "?" + q.Encode(), nil
}

type response struct {
	Rows []struct {
		ListItemID string `json:"listItemId"`
	} `json:"Rows"`
}

// Page implements output.ChangeFeed: the listItemIds of one page, newest
// modification first. An empty slice means the listing ended.
func (f *Feed) Page(ctx context.Context, feedSlug string, start, size int) ([]string, error) {
	u, err := f.URL(feedSlug, start, size)
	if err != nil {
		return nil, err
	}
	body, status, err := f.http.Get(ctx, u, "application/json")
	if err != nil {
		return nil, &output.FetchError{URL: u, Status: status, Body: body, Err: err}
	}
	var r response
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, &output.FetchError{URL: u, Status: status, Body: body, Err: fmt.Errorf("decode: %w", err)}
	}
	keys := make([]string, 0, len(r.Rows))
	for i, row := range r.Rows {
		k := strings.TrimSpace(row.ListItemID)
		if k == "" {
			return nil, &output.FetchError{URL: u, Status: status, Body: body, Err: fmt.Errorf("row %d has no listItemId", i)}
		}
		keys = append(keys, k)
	}
	return keys, nil
}
