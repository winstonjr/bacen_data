package parse

import (
	"archive/zip"
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"bacen/features/bacen_cadastro/domain"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	return b
}

func sedes(t *testing.T, name string) ([]domain.Sede, Meta) {
	t.Helper()
	rows, meta, err := Sedes(fixture(t, name))
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	return rows, meta
}

func congl(t *testing.T, name, period string) ([]domain.Conglomerado, Meta) {
	t.Helper()
	rows, meta, err := Conglomerados(fixture(t, name), period)
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	return rows, meta
}

func sedeByRaiz(rows []domain.Sede, raiz string) *domain.Sede {
	for i := range rows {
		if rows[i].CNPJRaiz == raiz {
			return &rows[i]
		}
	}
	return nil
}

// zipOf builds a ZIP with the given entries.
func zipOf(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, b := range entries {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write(b)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// xlsxOf builds an .xlsx whose first sheet holds rows (numbers stay numbers).
func xlsxOf(t *testing.T, rows [][]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	for i, r := range rows {
		cell, err := excelize.CoordinatesToCellName(1, i+1)
		require.NoError(t, err)
		require.NoError(t, f.SetSheetRow("Sheet1", cell, &r))
	}
	var buf bytes.Buffer
	require.NoError(t, f.Write(&buf))
	return buf.Bytes()
}

func TestSedes_ModernXLSX_K08(t *testing.T) {
	rows, meta := sedes(t, "202610SOCIEDADES.zip")
	assert.Equal(t, "2026-10-30", meta.Posicao)
	assert.Equal(t, "202610SOCIEDADES.xlsx", meta.Entry)
	tmb := sedeByRaiz(rows, "65815966")
	require.NotNil(t, tmb, "TMB row")
	assert.Equal(t, "TMB SOCIEDADE DE CRÉDITO DIRETO S.A.", tmb.Nome)
	assert.Equal(t, "Sociedade de Crédito Direto", tmb.Segmento)
	assert.Equal(t, "2026-10-30", tmb.Posicao)
	assert.Equal(t, "Plan1", tmb.Sheet)
	for _, r := range rows {
		for _, v := range []string{r.CNPJRaiz, r.Nome, r.Segmento, r.Endereco, r.Complemento, r.Bairro, r.CEP,
			r.Municipio, r.UF, r.DDD, r.Telefone, r.Email, r.Site, r.MunicipioIBGE} {
			assert.Equal(t, strings.TrimSpace(v), v, "row %d", r.RowNo)
		}
		assert.Len(t, r.CNPJRaiz, 8, "row %d", r.RowNo)
		assert.Empty(t, r.Flags, "row %d", r.RowNo)
	}
	// The "FONTE: …" footer and blank lines are not rows.
	assert.NotContains(t, rows[len(rows)-1].CNPJRaiz, "FONTE")
	assert.Equal(t, 0, meta.CNPJInvalid)
}

func TestSedes_OldXLS_K09(t *testing.T) {
	rows, meta := sedes(t, "200709SOCIEDADES.zip")
	assert.True(t, strings.HasPrefix(meta.Posicao, "2007-09-"), meta.Posicao)
	for _, r := range rows {
		assert.Len(t, r.CNPJRaiz, 8)
		assert.NotEmpty(t, r.Nome)
		assert.NotEmpty(t, r.Segmento)
	}
	bem := sedeByRaiz(rows, "00066670") // stored as the number 66670
	require.NotNil(t, bem)
	assert.Equal(t, "06029900", bem.CEP, "numeric CEP gets its leading zero back")
	assert.True(t, strings.HasSuffix(bem.Email, "@BRADESCO.COM.BR"))
}

func TestSedes_OldBancosColumns(t *testing.T) {
	rows, meta := sedes(t, "200709BANCOS.zip")
	// "03.9.2007": single-digit month.
	assert.Equal(t, "2007-09-03", meta.Posicao)
	arbi := sedeByRaiz(rows, "54403563")
	require.NotNil(t, arbi)
	assert.Equal(t, "213", arbi.CodCompensacao)
	assert.Equal(t, "SIM", arbi.CarteiraComercial)
	// EMAIL + ENDEREÇO ELETRÔNICO: the latter is the website here.
	assert.Equal(t, "WWW.BANCOARBI.COM.BR", arbi.Site)
	assert.True(t, strings.HasSuffix(arbi.Email, "@BANCOARBI.COM.BR"))
}

func TestSedes_Cooperativas_K12(t *testing.T) {
	rows, _ := sedes(t, "202610COOPERATIVAS.zip")
	// Centrais and some singulares leave criterio/categoria/filiacao blank;
	// every row has classe and most have the rest.
	var crit, cat, fil int
	for _, r := range rows {
		assert.NotEmpty(t, r.Classe, "row %d", r.RowNo)
		crit += min(len(r.CriterioAssociacao), 1)
		cat += min(len(r.CategoriaCoop), 1)
		fil += min(len(r.Filiacao), 1)
	}
	for _, n := range []int{crit, cat, fil} {
		assert.Greater(t, n, len(rows)/2)
	}
	r := sedeByRaiz(rows, "00068987")
	require.NotNil(t, r)
	assert.Equal(t, "Singular", r.Classe)
	assert.Equal(t, "Livre Admissão", r.CriterioAssociacao)
	assert.Equal(t, "Clássica", r.CategoriaCoop)
	assert.Equal(t, "CCC MINAS GERAIS - CREDIMINAS", r.Filiacao)
	assert.Equal(t, "3103504", r.MunicipioIBGE)
}

func TestSedes_SeveralSheets(t *testing.T) {
	rows, meta := sedes(t, "201212COOPERATIVAS.zip")
	bySheet := map[string]int{}
	for _, r := range rows {
		bySheet[r.Sheet]++
		assert.Equal(t, meta.Posicao, r.Posicao, "the SCM sheet has no Posição; it takes the file's")
	}
	assert.Equal(t, 39, bySheet["SCM"])
	assert.Greater(t, bySheet["Plan1"], 1000)
	assert.Equal(t, "2012-12-28", meta.Posicao)
	coop := sedeByRaiz(rows, "00058338")
	require.NotNil(t, coop)
	assert.Equal(t, "Plan1", coop.Sheet)
	assert.Equal(t, "Crédito Rural", coop.TipoCooperativa)
	assert.Equal(t, "Singular", coop.Classe)
}

func TestConglomerados_HeadersAcrossYears_K10_K11(t *testing.T) {
	for _, tc := range []struct{ file, period string }{
		{"201904CONGLOMERADOS.zip", "201904"}, // NOME CONGLOMERADO / CNPJ / DATA INÍCIO, xls
		{"202212CONGLOMERADOS.zip", "202212"}, // CNPJ PARTIC / DT. INICIO, xlsx
		{"102026CONGLOMERADO.zip", "202610"},  // CNPJ PARTICIPANTE / DATA INÍCIO
	} {
		t.Run(tc.file, func(t *testing.T) {
			rows, _ := congl(t, tc.file, tc.period)
			abc := rows[0]
			assert.NotEmpty(t, abc.Conglomerado)
			assert.NotEmpty(t, abc.Participante)
			assert.Len(t, abc.CNPJRaiz, 8)
			assert.Regexp(t, `^\d{4}-\d{2}-\d{2}$`, abc.DataInicio)
			for _, r := range rows {
				assert.NotContains(t, r.Flags, domain.FlagDateInvalid, "row %d", r.RowNo)
			}
		})
	}
	rows, _ := congl(t, "201904CONGLOMERADOS.zip", "201904")
	assert.Equal(t, "ABC-BRASIL", rows[0].Conglomerado)
	assert.Equal(t, "1988-06-01", rows[0].DataInicio, "Excel serial 32295")
	var marsau *domain.Conglomerado
	for i := range rows {
		if rows[i].Participante == "MARSAU URUGUAY HOLDINGS S.A." {
			marsau = &rows[i]
		}
	}
	require.NotNil(t, marsau)
	assert.Equal(t, "05717134", marsau.CNPJRaiz, "numeric 5717134 is padded (K11)")
}

func TestConglomerados_TypeByPeriod_K13(t *testing.T) {
	fin, _ := congl(t, "202212CONGLOMERADOS.zip", "202212")
	pru, _ := congl(t, "102026CONGLOMERADO.zip", "202301")
	assert.Equal(t, domain.ConglomeradoFinanceiro, fin[0].TipoConglomerado)
	assert.Equal(t, domain.ConglomeradoPrudencial, pru[0].TipoConglomerado)
}

func TestConglomerados_ForeignParticipantsWithoutCNPJ(t *testing.T) {
	rows, meta := congl(t, "102026CONGLOMERADO.zip", "202610")
	assert.Equal(t, 0, meta.CNPJInvalid)
	assert.Positive(t, meta.NoCNPJ)
	n := 0
	for _, r := range rows {
		if r.CNPJRaiz == "" {
			n++
			assert.Equal(t, []string{domain.FlagNoCNPJ}, r.Flags)
			assert.NotEmpty(t, r.Participante)
		}
	}
	assert.Equal(t, meta.NoCNPJ, n)
}

func TestSedes_UnknownColumnKept_K14(t *testing.T) {
	x := xlsxOf(t, [][]any{
		{"BANCO CENTRAL DO BRASIL - BACEN"},
		{"Posição: 30.10.2026"},
		{},
		{"CNPJ", "NOME INSTITUIÇÃO", "SEGMENTO", "NOVA COLUNA", ""},
		{"00.000.000", "  BANCO  DO BRASIL S.A. ", "Banco Múltiplo", "valor novo", "ignored: no header"},
		{5717134, "OUTRO", "", "", ""},
		{"12AB", "CNPJ ESTRANHO"},
		{},
		{"FONTE: INSTITUIÇÕES FINANCEIRAS"},
	})
	rows, meta, err := Sedes(zipOf(t, map[string][]byte{"202610X.xlsx": x}))
	require.NoError(t, err)
	require.Len(t, rows, 3)
	assert.Equal(t, map[string]string{"NOVA COLUNA": "valor novo"}, rows[0].Extra)
	assert.Equal(t, "BANCO DO BRASIL S.A.", rows[0].Nome, "trimmed, inner spaces collapsed")
	assert.Equal(t, 5, rows[0].RowNo)
	assert.Nil(t, rows[1].Extra)
	assert.Equal(t, "05717134", rows[1].CNPJRaiz)
	assert.Equal(t, "12AB", rows[2].CNPJRaiz)
	assert.Equal(t, []string{domain.FlagCNPJInvalid}, rows[2].Flags)
	assert.Equal(t, 1, meta.CNPJInvalid)
	assert.Equal(t, "2026-10-30", meta.Posicao)
}

func TestFindPosicao(t *testing.T) {
	for in, want := range map[string]string{
		"Posição: 30.10.2026": "2026-10-30",
		"Posição: 03.9.2007":  "2007-09-03",
		"Posição: 31,03,2026": "2026-03-31",
		"POSICAO 01/02/2020":  "2020-02-01",
		"Posição: 32.13.2020": "",
		"Posição:":            "",
	} {
		assert.Equal(t, want, findPosicao([][]string{{"BANCO CENTRAL"}, {in}}), in)
	}
}

func TestSedes_NoPosicao(t *testing.T) {
	x := xlsxOf(t, [][]any{{"CNPJ", "NOME"}, {"1", "A"}})
	rows, meta, err := Sedes(zipOf(t, map[string][]byte{"a.xlsx": x}))
	require.NoError(t, err)
	assert.Equal(t, "", meta.Posicao)
	assert.Equal(t, "", rows[0].Posicao)
}

func TestReadZip_Unparseable_K15(t *testing.T) {
	x := xlsxOf(t, [][]any{{"CNPJ", "NOME"}, {"1", "A"}})
	for name, z := range map[string][]byte{
		"no spreadsheet":  zipOf(t, map[string][]byte{"readme.txt": []byte("x")}),
		"two":             zipOf(t, map[string][]byte{"a.xlsx": x, "b.xls": x}),
		"not a zip":       []byte("<html>error</html>"),
		"corrupt xls":     zipOf(t, map[string][]byte{"a.xls": []byte("not biff")}),
		"corrupt xlsx":    zipOf(t, map[string][]byte{"a.xlsx": []byte("not ooxml")}),
		"no header":       zipOf(t, map[string][]byte{"a.xlsx": xlsxOf(t, [][]any{{"FOO", "BAR"}, {"1", "2"}})}),
		"missing nome":    zipOf(t, map[string][]byte{"a.xlsx": xlsxOf(t, [][]any{{"CNPJ", "SEGMENTO"}, {"1", "2"}})}),
		"wrong layout":    fixture(t, "201904CONGLOMERADOS.zip"),
		"duplicate field": zipOf(t, map[string][]byte{"a.xlsx": xlsxOf(t, [][]any{{"CNPJ", "NOME", "NOME DA INSTITUIÇÃO"}})}),
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := Sedes(z)
			assert.Error(t, err)
		})
	}
	_, _, err := Sedes(zipOf(t, map[string][]byte{"readme.txt": []byte("x")}))
	assert.ErrorIs(t, err, ErrNoSpreadsheet)
	_, _, err = Conglomerados(fixture(t, "202610BANCOS.zip"), "202610")
	assert.ErrorIs(t, err, ErrNoHeader)
}

