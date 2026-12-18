package controller

import (
	"bacen/features/common"
	commonview "bacen/features/common/view"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bacen/features/bacen_app/adapter/input/view"
	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
)

// SessionCookie is the name of the /app session cookie (§3.2).
const SessionCookie = "bacen_sessao"

func (h *handlers) registerAlertas(mux *http.ServeMux, app func(string, http.HandlerFunc)) {
	if h.auth == nil {
		return
	}
	app("GET /app/entrar", h.signInForm)
	app("POST /app/entrar", h.signIn)
	app("POST /app/sair", h.signed(h.signOut))
	app("GET /app/definir-senha", h.setPasswordForm)
	app("POST /app/definir-senha", h.setPassword)
	app("GET /app/alertas", h.signed(h.alertsPage))
	app("GET /app/alertas/nova", h.signed(h.newAlert))
	app("GET /app/alertas/instituicoes", h.signed(h.alertPick))
	app("GET /app/alertas/chip", h.signed(func(w http.ResponseWriter, r *http.Request, _ *input.Viewer) { h.bkoChip(w, r) }))
	app("GET /app/alertas/vazio", h.signed(func(http.ResponseWriter, *http.Request, *input.Viewer) {}))
	app("GET /app/alertas/{id}", h.signed(h.editAlert))
	app("POST /app/alertas/salvar", h.signed(h.saveAlert))
	app("POST /app/alertas/sugestao", h.signed(h.suggested))
	app("POST /app/instituicoes/{raiz}/acompanhar", h.signed(h.follow))
	app("POST /app/alertas/previa", h.signed(h.previewAlert))
	app("POST /app/alertas/{id}/excluir", h.signed(h.deleteAlert))
	app("POST /app/alertas/{id}/compartilhar", h.signed(h.shareAlert))
	app("POST /app/alertas/{id}/duplicar", h.signed(h.duplicateAlert))
	app("POST /app/alertas/notificacoes/lidas", h.signed(h.readAll))
	app("POST /app/alertas/notificacoes/{id}/lida", h.signed(h.readOne))
	mux.HandleFunc("GET /bko/contas", h.bkoAccounts)
	mux.HandleFunc("POST /bko/contas/criar", h.bkoCreateAccount)
	mux.HandleFunc("POST /bko/contas/{id}/link", h.bkoResetLink)
	mux.HandleFunc("POST /bko/contas/{id}/ativa", h.bkoSetActive)
	mux.HandleFunc("POST /bko/contas/{id}/bko", h.bkoSetOperator)
}

// withViewer resolves the session cookie into the request's viewer.
func (h *handlers) withViewer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.auth != nil {
			if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
				v, ok, err := h.auth.Viewer(r.Context(), c.Value)
				if err != nil {
					fail(w, r, err)
					return
				}
				if ok {
					r = r.WithContext(input.WithViewer(r.Context(), v))
					// Sessions from before bko_acesso had Path=/app: move them
					// to Path=/ so they also reach /bko (K7).
					if r.Method == http.MethodGet && r.Header.Get("HX-Request") == "" {
						h.setCookie(w, r, c.Value)
					}
				} else {
					h.clearCookie(w, r)
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// signed requires a signed-in user; POSTs also need the form's CSRF token (L6).
func (h *handlers) signed(next func(http.ResponseWriter, *http.Request, *input.Viewer)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := input.ViewerFrom(r.Context())
		if v == nil {
			if r.Method == http.MethodGet {
				http.Redirect(w, r, "/app/entrar?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
				return
			}
			http.Error(w, "sessão expirada", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("csrf")), []byte(v.CSRF)) != 1 {
				http.Error(w, "formulário inválido", http.StatusForbidden)
				return
			}
		}
		next(w, r, v)
	}
}

// setCookie issues the session cookie for the whole site, so one sign-in
// covers /app and /bko (bko_acesso K-D3), and expires the old Path=/app one.
func (h *handlers) setCookie(w http.ResponseWriter, r *http.Request, token string) {
	secure := h.secure || r.TLS != nil
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: secure, MaxAge: int(domain.SessionFor / time.Second)})
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/app", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: secure, MaxAge: -1})
}

func (h *handlers) clearCookie(w http.ResponseWriter, r *http.Request) {
	secure := h.secure || r.TLS != nil
	for _, path := range []string{"/", "/app"} {
		http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: path, HttpOnly: true,
			SameSite: http.SameSiteLaxMode, Secure: secure, MaxAge: -1})
	}
}

