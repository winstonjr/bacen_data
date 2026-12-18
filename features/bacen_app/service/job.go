package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
	"bacen/features/bacen_app/port/output"
)

// lateIndexWindow catches items indexed after the alert was created but
// published up to a day before (§3.5).
const lateIndexWindow = 24 * time.Hour

// Outbox statuses.
const (
	EmailPendente   = "pendente"
	EmailEnviado    = "enviado"
	EmailFalhou     = "falhou"
	EmailDesativado = "desativado"
)

// emailRetries are the waits after the first and second failed attempts.
var emailRetries = []time.Duration{5 * time.Minute, 30 * time.Minute}

// RunAlerts implements input.AlertJob: new matches become notifications, then
// immediate e-mails, digests and deliveries (L10–L15).
func (s *Service) RunAlerts(ctx context.Context) (input.AlertRun, error) {
	var run input.AlertRun
	if s.d.Alerts == nil {
		return run, nil
	}
	alerts, recipients, err := s.d.Alerts.ActiveAlerts(ctx)
	if err != nil {
		return run, err
	}
	now := s.d.Clock.Now()
	for _, a := range alerts {
		if err := ctx.Err(); err != nil {
			return run, err
		}
		run.Alerts++ // a team alert is evaluated once, not once per member (E7)
		items, err := s.evaluate(ctx, domain.CustomFeed{Name: a.Name, Rules: a.Rules}, a.From.Add(-lateIndexWindow), 0)
		if err != nil {
			return run, fmt.Errorf("alert %d: %w", a.ID, err)
		}
		hits := make([]output.Hit, 0, len(items))
		for _, it := range items {
			hits = append(hits, hitOf(it))
		}
		added, err := s.d.Alerts.AddHits(ctx, a.ID, hits, now)
		if err != nil {
			return run, err
		}
		run.NewHits += len(added)
		if err := s.d.Alerts.MarkAlertRun(ctx, a.ID, now); err != nil {
			return run, err
		}
		if a.Frequency != domain.FreqImediato || len(added) == 0 || s.d.Outbox == nil {
			continue
		}
		// One message per recipient: the owner, or each opted-in member (E9).
		for _, id := range a.EmailTo {
			acc, ok := recipients[id]
			if !ok {
				continue
			}
			subject := fmt.Sprintf("[BACEN Monitor] %s: %d novidade(s)", a.Name, len(added))
			if err := s.queue(ctx, acc, domain.FreqImediato, subject, s.emailBody(acc, map[string][]output.Hit{a.Name: added}), added, now); err != nil {
				return run, err
			}
			run.Queued++
		}
	}
	if s.d.Outbox != nil {
		n, err := s.digests(ctx, recipients, now)
		if err != nil {
			return run, err
		}
		run.Queued += n
		sent, failed, err := s.deliver(ctx, now)
		if err != nil {
			return run, err
		}
		run.Sent, run.Failed = sent, failed
	}
	return run, nil
}

func hitOf(it domain.Item) output.Hit {
	label := it.Label
	if it.Kind == domain.KindDOU && len(it.Institutions) > 0 {
		label += " · " + it.Institutions[0].Short
	}
	title := it.Title
	if it.Kind == domain.KindCadastro {
		label, title = it.Title, ""
	}
	return output.Hit{ItemKey: it.Key, Kind: it.Kind, ItemDate: it.Date, Label: label, Title: title, Link: it.Link,
		Reasons: strings.Join(it.Reasons, "; ")}
}

func (s *Service) queue(ctx context.Context, acc domain.Account, kind, subject, body string, hits []output.Hit, now time.Time) error {
	status := EmailDesativado
	if s.emailOn() {
		status = EmailPendente
	}
	if _, err := s.d.Outbox.QueueEmail(ctx, output.Email{AccountID: acc.ID, To: acc.Email, Subject: subject, Body: body,
		Kind: kind, Status: status}, now); err != nil {
		return err
	}
	ids := make([]int64, len(hits))
	for i, h := range hits {
		ids[i] = h.ID
	}
	return s.d.Alerts.MarkEmailed(ctx, acc.ID, ids, now)
}

// scopeOf is what an account reads when it is not the one asking: the alert
// job's recipients (the same rules as a signed-in viewer).
func (s *Service) scopeOf(ctx context.Context, accountID int64) (output.Scope, error) {
	sc := output.Scope{AccountID: accountID}
	if s.d.Teams == nil {
		return sc, nil
	}
	m, ok, err := s.d.Teams.Membership(ctx, accountID)
	if ok && m.TeamActive {
		sc.TeamID, sc.AddedAt = m.TeamID, m.AddedAt
	}
	return sc, err
}

