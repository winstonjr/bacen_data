package service_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
	"bacen/features/bacen_app/service"
)

func init() { service.BcryptCost = 4 } // bcrypt.MinCost: fast tests

type movingClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *movingClock) Now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *movingClock) set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }

type fakeMailer struct {
	on   bool
	fail int // fail this many sends first
	mu   sync.Mutex
	sent []string
}

func (m *fakeMailer) Enabled() bool { return m.on }
func (m *fakeMailer) Send(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail > 0 {
		m.fail--
		return errors.New("relay down")
	}
	m.sent = append(m.sent, to+"|"+subject+"|"+body)
	return nil
}

type alertEnv struct {
	*env
	clk  *movingClock
	mail *fakeMailer
	svc  *service.Service
}

func newAlertEnv(t *testing.T, mailOn bool) *alertEnv {
	e := newEnv(t)
	clk := &movingClock{t: time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)}
	m := &fakeMailer{on: mailOn}
	svc := service.New(service.Deps{Index: e.st, Reader: e.st, Feeds: e.st, Clock: clk, RegistryTTL: time.Hour,
		Accounts: e.st, Alerts: e.st, Outbox: e.st, Teams: e.st, Mailer: m, BaseURL: "https://monitor.example"})
	return &alertEnv{env: e, clk: clk, mail: m, svc: svc}
}

func tokenOf(t *testing.T, link string) string {
	t.Helper()
	_, tok, ok := strings.Cut(link, "token=")
	require.True(t, ok, link)
	return tok
}

// signUp creates an account in the back office and sets its password.
func (a *alertEnv) signUp(email string) (*input.Viewer, string) {
	a.t.Helper()
	_, link, errs, err := a.svc.CreateAccount(a.ctx, email, "Ana", 0, "")
	require.NoError(a.t, err)
	require.Empty(a.t, errs)
	session, problem, err := a.svc.SetPassword(a.ctx, tokenOf(a.t, link), "senha muito boa")
	require.NoError(a.t, err)
	require.Empty(a.t, problem)
	v, ok, err := a.svc.Viewer(a.ctx, session)
	require.NoError(a.t, err)
	require.True(a.t, ok)
	return v, session
}

// L1, L2, L3, L4, L16.
func TestAccountsAndSignIn(t *testing.T) {
	a := newAlertEnv(t, false)
	acc, link, errs, err := a.svc.CreateAccount(a.ctx, " Ana@Example.com ", "Ana", 0, "")
	require.NoError(t, err)
	require.Empty(t, errs)
	assert.Equal(t, "ana@example.com", acc.Email)
	assert.True(t, strings.HasPrefix(link, "https://monitor.example/app/definir-senha?token="))

	_, _, errs, err = a.svc.CreateAccount(a.ctx, "ana@example.com", "", 0, "")
	require.NoError(t, err)
	assert.Contains(t, errs, "email")
	assert.Contains(t, errs, "name")
	assert.Len(t, errs, 2, "accounts have no company field (§12)")
	list, err := a.svc.ListAccounts(a.ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.True(t, list[0].LastLoginAt.IsZero())

	tok := tokenOf(t, link)
	ok, err := a.svc.TokenValid(a.ctx, tok)
	require.NoError(t, err)
	assert.True(t, ok)
	_, problem, err := a.svc.SetPassword(a.ctx, tok, "curta")
	require.NoError(t, err)
	assert.NotEmpty(t, problem)
	session, problem, err := a.svc.SetPassword(a.ctx, tok, "senha muito boa")
	require.NoError(t, err)
	require.Empty(t, problem)
	require.NotEmpty(t, session)
	_, problem, err = a.svc.SetPassword(a.ctx, tok, "outra senha boa")
	require.NoError(t, err)
	assert.Contains(t, problem, "não é mais válido")

	v, ok, err := a.svc.Viewer(a.ctx, session)
	require.NoError(t, err)
	require.True(t, ok)
	assert.NotEmpty(t, v.CSRF)

	_, ok, err = a.svc.SignIn(a.ctx, "ANA@example.com", "senha muito boa")
	require.NoError(t, err)
	assert.True(t, ok)
	_, ok, err = a.svc.SignIn(a.ctx, "ninguem@example.com", "senha muito boa")
	require.NoError(t, err)
	assert.False(t, ok)

	for i := 0; i < domain.MaxFailedLogin; i++ {
		_, ok, err = a.svc.SignIn(a.ctx, "ana@example.com", "errada errada")
		require.NoError(t, err)
		assert.False(t, ok)
	}
	_, ok, err = a.svc.SignIn(a.ctx, "ana@example.com", "senha muito boa")
	require.NoError(t, err)
	assert.False(t, ok, "locked")
	a.clk.set(a.clk.Now().Add(domain.LockFor + time.Minute))
	_, ok, err = a.svc.SignIn(a.ctx, "ana@example.com", "senha muito boa")
	require.NoError(t, err)
	assert.True(t, ok, "unlocked after 15 minutes")

	require.NoError(t, a.svc.SignOut(a.ctx, session))
	_, ok, err = a.svc.Viewer(a.ctx, session)
	require.NoError(t, err)
	assert.False(t, ok)

	s2, ok, err := a.svc.SignIn(a.ctx, "ana@example.com", "senha muito boa")
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, a.svc.SetAccountActive(a.ctx, acc.ID, false))
	_, ok, err = a.svc.Viewer(a.ctx, s2)
	require.NoError(t, err)
	assert.False(t, ok, "deactivated: session gone")
	_, ok, err = a.svc.SignIn(a.ctx, "ana@example.com", "senha muito boa")
	require.NoError(t, err)
	assert.False(t, ok)

	reset, err := a.svc.ResetLink(a.ctx, acc.ID)
	require.NoError(t, err)
	assert.Contains(t, reset, "token=")
}

