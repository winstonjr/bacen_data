package service

import (
	"context"
	"errors"
	"fmt"

	"bacen/features/bacen_dou/domain"
	"bacen/features/bacen_dou/port/input"
	"bacen/features/bacen_dou/port/output"
)

// errStop ends a tick early: the portal blocked us or the context ended.
var errStop = errors.New("stop tick")

// Tick implements input.Dou.
func (s *Service) Tick(ctx context.Context) (input.TickResult, error) {
	var res input.TickResult
	st, err := s.Settings(ctx)
	if err != nil {
		return res, err
	}
	if !st.Enabled {
		res.Disabled = true
		return res, nil
	}
	s.d.Portal.SetGap(st.Gap)
	now := s.d.Clock.Now()
	s.mu.Lock()
	cooling := now.Before(s.blockedUntil)
	s.mu.Unlock()
	pv := st.EffectiveParserVersion()

	// 1. Re-parse stored pages first: no network (D8).
	stored, err := s.d.Pages.ReparseCandidates(ctx, pv, st.BatchPages)
	if err != nil {
		return res, err
	}
	if len(stored) > 0 {
		return s.run(ctx, domain.RunKindReparse, func(sum *domain.RunSummary) error {
			for _, p := range stored {
				text, next := p.Text, p.NextText
				b, err := safeParse(func() domain.Block {
					if next != "" {
						return domain.ParseContinued(text, next)
					}
					return domain.ParsePage(text)
				})
				if err != nil {
					sum.Fail(fmt.Sprintf("reparse %s p.%d", p.Key.Data, p.Key.Pagina), err.Error())
					continue
				}
				if err := s.d.Pages.SaveReparse(ctx, p.SHA256, b, pv); err != nil {
					return err
				}
				sum.AddDecisions(b.Decisions)
			}
			return nil
		})
	}

	if cooling {
		res.Idle = true // the portal blocked us recently
		return res, nil
	}

	months := domain.Months(st.FromMonth, now)
	states, err := s.d.Months.MonthStates(ctx)
	if err != nil {
		return res, err
	}
	due, err := s.d.Months.DueCandidates(ctx, 1, now)
	if err != nil {
		return res, err
	}
	toSearch := domain.MonthsToSearch(months, states, now)

	if !domain.BackfillDone(months, states) {
		if len(due) == 0 && len(toSearch) == 0 {
			res.Idle = true // remaining months wait for their backoff
			return res, nil
		}
		return s.run(ctx, domain.RunKindBackfill, func(sum *domain.RunSummary) error {
			budget := st.BatchPages
			for {
				n, err := s.fetchDue(ctx, st, budget, sum)
				budget -= n
				if err != nil || budget <= 0 {
					return err
				}
				states, err := s.d.Months.MonthStates(ctx)
				if err != nil {
					return err
				}
				next := domain.MonthsToSearch(months, states, s.d.Clock.Now())
				if len(next) == 0 {
					return nil
				}
				if err := s.searchMonth(ctx, st, next[0], sum); err != nil {
					return err
				}
			}
		})
	}

	// Backfill done: daily check when due, otherwise only retries (D11).
	last, err := s.d.Runs.LastFinished(ctx, domain.RunKindDaily)
	if err != nil {
		return res, err
	}
	checkDue := last.IsZero() || !now.Before(last.Add(st.CheckEvery))
	if !checkDue && len(due) == 0 {
		res.Idle = true
		return res, nil
	}
	return s.run(ctx, domain.RunKindDaily, func(sum *domain.RunSummary) error {
		if checkDue {
			from := domain.BusinessDaysBack(now, st.CheckDays)
			hits, err := s.searchAll(ctx, domain.SearchRanges(from, now), sum)
			switch {
			case err != nil && stopOn(ctx, err, sum) != nil:
				return errStop
			case err != nil:
				sum.Fail("daily search", err.Error()) // the retries below still run
			default:
				if _, err := s.d.Months.AddCandidates(ctx, hits, now); err != nil {
					return err
				}
			}
		}
		_, err := s.fetchDue(ctx, st, st.BatchPages, sum)
		return err
	})
}

