package service_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
	"bacen/features/bacen_app/port/output"
	"bacen/features/bacen_app/service"
	"bacen/features/bacen_app/store"
	"bacen/features/shared/sqlite"
)

// TestLiveAlertJob times the alert job on a copy of the live DB (local only):
// BACEN_APP_LIVE_DB=<copy> go test ./features/bacen_app/service -run TestLiveAlertJob -v
func TestLiveAlertJob(t *testing.T) {
	path := os.Getenv("BACEN_APP_LIVE_DB")
	if path == "" {
		t.Skip("BACEN_APP_LIVE_DB not set")
	}
	service.BcryptCost = 4
	ctx := context.Background()
	db, err := sqlite.Open(ctx, path)
	require.NoError(t, err)
	defer db.Close()
	st := store.New(db)
	require.NoError(t, st.Migrate(ctx))
	svc := service.New(service.Deps{Index: st, Reader: st, Feeds: st, Clock: realClock{}, Accounts: st, Alerts: st,
		Outbox: st, Mailer: &fakeMailer{}})
	_, err = svc.Index(ctx)
	require.NoError(t, err)
	_, link, errs, err := svc.CreateAccount(ctx, "perf@example.com", "Perf", 0, "")
	require.NoError(t, err)
	require.Empty(t, errs)
	session, _, err := svc.SetPassword(ctx, tokenOf(t, link), "senha muito boa")
	require.NoError(t, err)
	v, _, err := svc.Viewer(ctx, session)
	require.NoError(t, err)
	roots := []string{"34337707", "32402502", "11581339", "65815966", "39676772", "00000000", "60746948", "90400888"}
	for i := 0; i < 100; i++ {
		var a domain.Alert
		switch i % 4 {
		case 0:
			a = domain.Alert{Rules: domain.Rules{Institutions: []domain.InstRule{{Raiz: roots[i%len(roots)], Conglomerado: true}},
				Include: domain.Include{Mentions: true, Registry: true, DOU: true}}}
		case 1:
			a = domain.Alert{Rules: domain.Rules{Attrs: domain.Attrs{CreditoTrabalhador: true}, Include: domain.Include{DOU: true, DOUTipos: []string{"capital"}}}}
		case 2:
			a = domain.Alert{Rules: domain.Rules{Keywords: []string{"liquidação extrajudicial"}, Include: domain.Include{Mentions: true}}}
		default:
			a = domain.Alert{Rules: domain.Rules{Attrs: domain.Attrs{Sizes: []string{"S5"}}, Include: domain.Include{Registry: true, DOU: true}}}
		}
		a.Name, a.Frequency, a.Active, a.Email = fmt.Sprintf("perf %d", i), domain.FreqImediato, true, i%2 == 0
		_, errs, err := svc.SaveAlert(ctx, v, a)
		require.NoError(t, err)
		require.Empty(t, errs)
	}
	// Created now, so look back 30 days to make the first run do real work.
	_, err = db.Write.Exec(`UPDATE app_alerts SET created_at = ?`, time.Now().AddDate(0, 0, -30).UTC().Format(time.RFC3339))
	require.NoError(t, err)
	start := time.Now()
	run, err := svc.RunAlerts(ctx)
	require.NoError(t, err)
	t.Logf("first run: %+v in %s", run, time.Since(start))
	start = time.Now()
	run, err = svc.RunAlerts(ctx)
	require.NoError(t, err)
	t.Logf("second run: %+v in %s", run, time.Since(start))
	_ = input.AlertRun{}

	// bacen_app_equipes §5: the unread count stays under 20 ms with 1,000
	// hits per account, half of them read (one delivery row each).
	var hits int
	require.NoError(t, db.Read.QueryRow(`SELECT COUNT(*) FROM app_alert_hits`).Scan(&hits))
	for i := hits; i < 1000; i++ {
		now := time.Now().UTC().Format(time.RFC3339)
		_, err = db.Write.Exec(`INSERT INTO app_alert_hits (alert_id, item_key, kind, item_date, label, created_at)
VALUES ((SELECT MIN(alert_id) FROM app_alerts), ?, 'atos', ?, 'perf', ?)`, fmt.Sprintf("perf:%d", i), now, now)
		require.NoError(t, err)
	}
	_, err = db.Write.Exec(`INSERT OR IGNORE INTO app_alert_deliveries (hit_id, account_id, read_at)
SELECT hit_id, ?, ? FROM app_alert_hits WHERE hit_id % 2 = 0`, v.AccountID, time.Now().UTC().Format(time.RFC3339))
	require.NoError(t, err)
	const rounds = 20
	start = time.Now()
	var unread int
	for i := 0; i < rounds; i++ {
		unread, err = st.Unread(ctx, output.Scope{AccountID: v.AccountID})
		require.NoError(t, err)
	}
	per := time.Since(start) / rounds
	t.Logf("unread count: %d in %s per call", unread, per)
	require.Less(t, per, 20*time.Millisecond)
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
