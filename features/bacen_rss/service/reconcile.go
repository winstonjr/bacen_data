package service

import (
	"context"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
)

// reconcile pages the history source from the newest item until it reaches
// an item that was stored before this poll (S22). Items of the current Atom
// window are skipped: the poll already stored them with source "rss".
// It returns the number of items it inserted.
func (s *Service) reconcile(ctx context.Context, f domain.Feed, src output.HistorySource, window map[domain.ItemKey]bool) (int, error) {
	runID, err := s.d.Runs.Start(ctx, f.Slug, domain.RunReconcile, s.d.Clock.Now())
	if err != nil {
		return 0, err
	}
	res := domain.RunResult{ID: runID, Status: domain.RunOK}
	defer func() { res.Warning = joinWarnings(res.Summary.Warnings); s.finish(ctx, res) }()

	cursor := ""
	for page := 0; ; page++ {
		if page == MaxReconcilePages {
			res.Summary.Warn("reconcile_page_limit")
			res.Status = domain.RunPartial
			return res.ItemsInserted, nil
		}
		p, err := src.Page(ctx, f, cursor)
		if err != nil {
			res.Status, res.Error = domain.RunError, err.Error()
			res.HTTPStatus, res.RawErrorBody = fetchDetails(err)
			return res.ItemsInserted, err
		}
		res.ItemsSeen += len(p.Items)

		var keys []domain.ItemKey
		var fresh []domain.Candidate
		for _, c := range p.Items {
			if window[c.Key] {
				continue
			}
			keys = append(keys, c.Key)
			fresh = append(fresh, c)
		}
		known, err := s.d.Items.KnownKeys(ctx, f, keys)
		if err != nil {
			res.Status, res.Error = domain.RunError, err.Error()
			return res.ItemsInserted, err
		}
		// Pages are newest first: everything after the first known item is
		// older than the boundary and belongs to the backfill, not the gap.
		var toApply []domain.Candidate
		for _, c := range fresh {
			if known[c.Key] {
				break
			}
			toApply = append(toApply, c)
		}
		applied, err := s.d.Items.ApplyBatch(ctx, f, domain.SourceReconcile, runID, src.HashCompatible(f), s.d.Clock.Now(), toApply)
		if err != nil {
			res.Status, res.Error = domain.RunError, err.Error()
			return res.ItemsInserted, err
		}
		ins, ver := summarize(applied, &res.Summary)
		res.ItemsInserted += ins
		res.VersionsInserted += ver

		if len(known) > 0 || p.Done || p.Next == "" || p.Next == cursor {
			return res.ItemsInserted, nil
		}
		cursor = p.Next
	}
}
