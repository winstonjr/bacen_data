package domain

import (
	"fmt"
	"strconv"
	"time"
	_ "time/tzdata" // the zone database is embedded: no dependency on the host's
)

// BRT is the zone BCB publishes dates in: America/Sao_Paulo, with its
// historical daylight saving time (the zone database is embedded).
var BRT = mustZone("America/Sao_Paulo")

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(fmt.Sprintf("load time zone %s: %v", name, err))
	}
	return loc
}

// FirstPrudentialPeriod is the first month whose conglomerados file lists
// prudential conglomerates (Res. 4.950/2021); earlier files list financial ones.
const FirstPrudentialPeriod = "202301"

// Conglomerado types.
const (
	ConglomeradoFinanceiro = "financeiro"
	ConglomeradoPrudencial = "prudencial"
)

// ParsePeriod validates a YYYYMM period and returns year and month.
func ParsePeriod(p string) (year, month int, err error) {
	if len(p) != 6 {
		return 0, 0, fmt.Errorf("invalid period %q", p)
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 0 {
		return 0, 0, fmt.Errorf("invalid period %q", p)
	}
	year, month = n/100, n%100
	if year < 1900 || month < 1 || month > 12 {
		return 0, 0, fmt.Errorf("invalid period %q", p)
	}
	return year, month, nil
}

// IsQuarter reports whether p is a valid YYYYMM period ending a quarter (03, 06, 09, 12).
func IsQuarter(p string) bool {
	_, m, err := ParsePeriod(p)
	return err == nil && m%3 == 0
}

// Period formats year and month as YYYYMM.
func Period(year, month int) string { return fmt.Sprintf("%04d%02d", year, month) }

// QuarterOf returns the quarter (YYYYMM of its last month) containing t in BRT.
func QuarterOf(t time.Time) string {
	t = t.In(BRT)
	return Period(t.Year(), (int(t.Month())+2)/3*3)
}

// QuartersBetween lists every quarter from `from` up to the quarter containing
// now, ascending. An invalid or future `from` gives nil.
func QuartersBetween(from string, now time.Time) []string {
	y, m, err := ParsePeriod(from)
	if err != nil || m%3 != 0 {
		return nil
	}
	last := QuarterOf(now)
	var out []string
	for p := Period(y, m); p <= last; p = Period(y, m) {
		out = append(out, p)
		if m += 3; m > 12 {
			y, m = y+1, 3
		}
	}
	return out
}

// MonthFromDataDocumento turns a Unicad listing DataDocumento into the file's
// period. DataDocumento is local midnight on the 1st of the month
// ("2026-10-01T03:00:00Z"), but BCB's offset follows its own daylight saving
// rules: 201811 files are dated 2018-11-01T02:00:00Z although Brazil was still
// on UTC−3 that day (DST began on 4 November 2018), so no time zone gives the
// right month for every file (found by the live smoke test, 2026-12-06). The
// timestamp is rounded to the nearest UTC day instead, which is the 1st for
// any offset between UTC−11 and UTC+11.
func MonthFromDataDocumento(s string) (string, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return "", fmt.Errorf("invalid DataDocumento %q: %w", s, err)
	}
	t = t.UTC().Add(12 * time.Hour)
	return Period(t.Year(), int(t.Month())), nil
}

// ConglomeradoType returns financeiro before 2023-01 and prudencial from then on (K13).
func ConglomeradoType(period string) string {
	if period < FirstPrudentialPeriod {
		return ConglomeradoFinanceiro
	}
	return ConglomeradoPrudencial
}
