package service

import (
	"context"
	"fmt"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/input"
	"bacen/features/bacen_fulltext/port/output"
)

// maxIgnoredInSummary caps the ignored keys listed in one run summary.
const maxIgnoredInSummary = 50

// CheckChanges implements input.FullText (spec §4.5). For every source whose
// check is due, it walks the modification-ordered listing until the previous
// head, flags the stored documents above it as changed, and stores the new
// head. One ft_runs row covers all sources checked in this call. A source
// that fails keeps its previous head, so the next check covers the gap.
func (s *Service) CheckChanges(ctx context.Context) (input.ChangeResult, error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return input.ChangeResult{}, err
	}
	if !st.Enabled { // S02
		return input.ChangeResult{}, nil
	}
	sources, err := s.sources(ctx)
	if err != nil {
		return input.ChangeResult{}, err
	}

	var res input.ChangeResult
	var sum domain.RunSummary
	failed := 0
	for _, src := range sources {
		head, last, ok, err := s.d.Changes.Head(ctx, src.FeedSlug)
		if err != nil {
			return res, err
		}
		now := s.d.Clock.Now()
		if ok && !st.ChangeCheckDue(last, now) { // S22e
			continue
		}
		if res.RunID == "" {
			if res.RunID, err = s.d.Runs.StartRun(ctx, domain.RunKindChangeCheck, now); err != nil {
				return res, err
			}
		}
		res.Checked = append(res.Checked, src.FeedSlug)

		walk, err := s.walk(ctx, st, src.FeedSlug, head)
		if err != nil {
			failed++
			sum.Errors = append(sum.Errors, domain.DocError{FeedSlug: src.FeedSlug, Status: domain.StatusError, Error: err.Error()})
			s.d.Log.Warn("bacen_fulltext: change check failed", "source", src.FeedSlug, "err", err)
			continue
		}
		if walk.Stop == domain.StopPageLimit { // S22d
			sum.Warn(domain.WarnChangeCheckPageLimit)
		}
		marked, ignored, err := s.d.Changes.MarkChanged(ctx, src.FeedSlug, walk.Changed, s.d.Clock.Now())
		if err != nil {
			return res, err
		}
		if err := s.d.Changes.PutHead(ctx, src.FeedSlug, walk.NewHead, len(marked), s.d.Clock.Now()); err != nil {
			return res, err
		}
		res.Changed += len(marked)
		sum.Changed += len(marked)
		for _, k := range ignored { // S22c
			if len(sum.IgnoredKeys) < maxIgnoredInSummary {
				sum.IgnoredKeys = append(sum.IgnoredKeys, src.FeedSlug+":"+k)
			}
		}
	}
	if res.RunID == "" {
		return res, nil
	}

	status := domain.RunOK
	switch {
	case failed > 0 && failed == len(res.Checked):
		status = domain.RunError
	case failed > 0:
		status = domain.RunPartial
	}
	err = s.d.Runs.FinishRun(context.WithoutCancel(ctx), output.RunResult{
		ID: res.RunID, Status: status, Summary: sum, Finished: s.d.Clock.Now(),
	})
	return res, err
}

// walk pages the listing of one source through domain.Walk.
func (s *Service) walk(ctx context.Context, st domain.Settings, slug string, head []string) (domain.WalkResult, error) {
	w := domain.NewWalk(head, st.ChangePageSize, st.ChangeMaxPages)
	for start := 0; !w.Done(); start += st.ChangePageSize {
		keys, err := s.d.ChangeFeed.Page(ctx, slug, start, st.ChangePageSize)
		if err != nil {
			return domain.WalkResult{}, fmt.Errorf("page at %d: %w", start, err)
		}
		w.Feed(keys, len(keys) < st.ChangePageSize)
	}
	return w.Result(), nil
}
