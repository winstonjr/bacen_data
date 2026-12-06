package domain

import (
	"fmt"
	"time"
	_ "time/tzdata" // BRT without relying on the host's zoneinfo
)

// BRT is Brasília time; DOU dates are local dates.
var BRT = mustZone("America/Sao_Paulo")

func mustZone(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return l
}

// Months lists the months from from (yyyy-mm) to the month of now, oldest first.
func Months(from string, now time.Time) []string {
	start, err := time.ParseInLocation("2006-01", from, BRT)
	if err != nil {
		return nil
	}
	end := now.In(BRT)
	var out []string
	for m := start; !m.After(end); m = m.AddDate(0, 1, 0) {
		out = append(out, m.Format("2006-01"))
	}
	return out
}

// MonthBounds returns the first and last day of a month (yyyy-mm), in BRT.
func MonthBounds(month string) (time.Time, time.Time, error) {
	first, err := time.ParseInLocation("2006-01", month, BRT)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("month %q: %w", month, err)
	}
	return first, first.AddDate(0, 1, -1), nil
}

// BusinessDaysBack returns the first day of the window that holds the last n
// business days (Monday to Friday) up to now, in BRT. Holidays are not known;
// the window is only a little wider on those weeks.
func BusinessDaysBack(now time.Time, n int) time.Time {
	d := time.Date(now.In(BRT).Year(), now.In(BRT).Month(), now.In(BRT).Day(), 0, 0, 0, 0, BRT)
	for count := 0; ; d = d.AddDate(0, 0, -1) {
		if wd := d.Weekday(); wd != time.Saturday && wd != time.Sunday {
			count++
			if count == n {
				return d
			}
		}
	}
}

// SearchRange is one portal search window: the portal takes dd/mm bounds and
// a year, so a window that crosses a year boundary becomes two ranges.
type SearchRange struct {
	Year     int
	From, To time.Time // inclusive dates, same year
}

// FromDDMM and ToDDMM are the portal's dd/mm bounds.
func (r SearchRange) FromDDMM() string { return r.From.Format("02/01") }
func (r SearchRange) ToDDMM() string   { return r.To.Format("02/01") }

// SearchRanges splits [from, to] by calendar year.
func SearchRanges(from, to time.Time) []SearchRange {
	from, to = from.In(BRT), to.In(BRT)
	var out []SearchRange
	for y := from.Year(); y <= to.Year(); y++ {
		a, b := time.Date(y, 1, 1, 0, 0, 0, 0, BRT), time.Date(y, 12, 31, 0, 0, 0, 0, BRT)
		if y == from.Year() {
			a = from
		}
		if y == to.Year() {
			b = to
		}
		out = append(out, SearchRange{Year: y, From: a, To: b})
	}
	return out
}
