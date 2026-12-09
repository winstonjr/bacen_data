package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
	"bacen/features/bacen_app/port/output"
)

// BcryptCost is the password hashing cost (§3.2).
var BcryptCost = 12

var errNoAccounts = errors.New("bacen_app: accounts are not configured")

// dummyHash makes sign-in with an unknown e-mail cost as much as with a known one.
var dummyHash = sync.OnceValue(func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("dummy password for timing"), BcryptCost)
	return h
})

func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Service) accounts() (output.AccountRepo, error) {
	if s.d.Accounts == nil {
		return nil, errNoAccounts
	}
	return s.d.Accounts, nil
}

// touches remembers when each session was last renewed, so a page view does
// not write to the database every time.
var touches sync.Map // token hash → time.Time

const touchEvery = 10 * time.Minute

// Viewer implements input.Auth.
func (s *Service) Viewer(ctx context.Context, token string) (*input.Viewer, bool, error) {
	repo, err := s.accounts()
	if err != nil || token == "" {
		return nil, false, err
	}
	now := s.d.Clock.Now()
	h := domain.HashToken(token)
	id, csrf, ok, err := repo.Session(ctx, h, now)
	if err != nil || !ok {
		return nil, false, err
	}
	if last, seen := touches.Load(h); !seen || now.Sub(last.(time.Time)) > touchEvery {
		if err := repo.TouchSession(ctx, h, now, now.Add(domain.SessionFor)); err != nil {
			return nil, false, err
		}
		touches.Store(h, now)
	}
	acc, ok, err := repo.Account(ctx, id)
	if err != nil || !ok {
		return nil, false, err
	}
	v := &input.Viewer{AccountID: acc.ID, Name: acc.Name, Email: acc.Email, CompanyRaiz: acc.CompanyRaiz, CSRF: csrf, Bko: acc.Bko}
	if s.d.Alerts != nil {
		if v.Unread, err = s.d.Alerts.Unread(ctx, acc.ID); err != nil {
			return nil, false, err
		}
	}
	return v, true, nil
}

func (s *Service) startSession(ctx context.Context, accountID int64) (string, error) {
	token := newToken()
	now := s.d.Clock.Now()
	err := s.d.Accounts.CreateSession(ctx, domain.HashToken(token), accountID, newToken(), now, now.Add(domain.SessionFor))
	return token, err
}

// SignIn implements input.Auth: wrong passwords lock the account (§3.2, L4).
func (s *Service) SignIn(ctx context.Context, email, password string) (string, bool, error) {
	repo, err := s.accounts()
	if err != nil {
		return "", false, err
	}
	now := s.d.Clock.Now()
	acc, hash, found, err := repo.AccountByEmail(ctx, domain.NormalizeEmail(email))
	if err != nil {
		return "", false, err
	}
	if !found || hash == "" || !acc.Active {
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		return "", false, nil
	}
	if acc.LockedUntil.After(now) {
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		return "", false, nil
	}
	ok := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
	if err := repo.RecordLogin(ctx, acc.ID, ok, now, domain.MaxFailedLogin, domain.LockFor); err != nil {
		return "", false, err
	}
	if !ok {
		return "", false, nil
	}
	token, err := s.startSession(ctx, acc.ID)
	return token, err == nil, err
}

// SignOut implements input.Auth.
func (s *Service) SignOut(ctx context.Context, token string) error {
	repo, err := s.accounts()
	if err != nil || token == "" {
		return err
	}
	h := domain.HashToken(token)
	touches.Delete(h)
	return repo.DeleteSession(ctx, h)
}

// TokenValid implements input.Auth.
func (s *Service) TokenValid(ctx context.Context, token string) (bool, error) {
	repo, err := s.accounts()
	if err != nil || token == "" {
		return false, err
	}
	_, ok, err := repo.PeekToken(ctx, domain.HashToken(token), s.d.Clock.Now())
	return ok, err
}

