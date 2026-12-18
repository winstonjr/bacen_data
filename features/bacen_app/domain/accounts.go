package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"
)

// Account and session rules (bacen_app_alertas §3.2).
const (
	MinPasswordLen = 10
	MaxFailedLogin = 5
	LockFor        = 15 * time.Minute
	SessionFor     = 30 * 24 * time.Hour
	TokenFor       = 7 * 24 * time.Hour
)

// Token kinds.
const (
	TokenConvite     = "convite"
	TokenRedefinicao = "redefinicao"
)

// Account is a user of /app tied to one company.
type Account struct {
	ID           int64
	Email        string
	Name         string
	Active       bool
	CreatedAt    time.Time
	LastLoginAt  time.Time
	FailedLogins int
	LockedUntil  time.Time
	Alerts       int  // count, for lists
	Bko          bool // back-office operator (docs/specs/bko_acesso.md §3.1)
}

// ErrSelfRevoke: an operator cannot remove their own back-office permission,
// so at least one operator always remains (docs/specs/bko_acesso.md K5).
var ErrSelfRevoke = errors.New("você não pode remover o seu próprio acesso ao back-office")

// AuditEntry is one back-office action (bko_acesso §3.6).
type AuditEntry struct {
	At      time.Time
	Account string // the operator's name
	Action  string // route pattern
	Object  string // account id, feed slug…
}

// NormalizeEmail lower-cases and trims an e-mail address.
func NormalizeEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// ValidEmail reports whether e is a plain address ("ana@example.com").
func ValidEmail(e string) bool {
	a, err := mail.ParseAddress(e)
	return err == nil && a.Address == e && strings.Contains(e[strings.LastIndex(e, "@"):], ".")
}

// PasswordProblem returns why a password is refused, or "".
func PasswordProblem(p string) string {
	if utf8.RuneCountInString(p) < MinPasswordLen {
		return "Use ao menos 10 caracteres."
	}
	if len(p) > 72 { // bcrypt reads at most 72 bytes
		return "Use no máximo 72 caracteres."
	}
	return ""
}

// HashToken is how invite, reset and session tokens are stored.
func HashToken(raw string) string {
	h := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(h[:])
}

// MaskEmail hides the local part for logs ("a***@example.com").
func MaskEmail(e string) string {
	at := strings.LastIndex(e, "@")
	if at <= 0 {
		return "***"
	}
	return e[:1] + "***" + e[at:]
}

// Alert frequencies.
const (
	FreqImediato = "imediato"
	FreqDiario   = "diario"
	FreqSemanal  = "semanal"
)

// Alert is a rule set with an owner and a delivery channel.
type Alert struct {
	ID        int64
	AccountID int64
	Name      string
	Rules     Rules
	Frequency string
	Email     bool
	Active    bool
	CreatedAt time.Time
	UpdatedAt time.Time
	LastRunAt time.Time
	Unread    int // for lists
	// TeamID is the owning team (0 = personal; docs/specs/bacen_app_equipes.md
	// §3.3). AccountID is then the member who created it, named in CreatedBy.
	TeamID    int64
	CreatedBy string
	// Tags label the alert (up to 5, equipes §3.5); a team alert's are shared.
	Tags []string
}

// ValidateAlert checks an alert before it is saved (L8; the rule groups as in
// custom feeds, A14).
func ValidateAlert(a Alert) FieldErrors {
	errs := FieldErrors{}
	if strings.TrimSpace(a.Name) == "" {
		errs["name"] = "Informe o nome do alerta."
	} else if utf8.RuneCountInString(a.Name) > 60 {
		errs["name"] = "Use até 60 caracteres."
	}
	switch a.Frequency {
	case FreqImediato, FreqDiario, FreqSemanal:
	default:
		errs["frequency"] = "Escolha a frequência."
	}
	if msg := validateTags(a.Tags); msg != "" {
		errs["tags"] = msg
	}
	f := CustomFeed{Name: "x", Slug: "x", Status: StatusRascunho, Rules: a.Rules}
	for k, v := range Validate(f, nil) {
		errs[k] = v
	}
	return errs
}

// DigestWindow returns the window [since, until) a digest e-mail covers and
// whether one is due now: daily at 08:00 Brasília for the previous 24 hours,
// weekly on Mondays at 08:00 for the previous seven days. lastSent is when the
// last digest of that frequency went to the account (zero = never).
func DigestWindow(freq string, now, lastSent time.Time) (since, until time.Time, due bool) {
	since, due = DigestSince(freq, now, lastSent)
	switch freq {
	case FreqDiario:
		until = since.AddDate(0, 0, 1)
	case FreqSemanal:
		until = since.AddDate(0, 0, 7)
	}
	return since, until, due
}

// DigestSince is the start of the digest window and whether it is due (see
// DigestWindow).
func DigestSince(freq string, now, lastSent time.Time) (time.Time, bool) {
	n := now.In(BRT)
	slot := time.Date(n.Year(), n.Month(), n.Day(), 8, 0, 0, 0, BRT)
	switch freq {
	case FreqDiario:
		if n.Before(slot) {
			slot = slot.AddDate(0, 0, -1)
		}
		return slot.AddDate(0, 0, -1), lastSent.Before(slot)
	case FreqSemanal:
		back := (int(n.Weekday()) + 6) % 7 // days since Monday
		slot = slot.AddDate(0, 0, -back)
		if n.Before(slot) {
			slot = slot.AddDate(0, 0, -7)
		}
		return slot.AddDate(0, 0, -7), lastSent.Before(slot)
	}
	return time.Time{}, false
}
