package service

import (
	"context"
	"errors"
	"strconv"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
	"bacen/features/bacen_app/port/output"
)

var errNoTeams = errors.New("bacen_app: teams are not configured")

// teamAuditLimit is how many /app team actions /bko/equipes/<id> shows (§3.2).
const teamAuditLimit = 50

// Actions recorded in app_team_audit.
const (
	TeamActionRemove = "remover membro"
	TeamActionRole   = "mudar papel"
	TeamActionLeave  = "sair da equipe"
)

func (s *Service) teams() (output.TeamRepo, error) {
	if s.d.Teams == nil {
		return nil, errNoTeams
	}
	return s.d.Teams, nil
}

func accountObject(id int64) string { return "conta " + strconv.FormatInt(id, 10) }

// ListTeams implements input.TeamsAdmin.
func (s *Service) ListTeams(ctx context.Context) ([]domain.Team, error) {
	repo, err := s.teams()
	if err != nil {
		return nil, err
	}
	return repo.Teams(ctx)
}

func (s *Service) checkTeamName(ctx context.Context, repo output.TeamRepo, name string, exceptID int64) (domain.FieldErrors, error) {
	errs := domain.ValidateTeamName(name)
	if len(errs) > 0 {
		return errs, nil
	}
	taken, err := repo.TeamNameTaken(ctx, name, exceptID)
	if err != nil {
		return nil, err
	}
	if taken {
		errs["name"] = "Já existe uma equipe com este nome."
	}
	return errs, nil
}

// CreateTeam implements input.TeamsAdmin (E1, E2).
func (s *Service) CreateTeam(ctx context.Context, name string) (domain.Team, domain.FieldErrors, error) {
	repo, err := s.teams()
	if err != nil {
		return domain.Team{}, nil, err
	}
	t := domain.Team{Name: domain.CleanTeamName(name), Active: true}
	errs, err := s.checkTeamName(ctx, repo, t.Name, 0)
	if err != nil || len(errs) > 0 {
		return t, errs, err
	}
	now := s.d.Clock.Now()
	t.ID, err = repo.CreateTeam(ctx, t.Name, now)
	t.CreatedAt, t.ActiveSince = now, now
	return t, nil, err
}

// RenameTeam implements input.TeamsAdmin.
func (s *Service) RenameTeam(ctx context.Context, id int64, name string) (domain.FieldErrors, error) {
	repo, err := s.teams()
	if err != nil {
		return nil, err
	}
	name = domain.CleanTeamName(name)
	errs, err := s.checkTeamName(ctx, repo, name, id)
	if err != nil || len(errs) > 0 {
		return errs, err
	}
	return nil, repo.RenameTeam(ctx, id, name)
}

// TeamAdmin implements input.TeamsAdmin.
func (s *Service) TeamAdmin(ctx context.Context, id int64) (input.TeamAdminPage, bool, error) {
	var p input.TeamAdminPage
	repo, err := s.teams()
	if err != nil {
		return p, false, err
	}
	var ok bool
	if p.Team, ok, err = repo.Team(ctx, id); err != nil || !ok {
		return p, false, err
	}
	if p.Members, err = repo.Members(ctx, id); err != nil {
		return p, false, err
	}
	p.Team.Members = len(p.Members)
	if p.Audit, err = repo.TeamAudit(ctx, id, teamAuditLimit); err != nil {
		return p, false, err
	}
	if p.Feeds, err = s.d.Feeds.CurrentFeeds(ctx, id); err != nil {
		return p, false, err
	}
	return p, true, nil
}

// AddMember implements input.TeamsAdmin: one team per account (E3, E-D1).
func (s *Service) AddMember(ctx context.Context, teamID int64, email, role string) (int64, domain.FieldErrors, error) {
	repo, err := s.teams()
	if err != nil {
		return 0, nil, err
	}
	accounts, err := s.accounts()
	if err != nil {
		return 0, nil, err
	}
	if _, ok, err := repo.Team(ctx, teamID); err != nil || !ok {
		if err == nil {
			err = errors.New("equipe não encontrada")
		}
		return 0, nil, err
	}
	errs := domain.FieldErrors{}
	if !domain.ValidRole(role) {
		errs["role"] = domain.ErrInvalidRole.Error() + "."
	}
	acc, _, found, err := accounts.AccountByEmail(ctx, domain.NormalizeEmail(email))
	if err != nil {
		return 0, nil, err
	}
	if !found {
		errs["email"] = "Nenhuma conta com este e-mail. Crie a conta em Contas."
	} else if errs["role"] == "" {
		if msg, err := s.joinError(ctx, repo, acc.ID, teamID); err != nil {
			return 0, nil, err
		} else if msg != "" {
			errs["email"] = msg
		}
	}
	if len(errs) > 0 {
		return 0, errs, nil
	}
	return acc.ID, nil, repo.AddMember(ctx, teamID, acc.ID, role, s.d.Clock.Now())
}

