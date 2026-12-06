package service

import (
	"context"
	"errors"
	"fmt"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/input"
	"bacen/features/bacen_cadastro/port/output"
)

// errInterrupted means the context was cancelled during an item: the item is
// not recorded as failed and goes back to the queue (K25).
var errInterrupted = errors.New("interrupted")

// outcome is what processing one item changed.
type outcome struct {
	changed bool // a new file version, new or changed rows
	rows    int  // rows inserted
}

// RunBatch implements input.Cadastro (K07, K25). Items are processed one at a
// time; a failing item is recorded with backoff and the batch goes on. Only a
// persistence error stops it.
func (s *Service) RunBatch(ctx context.Context) (input.BatchResult, error) {
	var res input.BatchResult
	st, err := s.Settings(ctx)
	if err != nil || !st.Enabled {
		return res, err
	}
	s.mu.Lock()
	n := min(st.BatchSize, len(s.queue))
	jobs := append([]job(nil), s.queue[:n]...)
	s.queue = s.queue[n:]
	s.mu.Unlock()
	if len(jobs) == 0 {
		return res, nil
	}
	runID, err := s.d.Runs.StartRun(ctx, domain.RunKindBatch, s.d.Clock.Now())
	if err != nil {
		s.requeue(jobs)
		return res, err
	}
	res.RunID = runID
	pv := s.parserVersion(st)

	var changed, rows int
	var fatal error
	interrupted := false
	for i, j := range jobs {
		if ctx.Err() != nil {
			interrupted = true
			s.requeue(jobs[i:])
			break
		}
		out, err := s.process(ctx, st, pv, runID, j, &res.Summary)
		// A shutdown can also land inside a store call (the transaction rolls
		// back): that is an interruption, not a persistence failure (K25).
		if errors.Is(err, errInterrupted) || (err != nil && ctx.Err() != nil) {
			interrupted = true
			s.requeue(jobs[i:])
			break
		}
		if err != nil {
			fatal = err
			s.requeue(jobs[i:])
			break
		}
		res.Processed++
		rows += out.rows
		if out.changed {
			changed++
		}
	}

	status := res.Summary.RunStatus()
	if interrupted {
		res.Summary.Warn(domain.WarnInterrupted)
		if status == domain.RunOK {
			status = domain.RunPartial
		}
	}
	if fatal != nil {
		status = domain.RunError
		res.Summary.Warn("aborted: " + fatal.Error())
	}
	res.Status = status
	if err := s.finish(ctx, output.RunResult{ID: runID, Status: status, ItemsChanged: changed, RowsInserted: rows,
		Summary: res.Summary}); err != nil && fatal == nil {
		fatal = err
	}
	s.mu.Lock()
	res.Remaining = len(s.queue)
	s.mu.Unlock()
	return res, fatal
}

// requeue puts unprocessed jobs back at the front of the queue.
func (s *Service) requeue(jobs []job) {
	if len(jobs) == 0 {
		return
	}
	s.mu.Lock()
	s.queue = append(append([]job(nil), jobs...), s.queue...)
	s.mu.Unlock()
}