// safeNext keeps redirects inside /app and /bko.
func safeNext(n string) string {
	inside := n == "/app" || n == "/bko" || strings.HasPrefix(n, "/app/") || strings.HasPrefix(n, "/app?") ||
		strings.HasPrefix(n, "/bko/") || strings.HasPrefix(n, "/bko?")
	if inside && !strings.Contains(n, "\\") {
		return n
	}
	return "/app/alertas"
}

func (h *handlers) signInForm(w http.ResponseWriter, r *http.Request) {
	if input.ViewerFrom(r.Context()) != nil {
		// Already signed in (e.g. sent here by /bko with an old Path=/app
		// cookie): the cookie was just re-issued for the whole site (K7).
		http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusSeeOther)
		return
	}
	render(w, r, http.StatusOK, view.SignIn(h.shell(r.Context()), "", "", r.URL.Query().Get("next")))
}

func (h *handlers) signIn(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	email := r.PostForm.Get("email")
	token, ok, err := h.auth.SignIn(r.Context(), email, r.PostForm.Get("password"))
	if err != nil {
		fail(w, r, err)
		return
	}
	if !ok {
		render(w, r, http.StatusUnauthorized, view.SignIn(h.shell(r.Context()), email,
			"E-mail ou senha incorretos, ou acesso bloqueado temporariamente. Tente de novo em alguns minutos.", r.PostForm.Get("next")))
		return
	}
	h.setCookie(w, r, token)
	http.Redirect(w, r, safeNext(r.PostForm.Get("next")), http.StatusSeeOther)
}

func (h *handlers) signOut(w http.ResponseWriter, r *http.Request, _ *input.Viewer) {
	if c, err := r.Cookie(SessionCookie); err == nil {
		if err := h.auth.SignOut(r.Context(), c.Value); err != nil {
			fail(w, r, err)
			return
		}
	}
	h.clearCookie(w, r)
	http.Redirect(w, r, "/app", http.StatusSeeOther)
}

func (h *handlers) setPasswordForm(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	ok, err := h.auth.TokenValid(r.Context(), token)
	if err != nil {
		fail(w, r, err)
		return
	}
	render(w, r, http.StatusOK, view.SetPasswordPage(h.shell(r.Context()), token, ok, ""))
}

func (h *handlers) setPassword(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	token, pw := r.PostForm.Get("token"), r.PostForm.Get("password")
	if pw != r.PostForm.Get("confirm") {
		render(w, r, http.StatusUnprocessableEntity, view.SetPasswordPage(h.shell(r.Context()), token, true, "As senhas não conferem."))
		return
	}
	session, problem, err := h.auth.SetPassword(r.Context(), token, pw)
	if err != nil {
		fail(w, r, err)
		return
	}
	if problem != "" {
		valid, _ := h.auth.TokenValid(r.Context(), token)
		render(w, r, http.StatusUnprocessableEntity, view.SetPasswordPage(h.shell(r.Context()), token, valid, problem))
		return
	}
	h.setCookie(w, r, session)
	http.Redirect(w, r, "/app/alertas", http.StatusSeeOther)
}

func (h *handlers) alertsPage(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	p, err := h.alerts.AlertsPage(r.Context(), v, pageParam(r), r.URL.Query().Get("tag"))
	if err != nil {
		fail(w, r, err)
		return
	}
	flash := ""
	switch r.URL.Query().Get("ok") {
	case "salvo":
		flash = "Alerta salvo. Novos itens aparecem como notificações a partir de agora."
	case "excluido":
		flash = "Alerta excluído."
	case "saiu":
		flash = "Você saiu da equipe. Seus alertas pessoais continuam."
	}
	render(w, r, http.StatusOK, view.AlertsPage(p, flash))
}

func (h *handlers) newAlert(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	f, err := h.alerts.NewAlertForm(r.Context(), v)
	if err != nil {
		fail(w, r, err)
		return
	}
	render(w, r, http.StatusOK, view.AlertEdit(f))
}

var alertFlashes = map[string]string{
	"compartilhado": "Alerta compartilhado com a equipe. As notificações dele continuam suas.",
	"duplicado":     "Cópia pessoal criada, sem notificações anteriores.",
}