// L7, L8, L9, L10, L11, L12, L13.
func TestAlertsAndNotifications(t *testing.T) {
	a := newAlertEnv(t, false)
	e := a.env
	e.publish(parceiros())
	v, _ := a.signUp("ana@example.com")

	// L7: only custom feed suggestions; company ones are gone (§12).
	p, err := a.svc.AlertsPage(a.ctx, v, 1, "")
	require.NoError(t, err)
	var keys []string
	for _, s := range p.Suggestions {
		keys = append(keys, s.Key)
	}
	assert.Equal(t, []string{"feed:parceiros"}, keys)
	_, err = a.svc.CreateSuggested(a.ctx, v, "empresa")
	assert.Error(t, err)
	nf, err := a.svc.NewAlertForm(a.ctx, v)
	require.NoError(t, err)
	assert.Empty(t, nf.Alert.Rules.Institutions)

	// L8: follow from the institution page.
	id, existing, err := a.svc.Follow(a.ctx, v, "34337707", domain.FollowInstituicao)
	require.NoError(t, err)
	assert.False(t, existing)
	f, ok, err := a.svc.AlertForm(a.ctx, v, id)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, domain.DisplayCase("BMP SOCIEDADE DE CRÉDITO DIRETO S.A"), f.Alert.Name)
	assert.Equal(t, []domain.InstRule{{Raiz: "34337707"}}, f.Alert.Rules.Institutions)
	assert.True(t, f.Alert.Rules.Include.Mentions && f.Alert.Rules.Include.Registry && f.Alert.Rules.Include.DOU)

	// L11: documents from before the alert (04/12 is after the clock's 01/12,
	// so move the clock past them first) are not notified.
	a.clk.set(time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC))
	// The editor allows a second alert with the same rules (only "Acompanhar"
	// refuses duplicates, L-D8).
	second := f.Alert
	second.ID, second.Name = 0, "BMP de novo"
	id2, errs, err := a.svc.SaveAlert(a.ctx, v, second)
	require.NoError(t, err)
	require.Empty(t, errs)
	run, err := a.svc.RunAlerts(a.ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, run.Alerts)
	hits, err := a.svc.AlertsPage(a.ctx, v, 1, "")
	require.NoError(t, err)
	var fromFirst, fromSecond int
	for _, h := range hits.Hits {
		switch h.AlertID {
		case id:
			fromFirst++
		case id2:
			fromSecond++
		}
	}
	assert.Equal(t, 2, fromFirst, "alert of 01/12 sees the 03/12 and 04/12 comunicado/ato")
	assert.Zero(t, fromSecond, "alert of 07/12 sees nothing older than a day")
	pv, err := a.svc.PreviewAlert(a.ctx, v, f.Alert)
	require.NoError(t, err)
	assert.Positive(t, pv.Count, "the preview lists them")

	// L10: run again: nothing new; a new comunicado is notified once.
	run, err = a.svc.RunAlerts(a.ctx)
	require.NoError(t, err)
	assert.Zero(t, run.NewHits)
	_, err = e.db.Write.ExecContext(e.ctx, `INSERT INTO t_ft_documentos VALUES ('atosecomunicados','200010','Comunicado','46600',
'Comunicado Nº 46.600','2026-12-07T13:00:00Z','Novo.','<p>CNPJ 34.337.707.</p>','https://bcb/46600',0,0,0,NULL,'h10')`)
	require.NoError(t, err)
	_, err = a.svc.Index(a.ctx)
	require.NoError(t, err)
	run, err = a.svc.RunAlerts(a.ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, run.NewHits, "one per alert")
	run, err = a.svc.RunAlerts(a.ctx)
	require.NoError(t, err)
	assert.Zero(t, run.NewHits)
	p, err = a.svc.AlertsPage(a.ctx, v, 1, "")
	require.NoError(t, err)
	assert.Equal(t, "Comunicado nº 46.600", p.Hits[0].Label)
	assert.Contains(t, p.Hits[0].Reasons, "o CNPJ 34.337.707 está no texto")
	assert.Equal(t, "/app/documentos/atosecomunicados/200010", p.Hits[0].Link)

	// L12
	v, _, _ = a.svc.Viewer(a.ctx, mustSession(t, a))
	before := v.Unread
	require.NoError(t, a.svc.MarkRead(a.ctx, v, p.Hits[0].ID))
	v, _, _ = a.svc.Viewer(a.ctx, mustSession(t, a))
	assert.Equal(t, before-1, v.Unread)
	require.NoError(t, a.svc.MarkAllRead(a.ctx, v))
	v, _, _ = a.svc.Viewer(a.ctx, mustSession(t, a))
	assert.Zero(t, v.Unread)

	// L9: another user cannot see or change it.
	other, _ := a.signUp("bia@example.com")
	_, ok, err = a.svc.AlertForm(a.ctx, other, id)
	require.NoError(t, err)
	assert.False(t, ok)
	_, errs, err = a.svc.SaveAlert(a.ctx, other, domain.Alert{ID: id, Name: "x", Frequency: domain.FreqImediato,
		Rules: domain.Rules{Include: domain.Include{Mentions: true}}})
	assert.Error(t, err)
	assert.Empty(t, errs)

	// L8: edit frequency and e-mail.
	f.Alert.Frequency, f.Alert.Email = domain.FreqDiario, true
	_, errs, err = a.svc.SaveAlert(a.ctx, v, f.Alert)
	require.NoError(t, err)
	require.Empty(t, errs)
	f, _, err = a.svc.AlertForm(a.ctx, v, id)
	require.NoError(t, err)
	assert.Equal(t, domain.FreqDiario, f.Alert.Frequency)
	assert.True(t, f.Alert.Email)

	require.NoError(t, a.svc.DeleteAlert(a.ctx, v, id2))
	p, err = a.svc.AlertsPage(a.ctx, v, 1, "")
	require.NoError(t, err)
	assert.Len(t, p.Alerts, 1)
}