// SetPassword implements input.Auth (L3): the token is used once.
func (s *Service) SetPassword(ctx context.Context, token, password string) (string, string, error) {
	repo, err := s.accounts()
	if err != nil {
		return "", "", err
	}
	if p := domain.PasswordProblem(password); p != "" {
		return "", p, nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
	if err != nil {
		return "", "", err
	}
	id, ok, err := repo.UseToken(ctx, domain.HashToken(token), s.d.Clock.Now())
	if err != nil {
		return "", "", err
	}
	if !ok {
		return "", "Este link não é mais válido. Peça um novo.", nil
	}
	acc, found, err := repo.Account(ctx, id)
	if err != nil {
		return "", "", err
	}
	if !found || !acc.Active {
		return "", "Esta conta está desativada.", nil
	}
	if err := repo.SetPassword(ctx, id, string(hash)); err != nil {
		return "", "", err
	}
	if err := repo.DeleteSessions(ctx, id); err != nil {
		return "", "", err
	}
	tok, err := s.startSession(ctx, id)
	return tok, "", err
}

// ListAccounts implements input.AccountsAdmin.
func (s *Service) ListAccounts(ctx context.Context) ([]domain.Account, error) {
	repo, err := s.accounts()
	if err != nil {
		return nil, err
	}
	return repo.Accounts(ctx)
}

func (s *Service) link(token string) string {
	return strings.TrimRight(s.d.BaseURL, "/") + "/app/definir-senha?token=" + token
}

// CreateAccount implements input.AccountsAdmin (L1, L2): it returns the
// one-time link that sets the password.
func (s *Service) CreateAccount(ctx context.Context, email, name, raizIn string) (domain.Account, string, domain.FieldErrors, error) {
	return s.createAccount(ctx, email, name, raizIn, true)
}

// createAccount creates an account; withCompany false is a back-office
// operator, who has no company in the BCB registry (company_raiz is empty).
func (s *Service) createAccount(ctx context.Context, email, name, raizIn string, withCompany bool) (domain.Account, string, domain.FieldErrors, error) {
	repo, err := s.accounts()
	if err != nil {
		return domain.Account{}, "", nil, err
	}
	a := domain.Account{Email: domain.NormalizeEmail(email), Name: strings.TrimSpace(name)}
	errs := domain.FieldErrors{}
	if !domain.ValidEmail(a.Email) {
		errs["email"] = "Informe um e-mail válido."
	} else if _, _, found, err := repo.AccountByEmail(ctx, a.Email); err != nil {
		return a, "", nil, err
	} else if found {
		errs["email"] = "Já existe uma conta com este e-mail."
	}
	if a.Name == "" {
		errs["name"] = "Informe o nome."
	}
	if withCompany {
		raiz, ok := domain.QueryRaiz(raizIn)
		if !ok {
			errs["company"] = "Informe o CNPJ raiz da empresa."
		} else {
			reg, err := s.registry(ctx)
			if err != nil {
				return a, "", nil, err
			}
			if reg.byRaiz[raiz] == nil {
				errs["company"] = "Este CNPJ raiz não está no cadastro do BCB."
			}
			a.CompanyRaiz = raiz
		}
	}
	if len(errs) > 0 {
		return a, "", errs, nil
	}
	if a.ID, err = repo.CreateAccount(ctx, a, s.d.Clock.Now()); err != nil {
		return a, "", nil, err
	}
	a.Active = true
	link, err := s.issueToken(ctx, a.ID, domain.TokenConvite)
	return a, link, nil, err
}

func (s *Service) issueToken(ctx context.Context, accountID int64, kind string) (string, error) {
	token := newToken()
	now := s.d.Clock.Now()
	if err := s.d.Accounts.CreateToken(ctx, domain.HashToken(token), accountID, kind, now, now.Add(domain.TokenFor)); err != nil {
		return "", err
	}
	return s.link(token), nil
}

// ResetLink implements input.AccountsAdmin.
func (s *Service) ResetLink(ctx context.Context, accountID int64) (string, error) {
	repo, err := s.accounts()
	if err != nil {
		return "", err
	}
	if _, ok, err := repo.Account(ctx, accountID); err != nil || !ok {
		if err == nil {
			err = errors.New("conta não encontrada")
		}
		return "", err
	}
	return s.issueToken(ctx, accountID, domain.TokenRedefinicao)
}

// SetAccountActive implements input.AccountsAdmin (L16): deactivating ends
// every session.
func (s *Service) SetAccountActive(ctx context.Context, accountID int64, active bool) error {
	repo, err := s.accounts()
	if err != nil {
		return err
	}
	if err := repo.SetAccountActive(ctx, accountID, active); err != nil {
		return err
	}
	if !active {
		return repo.DeleteSessions(ctx, accountID)
	}
	return nil
}

// RecentEmails implements input.AccountsAdmin.
func (s *Service) RecentEmails(ctx context.Context) ([]output.Email, error) {
	if s.d.Outbox == nil {
		return nil, nil
	}
	return s.d.Outbox.Outbox(ctx, 50)
}
