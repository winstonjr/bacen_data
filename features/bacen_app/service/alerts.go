package service

import (
	"context"
	"errors"
	"strings"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
	"bacen/features/bacen_app/port/output"
)

var errNoAlerts = errors.New("bacen_app: alerts are not configured")

// scope is what the viewer may read: their alerts and their active team's
// (docs/specs/bacen_app_equipes.md §5).
func scope(v *input.Viewer) output.Scope {
	return output.Scope{AccountID: v.AccountID, TeamID: v.Team.TeamID, AddedAt: v.Team.AddedAt}
}

func (s *Service) emailOn() bool { return s.d.Mailer != nil && s.d.Mailer.Enabled() }

// suggestions lists the one-click alerts (§3.3, L7): one per published custom
// feed, global ("feed:") and of the viewer's team ("equipe:", equipes §3.4).
// Institutions are followed from their own page (§12).
func (s *Service) suggestions(ctx context.Context, v *input.Viewer) ([]input.Suggestion, error) {
	var out []input.Suggestion
	for _, scope := range []struct {
		team   int64
		prefix string
	}{{0, "feed:"}, {v.Team.TeamID, "equipe:"}} {
		if scope.prefix == "equipe:" && scope.team == 0 {
			continue
		}
		feeds, err := s.d.Feeds.CurrentFeeds(ctx, scope.team)
		if err != nil {
			return nil, err
		}
		for _, f := range feeds {
			if f.Status == domain.StatusPublicado {
				out = append(out, input.Suggestion{Key: scope.prefix + f.Slug, Name: "Seguir " + f.Name, Description: f.Description,
					Team: scope.team != 0})
			}
		}
	}
	return out, nil
}

// AlertsPage implements input.Alerts.
func (s *Service) AlertsPage(ctx context.Context, v *input.Viewer, pg int, tag string) (input.AlertsPage, error) {
	var p input.AlertsPage
	if s.d.Alerts == nil {
		return p, errNoAlerts
	}
	if pg < 1 {
		pg = 1
	}
	var err error
	if p.Shell, err = s.Shell(ctx); err != nil {
		return p, err
	}
	if p.Suggestions, err = s.suggestions(ctx, v); err != nil {
		return p, err
	}
	if p.Alerts, err = s.d.Alerts.Alerts(ctx, scope(v), tag); err != nil {
		return p, err
	}
	hits, err := s.d.Alerts.Hits(ctx, scope(v), tag, PageSize+1, (pg-1)*PageSize)
	if err != nil {
		return p, err
	}
	p.HasMore = len(hits) > PageSize
	p.Hits = hits[:min(len(hits), PageSize)]
	p.Page, p.EmailOn, p.Tag = pg, s.emailOn(), tag
	p.Tags, err = s.d.Alerts.TagsInUse(ctx, scope(v))
	return p, err
}

func (s *Service) alertForm(ctx context.Context, v *input.Viewer, a domain.Alert) (input.AlertForm, error) {
	f := input.AlertForm{Alert: a, EmailOn: s.emailOn()}
	var err error
	if f.Shell, err = s.Shell(ctx); err != nil {
		return f, err
	}
	if f.TagsInUse, err = s.d.Alerts.TagsInUse(ctx, scope(v)); err != nil {
		return f, err
	}
	roots := make([]string, len(a.Rules.Institutions))
	for i, in := range a.Rules.Institutions {
		roots[i] = in.Raiz
	}
	f.Names = s.InstitutionNames(ctx, roots)
	f.Segments = s.Segments(ctx)
	return f, nil
}

// NewAlertForm implements input.Alerts: a new alert with no institution yet.
func (s *Service) NewAlertForm(ctx context.Context, v *input.Viewer) (input.AlertForm, error) {
	a := domain.Alert{Frequency: domain.FreqImediato, Active: true,
		Rules: domain.Rules{Include: domain.Include{Mentions: true, Registry: true, DOU: true}}}
	return s.alertForm(ctx, v, a)
}

// AlertForm implements input.Alerts (L9, E11: only the viewer's and their team's).
func (s *Service) AlertForm(ctx context.Context, v *input.Viewer, id int64) (input.AlertForm, bool, error) {
	if s.d.Alerts == nil {
		return input.AlertForm{}, false, errNoAlerts
	}
	a, ok, err := s.d.Alerts.Alert(ctx, scope(v), id)
	if err != nil || !ok {
		return input.AlertForm{}, ok, err
	}
	f, err := s.alertForm(ctx, v, a)
	return f, err == nil, err
}

func cleanAlert(a domain.Alert) domain.Alert {
	a.Name = strings.TrimSpace(a.Name)
	var kws []string
	for _, k := range a.Rules.Keywords {
		if k = strings.TrimSpace(k); k != "" && !contains(kws, k) {
			kws = append(kws, k)
		}
	}
	a.Rules.Keywords = kws
	a.Tags = domain.CleanTags(a.Tags)
	return a
}