func mustSession(t *testing.T, a *alertEnv) string {
	t.Helper()
	s, ok, err := a.svc.SignIn(a.ctx, "ana@example.com", "senha muito boa")
	require.NoError(t, err)
	require.True(t, ok)
	return s
}

// L13, L14 (with a fake relay), L15.
func TestAlertEmails(t *testing.T) {
	a := newAlertEnv(t, false)
	e := a.env
	v, _ := a.signUp("ana@example.com")
	_, errs, err := a.svc.SaveAlert(a.ctx, v, domain.Alert{Name: "BMP já", Frequency: domain.FreqImediato, Email: true, Active: true,
		Rules: domain.Rules{Institutions: []domain.InstRule{{Raiz: "34337707"}}, Include: domain.Include{Mentions: true}}})
	require.NoError(t, err)
	require.Empty(t, errs)
	run, err := a.svc.RunAlerts(a.ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, run.NewHits)
	assert.Equal(t, 1, run.Queued)
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM app_email_outbox WHERE status = 'desativado' AND to_addr = 'ana@example.com'`))
	assert.Empty(t, a.mail.sent, "no network without SMTP")

	// With a relay that fails once: retried, then sent.
	a.mail.on, a.mail.fail = true, 1
	_, err = e.db.Write.ExecContext(e.ctx, `INSERT INTO t_ft_documentos VALUES ('atosecomunicados','200011','Comunicado','46601',
'Comunicado Nº 46.601','2026-12-05T13:00:00Z','Novo.','<p>CNPJ 34.337.707.</p>','https://bcb/46601',0,0,0,NULL,'h11')`)
	require.NoError(t, err)
	_, err = a.svc.Index(a.ctx)
	require.NoError(t, err)
	run, err = a.svc.RunAlerts(a.ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, run.Queued)
	assert.Zero(t, run.Sent)
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM app_email_outbox WHERE status = 'pendente' AND attempts = 1`))
	a.clk.set(a.clk.Now().Add(6 * time.Minute))
	run, err = a.svc.RunAlerts(a.ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, run.Sent)
	require.Len(t, a.mail.sent, 1)
	assert.Contains(t, a.mail.sent[0], "ana@example.com|[BACEN Monitor] BMP já: 1 novidade(s)|")
	assert.Contains(t, a.mail.sent[0], "https://monitor.example/app/documentos/atosecomunicados/200011")
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM app_email_outbox WHERE status = 'enviado'`))

	// L15: a daily alert; its matches go out in one digest at 08:00.
	_, errs, err = a.svc.SaveAlert(a.ctx, v, domain.Alert{Name: "TMB diário", Frequency: domain.FreqDiario, Email: true, Active: true,
		Rules: domain.Rules{Institutions: []domain.InstRule{{Raiz: "41592532"}}, Include: domain.Include{Mentions: true}}})
	require.NoError(t, err)
	require.Empty(t, errs)
	for i, day := range []string{"2026-12-01T16:00:00Z", "2026-12-01T17:00:00Z"} {
		_, err = e.db.Write.ExecContext(e.ctx, `INSERT INTO t_ft_documentos VALUES ('atosecomunicados',?, 'Comunicado', ?,
'Comunicado', ?, 'TMB.', '<p>TMB Sociedade de Crédito Direto S.A.</p>', 'https://bcb/x', 0, 0, 0, NULL, ?)`,
			"30000"+string(rune('0'+i)), "4700"+string(rune('0'+i)), day, "ht"+string(rune('0'+i)))
		require.NoError(t, err)
	}
	_, err = a.svc.Index(a.ctx)
	require.NoError(t, err)
	run, err = a.svc.RunAlerts(a.ctx) // 01/12 12:06 Brasília: hits created, digest not due before tomorrow 08:00
	require.NoError(t, err)
	assert.Equal(t, 2, run.NewHits)
	assert.Zero(t, e.count(`SELECT COUNT(*) FROM app_email_outbox WHERE kind = 'diario'`))
	a.clk.set(time.Date(2026, 12, 2, 11, 5, 0, 0, time.UTC)) // 08:05 Brasília
	_, err = a.svc.RunAlerts(a.ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM app_email_outbox WHERE kind = 'diario' AND status = 'enviado'`))
	digest := a.mail.sent[len(a.mail.sent)-1]
	assert.Contains(t, digest, "Resumo diário: 2 novidade(s)")
	a.clk.set(time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC))
	_, err = a.svc.RunAlerts(a.ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM app_email_outbox WHERE kind = 'diario'`), "once a day")
}