// run wraps a unit of work in a dou_runs row. A firewall answer or a
// cancelled context ends the work early without failing the tick.
func (s *Service) run(ctx context.Context, kind string, work func(*domain.RunSummary) error) (input.TickResult, error) {
	res := input.TickResult{Kind: kind}
	id, err := s.d.Runs.StartRun(ctx, kind, s.d.Clock.Now())
	if err != nil {
		return res, err
	}
	res.RunID = id
	werr := work(&res.Summary)
	status := res.Summary.Status()
	switch {
	case errors.Is(werr, errStop) || (werr != nil && ctx.Err() != nil):
		if ctx.Err() != nil {
			res.Summary.Warn(domain.WarnInterrupted)
		}
		status, werr = domain.RunPartial, nil
	case werr != nil:
		status = domain.RunError
		res.Summary.Fail("run", werr.Error())
	}
	res.Status = status
	for _, w := range res.Summary.Warnings {
		if w == domain.WarnBlocked {
			if st, err := s.Settings(ctx); err == nil {
				s.mu.Lock()
				s.blockedUntil = s.d.Clock.Now().Add(st.BlockCooldown)
				s.mu.Unlock()
			}
		}
	}
	if err := s.d.Runs.FinishRun(context.WithoutCancel(ctx), output.RunResult{ID: id, Status: status, Summary: res.Summary,
		Finished: s.d.Clock.Now()}); err != nil && werr == nil {
		werr = err
	}
	return res, werr
}

// stopOn turns a firewall answer or a cancelled context into errStop.
func stopOn(ctx context.Context, err error, sum *domain.RunSummary) error {
	if errors.Is(err, output.ErrBlocked) {
		sum.Warn(domain.WarnBlocked)
		return errStop
	}
	if ctx.Err() != nil {
		return errStop
	}
	return nil
}

// searchMonth runs both searches over a whole month and records its
// candidates (D2). A failed search backs the month off.
func (s *Service) searchMonth(ctx context.Context, st domain.Settings, month string, sum *domain.RunSummary) error {
	first, last, err := domain.MonthBounds(month)
	if err != nil {
		return err
	}
	if today := s.d.Clock.Now().In(domain.BRT); last.After(today) {
		last = today
	}
	hits, err := s.searchAll(ctx, domain.SearchRanges(first, last), sum)
	if err != nil {
		if stop := stopOn(ctx, err, sum); stop != nil {
			if errors.Is(err, output.ErrBlocked) {
				_ = s.d.Months.FailSearch(context.WithoutCancel(ctx), month, err.Error(), s.d.Clock.Now(), st.RetryMaxHours)
			}
			return stop
		}
		sum.Fail("search "+month, err.Error())
		return s.d.Months.FailSearch(ctx, month, err.Error(), s.d.Clock.Now(), st.RetryMaxHours)
	}
	return s.d.Months.SaveSearch(ctx, month, hits, s.d.Clock.Now())
}

// searchAll runs the strict and loose terms over the ranges, following every
// result page, and returns the distinct pages found.
func (s *Service) searchAll(ctx context.Context, ranges []domain.SearchRange, sum *domain.RunSummary) ([]domain.Candidate, error) {
	seen := map[domain.PageKey]bool{}
	var out []domain.Candidate
	for _, term := range []string{domain.TermStrict, domain.TermLoose} {
		for _, r := range ranges {
			for page, pages := 1, 1; page <= pages; page++ {
				res, err := s.d.Portal.Search(ctx, term, r, page)
				sum.Searches++
				if err != nil {
					return nil, fmt.Errorf("search %q %d %s–%s p.%d: %w", term, r.Year, r.FromDDMM(), r.ToDDMM(), page, err)
				}
				pages = (res.Total + 9) / 10
				for _, h := range res.Hits {
					c := domain.Candidate{Data: h.Data, Jornal: h.Jornal, Pagina: h.Pagina}
					if !seen[c.Key()] {
						seen[c.Key()] = true
						out = append(out, c)
					}
				}
			}
		}
	}
	return out, nil
}

// fetchDue fetches up to budget due candidate pages and returns how many
// pages it downloaded (continuations included).
func (s *Service) fetchDue(ctx context.Context, st domain.Settings, budget int, sum *domain.RunSummary) (int, error) {
	if budget <= 0 {
		return 0, nil
	}
	cands, err := s.d.Months.DueCandidates(ctx, budget, s.d.Clock.Now())
	if err != nil {
		return 0, err
	}
	used := 0
	for _, c := range cands {
		if used >= budget {
			break
		}
		n, err := s.fetchPage(ctx, st, c.Key(), sum)
		used += n
		if err != nil {
			return used, err
		}
	}
	return used, nil
}

