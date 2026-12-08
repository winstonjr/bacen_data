package store_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_cadastro/domain"
)

func baasRow(provedor, cliente, inicio, fim string) domain.SnapshotRow {
	raw := json.RawMessage(`{"CnpjInstituicaoFinanceira":"` + provedor + `","InstituicaoFinanceira":"PROVEDOR ` + provedor +
		`","CnpjTomadorDeServicos":"` + cliente + `","TomadorDeServicos":"CLIENTE ` + cliente +
		`","DataInicioVinculo":"` + inicio + `","DataFimVinculo":"` + fim + `"}`)
	h, _ := domain.CanonicalHash(raw)
	return domain.SnapshotRow{Key: provedor + "|" + cliente + "|" + inicio, CNPJRaiz: provedor, Raw: raw, Hash: h}
}

func TestViews_BaaSCurrent_A17(t *testing.T) {
	e := newEnv(t)
	yesterday := now.Add(-24 * time.Hour)
	_, err := e.st.SaveSnapshot(e.ctx, domain.SourceBaaS, []domain.SnapshotRow{
		baasRow("34337707", "11111111", "01/02/2024", "AINDA VIGENTE"),
		baasRow("34337707", "22222222", "05/06/2023", "14/11/2026"),
		baasRow("34337707", "33333333", "01/01/2022", "AINDA VIGENTE"), // gone from the latest snapshot
	}, yesterday)
	require.NoError(t, err)
	_, err = e.st.SaveSnapshot(e.ctx, domain.SourceBaaS, []domain.SnapshotRow{
		baasRow("34337707", "11111111", "01/02/2024", "AINDA VIGENTE"),
		baasRow("34337707", "22222222", "05/06/2023", "14/11/2026"),
	}, now)
	require.NoError(t, err)
	_, err = e.st.SaveSnapshot(e.ctx, domain.SourceDominios, []domain.SnapshotRow{snap("X|", "34337707", "1")}, now)
	require.NoError(t, err)

	rows, err := e.db.Read.QueryContext(e.ctx, `SELECT provedor_cnpj_raiz, provedor_nome, cliente_cnpj_raiz, cliente_nome,
		data_inicio, COALESCE(data_fim, '') FROM cad_baas_current ORDER BY cliente_cnpj_raiz`)
	require.NoError(t, err)
	defer rows.Close()
	var got [][6]string
	for rows.Next() {
		var r [6]string
		require.NoError(t, rows.Scan(&r[0], &r[1], &r[2], &r[3], &r[4], &r[5]))
		got = append(got, r)
	}
	assert.Equal(t, [][6]string{
		{"34337707", "PROVEDOR 34337707", "11111111", "CLIENTE 11111111", "2024-02-01", ""},
		{"34337707", "PROVEDOR 34337707", "22222222", "CLIENTE 22222222", "2023-06-05", "2026-11-14"},
	}, got)
}