// digests queues the daily and weekly e-mails that are due (L15), per
// recipient account across its personal and team alerts.
func (s *Service) digests(ctx context.Context, owners map[int64]domain.Account, now time.Time) (int, error) {
	ids := make([]int64, 0, len(owners))
	for id := range owners {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	queued := 0
	for _, id := range ids {
		acc := owners[id]
		sc, err := s.scopeOf(ctx, id)
		if err != nil {
			return queued, err
		}
		for _, freq := range []string{domain.FreqDiario, domain.FreqSemanal} {
			last, err := s.d.Outbox.LastDigest(ctx, acc.ID, freq)
			if err != nil {
				return queued, err
			}
			since, until, due := domain.DigestWindow(freq, now, last)
			if !due {
				continue
			}
			hits, err := s.d.Alerts.HitsForDigest(ctx, sc, freq, since)
			if err != nil {
				return queued, err
			}
			byAlert := map[string][]output.Hit{}
			var in []output.Hit
			for _, h := range hits {
				if h.CreatedAt.Before(until) {
					byAlert[h.AlertName] = append(byAlert[h.AlertName], h)
					in = append(in, h)
				}
			}
			if len(in) == 0 {
				continue
			}
			what := "Resumo diário"
			if freq == domain.FreqSemanal {
				what = "Resumo semanal"
			}
			subject := fmt.Sprintf("[BACEN Monitor] %s: %d novidade(s)", what, len(in))
			if err := s.queue(ctx, acc, freq, subject, s.emailBody(acc, byAlert), in, now); err != nil {
				return queued, err
			}
			queued++
		}
	}
	return queued, nil
}

// emailBody is the plain-text message: the items of each alert with links.
func (s *Service) emailBody(acc domain.Account, byAlert map[string][]output.Hit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Olá, %s.\n\n", acc.Name)
	names := make([]string, 0, len(byAlert))
	for n := range byAlert {
		names = append(names, n)
	}
	sort.Strings(names)
	base := strings.TrimRight(s.d.BaseURL, "/")
	for _, n := range names {
		fmt.Fprintf(&b, "%s\n%s\n", n, strings.Repeat("-", len([]rune(n))))
		for _, h := range byAlert[n] {
			fmt.Fprintf(&b, "%s · %s\n", domain.FormatDate(h.ItemDate), h.Label)
			if h.Title != "" {
				fmt.Fprintf(&b, "  %s\n", h.Title)
			}
			if h.Link != "" {
				link := h.Link
				if strings.HasPrefix(link, "/") {
					link = base + link
				}
				fmt.Fprintf(&b, "  %s\n", link)
			}
			if h.Reasons != "" {
				fmt.Fprintf(&b, "  por que aparece: %s\n", h.Reasons)
			}
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "Gerencie seus alertas em %s/app/alertas\n", base)
	return b.String()
}

// deliver sends the pending messages through the mailer (L14).
func (s *Service) deliver(ctx context.Context, now time.Time) (sent, failed int, err error) {
	if !s.emailOn() {
		return 0, 0, nil
	}
	due, err := s.d.Outbox.DueEmails(ctx, now, 50)
	if err != nil {
		return 0, 0, err
	}
	for _, e := range due {
		attempts := e.Attempts + 1
		sendErr := s.d.Mailer.Send(ctx, e.To, e.Subject, e.Body)
		switch {
		case sendErr == nil:
			err = s.d.Outbox.EmailResult(ctx, e.ID, EmailEnviado, "", attempts, time.Time{}, now)
			sent++
		case attempts <= len(emailRetries):
			s.d.Log.Warn("bacen_app: e-mail failed, will retry", "to", domain.MaskEmail(e.To), "err", sendErr)
			err = s.d.Outbox.EmailResult(ctx, e.ID, EmailPendente, sendErr.Error(), attempts, now.Add(emailRetries[attempts-1]), now)
		default:
			s.d.Log.Error("bacen_app: e-mail failed", "to", domain.MaskEmail(e.To), "err", sendErr)
			err = s.d.Outbox.EmailResult(ctx, e.ID, EmailFalhou, sendErr.Error(), attempts, time.Time{}, now)
			failed++
		}
		if err != nil {
			return sent, failed, err
		}
	}
	return sent, failed, nil
}
