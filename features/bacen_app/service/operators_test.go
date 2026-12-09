package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_app/service"
)

// bko_acesso K5, K6, K8 at the service level.
func TestOperators(t *testing.T) {
	service.BcryptCost = 4
	a := newAlertEnv(t, false)

	has, err := a.svc.HasOperator(a.ctx)
	require.NoError(t, err)
	assert.False(t, has, "empty database has no operator")

	// K6: the first operator from the command line, with no company.
	link, created, errs, err := a.svc.EnsureOperator(a.ctx, "op@example.com", "Op")
	require.NoError(t, err)
	require.Empty(t, errs)
	assert.True(t, created)
	assert.Contains(t, link, "/app/definir-senha?token=")
	has, err = a.svc.HasOperator(a.ctx)
	require.NoError(t, err)
	assert.True(t, has)

	session, problem, err := a.svc.SetPassword(a.ctx, tokenOf(t, link), "senha muito boa")
	require.NoError(t, err)
	require.Empty(t, problem)
	op, ok, err := a.svc.Viewer(a.ctx, session)
	require.NoError(t, err)
	require.True(t, ok)
	assert.True(t, op.Bko)
	assert.Empty(t, op.CompanyRaiz, "operators are not from a supervised institution")

	// Without a company, /app/alertas offers no company suggestions and the
	// new-alert form starts with no institution.
	page, err := a.svc.AlertsPage(a.ctx, op, 1)
	require.NoError(t, err)
	assert.Nil(t, page.Company)
	for _, sg := range page.Suggestions {
		assert.NotContains(t, []string{"empresa", "conglomerado", "segmento"}, sg.Key)
	}
	form, err := a.svc.NewAlertForm(a.ctx, op)
	require.NoError(t, err)
	assert.Empty(t, form.Alert.Rules.Institutions)
	_, err = a.svc.CreateSuggested(a.ctx, op, "empresa")
	assert.Error(t, err)

	// Running it again for an account with a password only grants, no link.
	link, created, errs, err = a.svc.EnsureOperator(a.ctx, "OP@example.com", "")
	require.NoError(t, err)
	assert.Empty(t, errs)
	assert.False(t, created)
	assert.Empty(t, link)

	// Validation is the same as /bko/contas.
	_, _, errs, err = a.svc.EnsureOperator(a.ctx, "nao-e-email", "X")
	require.NoError(t, err)
	assert.Contains(t, errs, "email")

	// K5: grant, revoke, and no self-revoke.
	ana, _ := a.signUp("ana@example.com", "34337707")
	assert.False(t, ana.Bko)
	require.NoError(t, a.svc.SetOperator(a.ctx, op.AccountID, ana.AccountID, true))
	list, err := a.svc.ListAccounts(a.ctx)
	require.NoError(t, err)
	for _, acc := range list {
		assert.True(t, acc.Bko, acc.Email)
	}
	require.NoError(t, a.svc.SetOperator(a.ctx, op.AccountID, ana.AccountID, false))
	assert.ErrorIs(t, a.svc.SetOperator(a.ctx, op.AccountID, op.AccountID, false), service.ErrSelfRevoke)

	// A deactivated operator does not count.
	require.NoError(t, a.svc.SetAccountActive(a.ctx, op.AccountID, false))
	has, err = a.svc.HasOperator(a.ctx)
	require.NoError(t, err)
	assert.False(t, has)
	_, _, errs, err = a.svc.EnsureOperator(a.ctx, "op@example.com", "Op")
	require.NoError(t, err)
	assert.Contains(t, errs, "email", "inactive accounts are not re-enabled silently")

	// K8: audit entries, newest first.
	require.NoError(t, a.svc.RecordBkoAction(a.ctx, op.AccountID, "POST /bko/contas/criar", "conta 2"))
	require.NoError(t, a.svc.RecordBkoAction(a.ctx, op.AccountID, "POST /bko/feeds-personalizados/salvar", "parceiros"))
	audit, err := a.svc.RecentAudit(a.ctx)
	require.NoError(t, err)
	require.Len(t, audit, 2)
	assert.Equal(t, "parceiros", audit[0].Object)
	assert.Equal(t, "Op", audit[0].Account)
}
