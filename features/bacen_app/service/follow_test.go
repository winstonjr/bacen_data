package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_app/domain"
)

// docs/specs/bacen_app_alertas.md §12: L8, L18, L19, L20, L22.
func TestFollow(t *testing.T) {
	a := newAlertEnv(t, false)
	_, err := a.env.db.Write.ExecContext(a.ctx, `INSERT INTO t_cad_instituicao (cnpj_raiz, nome, em_funcionamento) VALUES ('12121212', 'SEM SEGMENTO S.A.', 1)`)
	require.NoError(t, err)
	v, _ := a.signUp("ana@example.com")

	// L8: this institution.
	bmp, existing, err := a.svc.Follow(a.ctx, v, "34337707", domain.FollowInstituicao)
	require.NoError(t, err)
	assert.False(t, existing)
	f, ok, err := a.svc.AlertForm(a.ctx, v, bmp)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, []domain.InstRule{{Raiz: "34337707"}}, f.Alert.Rules.Institutions)
	in := f.Alert.Rules.Include
	assert.True(t, in.Mentions && in.Registry && in.DOU)
	assert.Equal(t, domain.FreqImediato, f.Alert.Frequency)
	assert.False(t, f.Alert.Email)
	assert.True(t, f.Alert.Active)

	// L20: the same choice again returns the existing alert.
	again, existing, err := a.svc.Follow(a.ctx, v, "34337707", domain.FollowInstituicao)
	require.NoError(t, err)
	assert.True(t, existing)
	assert.Equal(t, bmp, again)

	// L18: with the conglomerado, only where there is one.
	_, _, err = a.svc.Follow(a.ctx, v, "34337707", domain.FollowConglomerado)
	assert.ErrorIs(t, err, domain.ErrCannotFollow, "BMP has no conglomerado in the fixtures")
	qi, existing, err := a.svc.Follow(a.ctx, v, "32402502", domain.FollowConglomerado)
	require.NoError(t, err)
	assert.False(t, existing)
	f, _, err = a.svc.AlertForm(a.ctx, v, qi)
	require.NoError(t, err)
	assert.Equal(t, "Conglomerado de "+domain.DisplayCase("QI SOCIEDADE DE CRÉDITO DIRETO S.A."), f.Alert.Name)
	assert.Equal(t, []domain.InstRule{{Raiz: "32402502", Conglomerado: true}}, f.Alert.Rules.Institutions)
	page, found, err := a.svc.Institution(a.ctx, "32402502", "")
	require.NoError(t, err)
	require.True(t, found)
	assert.True(t, page.HasConglomerado)
	page, _, err = a.svc.Institution(a.ctx, "34337707", "")
	require.NoError(t, err)
	assert.False(t, page.HasConglomerado)

	// L19: same segment and size: DOU and registry, the institutions of that
	// segment and size; not offered without a segment.
	seg, _, err := a.svc.Follow(a.ctx, v, "41592532", domain.FollowSegmento)
	require.NoError(t, err)
	f, _, err = a.svc.AlertForm(a.ctx, v, seg)
	require.NoError(t, err)
	assert.Equal(t, "Segmento e porte de "+domain.DisplayCase("TMB SOCIEDADE DE CRÉDITO DIRETO S.A."), f.Alert.Name)
	assert.False(t, f.Alert.Rules.Include.Mentions)
	assert.True(t, f.Alert.Rules.Include.Registry && f.Alert.Rules.Include.DOU)
	assert.Contains(t, f.Alert.Rules.Institutions, domain.InstRule{Raiz: "41592532"})
	_, _, err = a.svc.Follow(a.ctx, v, "12121212", domain.FollowSegmento)
	assert.ErrorIs(t, err, domain.ErrCannotFollow, "an institution without a segment")

	// Unknown institutions and kinds.
	_, _, err = a.svc.Follow(a.ctx, v, "12345678", domain.FollowInstituicao)
	assert.ErrorIs(t, err, domain.ErrCannotFollow)
	_, _, err = a.svc.Follow(a.ctx, v, "34337707", "outra")
	assert.ErrorIs(t, err, domain.ErrCannotFollow)

	// L22: many institutions per account; each alert is its own.
	_, _, err = a.svc.Follow(a.ctx, v, "62144175", domain.FollowInstituicao)
	require.NoError(t, err)
	p, err := a.svc.AlertsPage(a.ctx, v, 1, "")
	require.NoError(t, err)
	assert.Len(t, p.Alerts, 4)

	// Another account following the same institution gets its own alert.
	bia, _ := a.signUp("bia@example.com")
	other, existing, err := a.svc.Follow(a.ctx, bia, "34337707", domain.FollowInstituicao)
	require.NoError(t, err)
	assert.False(t, existing)
	assert.NotEqual(t, bmp, other)
}