// joinError says why the account can't join the team ("" = it can).
func (s *Service) joinError(ctx context.Context, repo output.TeamRepo, accountID, teamID int64) (string, error) {
	m, ok, err := repo.Membership(ctx, accountID)
	if err != nil || !ok {
		return "", err
	}
	if m.TeamID == teamID {
		return "Esta conta já é desta equipe.", nil
	}
	return "Esta conta já é da equipe " + m.TeamName, nil
}

// RemoveMember implements input.TeamsAdmin (the back office may remove the
// last admin, E-D12).
func (s *Service) RemoveMember(ctx context.Context, teamID, accountID int64) error {
	repo, err := s.teams()
	if err != nil {
		return err
	}
	return repo.RemoveMember(ctx, teamID, accountID)
}

// SetMemberRole implements input.TeamsAdmin.
func (s *Service) SetMemberRole(ctx context.Context, teamID, accountID int64, role string) error {
	repo, err := s.teams()
	if err != nil {
		return err
	}
	if !domain.ValidRole(role) {
		return domain.ErrInvalidRole
	}
	return repo.SetRole(ctx, teamID, accountID, role)
}

// SetTeamActive implements input.TeamsAdmin (E21).
func (s *Service) SetTeamActive(ctx context.Context, id int64, active bool) error {
	repo, err := s.teams()
	if err != nil {
		return err
	}
	return repo.SetTeamActive(ctx, id, active, s.d.Clock.Now())
}

// TeamPage implements input.MyTeam (E4): members without e-mails.
func (s *Service) TeamPage(ctx context.Context, v *input.Viewer) (input.TeamPage, bool, error) {
	var p input.TeamPage
	if s.d.Teams == nil || v == nil || v.Team.TeamID == 0 {
		return p, false, nil
	}
	var err error
	if p.Shell, err = s.Shell(ctx); err != nil {
		return p, false, err
	}
	p.Team = v.Team
	if p.Members, err = s.d.Teams.Members(ctx, v.Team.TeamID); err != nil {
		return p, false, err
	}
	for i := range p.Members {
		p.Members[i].Email = ""
	}
	return p, true, nil
}

// memberChange checks a change made from /app (E5, E6) and returns the
// team's members.
func (s *Service) memberChange(ctx context.Context, v *input.Viewer, accountID int64, newRole string) (output.TeamRepo, error) {
	repo, err := s.teams()
	if err != nil {
		return nil, err
	}
	if v.Team.TeamID == 0 {
		return nil, domain.ErrNotInTeam
	}
	self := accountID == v.AccountID
	if !self && !v.Team.IsAdmin() {
		return nil, domain.ErrNotAdmin
	}
	if self && newRole != "" && !v.Team.IsAdmin() {
		return nil, domain.ErrNotAdmin // a member can't promote themselves
	}
	members, err := repo.Members(ctx, v.Team.TeamID)
	if err != nil {
		return nil, err
	}
	in := false
	for _, m := range members {
		in = in || m.AccountID == accountID
	}
	if !in {
		return nil, domain.ErrNotInTeam
	}
	return repo, domain.CheckKeepsAdmin(members, accountID, newRole)
}

// RemoveTeamMember implements input.MyTeam (admins only).
func (s *Service) RemoveTeamMember(ctx context.Context, v *input.Viewer, accountID int64) error {
	if accountID == v.AccountID {
		return s.LeaveTeam(ctx, v)
	}
	repo, err := s.memberChange(ctx, v, accountID, "")
	if err != nil {
		return err
	}
	if err := repo.RemoveMember(ctx, v.Team.TeamID, accountID); err != nil {
		return err
	}
	return repo.RecordTeamAction(ctx, v.Team.TeamID, v.AccountID, TeamActionRemove, accountObject(accountID), s.d.Clock.Now())
}

// SetTeamRole implements input.MyTeam (admins only).
func (s *Service) SetTeamRole(ctx context.Context, v *input.Viewer, accountID int64, role string) error {
	if !domain.ValidRole(role) {
		return domain.ErrInvalidRole
	}
	repo, err := s.memberChange(ctx, v, accountID, role)
	if err != nil {
		return err
	}
	if err := repo.SetRole(ctx, v.Team.TeamID, accountID, role); err != nil {
		return err
	}
	return repo.RecordTeamAction(ctx, v.Team.TeamID, v.AccountID, TeamActionRole,
		accountObject(accountID)+" "+role, s.d.Clock.Now())
}

// LeaveTeam implements input.MyTeam: any member, except the last admin.
func (s *Service) LeaveTeam(ctx context.Context, v *input.Viewer) error {
	repo, err := s.memberChange(ctx, v, v.AccountID, "")
	if err != nil {
		return err
	}
	if err := repo.RemoveMember(ctx, v.Team.TeamID, v.AccountID); err != nil {
		return err
	}
	return repo.RecordTeamAction(ctx, v.Team.TeamID, v.AccountID, TeamActionLeave, accountObject(v.AccountID), s.d.Clock.Now())
}
