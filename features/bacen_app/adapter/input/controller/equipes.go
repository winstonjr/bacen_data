package controller

import (
	"errors"
	"net/http"
	"strconv"

	"bacen/features/bacen_app/adapter/input/view"
	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
	"bacen/features/common"
)

// registerEquipes mounts /bko/equipes* and /app/equipe*
// (docs/specs/bacen_app_equipes.md §3.1, §3.2).
func (h *handlers) registerEquipes(mux *http.ServeMux, app func(string, http.HandlerFunc)) {
	if h.teams == nil || h.myTeam == nil {
		return
	}
	mux.HandleFunc("GET /bko/equipes", h.bkoTeams)
	mux.HandleFunc("POST /bko/equipes/criar", h.bkoCreateTeam)
	mux.HandleFunc("GET /bko/equipes/{id}", h.bkoTeam)
	mux.HandleFunc("POST /bko/equipes/{id}/nome", h.bkoRenameTeam)
	mux.HandleFunc("POST /bko/equipes/{id}/ativa", h.bkoSetTeamActive)
	mux.HandleFunc("POST /bko/equipes/{id}/membros", h.bkoAddMember)
	mux.HandleFunc("POST /bko/equipes/{id}/membros/{conta}/papel", h.bkoSetRole)
	mux.HandleFunc("POST /bko/equipes/{id}/membros/{conta}/remover", h.bkoRemoveMember)

	app("GET /app/equipe", h.signed(h.myTeamPage))
	app("POST /app/equipe/membros/{conta}/papel", h.signed(h.myTeamRole))
	app("POST /app/equipe/membros/{conta}/remover", h.signed(h.myTeamRemove))
	app("POST /app/equipe/sair", h.signed(h.myTeamLeave))
}

func pathAccount(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("conta"), 10, 64)
	return id, err == nil && id > 0
}

// memberObject names a member change in the /bko audit: ids only (§3.1).
func memberObject(teamID, accountID int64) string {
	return "equipe " + strconv.FormatInt(teamID, 10) + " conta " + strconv.FormatInt(accountID, 10)
}

// ---- /bko/equipes ----

func (h *handlers) bkoTeams(w http.ResponseWriter, r *http.Request) {
	h.renderTeams(w, r, http.StatusOK, "", nil, "")
}

