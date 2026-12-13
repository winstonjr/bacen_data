// Package view renders the /bko dashboard.
package view

import (
	"fmt"
	"time"

	"bacen/features/bko_painel/domain"
)

var brt = time.FixedZone("BRT", -3*3600)

// ago is "há 12 min" relative to now; "—" for a zero time.
func ago(t, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "agora"
	case d < time.Hour:
		return fmt.Sprintf("há %d min", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("há %d h", int(d/time.Hour))
	default:
		return fmt.Sprintf("há %d dias", int(d/(24*time.Hour)))
	}
}

// full is the hover text: date and time in Brasília.
func full(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(brt).Format("02/01/2006 15:04") + " (Brasília)"
}

// badge is the class set of a state's badge (§3.1 colours).
func badge(s domain.State) string {
	base := "inline-block text-xs font-bold rounded-full px-3 py-1 border "
	switch s {
	case domain.Erro:
		return base + "bg-red-lightest text-red-dark border-red-light"
	case domain.Atrasado:
		return base + "bg-orange-lightest text-orange-darker border-orange-light"
	case domain.EmCarga:
		return base + "bg-blue-lightest text-blue-dark border-blue-light"
	case domain.EmDia:
		return base + "bg-green-lightest text-green-dark border-green-light"
	default: // indisponivel, pausado
		return base + "bg-grey-light text-grey-darker border-grey"
	}
}

func summaryClass(s domain.Summary) string {
	if s.Attention > 0 {
		return "bg-orange-lightest border border-orange-light text-orange-darker rounded p-3 mb-4"
	}
	return "bg-green-lightest border border-green-light text-green-dark rounded p-3 mb-4"
}

// clock is the time of day in Brasília.
func clock(t time.Time) string { return t.In(brt).Format("15:04:05") }

func errText(s string) string { return domain.Truncate(s, 200) }
