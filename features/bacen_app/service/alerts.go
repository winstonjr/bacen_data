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

// suggestions lists the one-click alerts for an account (§3.3, L7). The
// company ones need a company: operators' accounts have none.
func (s *Service) suggestions(ctx context.Context, companyRaiz string) ([]input.Suggestion, error) {
	var out []input.Suggestion
	if companyRaiz != "" {
		out = []input.Suggestion{
			{Key: "empresa", Name: "Minha empresa", Description: "Publicações que citam a empresa, eventos do cadastro e decisões do BCB no DOU."},
			{Key: "conglomerado", Name: "Meu conglomerado", Description: "O mesmo, incluindo o conglomerado prudencial."},
			{Key: "segmento", Name: "Mesmo segmento e porte", Description: "Decisões do BCB e eventos do cadastro de instituições do mesmo segmento e porte."},
		}
	}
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
	reg, err := s.registry(ctx)
	if err != nil {
		return p, err
	}
	if in := reg.byRaiz[v.CompanyRaiz]; in != nil {
		c := *in
		p.Company = &c
	}
	if p.Suggestions, err = s.suggestions(ctx, v.CompanyRaiz); err != nil {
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

// NewAlertForm implements input.Alerts: a new alert on the user's company.
func (s *Service) NewAlertForm(ctx context.Context, v *input.Viewer) (input.AlertForm, error) {
	a := domain.Alert{Frequency: domain.FreqImediato, Active: true,
		Rules: domain.Rules{Include: domain.Include{Mentions: true, Registry: true, DOU: true}}}
	if v.CompanyRaiz != "" {
		a.Rules.Institutions = []domain.InstRule{{Raiz: v.CompanyRaiz}}
	}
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

// CreateSuggested implements input.Alerts (L8).
func (s *Service) CreateSuggested(ctx context.Context, v *input.Viewer, key string) (int64, error) {
	if s.d.Alerts == nil {
		return 0, errNoAlerts
	}
	all := domain.Include{Mentions: true, Registry: true, DOU: true}
	a := domain.Alert{AccountID: v.AccountID, Frequency: domain.FreqImediato, Active: true}
	if v.CompanyRaiz == "" && !strings.HasPrefix(key, "feed:") {
		return 0, errors.New("esta conta não tem empresa")
	}
	switch {
	case key == "empresa":
		a.Name = "Minha empresa"
		a.Rules = domain.Rules{Institutions: []domain.InstRule{{Raiz: v.CompanyRaiz}}, Include: all}
	case key == "conglomerado":
		a.Name = "Meu conglomerado"
		a.Rules = domain.Rules{Institutions: []domain.InstRule{{Raiz: v.CompanyRaiz, Conglomerado: true}}, Include: all}
	case key == "segmento":
		reg, err := s.registry(ctx)
		if err != nil {
			return 0, err
		}
		in := reg.byRaiz[v.CompanyRaiz]
		if in == nil || in.Segmento == "" {
			return 0, errors.New("a empresa não tem segmento no cadastro")
		}
		a.Name = "Mesmo segmento e porte"
		attrs := domain.Attrs{Segments: []string{in.Segmento}}
		if in.Porte != "" {
			attrs.Sizes = []string{in.Porte}
		}
		// Segment AND size: two groups would be OR inside group 2, so the size
		// goes in through the segment filter's institutions instead.
		a.Rules = domain.Rules{Attrs: attrs, Include: domain.Include{Registry: true, DOU: true}}
		if in.Porte != "" {
			var roots []domain.InstRule
			for _, o := range reg.list {
				if o.Segmento == in.Segmento && o.Porte == in.Porte && o.EmFuncionamento {
					roots = append(roots, domain.InstRule{Raiz: o.Raiz})
				}
			}
			a.Rules = domain.Rules{Institutions: roots, Include: domain.Include{Registry: true, DOU: true}}
		}
	case strings.HasPrefix(key, "feed:"):
		f, ok, err := s.d.Feeds.CurrentFeed(ctx, strings.TrimPrefix(key, "feed:"))
		if err != nil {
			return 0, err
		}
		if !ok || f.Status != domain.StatusPublicado {
			return 0, errors.New("feed não encontrado")
		}
		a.Name, a.Rules = "Seguir "+f.Name, f.Rules
	default:
		return 0, errors.New("sugestão desconhecida")
	}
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
