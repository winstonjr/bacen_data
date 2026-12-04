package service

import (
	"context"
	"time"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/input"
)

// Snapshot implements input.Status (S28): per-source counts, pending work,
// an ETA at the shared request rate, and the latest runs.
func (s *Service) Snapshot(ctx context.Context, runs int) (input.Snapshot, error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return input.Snapshot{}, err
	}
	sources, err := s.sources(ctx)
	if err != nil {
		return input.Snapshot{}, err
	}
	snap := input.Snapshot{Enabled: st.Enabled}
	p := queueParams(st, st.BatchSize, s.d.Clock.Now())
	for _, src := range sources {
		pr, err := s.d.Progress.Progress(ctx, src, p)
		if err != nil {
			return snap, err
		}
		row := input.SourceStatus{FeedSlug: pr.FeedSlug, Total: pr.Total, ByStatus: pr.ByStatus, Pending: pr.Pending,
			Done: pr.ByStatus[domain.StatusDone] + pr.ByStatus[domain.StatusPDFOnly]}
		if pr.Total > 0 {
			row.Percent = 100 * float64(row.Done) / float64(pr.Total)
		}
		snap.Sources = append(snap.Sources, row)
		snap.TotalPending += pr.Pending
	}
	if s.d.RequestInterval != nil {
		snap.ETA = time.Duration(snap.TotalPending) * s.d.RequestInterval()
	}
	if runs > 0 {
		if snap.Runs, err = s.d.Progress.LatestRuns(ctx, runs); err != nil {
			return snap, err
		}
	}
	return snap, nil
}
