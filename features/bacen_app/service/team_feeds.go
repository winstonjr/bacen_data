package service

import (
	"context"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
)

var _ input.TeamFeeds = (*Service)(nil)

// reservedTeamSlugs would clash with the editor's own routes.
var reservedTeamSlugs = map[string]bool{"nova": true, "salvar": true, "previa": true}

// TeamFeedsPage implements input.TeamFeeds: every team feed, any status.
func (s *Service) TeamFeedsPage(ctx context.Context, v *input.Viewer) (input.TeamFeedsPage, bool, error) {
	var p input.TeamFeedsPage
	if v.Team.TeamID == 0 {
		return p, false, nil
	}
	var err error
	if p.Shell, err = s.Shell(ctx); err != nil {
		return p, false, err
	}
	p.Feeds, err = s.feedSummaries(ctx, v.Team.TeamID)
	return p, err == nil, err
}

// TeamFeedForm implements input.TeamFeeds.
func (s *Service) TeamFeedForm(ctx context.Context, v *input.Viewer, slug string) (input.TeamFeedForm, bool, error) {
	var f input.TeamFeedForm
	if v.Team.TeamID == 0 {
		return f, false, nil
	}
	if slug == "" {
		f.Feed = domain.CustomFeed{Status: domain.StatusRascunho, TeamID: v.Team.TeamID,
			Rules: domain.Rules{Include: domain.Include{Mentions: true, Registry: true}}}
	} else {
		cur, ok, err := s.d.Feeds.CurrentFeed(ctx, v.Team.TeamID, slug)
		if err != nil || !ok {
			return f, false, err
		}
		f.Feed, f.PrevSlug = cur, cur.Slug
		f.CanHide = cur.Status != domain.StatusOculto && domain.CanHideFeed(cur, v.AccountID, v.Team)
	}
	return s.fillTeamFeedForm(ctx, f)
}

func (s *Service) fillTeamFeedForm(ctx context.Context, f input.TeamFeedForm) (input.TeamFeedForm, bool, error) {
	var err error
	if f.Shell, err = s.Shell(ctx); err != nil {
		return f, false, err
	}
	roots := make([]string, len(f.Feed.Rules.Institutions))
	for i, in := range f.Feed.Rules.Institutions {
		roots[i] = in.Raiz
	}
	f.Names = s.InstitutionNames(ctx, roots)
	f.Segments = s.Segments(ctx)
	return f, true, nil
}

// SaveTeamFeed implements input.TeamFeeds: any member creates and edits
// (E15, E17); hiding is for the current version's creator or an admin.
func (s *Service) SaveTeamFeed(ctx context.Context, v *input.Viewer, f domain.CustomFeed, prevSlug string) (domain.CustomFeed, domain.FieldErrors, error) {
	if v.Team.TeamID == 0 {
		return f, nil, domain.ErrNotInTeam
	}
	f.TeamID, f.CreatedBy = v.Team.TeamID, v.AccountID
	if prevSlug != "" {
		cur, ok, err := s.d.Feeds.CurrentFeed(ctx, v.Team.TeamID, prevSlug)
		if err != nil {
			return f, nil, err
		}
		if !ok {
			return f, nil, domain.ErrNotInTeam
		}
		if f.Status == domain.StatusOculto && cur.Status != domain.StatusOculto && !domain.CanHideFeed(cur, v.AccountID, v.Team) {
			return f, nil, domain.ErrCannotHide
		}
	} else if f.Status == domain.StatusOculto {
		f.Status = domain.StatusRascunho
	}
	if reservedTeamSlugs[f.Slug] {
		return f, domain.FieldErrors{"slug": "Este endereço é reservado; escolha outro."}, nil
	}
	return s.saveFeed(ctx, f, prevSlug)
}

// TeamFeed implements input.TeamFeeds: /app/feed/equipe/<slug>, published
// and for members only (E15, E-D9).
func (s *Service) TeamFeed(ctx context.Context, v *input.Viewer, slug string, q input.FeedQuery) (input.FeedPage, bool, error) {
	if q.Page < 1 {
		q.Page = 1
	}
	p := input.FeedPage{Query: q}
	if v == nil || v.Team.TeamID == 0 {
		return p, false, nil
	}
	f, ok, err := s.d.Feeds.CurrentFeed(ctx, v.Team.TeamID, slug)
	if err != nil || !ok || f.Status != domain.StatusPublicado {
		return p, false, err
	}
	if p.Shell, err = s.Shell(ctx); err != nil {
		return p, false, err
	}
	return s.customFeedPage(ctx, p, f, "/app/feed/equipe/"+f.Slug)
}
