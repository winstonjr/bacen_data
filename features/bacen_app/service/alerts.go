package service

import (
	"context"
	"errors"
	"strings"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
)

var errNoAlerts = errors.New("bacen_app: alerts are not configured")

func (s *Service) emailOn() bool { return s.d.Mailer != nil && s.d.Mailer.Enabled() }

// suggestions lists the one-click alerts (§3.3, L7): one per published custom
// feed. Institutions are followed from their own page (§12).
func (s *Service) suggestions(ctx context.Context) ([]input.Suggestion, error) {
	var out []input.Suggestion
	feeds, err := s.d.Feeds.CurrentFeeds(ctx)
	if err != nil {
		return nil, err
	}
	for _, f := range feeds {
		if f.Status == domain.StatusPublicado {
			out = append(out, input.Suggestion{Key: "feed:" + f.Slug, Name: "Seguir " + f.Name, Description: f.Description})
		}
	}
	return out, nil
}

// AlertsPage implements input.Alerts.
func (s *Service) AlertsPage(ctx context.Context, v *input.Viewer, pg int) (input.AlertsPage, error) {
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
	if p.Suggestions, err = s.suggestions(ctx); err != nil {
		return p, err
	}
	if p.Alerts, err = s.d.Alerts.Alerts(ctx, v.AccountID); err != nil {
		return p, err
	}
	hits, err := s.d.Alerts.Hits(ctx, v.AccountID, PageSize+1, (pg-1)*PageSize)
	if err != nil {
		return p, err
	}
	p.HasMore = len(hits) > PageSize
	p.Hits = hits[:min(len(hits), PageSize)]
	p.Page, p.EmailOn = pg, s.emailOn()
	return p, nil
}

func (s *Service) alertForm(ctx context.Context, a domain.Alert) (input.AlertForm, error) {
	f := input.AlertForm{Alert: a, EmailOn: s.emailOn()}
	var err error
	if f.Shell, err = s.Shell(ctx); err != nil {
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
	return s.alertForm(ctx, a)
}

// AlertForm implements input.Alerts (L9: only the owner's).
func (s *Service) AlertForm(ctx context.Context, v *input.Viewer, id int64) (input.AlertForm, bool, error) {
	if s.d.Alerts == nil {
		return input.AlertForm{}, false, errNoAlerts
	}
	a, ok, err := s.d.Alerts.Alert(ctx, v.AccountID, id)
	if err != nil || !ok {
		return input.AlertForm{}, ok, err
	}
	f, err := s.alertForm(ctx, a)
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
	return a
}

// SaveAlert implements input.Alerts (L8).
func (s *Service) SaveAlert(ctx context.Context, v *input.Viewer, a domain.Alert) (int64, domain.FieldErrors, error) {
	if s.d.Alerts == nil {
		return 0, nil, errNoAlerts
	}
	a = cleanAlert(a)
	a.AccountID = v.AccountID
	if errs := domain.ValidateAlert(a); len(errs) > 0 {
		return 0, errs, nil
	}
	if a.ID != 0 {
		if _, ok, err := s.d.Alerts.Alert(ctx, v.AccountID, a.ID); err != nil || !ok {
			if err == nil {
				err = errors.New("alerta não encontrado")
			}
			return 0, nil, err
		}
	}
	id, err := s.d.Alerts.SaveAlert(ctx, a, s.d.Clock.Now())
	return id, nil, err
}

// CreateSuggested implements input.Alerts (L7): a copy of a published custom
// feed's rules, as an alert.
func (s *Service) CreateSuggested(ctx context.Context, v *input.Viewer, key string) (int64, error) {
	if s.d.Alerts == nil {
		return 0, errNoAlerts
	}
	slug, ok := strings.CutPrefix(key, "feed:")
	if !ok {
		return 0, errors.New("sugestão desconhecida")
	}
	f, ok, err := s.d.Feeds.CurrentFeed(ctx, slug)
	if err != nil {
		return 0, err
	}
	if !ok || f.Status != domain.StatusPublicado {
		return 0, errors.New("feed não encontrado")
	}
	a := domain.Alert{AccountID: v.AccountID, Name: "Seguir " + f.Name, Rules: f.Rules,
		Frequency: domain.FreqImediato, Active: true}
	return s.d.Alerts.SaveAlert(ctx, a, s.d.Clock.Now())
}

// DeleteAlert implements input.Alerts.
func (s *Service) DeleteAlert(ctx context.Context, v *input.Viewer, id int64) error {
	if s.d.Alerts == nil {
		return errNoAlerts
	}
	return s.d.Alerts.DeleteAlert(ctx, v.AccountID, id, s.d.Clock.Now())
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
	return s.d.Alerts.MarkRead(ctx, v.AccountID, hitID, s.d.Clock.Now())
}

// MarkAllRead implements input.Alerts.
func (s *Service) MarkAllRead(ctx context.Context, v *input.Viewer) error {
	if s.d.Alerts == nil {
		return errNoAlerts
	}
	return s.d.Alerts.MarkAllRead(ctx, v.AccountID, s.d.Clock.Now())
}
