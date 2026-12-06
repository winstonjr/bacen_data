package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePeriod(t *testing.T) {
	y, m, err := ParsePeriod("202610")
	require.NoError(t, err)
	assert.Equal(t, [2]int{2026, 10}, [2]int{y, m})
	for _, bad := range []string{"", "20261", "2026-1", "202613", "202600", "abcdef", "180001"} {
		_, _, err := ParsePeriod(bad)
		assert.Error(t, err, bad)
	}
	assert.True(t, IsQuarter("202606"))
	assert.False(t, IsQuarter("202605"))
}

func TestQuarterOf_UsesBRT(t *testing.T) {
	assert.Equal(t, "202612", QuarterOf(time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)))
	assert.Equal(t, "202603", QuarterOf(time.Date(2026, 1, 1, 0, 0, 0, 0, BRT)))
	// 2026-04-01 01:00 UTC is still 31 March in BRT.
	assert.Equal(t, "202603", QuarterOf(time.Date(2026, 4, 1, 1, 0, 0, 0, time.UTC)))
}

func TestQuartersBetween_K17(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	assert.Equal(t, []string{"202503", "202506", "202509", "202512", "202603", "202606", "202609", "202612"},
		QuartersBetween("202503", now))
	all := QuartersBetween("200003", now)
	assert.Len(t, all, 108)
	assert.Equal(t, "200003", all[0])
	assert.Nil(t, QuartersBetween("202702", now))
	assert.Empty(t, QuartersBetween("202703", now))
}

func TestMonthFromDataDocumento(t *testing.T) {
	p, err := MonthFromDataDocumento("2026-10-01T03:00:00Z")
	require.NoError(t, err)
	assert.Equal(t, "202610", p)
	p, err = MonthFromDataDocumento("2011-06-01T03:00:00Z")
	require.NoError(t, err)
	assert.Equal(t, "201106", p)
	_, err = MonthFromDataDocumento("10/2026")
	assert.Error(t, err)

	// BCB's offsets follow its own DST rules: 201811 is dated 02:00Z although
	// Brazil was on UTC−3 until 4 Nov 2018 (real listing dates, live smoke test).
	for in, want := range map[string]string{
		"2018-10-01T03:00:00Z": "201810",
		"2018-11-01T02:00:00Z": "201811",
		"2018-12-01T02:00:00Z": "201812",
		"2019-02-01T02:00:00Z": "201902",
		"2019-03-01T03:00:00Z": "201903",
		"2008-01-01T02:00:00Z": "200801",
	} {
		p, err := MonthFromDataDocumento(in)
		require.NoError(t, err)
		assert.Equal(t, want, p, in)
	}
	assert.Equal(t, "America/Sao_Paulo", BRT.String())
}

func TestConglomeradoType_K13(t *testing.T) {
	assert.Equal(t, ConglomeradoFinanceiro, ConglomeradoType("202212"))
	assert.Equal(t, ConglomeradoPrudencial, ConglomeradoType("202301"))
	assert.Equal(t, ConglomeradoFinanceiro, ConglomeradoType("201106"))
}

func TestNormalizeRaiz_K11(t *testing.T) {
	for in, want := range map[string]string{
		"00.066.670":         "00066670",
		"5717134":            "05717134",
		"5717134.0":          "05717134",
		"24313102   ":        "24313102",
		"65815966":           "65815966",
		"60.746.948/0001-12": "60746948",
		"0":                  "00000000",
	} {
		got, ok := NormalizeRaiz(in)
		assert.True(t, ok, in)
		assert.Equal(t, want, got, in)
	}
	for in, want := range map[string]string{"": "", "  ": "", "123456789": "123456789", "12A34": "12", "N/D": ""} {
		got, ok := NormalizeRaiz(in)
		assert.False(t, ok, in)
		assert.Equal(t, want, got, in)
	}
}
