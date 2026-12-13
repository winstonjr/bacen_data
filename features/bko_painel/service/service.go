// Package service reads every dashboard source and evaluates the cards.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"bacen/features/bko_painel/domain"
	"bacen/features/bko_painel/port/output"
)

// DefaultTimeout is the per-source read limit (§3.3).
const DefaultTimeout = 3 * time.Second

// Service implements input.Dashboard.
type Service struct {
	sources []output.Source
	clock   output.Clock
	timeout time.Duration
	log     *slog.Logger
}

// New builds the service; timeout 0 means DefaultTimeout.
func New(sources []output.Source, clock output.Clock, timeout time.Duration, log *slog.Logger) *Service {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{sources: sources, clock: clock, timeout: timeout, log: log}
}

// Dashboard reads all sources in parallel. A source that fails or doesn't
// answer within the timeout becomes an indisponivel card (P10); the others
// are unaffected. Cards keep the registration order.
func (s *Service) Dashboard(ctx context.Context) domain.Dashboard {
	cards := make([]domain.Card, len(s.sources))
	var wg sync.WaitGroup
	for i, src := range s.sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cards[i] = s.read(ctx, src)
		}()
	}
	wg.Wait()
	return domain.Dashboard{At: s.clock.Now(), Cards: cards, Summary: domain.Summarize(cards)}
}

type result struct {
	r   domain.Report
	err error
}

func (s *Service) read(ctx context.Context, src output.Source) domain.Card {
	card := domain.Card{Key: src.Key(), Title: src.Title(), Href: src.Href()}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	ch := make(chan result, 1) // buffered: a late reader doesn't leak blocked
	go func() {
		defer func() {
			if p := recover(); p != nil {
				ch <- result{err: fmt.Errorf("panic: %v", p)}
			}
		}()
		r, err := src.Read(ctx)
		ch <- result{r, err}
	}()
	var res result
	select {
	case res = <-ch:
	case <-ctx.Done():
		res.err = ctx.Err()
	}
	if res.err != nil {
		card.State = domain.Indisponivel
		card.Unavailable = "Não foi possível ler o status."
		if errors.Is(res.err, context.DeadlineExceeded) {
			card.Unavailable = "Sem resposta em " + s.timeout.String() + "."
		}
		s.log.Warn("bko_painel: source unavailable", "source", src.Key(), "err", res.err)
		return card
	}
	card.Report = res.r
	card.State = domain.Evaluate(&card.Report, s.clock.Now())
	return card
}
