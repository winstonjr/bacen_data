package service

import (
	"context"
	"net/url"
	"path"
	"sort"
	"strings"

	"bacen/features/bacen_rss/domain"
)

// DiscoverFeeds implements input.Sync (S30, S31). It only warns; it never
// writes the registry (D8).
func (s *Service) DiscoverFeeds(ctx context.Context) error {
	runID, err := s.d.Runs.Start(ctx, "", domain.RunDiscovery, s.d.Clock.Now())
	if err != nil {
		return err
	}
	res := domain.RunResult{ID: runID, Status: domain.RunOK}

	index, err := s.d.Index.FetchIndex(ctx)
	if err != nil {
		res.Status, res.Error = domain.RunError, err.Error()
		res.HTTPStatus, res.RawErrorBody = fetchDetails(err)
		s.finish(ctx, res)
		return errf("discovery: %w", err)
	}
	feeds, _, err := s.d.Registry.List(ctx)
	if err != nil {
		res.Status, res.Error = domain.RunError, err.Error()
		s.finish(ctx, res)
		return errf("discovery: %w", err)
	}

	registered := map[string]domain.Feed{}
	for _, f := range feeds {
		registered[normURL(f.URL)] = f
	}
	listed := map[string]bool{}
	for _, ix := range index {
		u := normURL(ix.URL)
		listed[u] = true
		if _, ok := registered[u]; !ok {
			res.Summary.Warn("unregistered_feed: " + feedName(ix.URL))
		}
	}
	var missing []string
	for u, f := range registered {
		if f.Active && !listed[u] {
			missing = append(missing, "feed_missing_from_index: "+f.Slug)
		}
	}
	sort.Strings(missing)
	for _, m := range missing {
		res.Summary.Warn(m)
	}
	res.ItemsSeen = len(index)
	res.Warning = joinWarnings(res.Summary.Warnings)
	s.finish(ctx, res)
	return nil
}

// normURL compares feed URLs case-insensitively and ignores the query
// (?ano= is meaningless, F4).
func normURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return strings.ToLower(raw)
	}
	return strings.ToLower(u.Host + strings.TrimRight(u.Path, "/"))
}

func feedName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return path.Base(u.Path)
}
