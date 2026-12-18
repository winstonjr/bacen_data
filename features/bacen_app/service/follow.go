package service

import (
	"context"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
)

// Follow implements input.Alerts (L8, L18–L20): it creates an alert on one
// institution, or returns the viewer's existing alert with the same rules.
func (s *Service) Follow(ctx context.Context, v *input.Viewer, raiz, kind string) (int64, bool, error) {
	if s.d.Alerts == nil {
		return 0, false, errNoAlerts
	}
	reg, err := s.registry(ctx)
	if err != nil {
		return 0, false, err
	}
	in := reg.byRaiz[raiz]
	if in == nil {
		return 0, false, domain.ErrCannotFollow
	}
	nome := domain.DisplayCase(in.Nome)
	all := domain.Include{Mentions: true, Registry: true, DOU: true}
	a := domain.Alert{AccountID: v.AccountID, Frequency: domain.FreqImediato, Active: true}
	switch kind {
	case domain.FollowInstituicao:
		a.Name = nome
		a.Rules = domain.Rules{Institutions: []domain.InstRule{{Raiz: raiz}}, Include: all}
	case domain.FollowConglomerado:
		has, err := s.hasConglomerado(ctx, raiz)
		if err != nil {
			return 0, false, err
		}
		if !has {
			return 0, false, domain.ErrCannotFollow
		}
		a.Name = "Conglomerado de " + nome
		a.Rules = domain.Rules{Institutions: []domain.InstRule{{Raiz: raiz, Conglomerado: true}}, Include: all}
	case domain.FollowSegmento:
		if in.Segmento == "" {
			return 0, false, domain.ErrCannotFollow
		}
		a.Name = "Segmento e porte de " + nome
		include := domain.Include{Registry: true, DOU: true}
		a.Rules = domain.Rules{Attrs: domain.Attrs{Segments: []string{in.Segmento}}, Include: include}
		if in.Porte != "" {
			// Segment AND size: two attributes would be OR inside group 2, so
			// the institutions of that segment and size go in by root instead
			// (a snapshot at creation; §11).
			var roots []domain.InstRule
			for _, o := range reg.list {
				if o.Segmento == in.Segmento && o.Porte == in.Porte && o.EmFuncionamento {
					roots = append(roots, domain.InstRule{Raiz: o.Raiz})
				}
			}
			a.Rules = domain.Rules{Institutions: roots, Include: include}
		}
	default:
		return 0, false, domain.ErrCannotFollow
	}
	mine, err := s.d.Alerts.Alerts(ctx, scope(v), "")
	if err != nil {
		return 0, false, err
	}
	for _, m := range mine {
		// L-D8 per owner: "Acompanhar" creates a personal alert, so only the
		// viewer's personal alerts count as the same one (equipes §3.3).
		if m.TeamID == 0 && domain.SameRules(m.Rules, a.Rules) {
			return m.ID, true, nil
		}
	}
	id, err := s.d.Alerts.SaveAlert(ctx, scope(v), a, s.d.Clock.Now())
	return id, false, err
}

// hasConglomerado reports whether the root has other members in its
// prudential conglomerado.
func (s *Service) hasConglomerado(ctx context.Context, raiz string) (bool, error) {
	members, err := s.d.Reader.ConglomeradoMembers(ctx, raiz)
	return len(members) > 0, err // members exclude the root itself
}
