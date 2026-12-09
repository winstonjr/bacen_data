package service

import (
	"context"
	"errors"

	"bacen/features/bacen_app/domain"
)

// ErrSelfRevoke is domain.ErrSelfRevoke.
var ErrSelfRevoke = domain.ErrSelfRevoke

// SetOperator implements input.AccountsAdmin.
func (s *Service) SetOperator(ctx context.Context, actorID, accountID int64, on bool) error {
	repo, err := s.accounts()
	if err != nil {
		return err
	}
	if !on && actorID == accountID {
		return ErrSelfRevoke
	}
	if _, ok, err := repo.Account(ctx, accountID); err != nil || !ok {
		if err == nil {
			err = errors.New("conta não encontrada")
		}
		return err
	}
	return repo.SetOperator(ctx, accountID, on)
}

// RecentAudit implements input.AccountsAdmin: the last 50 back-office actions.
func (s *Service) RecentAudit(ctx context.Context) ([]domain.AuditEntry, error) {
	repo, err := s.accounts()
	if err != nil {
		return nil, err
	}
	return repo.BkoAudit(ctx, 50)
}

// HasOperator implements input.Operators.
func (s *Service) HasOperator(ctx context.Context) (bool, error) {
	repo, err := s.accounts()
	if err != nil {
		return false, err
	}
	return repo.HasOperator(ctx)
}

// RecordBkoAction implements input.Operators.
func (s *Service) RecordBkoAction(ctx context.Context, accountID int64, action, object string) error {
	repo, err := s.accounts()
	if err != nil {
		return err
	}
	return repo.RecordBkoAction(ctx, accountID, action, object, s.d.Clock.Now())
}

// EnsureOperator implements input.Operators (K6): it creates the account when
// the e-mail is new (same validation as /bko/contas, but with no company: an
// operator is not someone from a supervised institution), grants the
// permission, and returns a one-time link while the account has no password.
func (s *Service) EnsureOperator(ctx context.Context, email, name string) (string, bool, domain.FieldErrors, error) {
	repo, err := s.accounts()
	if err != nil {
		return "", false, nil, err
	}
	acc, hash, found, err := repo.AccountByEmail(ctx, domain.NormalizeEmail(email))
	if err != nil {
		return "", false, nil, err
	}
	if !found {
		a, link, errs, err := s.createAccount(ctx, email, name, "", false)
		if err != nil || len(errs) > 0 {
			return "", false, errs, err
		}
		return link, true, nil, repo.SetOperator(ctx, a.ID, true)
	}
	if !acc.Active {
		return "", false, domain.FieldErrors{"email": "Esta conta está desativada; reative-a antes."}, nil
	}
	if err := repo.SetOperator(ctx, acc.ID, true); err != nil {
		return "", false, nil, err
	}
	if hash != "" {
		return "", false, nil, nil
	}
	link, err := s.issueToken(ctx, acc.ID, domain.TokenConvite)
	return link, false, nil, err
}
