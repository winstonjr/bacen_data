package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"bacen/features/bacen_app/domain"
)

const teamCols = `t.team_id, t.name, t.active, t.created_at, t.active_since`

func scanTeam(sc interface{ Scan(...any) error }, extra ...any) (domain.Team, error) {
	var t domain.Team
	var created, since string
	if err := sc.Scan(append([]any{&t.ID, &t.Name, &t.Active, &created, &since}, extra...)...); err != nil {
		return t, err
	}
	t.CreatedAt, t.ActiveSince = parseTS(created), parseTS(since)
	return t, nil
}

// CreateTeam implements output.TeamRepo.
func (s *Store) CreateTeam(ctx context.Context, name string, now time.Time) (int64, error) {
	res, err := s.w.ExecContext(ctx, `INSERT INTO app_teams (name, active, created_at, active_since) VALUES (?, 1, ?, ?)`,
		name, ts(now), ts(now))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// TeamNameTaken implements output.TeamRepo: another team (not exceptID) has
// the name, compared case-insensitively. SQLite's NOCASE folds ASCII only
// ("Ó" ≠ "ó"), so the comparison runs in Go; teams are few.
func (s *Store) TeamNameTaken(ctx context.Context, name string, exceptID int64) (bool, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT name FROM app_teams WHERE team_id <> ?`, exceptID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return false, err
		}
		if strings.EqualFold(n, name) {
			return true, nil
		}
	}
	return false, rows.Err()
}

// RenameTeam implements output.TeamRepo.
func (s *Store) RenameTeam(ctx context.Context, id int64, name string) error {
	_, err := s.w.ExecContext(ctx, `UPDATE app_teams SET name = ? WHERE team_id = ?`, name, id)
	return err
}

// SetTeamActive implements output.TeamRepo. Reactivating moves active_since
// to now, so alerts don't backfill the inactive period (E-D14).
func (s *Store) SetTeamActive(ctx context.Context, id int64, active bool, now time.Time) error {
	q := `UPDATE app_teams SET active = 0, deactivated_at = ? WHERE team_id = ? AND active = 1`
	if active {
		q = `UPDATE app_teams SET active = 1, deactivated_at = NULL, active_since = ? WHERE team_id = ? AND active = 0`
	}
	_, err := s.w.ExecContext(ctx, q, ts(now), id)
	return err
}

// Teams implements output.TeamRepo: every team with its member count.
func (s *Store) Teams(ctx context.Context) ([]domain.Team, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+teamCols+`,
  (SELECT COUNT(*) FROM app_team_members m WHERE m.team_id = t.team_id),
  (SELECT COUNT(*) FROM app_alerts al WHERE al.team_id = t.team_id AND al.deleted_at IS NULL),
  (SELECT COUNT(*) FROM app_custom_feeds f WHERE f.team_id = t.team_id AND f.version_status = 'current')
FROM app_teams t ORDER BY t.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Team
	for rows.Next() {
		var n, alerts, feeds int
		t, err := scanTeam(rows, &n, &alerts, &feeds)
		if err != nil {
			return nil, err
		}
		t.Members, t.Alerts, t.Feeds = n, alerts, feeds
		out = append(out, t)
	}
	return out, rows.Err()
}

// Team implements output.TeamRepo.
func (s *Store) Team(ctx context.Context, id int64) (domain.Team, bool, error) {
	t, err := scanTeam(s.r.QueryRowContext(ctx, `SELECT `+teamCols+` FROM app_teams t WHERE t.team_id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return t, false, nil
	}
	return t, err == nil, err
}

// Members implements output.TeamRepo: admins first, then by name.
func (s *Store) Members(ctx context.Context, teamID int64) ([]domain.Member, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT m.account_id, a.name, a.email, m.role, m.added_at
FROM app_team_members m JOIN app_accounts a ON a.account_id = m.account_id
WHERE m.team_id = ? ORDER BY m.role = 'membro', a.name COLLATE NOCASE`, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Member
	for rows.Next() {
		var m domain.Member
		var added string
		if err := rows.Scan(&m.AccountID, &m.Name, &m.Email, &m.Role, &added); err != nil {
			return nil, err
		}
		m.AddedAt = parseTS(added)
		out = append(out, m)
	}
	return out, rows.Err()
}

// Membership implements output.TeamRepo: the account's team, active or not
// (ok = false when it has none).
func (s *Store) Membership(ctx context.Context, accountID int64) (domain.Membership, bool, error) {
	var m domain.Membership
	var added string
	err := s.r.QueryRowContext(ctx, `SELECT m.team_id, t.name, t.active, m.role, m.added_at
FROM app_team_members m JOIN app_teams t ON t.team_id = m.team_id WHERE m.account_id = ?`, accountID).
		Scan(&m.TeamID, &m.TeamName, &m.TeamActive, &m.Role, &added)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Membership{}, false, nil
	}
	m.AddedAt = parseTS(added)
	return m, err == nil, err
}

// AddMember implements output.TeamRepo.
func (s *Store) AddMember(ctx context.Context, teamID, accountID int64, role string, now time.Time) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO app_team_members (account_id, team_id, role, added_at) VALUES (?, ?, ?, ?)`,
		accountID, teamID, role, ts(now))
	return err
}

// RemoveMember implements output.TeamRepo. In the same transaction it drops
// the account's e-mail opt-ins and read state for the team's alerts (E14).
func (s *Store) RemoveMember(ctx context.Context, teamID, accountID int64) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	const teamAlerts = `SELECT alert_id FROM app_alerts WHERE team_id = ?`
	for _, q := range []string{
		`DELETE FROM app_team_members WHERE account_id = ? AND team_id = ?`,
		`DELETE FROM app_alert_email_optin WHERE account_id = ? AND alert_id IN (` + teamAlerts + `)`,
		`DELETE FROM app_alert_deliveries WHERE account_id = ? AND hit_id IN
  (SELECT hit_id FROM app_alert_hits WHERE alert_id IN (` + teamAlerts + `))`,
	} {
		if _, err := tx.ExecContext(ctx, q, accountID, teamID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetRole implements output.TeamRepo.
func (s *Store) SetRole(ctx context.Context, teamID, accountID int64, role string) error {
	_, err := s.w.ExecContext(ctx, `UPDATE app_team_members SET role = ? WHERE team_id = ? AND account_id = ?`,
		role, teamID, accountID)
	return err
}

// RecordTeamAction implements output.TeamRepo (ids only, §5).
func (s *Store) RecordTeamAction(ctx context.Context, teamID, accountID int64, action, object string, now time.Time) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO app_team_audit (team_id, account_id, action, object, created_at)
VALUES (?, ?, ?, ?, ?)`, teamID, accountID, action, object, ts(now))
	return err
}

// TeamAudit implements output.TeamRepo: the team's latest /app actions.
func (s *Store) TeamAudit(ctx context.Context, teamID int64, limit int) ([]domain.AuditEntry, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT au.created_at, a.name, au.action, au.object
FROM app_team_audit au JOIN app_accounts a ON a.account_id = au.account_id
WHERE au.team_id = ? ORDER BY au.audit_id DESC LIMIT ?`, teamID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.AuditEntry
	for rows.Next() {
		var e domain.AuditEntry
		var at string
		if err := rows.Scan(&at, &e.Account, &e.Action, &e.Object); err != nil {
			return nil, err
		}
		e.At = parseTS(at)
		out = append(out, e)
	}
	return out, rows.Err()
}
