package domain

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// Team roles (docs/specs/bacen_app_equipes.md §3.1).
const (
	RoleAdmin  = "admin"
	RoleMembro = "membro"
)

// Team is a firm whose members share alerts and feeds.
type Team struct {
	ID          int64
	Name        string
	Active      bool
	CreatedAt   time.Time
	ActiveSince time.Time // creation or last reactivation (E-D14)
	Members     int       // counts, for lists
	Alerts      int
	Feeds       int
}

// Member is an account in a team.
type Member struct {
	AccountID int64
	Name      string
	Email     string // back office only; /app/equipe never shows it
	Role      string
	AddedAt   time.Time
}

// Membership is an account's place in its team (zero TeamID = none).
type Membership struct {
	TeamID     int64
	TeamName   string
	TeamActive bool
	Role       string
	AddedAt    time.Time
}

// IsAdmin reports whether the membership is an admin one.
func (m Membership) IsAdmin() bool { return m.TeamID != 0 && m.Role == RoleAdmin }

// Team errors shown to users.
var (
	ErrLastAdmin   = errors.New("A equipe precisa de pelo menos um administrador")
	ErrNotAdmin    = errors.New("Só administradores da equipe podem fazer isso")
	ErrNotInTeam   = errors.New("Esta conta não é da equipe")
	ErrInvalidRole = errors.New("Papel inválido")
	// ErrAlertNotFound: not the viewer's alert nor their team's (404, E11).
	ErrAlertNotFound = errors.New("alerta não encontrado")
	// ErrCannotDelete: a team alert deleted by someone who is neither its
	// creator nor a team admin (403, E10).
	ErrCannotDelete = errors.New("Só quem criou o alerta ou um administrador da equipe pode excluí-lo")
)

// ErrCannotHide: a team feed hidden by someone who is neither the creator of
// its current version nor a team admin (403, E-D3).
var ErrCannotHide = errors.New("Só quem criou a versão atual ou um administrador da equipe pode ocultar este feed")

// CanHideFeed reports whether the account may hide the team feed (E-D3).
func CanHideFeed(f CustomFeed, accountID int64, m Membership) bool {
	if f.TeamID == 0 || m.TeamID != f.TeamID {
		return false
	}
	return f.CreatedBy == accountID || m.IsAdmin()
}

// CanDeleteAlert reports whether the account may delete the alert (E-D3):
// personal alerts are only ever seen by their owner.
func CanDeleteAlert(a Alert, accountID int64, m Membership) bool {
	if a.TeamID == 0 || a.AccountID == accountID {
		return true
	}
	return m.TeamID == a.TeamID && m.IsAdmin()
}

// ValidRole reports whether r is a team role.
func ValidRole(r string) bool { return r == RoleAdmin || r == RoleMembro }

// CleanTeamName trims a team name.
func CleanTeamName(n string) string { return strings.Join(strings.Fields(n), " ") }

// ValidateTeamName checks a cleaned name: 2–80 characters (§3.1, E2).
// Uniqueness is the store's job.
func ValidateTeamName(n string) FieldErrors {
	errs := FieldErrors{}
	if l := utf8.RuneCountInString(n); l < 2 || l > 80 {
		errs["name"] = "Informe um nome de 2 a 80 caracteres."
	}
	return errs
}

// CheckKeepsAdmin enforces E-D12 for /app: the change (removing accountID, or
// giving it newRole; "" = removal) must leave an admin while members remain.
func CheckKeepsAdmin(members []Member, accountID int64, newRole string) error {
	remaining, admins := 0, 0
	for _, m := range members {
		role := m.Role
		if m.AccountID == accountID {
			if newRole == "" {
				continue
			}
			role = newRole
		}
		remaining++
		if role == RoleAdmin {
			admins++
		}
	}
	if remaining > 0 && admins == 0 {
		return ErrLastAdmin
	}
	return nil
}

// CopyName names the personal copy of a team alert ("Duplicar como pessoal"),
// within the 60-character limit of alert names.
func CopyName(name string) string {
	const suffix = " (pessoal)"
	r := []rune(strings.TrimSpace(name))
	if max := 60 - utf8.RuneCountInString(suffix); len(r) > max {
		r = []rune(strings.TrimSpace(string(r[:max])))
	}
	return string(r) + suffix
}