func (h *handlers) renderTeams(w http.ResponseWriter, r *http.Request, status int, flash string, errs domain.FieldErrors, name string) {
	list, err := h.teams.ListTeams(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	render(w, r, status, view.BkoTeams(list, flash, errs, name))
}

func (h *handlers) bkoCreateTeam(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	name := r.PostForm.Get("name")
	t, errs, err := h.teams.CreateTeam(r.Context(), name)
	if err != nil {
		fail(w, r, err)
		return
	}
	if len(errs) > 0 {
		h.renderTeams(w, r, http.StatusUnprocessableEntity, "", errs, name)
		return
	}
	common.SetAuditObject(r.Context(), strconv.FormatInt(t.ID, 10))
	http.Redirect(w, r, "/bko/equipes/"+strconv.FormatInt(t.ID, 10)+"?ok=criada", http.StatusSeeOther)
}

var teamFlashes = map[string]string{
	"criada":     "Equipe criada.",
	"nome":       "Nome alterado.",
	"desativa":   "Equipe desativada: os alertas e feeds dela param, nada foi apagado.",
	"reativa":    "Equipe reativada.",
	"adicionado": "Membro adicionado.",
	"papel":      "Papel alterado.",
	"removido":   "Membro removido.",
}

func (h *handlers) bkoTeam(w http.ResponseWriter, r *http.Request) {
	h.renderTeam(w, r, http.StatusOK, teamFlashes[r.URL.Query().Get("ok")], nil, view.TeamAdminForm{})
}

func (h *handlers) renderTeam(w http.ResponseWriter, r *http.Request, status int, flash string, errs domain.FieldErrors, form view.TeamAdminForm) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	p, found, err := h.teams.TeamAdmin(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	form.Flash, form.Errors = flash, errs
	render(w, r, status, view.BkoTeam(p, form))
}

func (h *handlers) teamRedirect(w http.ResponseWriter, r *http.Request, id int64, ok string) {
	http.Redirect(w, r, "/bko/equipes/"+strconv.FormatInt(id, 10)+"?ok="+ok, http.StatusSeeOther)
}

func (h *handlers) bkoRenameTeam(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	name := r.PostForm.Get("name")
	errs, err := h.teams.RenameTeam(r.Context(), id, name)
	if err != nil {
		fail(w, r, err)
		return
	}
	if len(errs) > 0 {
		h.renderTeam(w, r, http.StatusUnprocessableEntity, "", errs, view.TeamAdminForm{Name: name})
		return
	}
	h.teamRedirect(w, r, id, "nome")
}

func (h *handlers) bkoSetTeamActive(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	active := r.PostForm.Get("active") == "1"
	if err := h.teams.SetTeamActive(r.Context(), id, active); err != nil {
		fail(w, r, err)
		return
	}
	if active {
		h.teamRedirect(w, r, id, "reativa")
		return
	}
	h.teamRedirect(w, r, id, "desativa")
}

func (h *handlers) bkoAddMember(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	email, role := r.PostForm.Get("email"), r.PostForm.Get("role")
	accountID, errs, err := h.teams.AddMember(r.Context(), id, email, role)
	if err != nil {
		fail(w, r, err)
		return
	}
	if len(errs) > 0 {
		h.renderTeam(w, r, http.StatusUnprocessableEntity, "", errs, view.TeamAdminForm{Email: email, Role: role})
		return
	}
	common.SetAuditObject(r.Context(), memberObject(id, accountID))
	h.teamRedirect(w, r, id, "adicionado")
}

func (h *handlers) bkoSetRole(w http.ResponseWriter, r *http.Request) {
	id, ok1 := pathID(r)
	acc, ok2 := pathAccount(r)
	if !ok1 || !ok2 {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	err := h.teams.SetMemberRole(r.Context(), id, acc, r.PostForm.Get("role"))
	if errors.Is(err, domain.ErrInvalidRole) {
		h.renderTeam(w, r, http.StatusUnprocessableEntity, err.Error(), nil, view.TeamAdminForm{})
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	common.SetAuditObject(r.Context(), memberObject(id, acc))
	h.teamRedirect(w, r, id, "papel")
}

func (h *handlers) bkoRemoveMember(w http.ResponseWriter, r *http.Request) {
	id, ok1 := pathID(r)
	acc, ok2 := pathAccount(r)
	if !ok1 || !ok2 {
		http.NotFound(w, r)
		return
	}
	if err := h.teams.RemoveMember(r.Context(), id, acc); err != nil {
		fail(w, r, err)
		return
	}
	common.SetAuditObject(r.Context(), memberObject(id, acc))
	h.teamRedirect(w, r, id, "removido")
}

// ---- /app/equipe ----

var myTeamFlashes = map[string]string{
	"papel":    "Papel alterado.",
	"removido": "Membro removido da equipe.",
}

func (h *handlers) myTeamPage(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	h.renderMyTeam(w, r, v, http.StatusOK, myTeamFlashes[r.URL.Query().Get("ok")], "")
}

func (h *handlers) renderMyTeam(w http.ResponseWriter, r *http.Request, v *input.Viewer, status int, flash, problem string) {
	p, ok, err := h.myTeam.TeamPage(r.Context(), v)
	if err != nil {
		fail(w, r, err)
		return
	}
	if !ok {
		http.NotFound(w, r) // E-D9: no team, or not an active one
		return
	}
	render(w, r, status, view.MyTeam(p, flash, problem))
}

// teamActionDone answers an /app/equipe action: user-facing refusals show on
// the page with 422; a viewer without a team gets 404.
func (h *handlers) teamActionDone(w http.ResponseWriter, r *http.Request, v *input.Viewer, err error, ok string) {
	switch {
	case err == nil:
		http.Redirect(w, r, "/app/equipe?ok="+ok, http.StatusSeeOther)
	case v.Team.TeamID == 0:
		http.NotFound(w, r)
	case errors.Is(err, domain.ErrLastAdmin), errors.Is(err, domain.ErrNotAdmin),
		errors.Is(err, domain.ErrNotInTeam), errors.Is(err, domain.ErrInvalidRole):
		h.renderMyTeam(w, r, v, http.StatusUnprocessableEntity, "", err.Error())
	default:
		fail(w, r, err)
	}
}

func (h *handlers) myTeamRole(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	acc, ok := pathAccount(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	h.teamActionDone(w, r, v, h.myTeam.SetTeamRole(r.Context(), v, acc, r.PostForm.Get("role")), "papel")
}

func (h *handlers) myTeamRemove(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	acc, ok := pathAccount(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	h.teamActionDone(w, r, v, h.myTeam.RemoveTeamMember(r.Context(), v, acc), "removido")
}

func (h *handlers) myTeamLeave(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	err := h.myTeam.LeaveTeam(r.Context(), v)
	if err == nil {
		http.Redirect(w, r, "/app/alertas?ok=saiu", http.StatusSeeOther)
		return
	}
	h.teamActionDone(w, r, v, err, "")
}