// SaveAlert implements input.Alerts (L8). A new alert is the team's when
// a.TeamID is set and the viewer is in that team (equipes §3.3); an existing
// one keeps its owner and creator, and any member may edit a team alert (E10).
func (s *Service) SaveAlert(ctx context.Context, v *input.Viewer, a domain.Alert) (int64, domain.FieldErrors, error) {
	if s.d.Alerts == nil {
		return 0, nil, errNoAlerts
	}
	a = cleanAlert(a)
	if errs := domain.ValidateAlert(a); len(errs) > 0 {
		return 0, errs, nil
	}
	if a.ID != 0 {
		old, ok, err := s.d.Alerts.Alert(ctx, scope(v), a.ID)
		if err != nil {
			return 0, nil, err
		}
		if !ok {
			return 0, nil, domain.ErrAlertNotFound
		}
		a.AccountID, a.TeamID = old.AccountID, old.TeamID
	} else {
		a.AccountID = v.AccountID
		if a.TeamID != 0 && a.TeamID != v.Team.TeamID {
			a.TeamID = 0
		}
	}
	id, err := s.d.Alerts.SaveAlert(ctx, scope(v), a, s.d.Clock.Now())
	return id, nil, err
}

// CreateSuggested implements input.Alerts (L7): a copy of a published custom
// feed's rules, as an alert: personal for a global feed, the team's for a
// team feed (E18).
func (s *Service) CreateSuggested(ctx context.Context, v *input.Viewer, key string) (int64, error) {
	if s.d.Alerts == nil {
		return 0, errNoAlerts
	}
	var team int64
	slug, ok := strings.CutPrefix(key, "feed:")
	if !ok {
		if slug, ok = strings.CutPrefix(key, "equipe:"); !ok || v.Team.TeamID == 0 {
			return 0, errors.New("sugestão desconhecida")
		}
		team = v.Team.TeamID
	}
	f, ok, err := s.d.Feeds.CurrentFeed(ctx, team, slug)
	if err != nil {
		return 0, err
	}
	if !ok || f.Status != domain.StatusPublicado {
		return 0, errors.New("feed não encontrado")
	}
	a := domain.Alert{AccountID: v.AccountID, TeamID: team, Name: "Seguir " + f.Name, Rules: f.Rules,
		Frequency: domain.FreqImediato, Active: true}
	return s.d.Alerts.SaveAlert(ctx, scope(v), a, s.d.Clock.Now())
}

// DeleteAlert implements input.Alerts: domain.ErrAlertNotFound outside the
// viewer's scope (E11), domain.ErrCannotDelete for a team alert the viewer
// neither created nor administers (E10).
func (s *Service) DeleteAlert(ctx context.Context, v *input.Viewer, id int64) error {
	if s.d.Alerts == nil {
		return errNoAlerts
	}
	a, ok, err := s.d.Alerts.Alert(ctx, scope(v), id)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrAlertNotFound
	}
	if !domain.CanDeleteAlert(a, v.AccountID, v.Team) {
		return domain.ErrCannotDelete
	}
	return s.d.Alerts.DeleteAlert(ctx, scope(v), id, s.d.Clock.Now())
}

// ShareAlert implements input.Alerts (E13): the creator moves a personal
// alert to their team; there is no way back (E-D7).
func (s *Service) ShareAlert(ctx context.Context, v *input.Viewer, id int64) error {
	if s.d.Alerts == nil {
		return errNoAlerts
	}
	if v.Team.TeamID == 0 {
		return domain.ErrAlertNotFound
	}
	return s.d.Alerts.ShareAlert(ctx, scope(v), id, s.d.Clock.Now())
}

// DuplicateAlert implements input.Alerts: "Duplicar como pessoal" copies a
// team alert's rules into a new personal alert with no notifications (E-D7).
func (s *Service) DuplicateAlert(ctx context.Context, v *input.Viewer, id int64) (int64, error) {
	if s.d.Alerts == nil {
		return 0, errNoAlerts
	}
	a, ok, err := s.d.Alerts.Alert(ctx, scope(v), id)
	if err != nil {
		return 0, err
	}
	if !ok || a.TeamID == 0 {
		return 0, domain.ErrAlertNotFound
	}
	cp := domain.Alert{AccountID: v.AccountID, Name: domain.CopyName(a.Name), Rules: a.Rules, Frequency: a.Frequency,
		Email: a.Email, Active: true, Tags: a.Tags}
	return s.d.Alerts.SaveAlert(ctx, scope(v), cp, s.d.Clock.Now())
}

// PreviewAlert implements input.Alerts (L11): the last 6 months, as custom feeds.
func (s *Service) PreviewAlert(ctx context.Context, _ *input.Viewer, a domain.Alert) (input.Preview, error) {
	return s.Preview(ctx, domain.CustomFeed{Name: a.Name, Rules: cleanAlert(a).Rules})
}

// MarkRead implements input.Alerts.
func (s *Service) MarkRead(ctx context.Context, v *input.Viewer, hitID int64) error {
	if s.d.Alerts == nil {
		return errNoAlerts
	}
	return s.d.Alerts.MarkRead(ctx, scope(v), hitID, s.d.Clock.Now())
}

// MarkAllRead implements input.Alerts.
func (s *Service) MarkAllRead(ctx context.Context, v *input.Viewer) error {
	if s.d.Alerts == nil {
		return errNoAlerts
	}
	return s.d.Alerts.MarkAllRead(ctx, scope(v), s.d.Clock.Now())
}
