package atom

import (
	"context"

	"bacen/features/bacen_rss/port/output"
)

// Getter is the subset of bcbhttp.Client the fetcher needs.
type Getter interface {
	Get(ctx context.Context, url, accept string) ([]byte, int, error)
}

// Fetcher implements output.FeedFetcher.
type Fetcher struct{ http Getter }

// NewFetcher builds a Fetcher.
func NewFetcher(g Getter) *Fetcher { return &Fetcher{http: g} }

var _ output.FeedFetcher = (*Fetcher)(nil)

// FetchAtom downloads url exactly as given (S25) and parses it. A body that
// does not parse is returned inside an *output.FetchError (S28).
func (f *Fetcher) FetchAtom(ctx context.Context, url string) ([]output.AtomEntry, int, error) {
	body, status, err := f.http.Get(ctx, url, "application/atom+xml, application/xml;q=0.9, */*;q=0.1")
	if err != nil {
		return nil, status, err
	}
	entries, err := Parse(body)
	if err != nil {
		return nil, status, &output.FetchError{URL: url, Status: status, Body: body, Err: err}
	}
	return entries, status, nil
}
