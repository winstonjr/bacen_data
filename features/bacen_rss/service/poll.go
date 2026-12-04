package service

import (
	"context"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
)

// PollFeed implements input.Sync (S13, S15–S23, S25, S27, S28).
func (s *Service) PollFeed(ctx context.Context, f domain.Feed) error {
	started := s.d.Clock.Now()
	runID, err := s.d.Runs.Start(ctx, f.Slug, domain.RunPoll, started)
	if err != nil {
		return errf("start poll run %s: %w", f.Slug, err)
	}
	res := domain.RunResult{ID: runID, Status: domain.RunOK}

	entries, status, err := s.d.Fetcher.FetchAtom(ctx, f.URL)
	res.HTTPStatus = status
	if err != nil {
		res.Status, res.Error = domain.RunError, err.Error()
		if st, body := fetchDetails(err); len(body) > 0 {
			res.HTTPStatus, res.RawErrorBody = st, body
		}
		s.finish(ctx, res)
		if merr := s.d.State.MarkPolled(ctx, f.Slug, s.d.Clock.Now(), err.Error()); merr != nil {
			s.d.Log.Error("mark polled", "slug", f.Slug, "err", merr)
		}
		return errf("poll %s: %w", f.Slug, err)
	}

	cands := make([]domain.Candidate, 0, len(entries))
	window := make(map[domain.ItemKey]bool, len(entries))
	for _, e := range entries {
		key, kerr := domain.DeriveKey(f.KeyRule, domain.AtomEntry{ID: e.ID, Title: e.Title, Published: e.Updated})
		if kerr != nil {
			res.Summary.Warn("no_key: " + e.ID)
			res.Status = domain.RunPartial
			continue
		}
		window[key] = true
		cands = append(cands, candidateFromAtom(key, e))
	}
	res.ItemsSeen = len(entries)

	gapIn, err := s.gapInput(ctx, f, window)
	if err != nil {
		return s.failRun(ctx, f, res, err)
	}

	src := s.historyFor(f)
	compatible := src != nil && src.HashCompatible(f)
	applied, err := s.d.Items.ApplyBatch(ctx, f, domain.SourceRSS, runID, compatible, s.d.Clock.Now(), cands)
	if err != nil {
		return s.failRun(ctx, f, res, err)
	}
	res.ItemsInserted, res.VersionsInserted = summarize(applied, &res.Summary)

	if domain.IsGap(gapIn) {
		if src != nil {
			n, rerr := s.reconcile(ctx, f, src, window)
			if rerr != nil {
				res.Summary.Warn("reconcile_failed: " + rerr.Error())
				res.Status = domain.RunPartial
			} else if n > 0 {
				res.Summary.Warn("gap_reconciled")
			}
		} else {
			res.Summary.Warn("possible_gap")
		}
	}

	res.Warning = joinWarnings(res.Summary.Warnings)
	s.finish(ctx, res)
	if err := s.d.State.MarkPolled(ctx, f.Slug, s.d.Clock.Now(), ""); err != nil {
		return errf("mark polled %s: %w", f.Slug, err)
	}
	return nil
}

func (s *Service) gapInput(ctx context.Context, f domain.Feed, window map[domain.ItemKey]bool) (domain.GapInput, error) {
	in := domain.GapInput{Kind: f.Kind, WindowSize: len(window)}
	st, err := s.d.State.Get(ctx, f.Slug)
	if err != nil {
		return in, err
	}
	in.Backfill = st.Status
	if in.StoredItems, err = s.d.Items.CountCurrent(ctx, f); err != nil {
		return in, err
	}
	keys := make([]domain.ItemKey, 0, len(window))
	for k := range window {
		keys = append(keys, k)
	}
	known, err := s.d.Items.KnownKeys(ctx, f, keys)
	if err != nil {
		return in, err
	}
	in.WindowKnown = len(known)
	return in, nil
}

func (s *Service) failRun(ctx context.Context, f domain.Feed, res domain.RunResult, err error) error {
	res.Status, res.Error = domain.RunError, err.Error()
	s.finish(ctx, res)
	if merr := s.d.State.MarkPolled(ctx, f.Slug, s.d.Clock.Now(), err.Error()); merr != nil {
		s.d.Log.Error("mark polled", "slug", f.Slug, "err", merr)
	}
	return errf("poll %s: %w", f.Slug, err)
}

func candidateFromAtom(key domain.ItemKey, e output.AtomEntry) domain.Candidate {
	return domain.Candidate{
		Key:          key,
		EntryID:      e.ID,
		Title:        e.Title,
		Link:         e.Link,
		PublishedAt:  e.Updated,
		PublishedRaw: e.UpdatedRaw,
		Body:         e.ContentHTML,
		RawFormat:    domain.RawAtomEntryXML,
		Raw:          e.RawXML,
	}
}