// fetchPage downloads, reads and stores one page; a cut block also brings
// the next page (D7). Fetch failures are recorded with backoff.
func (s *Service) fetchPage(ctx context.Context, st domain.Settings, k domain.PageKey, sum *domain.RunSummary) (int, error) {
	pv := st.EffectiveParserVersion()
	page, text, err := s.download(ctx, st, k, sum)
	if err != nil {
		return 1, err
	}
	if page == nil {
		return 1, nil // recorded as failed
	}
	used := 1
	b, err := safeParse(func() domain.Block { return domain.ParsePage(text) })
	if err != nil {
		return used, s.failPage(ctx, st, k, err, sum)
	}
	if b.Cut {
		nk := domain.PageKey{Data: k.Data, Jornal: k.Jornal, Pagina: k.Pagina + 1}
		nextText, err := s.d.Pages.PageText(ctx, nk)
		if err != nil {
			return used, err
		}
		if nextText == "" {
			np, nt, err := s.download(ctx, st, nk, sum)
			used++
			if err != nil {
				return used, err
			}
			if np != nil {
				nb, perr := safeParse(func() domain.Block { return domain.ParsePage(nt) })
				if perr != nil {
					return used, s.failPage(ctx, st, nk, perr, sum)
				}
				if err := s.save(ctx, pv, nk, np, nt, nb, sum); err != nil {
					return used, err
				}
				nextText = nt
			}
		}
		if nextText != "" {
			if cb, err := safeParse(func() domain.Block { return domain.ParseContinued(text, nextText) }); err == nil {
				b = cb
			}
		}
	}
	return used, s.save(ctx, pv, k, page, text, b, sum)
}

// download returns the PDF and its text, or nil after recording a failure.
func (s *Service) download(ctx context.Context, st domain.Settings, k domain.PageKey, sum *domain.RunSummary) ([]byte, string, error) {
	pdf, err := s.d.Portal.Page(ctx, k)
	if err == nil {
		var text string
		if text, err = s.d.Extractor.Text(pdf); err == nil {
			return pdf, text, nil
		}
		err = fmt.Errorf("read pdf: %w", err)
	}
	stop := stopOn(ctx, err, sum)
	if stop != nil && ctx.Err() != nil {
		return nil, "", stop
	}
	sum.Fail(fmt.Sprintf("page %s p.%d", k.Data, k.Pagina), err.Error())
	if ferr := s.d.Months.FailCandidate(context.WithoutCancel(ctx), k, err.Error(), httpStatus(err), s.d.Clock.Now(),
		st.RetryMaxHours); ferr != nil {
		return nil, "", ferr
	}
	return nil, "", stop
}

func (s *Service) save(ctx context.Context, pv int, k domain.PageKey, pdf []byte, text string, b domain.Block, sum *domain.RunSummary) error {
	r, err := s.d.Pages.SavePage(ctx, output.PageSave{Key: k, Edicao: domain.Edicao(text), PDF: pdf,
		SHA256: sha256Hex(pdf), Text: text, Block: b, ParserVersion: pv, Now: s.d.Clock.Now()})
	if err != nil {
		return fmt.Errorf("save page %s p.%d: %w", k.Data, k.Pagina, err)
	}
	sum.PagesFetched++
	if b.Relevant {
		sum.PagesRelevant++
	}
	if r.NewVersion {
		sum.AddDecisions(b.Decisions)
	}
	return nil
}

// safeParse runs a parse and turns a panic into an error, so one odd page is
// recorded as failed instead of stopping the app.
func safeParse(f func() domain.Block) (b domain.Block, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("parser panic: %v", r)
		}
	}()
	return f(), nil
}

// failPage records a page that could not be read; it is retried with backoff.
func (s *Service) failPage(ctx context.Context, st domain.Settings, k domain.PageKey, cause error, sum *domain.RunSummary) error {
	sum.Fail(fmt.Sprintf("page %s p.%d", k.Data, k.Pagina), cause.Error())
	return s.d.Months.FailCandidate(context.WithoutCancel(ctx), k, cause.Error(), 0, s.d.Clock.Now(), st.RetryMaxHours)
}
