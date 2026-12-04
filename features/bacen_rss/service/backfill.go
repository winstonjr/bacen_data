package service

import (
	"context"
	"errors"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
)

// ErrCursorStuck guards against a history source that never advances.
var ErrCursorStuck = errors.New("history cursor did not advance")

// BackfillFeed implements input.Sync (S07–S12, S14). Each page is applied in
// one transaction and recorded as its own backfill run, then the cursor is
// saved, so an interruption resumes at the last committed page (S10).
func (s *Service) BackfillFeed(ctx context.Context, f domain.Feed) error {
	st, err := s.d.State.Get(ctx, f.Slug)
	if err != nil {
		return errf("backfill %s: %w", f.Slug, err)
	}
	if st.Status.Finished() {
		return nil // S12
	}

	if f.HistoryStrategy == domain.HistoryNone {
		st.Status, st.FinishedAt, st.LastError = domain.BackfillUnavailable, s.d.Clock.Now(), ""
		return s.saveState(ctx, st) // S14: polling stores the RSS window
	}
	src := s.d.History[f.HistoryStrategy]
	if src == nil {
		st.Status, st.LastError = domain.BackfillFailed, "no history source registered for strategy "+string(f.HistoryStrategy)
		_ = s.saveState(ctx, st)
		return errf("backfill %s: %s", f.Slug, st.LastError)
	}

	if st.StartedAt.IsZero() {
		st.StartedAt = s.d.Clock.Now()
	}
	st.Status, st.LastError = domain.BackfillInProgress, ""
	if err := s.saveState(ctx, st); err != nil {
		return err
	}

	for {
		if err := ctx.Err(); err != nil {
			return err // stays in_progress; resumes from the saved cursor
		}
		done, next, err := s.backfillPage(ctx, f, src, st.Cursor)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			st.Status, st.LastError = domain.BackfillFailed, err.Error()
			_ = s.saveState(ctx, st) // cursor kept (S11)
			return errf("backfill %s: %w", f.Slug, err)
		}
		if done {
			st.Status, st.FinishedAt, st.Cursor = domain.BackfillDone, s.d.Clock.Now(), next
			return s.saveState(ctx, st)
		}
		if next == st.Cursor {
			st.Status, st.LastError = domain.BackfillFailed, ErrCursorStuck.Error()
			_ = s.saveState(ctx, st)
			return errf("backfill %s: %w", f.Slug, ErrCursorStuck)
		}
		st.Cursor = next
		if err := s.saveState(ctx, st); err != nil {
			return err
		}
	}
}

func (s *Service) backfillPage(ctx context.Context, f domain.Feed, src output.HistorySource, cursor string) (done bool, next string, err error) {
	runID, err := s.d.Runs.Start(ctx, f.Slug, domain.RunBackfill, s.d.Clock.Now())
	if err != nil {
		return false, "", err
	}
	res := domain.RunResult{ID: runID, Status: domain.RunOK}
	defer func() { res.Warning = joinWarnings(res.Summary.Warnings); s.finish(context.WithoutCancel(ctx), res) }()

	p, err := src.Page(ctx, f, cursor)
	if err != nil {
		res.Status, res.Error = domain.RunError, err.Error()
		res.HTTPStatus, res.RawErrorBody = fetchDetails(err)
		return false, cursor, err
	}
	res.ItemsSeen = len(p.Items)
	applied, err := s.d.Items.ApplyBatch(ctx, f, domain.SourceBackfill, runID, src.HashCompatible(f), s.d.Clock.Now(), p.Items)
	if err != nil {
		res.Status, res.Error = domain.RunError, err.Error()
		return false, cursor, err
	}
	res.ItemsInserted, res.VersionsInserted = summarize(applied, &res.Summary)
	return p.Done, p.Next, nil
}

func (s *Service) saveState(ctx context.Context, st domain.FeedState) error {
	if err := s.d.State.SaveBackfill(context.WithoutCancel(ctx), st); err != nil {
		return errf("save state %s: %w", st.Slug, err)
	}
	return nil
}