// process handles one item. Fetch failures are recorded (state error with
// backoff, run summary) and return nil; persistence failures return an error.
func (s *Service) process(ctx context.Context, st domain.Settings, pv int, runID string, j job, sum *domain.RunSummary) (outcome, error) {
	it := j.item
	fail := func(err error) (outcome, error) {
		if ctx.Err() != nil {
			return outcome{}, errInterrupted
		}
		sum.Count(it.Source, it.Period, domain.StatusError, err.Error())
		if mErr := s.d.State.MarkFailed(ctx, output.Failure{Source: it.Source, Period: it.Period, Error: err.Error(),
			HTTPStatus: httpStatus(err), Now: s.d.Clock.Now(), RetryMaxHours: st.RetryMaxHours}); mErr != nil {
			return outcome{}, fmt.Errorf("mark %s/%s failed: %w", it.Source, it.Period, mErr)
		}
		return outcome{}, nil
	}

	switch {
	case it.Source == domain.SourceCTrab:
		return s.processCTrab(ctx, pv, runID, it, sum, fail)

	case it.Reason == domain.ReasonSnapshot:
		rows, err := s.d.Fetcher.Snapshot(ctx, it.Source)
		if err != nil {
			return fail(err)
		}
		r, err := s.d.Snapshots.SaveSnapshot(ctx, it.Source, rows, s.d.Clock.Now())
		if err != nil {
			return outcome{}, fmt.Errorf("save snapshot %s: %w", it.Source, err)
		}
		sum.Count(it.Source, it.Period, statusOf(len(rows)), "")
		return outcome{changed: r.Inserted+r.NewVersions+r.Removed > 0, rows: r.Inserted + r.NewVersions}, nil

	case it.Source == domain.SourceIFData:
		rows, err := s.d.Quarters.Quarter(ctx, it.Period)
		if err != nil {
			return fail(err)
		}
		r, err := s.d.IFData.SaveQuarter(ctx, it.Period, rows, runID, s.d.Clock.Now())
		if err != nil {
			return outcome{}, fmt.Errorf("save IF.data %s: %w", it.Period, err)
		}
		sum.Count(it.Source, it.Period, statusOf(len(rows)), "")
		return outcome{changed: r.Inserted+r.Restored+r.Removed > 0, rows: r.Inserted}, nil
	}
	return s.processFile(ctx, pv, runID, j, sum, fail)
}

func statusOf(rows int) string {
	if rows == 0 {
		return domain.StatusEmpty
	}
	return domain.StatusDone
}

// processFile downloads (or takes the kept ZIP of) a Unicad file, parses it
// and stores it (K05, K06, K15, K16).
func (s *Service) processFile(ctx context.Context, pv int, runID string, j job, sum *domain.RunSummary,
	fail func(error) (outcome, error)) (outcome, error) {
	it := j.item
	if it.File == nil {
		return outcome{}, fmt.Errorf("unicad item %s/%s without a file", it.Source, it.Period)
	}
	var zip []byte
	listed := *it.File
	if j.stored != nil {
		zip = j.stored.Zip
	} else {
		b, err := s.d.Downloader.Download(ctx, listed.URL)
		if err != nil {
			return fail(err)
		}
		zip = b
	}
	f := output.FileSave{Source: it.Source, Period: it.Period, Item: listed, Zip: zip, SHA256: domain.BytesHash(zip),
		ParserVersion: pv, RunID: runID, Now: s.d.Clock.Now()}
	var meta output.ParseMeta
	var err error
	if it.Source == domain.SourceUnicadConglomerado {
		f.Conglomerados, meta, err = s.d.Parser.Conglomerados(zip, it.Period)
	} else {
		f.Sedes, meta, err = s.d.Parser.Sedes(zip)
	}
	f.Inner = meta.Entry
	if err != nil {
		f.Sedes, f.Conglomerados, f.ParseError = nil, nil, err.Error()
	}
	r, err := s.d.Files.SaveFile(ctx, f)
	if err != nil {
		return outcome{}, fmt.Errorf("save %s/%s: %w", it.Source, it.Period, err)
	}
	where := it.Source + "/" + it.Period
	if f.ParseError != "" {
		sum.Count(it.Source, it.Period, domain.StatusParseError, f.ParseError)
	} else {
		sum.Count(it.Source, it.Period, domain.StatusDone, "")
		if meta.CNPJInvalid > 0 {
			sum.Warn(fmt.Sprintf("%s%s:%d", domain.WarnCNPJInvalidPrefix, where, meta.CNPJInvalid))
		}
	}
	if meta.ExtraEntries > 0 {
		sum.Warn(fmt.Sprintf("%s%s:%d", domain.WarnZipExtraEntriesPrefix, where, meta.ExtraEntries))
	}
	return outcome{changed: r.NewFile || r.NewVersion || r.Restored || r.RowsInserted > 0, rows: r.RowsInserted}, nil
}
