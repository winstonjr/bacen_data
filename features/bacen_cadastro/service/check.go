package service

import (
	"context"
	"fmt"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/input"
	"bacen/features/bacen_cadastro/port/output"
)

// Check implements input.Cadastro (spec §4.2; K03, K04, K06, K16–K19).
//
// It lists every active Unicad folder, works out the due IF.data quarters and
// queues each snapshot once, then replaces the queue, ordered snapshots first
// and newest period first. A folder whose listing fails is recorded in the run
// and skipped; the other sources go on.
func (s *Service) Check(ctx context.Context) (input.CheckResult, error) {
	var res input.CheckResult
	st, err := s.Settings(ctx)
	if err != nil {
		return res, err
	}
	sources, err := s.activeSources(ctx)
	if err != nil {
		return res, err
	}
	now := s.d.Clock.Now()
	runID, err := s.d.Runs.StartRun(ctx, domain.RunKindCheck, now)
	if err != nil {
		return res, err
	}
	res.RunID = runID
	pv := s.parserVersion(st)

	stored, err := s.d.Files.ReparseCandidates(ctx, pv)
	if err != nil {
		return res, s.abortCheck(ctx, runID, &res, err)
	}
	reparse := map[[2]string]*output.StoredFile{}
	for i := range stored {
		reparse[[2]string{stored[i].Source, stored[i].Period}] = &stored[i]
	}

	var jobs []job
	queued := map[[2]string]bool{}
	for _, src := range sources {
		if ctx.Err() != nil {
			break
		}
		switch src.Kind {
		case domain.KindUnicadFile:
			items, err := s.d.Lister.List(ctx, src.Pasta)
			if err != nil {
				if ctx.Err() != nil {
					continue // shutdown: the loop stops on the next iteration
				}
				res.Summary.Fail(src.Name, fmt.Sprintf("list %s: %v", src.Pasta, err))
				continue
			}
			states, err := s.d.State.States(ctx, src.Name)
			if err != nil {
				return res, s.abortCheck(ctx, runID, &res, err)
			}
			for _, it := range items {
				var stp *domain.State
				if x, ok := states[it.Period]; ok {
					stp = &x
				}
				item, due := domain.UnicadDue(src.Name, it, stp, pv, now)
				if !due {
					continue
				}
				j := job{item: item}
				if item.Reason == domain.ReasonReparse {
					j.stored = reparse[[2]string{src.Name, it.Period}]
				}
				jobs = append(jobs, j)
				queued[[2]string{src.Name, it.Period}] = true
			}
		case domain.KindOlindaQuarter:
			states, err := s.d.State.States(ctx, src.Name)
			if err != nil {
				return res, s.abortCheck(ctx, runID, &res, err)
			}
			for _, item := range domain.IFDataDue(domain.QuartersBetween(st.IFDataFrom, now), states, st.IFDataRecheck, now) {
				jobs = append(jobs, job{item: item})
			}
		case domain.KindHTMLSnapshot:
			items, err := s.ctrabItems(ctx, st, now, &res.Summary)
			if err != nil {
				return res, s.abortCheck(ctx, runID, &res, err)
			}
			for _, it := range items {
				jobs = append(jobs, job{item: it})
			}
		case domain.KindOlindaSnapshot:
			jobs = append(jobs, job{item: domain.Item{Source: src.Name, Period: domain.PeriodCurrent, Reason: domain.ReasonSnapshot}})
		}
	}
	// Stored files to re-parse that the listings no longer show.
	active := map[string]bool{}
	for _, src := range sources {
		active[src.Name] = true
	}
	for _, sf := range stored {
		k := [2]string{sf.Source, sf.Period}
		if queued[k] || !active[sf.Source] {
			continue
		}
		sf := sf
		item := sf.Item
		jobs = append(jobs, job{item: domain.Item{Source: sf.Source, Period: sf.Period, Reason: domain.ReasonReparse, File: &item}, stored: &sf})
	}

	interrupted := ctx.Err() != nil
	if interrupted {
		res.Summary.Warn(domain.WarnInterrupted)
	} else {
		order := sortJobs(jobs)
		s.mu.Lock()
		s.queue = order
		s.lastCheck = s.d.Clock.Now()
		s.mu.Unlock()
		res.Due = len(order)
	}
	status := res.Summary.RunStatus()
	if interrupted && status == domain.RunOK {
		status = domain.RunPartial
	}
	res.Status = status
	err = s.finish(ctx, output.RunResult{ID: runID, Status: status, ItemsChanged: res.Due, Summary: res.Summary})
	return res, err
}

// sortJobs orders jobs like domain.SortItems.
func sortJobs(jobs []job) []job {
	items := make([]domain.Item, len(jobs))
	byItem := map[[2]string]job{}
	for i, j := range jobs {
		items[i] = j.item
		byItem[[2]string{j.item.Source, j.item.Period}] = j
	}
	domain.SortItems(items)
	out := make([]job, len(items))
	for i, it := range items {
		out[i] = byItem[[2]string{it.Source, it.Period}]
	}
	return out
}

// abortCheck finishes the run as error after a persistence failure.
func (s *Service) abortCheck(ctx context.Context, runID string, res *input.CheckResult, cause error) error {
	res.Status = domain.RunError
	res.Summary.Warn("aborted: " + cause.Error())
	if err := s.finish(ctx, output.RunResult{ID: runID, Status: domain.RunError, Summary: res.Summary}); err != nil {
		s.d.Log.Error("bacen_cadastro: finish check run", "err", err)
	}
	return cause
}