func TestReadZip_ExtraEntriesIgnored(t *testing.T) {
	x := xlsxOf(t, [][]any{{"CNPJ", "NOME"}, {"1", "A"}})
	z := zipOf(t, map[string][]byte{"200803SOCIEDADES.xlsx": x, "201201.zip": []byte("nested"), "201202.zip": []byte("nested")})
	rows, meta, err := Sedes(z)
	require.NoError(t, err)
	assert.Len(t, rows, 1)
	assert.Equal(t, 2, meta.ExtraEntries)
	assert.Equal(t, "200803SOCIEDADES.xlsx", meta.Entry)
}

func TestParseDate(t *testing.T) {
	for in, want := range map[string]string{
		"32295":               "1988-06-01",
		"45483":               "2024-07-10",
		"45483.0":             "2024-07-10",
		"01/06/1988":          "1988-06-01",
		"1.6.1988":            "1988-06-01",
		"1988-06-01":          "1988-06-01",
		"2024-07-10T00:00:00": "2024-07-10",
	} {
		got, ok := ParseDate(in)
		assert.True(t, ok, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{"", "abc", "0", "31/02/2020", "30/02/16", "-5", "99999999"} {
		got, ok := ParseDate(in)
		assert.False(t, ok, in)
		assert.Equal(t, strings.TrimSpace(in), got)
	}
}

func TestConglomerados_DateInvalidFlagged(t *testing.T) {
	x := xlsxOf(t, [][]any{
		{"NOME DO CONGLOMERADO", "CNPJ PARTICIPANTE", "NOME DO PARTICIPANTE", "DATA INÍCIO"},
		{"X", "1", "A", "sem data"},
	})
	rows, _, err := Conglomerados(zipOf(t, map[string][]byte{"a.xlsx": x}), "202610")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "sem data", rows[0].DataInicio)
	assert.Equal(t, []string{domain.FlagDateInvalid}, rows[0].Flags)
}

func TestCEP(t *testing.T) {
	for in, want := range map[string]string{
		"6029900":   "06029900",
		"06029-900": "06029900",
		"70040912":  "70040912",
		"":          "",
		"123":       "123",
		"ABCDE-FGH": "ABCDE-FGH",
		"123456789": "123456789",
	} {
		assert.Equal(t, want, cep(in), in)
	}
}
