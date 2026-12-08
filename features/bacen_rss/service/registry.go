package service

import (
	"context"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/input"
)

// Bootstrap implements input.Sync (S01, S02).
func (s *Service) Bootstrap(ctx context.Context) error {
	now := s.d.Clock.Now()
	seeded, err := s.d.Registry.SeedIfEmpty(ctx, domain.SeedFeeds(), now)
	if err != nil {
		return errf("seed registry: %w", err)
	}
	if seeded {
		s.d.Log.Info("feed registry seeded", "feeds", len(domain.SeedFeeds()))
	}
	if err := s.d.Settings.SeedDefaults(ctx, domain.DefaultSettingsMap(), now); err != nil {
		return errf("seed settings: %w", err)
	}
	return nil
}

// SyncRegistry implements input.Sync. It is called on every scheduler tick,
// so registry edits apply without a restart (S03, S04).
func (s *Service) SyncRegistry(ctx context.Context) (input.Snapshot, error) {
	snap := input.Snapshot{States: map[string]domain.FeedState{}}

	kv, err := s.d.Settings.All(ctx)
	if err != nil {
		return snap, errf("load settings: %w", err)
	}
	settings, perr := domain.ParseSettings(kv)
	if perr != nil {
		s.d.Log.Warn("invalid setting, default kept", "err", perr)
	}
	snap.Settings = settings

	feeds, invalid, err := s.d.Registry.List(ctx)
	if err != nil {
		return snap, errf("load registry: %w", err)
	}
	for slug, verr := range invalid {
		s.reportInvalid(ctx, slug, verr)
	}

	for _, f := range feeds {
		if !f.Active {
			continue // S04: no polling, data kept
		}
		if err := s.d.Tables.EnsureFeedTable(ctx, f); err != nil {
			s.reportInvalid(ctx, f.Slug, err)
			continue
		}
		if err := s.d.State.EnsureState(ctx, f.Slug); err != nil {
			return snap, errf("ensure state %s: %w", f.Slug, err)
		}
		st, err := s.d.State.Get(ctx, f.Slug)
		if err != nil {
			return snap, errf("load state %s: %w", f.Slug, err)
		}
		snap.Feeds = append(snap.Feeds, f)
		snap.States[f.Slug] = st
	}
	if err := s.d.Tables.RebuildPublicacoesView(ctx); err != nil {
		return snap, errf("rebuild publicacoes view: %w", err)
	}
	return snap, nil
}

// reportInvalid records a registry error once per distinct message (S05).
func (s *Service) reportInvalid(ctx context.Context, slug string, verr error) {
	msg := verr.Error()
	s.mu.Lock()
	if s.reportedInvalid[slug] == msg {
		s.mu.Unlock()
		return
	}
	s.reportedInvalid[slug] = msg
	s.mu.Unlock()

	s.d.Log.Error("invalid registry row", "slug", slug, "err", verr)
	id, err := s.d.Runs.Start(ctx, slug, domain.RunRegistry, s.d.Clock.Now())
	if err != nil {
		s.d.Log.Error("start registry run", "err", err)
		return
	}
	s.finish(ctx, domain.RunResult{ID: id, Status: domain.RunError, Error: msg})
}
