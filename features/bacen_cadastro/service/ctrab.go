package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// ctrabItems works out the Crédito do Trabalhador items of a check (spec
// cadastro_credito_trabalhador §4.6; T11, T15). Only persistence failures are
// returned; a failed Wayback listing is recorded and the live item waits.
func (s *Service) ctrabItems(ctx context.Context, st domain.Settings, now time.Time, sum *domain.RunSummary) ([]domain.Item, error) {
	states, err := s.d.State.States(ctx, domain.SourceCTrab)
	if err != nil {
		return nil, err
	}
	live, err := s.d.CTrab.CTrabLiveExists(ctx)
	if err != nil {
		return nil, err
	}
	in := domain.CTrabQueueInput{States: states, LiveExists: live, Wayback: st.CTWayback,
		RetryMaxHours: st.RetryMaxHours, Now: now}
	if in.CTrabWaybackPending() {
		caps, err := s.d.Wayback.Captures(ctx, domain.CTrabURL)
		switch {
		case err != nil && ctx.Err() != nil:
			return nil, nil
		case err != nil:
			sum.Fail(domain.SourceCTrab, fmt.Sprintf("wayback captures: %v", err))
		default:
			in.Captures = caps
		}
	}
	items, warns := domain.CTrabQueue(in)
	for _, w := range warns {
		sum.Warn(w)
	}
	return items, nil
}

// processCTrab fetches, parses and stores one page: the live page or a
// Wayback capture (§4.2–§4.5; T2, T10, T12, T14). Fetch failures and a
// truncated page go through fail (error state with backoff).
func (s *Service) processCTrab(ctx context.Context, pv int, runID string, it domain.Item, sum *domain.RunSummary,
	fail func(error) (outcome, error)) (outcome, error) {
	save := output.CTrabSave{Period: it.Period, ParserVersion: pv, RunID: runID}
	var err error
	if ts, ok := strings.CutPrefix(it.Period, domain.CTrabWaybackPrefix); ok {
		save.Origin = domain.OriginWayback
		if save.Now, err = time.Parse("20060102150405", ts); err != nil {
			return fail(fmt.Errorf("bad capture timestamp %q", ts))
		}
		save.HTML, save.URL, err = s.d.Wayback.Capture(ctx, ts, domain.CTrabURL)
	} else {
		save.Origin, save.Now = domain.OriginLive, s.d.Clock.Now()
		save.HTML, save.URL, err = s.d.CTrabPage.CTrabPage(ctx)
	}
	if err != nil {
		return fail(err)
	}
	save.SHA256 = domain.BytesHash(save.HTML)

	page, perr := s.d.CTrabParser.CTrab(save.HTML, save.Origin)
	if perr == nil && page.Layout == domain.CTrabLayoutV1 {
		pairs, err := s.d.CTrab.CTrabNames(ctx)
		if err != nil {
			return outcome{}, fmt.Errorf("name history: %w", err)
		}
		if n := domain.ResolveNames(page.Rows, domain.BuildNameIndex(pairs)); n > 0 {
			sum.Warn(domain.WarnUnresolvedNames + strconv.Itoa(n))
		}
	}
	if perr == nil {
		save.Page = page
		save.Rows, perr = page.SnapshotRows(save.Origin)
	}
	if perr != nil {
		save.Page, save.Rows, save.ParseError = domain.CTrabPage{}, nil, perr.Error()
	}

	res, err := s.d.CTrab.SaveCTrab(ctx, save)
	if errors.Is(err, domain.ErrTruncatedPage) || errors.Is(err, domain.ErrEmptyPage) {
		return fail(err)
	}
	if err != nil {
		return outcome{}, fmt.Errorf("save %s/%s: %w", it.Source, it.Period, err)
	}
	if save.ParseError != "" {
		sum.Count(it.Source, it.Period, domain.StatusParseError, save.ParseError)
		return outcome{}, nil
	}
	sum.Count(it.Source, it.Period, domain.StatusDone, "")
	if page.PageUpdated != "" {
		sum.Warn(domain.WarnPageUpdated + page.PageUpdated)
	}
	r := res.Snapshot
	return outcome{changed: r.Inserted+r.NewVersions+r.Removed > 0 || len(res.Changes) > 0,
		rows: r.Inserted + r.NewVersions}, nil
}