// alertDone answers an alert action that failed: 404 outside the viewer's
// scope (E11), 403 when they may not delete it (E10).
func alertDone(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, domain.ErrAlertNotFound):
		http.NotFound(w, r)
	case errors.Is(err, domain.ErrCannotDelete):
		http.Error(w, err.Error(), http.StatusForbidden)
	default:
		fail(w, r, err)
	}
	return true
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func (h *handlers) editAlert(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	f, found, err := h.alerts.AlertForm(r.Context(), v, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	f.Flash = alertFlashes[r.URL.Query().Get("ok")]
	render(w, r, http.StatusOK, view.AlertEdit(f))
}

func parseAlert(r *http.Request) domain.Alert {
	v := r.PostForm
	id, _ := strconv.ParseInt(v.Get("id"), 10, 64)
	return domain.Alert{ID: id, Name: v.Get("name"), Frequency: v.Get("frequency"), Email: v.Get("email") == "1",
		Active: v.Get("active") == "1", Rules: parseRules(v), Tags: domain.CleanTags(v["tag"])}
}

func (h *handlers) saveAlert(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	a := parseAlert(r)
	if r.PostForm.Get("owner") == "equipe" {
		a.TeamID = v.Team.TeamID // "Dono: Equipe" (equipes §3.3)
	}
	_, errs, err := h.alerts.SaveAlert(r.Context(), v, a)
	if alertDone(w, r, err) {
		return
	}
	if len(errs) > 0 {
		var f input.AlertForm
		if a.ID != 0 {
			var found bool
			f, found, err = h.alerts.AlertForm(r.Context(), v, a.ID)
			if err == nil && !found {
				err = domain.ErrAlertNotFound
			}
		} else {
			f, err = h.alerts.NewAlertForm(r.Context(), v)
		}
		if alertDone(w, r, err) {
			return
		}
		if a.ID != 0 {
			a.TeamID, a.AccountID, a.CreatedBy = f.Alert.TeamID, f.Alert.AccountID, f.Alert.CreatedBy
		}
		f.Alert, f.Errors = a, errs
		f.Names = h.admin.InstitutionNames(r.Context(), roots(a.Rules))
		render(w, r, http.StatusUnprocessableEntity, view.AlertEdit(f))
		return
	}
	http.Redirect(w, r, "/app/alertas?ok=salvo", http.StatusSeeOther)
}

func roots(r domain.Rules) []string {
	out := make([]string, len(r.Institutions))
	for i, in := range r.Institutions {
		out[i] = in.Raiz
	}
	return out
}

func (h *handlers) suggested(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	if _, err := h.alerts.CreateSuggested(r.Context(), v, r.PostForm.Get("key")); err != nil {
		fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/app/alertas?ok=salvo", http.StatusSeeOther)
}

// follow is "Acompanhar" on an institution's page (§12, L8, L18–L20): it
// creates the alert, or finds the same one, and goes back to the page.
func (h *handlers) follow(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	raiz, ok := domain.NormalizeRaiz(r.PathValue("raiz"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	id, existing, err := h.alerts.Follow(r.Context(), v, raiz, r.PostForm.Get("tipo"))
	if errors.Is(err, domain.ErrCannotFollow) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	result := "criado"
	if existing {
		result = "existe"
	}
	http.Redirect(w, r, "/app/instituicoes/"+raiz+"?acompanhar="+result+"&alerta="+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

func (h *handlers) previewAlert(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	a := parseAlert(r)
	if in := a.Rules.Include; !in.Mentions && !in.Registry && !in.DOU && len(in.Eventos) == 0 {
		render(w, r, http.StatusOK, view.PreviewBox(input.Preview{}, domain.FieldErrors{"include": "Escolha ao menos uma opção em \"O que entra\"."}))
		return
	}
	p, err := h.alerts.PreviewAlert(r.Context(), v, a)
	if err != nil {
		fail(w, r, err)
		return
	}
	render(w, r, http.StatusOK, view.PreviewBox(p, nil))
}

func (h *handlers) deleteAlert(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if alertDone(w, r, h.alerts.DeleteAlert(r.Context(), v, id)) {
		return
	}
	http.Redirect(w, r, "/app/alertas?ok=excluido", http.StatusSeeOther)
}

// shareAlert is "Compartilhar com a equipe" (E13).
func (h *handlers) shareAlert(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if alertDone(w, r, h.alerts.ShareAlert(r.Context(), v, id)) {
		return
	}
	http.Redirect(w, r, "/app/alertas/"+strconv.FormatInt(id, 10)+"?ok=compartilhado", http.StatusSeeOther)
}

// duplicateAlert is "Duplicar como pessoal" (E-D7).
func (h *handlers) duplicateAlert(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	cp, err := h.alerts.DuplicateAlert(r.Context(), v, id)
	if alertDone(w, r, err) {
		return
	}
	http.Redirect(w, r, "/app/alertas/"+strconv.FormatInt(cp, 10)+"?ok=duplicado", http.StatusSeeOther)
}

func (h *handlers) readOne(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if err := h.alerts.MarkRead(r.Context(), v, id); err != nil {
		fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/app/alertas", http.StatusSeeOther)
}

func (h *handlers) readAll(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	if err := h.alerts.MarkAllRead(r.Context(), v); err != nil {
		fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/app/alertas", http.StatusSeeOther)
}

func (h *handlers) alertPick(w http.ResponseWriter, r *http.Request, _ *input.Viewer) {
	h.bkoPick(w, r)
}

func (h *handlers) bkoAccounts(w http.ResponseWriter, r *http.Request) {
	h.renderAccounts(w, r, http.StatusOK, "", "", nil, "", "")
}

func (h *handlers) renderAccounts(w http.ResponseWriter, r *http.Request, status int, link, flash string,
	errs domain.FieldErrors, email, name string) {
	list, err := h.accounts.ListAccounts(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	emails, err := h.accounts.RecentEmails(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	audit, err := h.accounts.RecentAudit(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	f := view.AccountForm{Email: email, Name: name, TeamID: r.PostForm.Get("team"), Role: r.PostForm.Get("role")}
	if h.teams != nil {
		if f.Teams, err = h.teams.ListTeams(r.Context()); err != nil {
			fail(w, r, err)
			return
		}
	}
	render(w, r, status, view.BkoAccounts(list, emails, audit, link, flash, errs, f))
}

func (h *handlers) bkoCreateAccount(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	email, name := r.PostForm.Get("email"), r.PostForm.Get("name")
	teamID, _ := strconv.ParseInt(r.PostForm.Get("team"), 10, 64)
	a, link, errs, err := h.accounts.CreateAccount(r.Context(), email, name, teamID, r.PostForm.Get("role"))
	if err != nil {
		fail(w, r, err)
		return
	}
	if len(errs) > 0 {
		h.renderAccounts(w, r, http.StatusUnprocessableEntity, "", "", errs, email, name)
		return
	}
	common.SetAuditObject(r.Context(), strconv.FormatInt(a.ID, 10))
	h.renderAccounts(w, r, http.StatusOK, link, "Conta "+a.Email+" criada.", nil, "", "")
}

func (h *handlers) bkoResetLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	link, err := h.accounts.ResetLink(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	h.renderAccounts(w, r, http.StatusOK, link, "Link de redefinição gerado.", nil, "", "")
}

func (h *handlers) bkoSetActive(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	active := r.PostForm.Get("active") == "1"
	if err := h.accounts.SetAccountActive(r.Context(), id, active); err != nil {
		fail(w, r, err)
		return
	}
	msg := "Conta reativada."
	if !active {
		msg = "Conta desativada; as sessões foram encerradas e os alertas param."
	}
	h.renderAccounts(w, r, http.StatusOK, "", msg, nil, "", "")
}

// bkoSetOperator grants or revokes the back-office permission (bko_acesso K5).
func (h *handlers) bkoSetOperator(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	op := commonview.OperatorFrom(r.Context())
	if op == nil {
		http.Error(w, "sem operador", http.StatusForbidden)
		return
	}
	_ = r.ParseForm()
	on := r.PostForm.Get("bko") == "1"
	err := h.accounts.SetOperator(r.Context(), op.AccountID, id, on)
	if errors.Is(err, domain.ErrSelfRevoke) {
		h.renderAccounts(w, r, http.StatusUnprocessableEntity, "", err.Error(), nil, "", "")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	msg := "Acesso ao back-office liberado."
	if !on {
		msg = "Acesso ao back-office removido."
	}
	h.renderAccounts(w, r, http.StatusOK, "", msg, nil, "", "")
}
