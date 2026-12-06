package service

import (
	"context"
	"strings"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/input"
)

// Snapshot implements input.Status (K29).
func (s *Service) Snapshot(ctx context.Context, runs int) (input.Snapshot, error) {
	var snap input.Snapshot
	st, err := s.Settings(ctx)
	if err != nil {
		return snap, err
	}
	snap.Enabled = st.Enabled
	if snap.Sources, err = s.d.Status.SourceStatuses(ctx); err != nil {
		return snap, err
	}
	if snap.Runs, err = s.d.Status.LatestRuns(ctx, runs); err != nil {
		return snap, err
	}
	if snap.LastCheck, err = s.d.Status.LastCheckFinished(ctx); err != nil {
		return snap, err
	}
	s.mu.Lock()
	snap.Queued = len(s.queue)
	s.mu.Unlock()
	return snap, nil
}

// Lookup implements input.Status (K26, K27, K29). The query may be a CNPJ raiz
// or a full CNPJ, with or without punctuation; anything else finds nothing.
func (s *Service) Lookup(ctx context.Context, query string) (input.LookupResult, error) {
	res := input.LookupResult{Query: strings.TrimSpace(query)}
	if res.Query == "" {
		return res, nil
	}
	raiz, ok := domain.NormalizeRaiz(res.Query)
	if !ok {
		return res, nil
	}
	res.CNPJRaiz = raiz
	in, names, err := s.d.Status.Lookup(ctx, raiz)
	if err != nil {
		return res, err
	}
	res.Institution, res.Names = in, names
	if in == nil {
		return res, nil
	}
	res.CTrab, res.Events, err = s.d.Status.CTrab(ctx, raiz)
	return res, err
}
