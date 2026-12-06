package service

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/input"
	"bacen/features/bacen_fulltext/port/output"
)

// job is one queued document with its source.
type job struct {
	src  domain.Source
	item output.QueueItem
}

// counters are the ft_runs totals of a batch.
type counters struct{ docs, versions, files int }

// RunBatch implements input.FullText (S02–S06, S23, S27). Documents are
// fetched one at a time; a failing document is recorded and the batch goes
// on. Only a persistence error stops the batch.
func (s *Service) RunBatch(ctx context.Context) (input.BatchResult, error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return input.BatchResult{}, err
	}
	if !st.Enabled { // S02
		return input.BatchResult{}, nil
	}
	jobs, err := s.nextJobs(ctx, st)
	if err != nil || len(jobs) == 0 {
		return input.BatchResult{}, err
	}

	kind := domain.RunKindRefresh
	for _, j := range jobs {
		if j.item.Tier != domain.TierRefresh {
			kind = domain.RunKindBatch
		}
	}
	runID, err := s.d.Runs.StartRun(ctx, kind, s.d.Clock.Now())
	if err != nil {
		return input.BatchResult{}, err
	}

	var sum domain.RunSummary
	var c counters
	var fatal error
	interrupted := false
	for _, j := range jobs {
		if ctx.Err() != nil { // shutdown: stop between documents (S06)
			interrupted = true
			break
		}
		if err := s.fetchOne(ctx, st, runID, j, &sum, &c); err != nil {
			if ctx.Err() != nil {
				// Cancelled mid-document: not a failure. The document keeps
				// its previous state and is picked up again on next start.
				interrupted = true
				break
			}
			fatal = err
			break
		}
	}

	status := sum.RunStatus()
	if interrupted {
		sum.Warn(domain.WarnInterrupted)
	}
	if fatal != nil {
		status = domain.RunError
		sum.Warn("aborted: " + fatal.Error())
	}
	// Record the run even when ctx was cancelled.
	finishCtx := context.WithoutCancel(ctx)
	if err := s.d.Runs.FinishRun(finishCtx, output.RunResult{
		ID: runID, Status: status, DocsInserted: c.docs, VersionsInserted: c.versions, FilesInserted: c.files,
		Summary: sum, Finished: s.d.Clock.Now(),
	}); err != nil && fatal == nil {
		fatal = err
	}
	return input.BatchResult{RunID: runID, Summary: sum}, fatal
}

// nextJobs merges every source's queue head and keeps the batch_size best by
// (tier, published_at desc) (spec §4.1, S04, S05).
func (s *Service) nextJobs(ctx context.Context, st domain.Settings) ([]job, error) {
	sources, err := s.sources(ctx)
	if err != nil {
		return nil, err
	}
	p := queueParams(st, st.BatchSize, s.d.Clock.Now())
	var jobs []job
	for _, src := range sources {
		items, err := s.d.Queue.Pending(ctx, src, p)
		if err != nil {
			return nil, fmt.Errorf("queue %s: %w", src.FeedSlug, err)
		}
		for _, it := range items {
			jobs = append(jobs, job{src: src, item: it})
		}
	}
	sort.SliceStable(jobs, func(a, b int) bool {
		x, y := jobs[a].item, jobs[b].item
		if x.Tier != y.Tier {
			return x.Tier < y.Tier
		}
		return x.Row.PublishedAt.After(y.Row.PublishedAt)
	})
	if len(jobs) > st.BatchSize {
		jobs = jobs[:st.BatchSize]
	}
	return jobs, nil
}

// errPersist marks errors from the store, which abort the batch.
type errPersist struct{ err error }

func (e errPersist) Error() string { return e.err.Error() }
func (e errPersist) Unwrap() error { return e.err }

// fetchOne processes one document and records its outcome. It returns an
// error only for persistence failures.
func (s *Service) fetchOne(ctx context.Context, st domain.Settings, runID string, j job, sum *domain.RunSummary, c *counters) error {
	status, err := s.process(ctx, st, runID, j, c, sum.Warn)
	ref := refOf(j)
	var pe errPersist
	switch {
	case err != nil && ctx.Err() != nil:
		return ctx.Err() // shutdown: do not record a failure
	case errors.As(err, &pe):
		return pe.err
	case err != nil:
		f := output.Failure{Status: status, Error: err.Error(), HTTPStatus: httpStatus(err),
			Now: s.d.Clock.Now(), RetryMaxHours: st.RetryMaxHours}
		if ep, ok := endpointOf(err); ok {
			f.Endpoint = ep
		}
		if merr := s.d.Docs.MarkFailed(ctx, ref, f); merr != nil {
			return merr
		}
		sum.Count(ref, status, err.Error())
		s.d.Log.Debug("bacen_fulltext: document failed", "source", ref.FeedSlug, "item", ref.ItemKey, "status", status, "err", err)
	default:
		sum.Count(ref, status, "")
	}
	return nil
}

// refOf is the best reference available, even when the feed row is unusable.
func refOf(j job) domain.DocRef {
	ref, _ := domain.RefFromFeedRow(j.src.FeedSlug, j.item.Row)
	ref.Changed = j.item.Changed
	return ref
}

// endpointErr carries the endpoint a failure happened on.
type endpointErr struct {
	ep  domain.Endpoint
	err error
}

func (e endpointErr) Error() string { return e.err.Error() }
func (e endpointErr) Unwrap() error { return e.err }

func endpointOf(err error) (domain.Endpoint, bool) {
	var ee endpointErr
	if errors.As(err, &ee) {
		return ee.ep, true
	}
	return "", false
}
