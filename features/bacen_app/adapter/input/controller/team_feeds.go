package controller

import (
	"errors"
	"net/http"
	"strconv"

	"bacen/features/bacen_app/adapter/input/view"
	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
)

// registerTeamFeeds mounts the team feeds (docs/specs/bacen_app_equipes.md
// §3.4): the editor at /app/equipe/feeds and the pages at /app/feed/equipe/*.
// Everything answers 404 to non-members (E-D9).
func (h *handlers) registerTeamFeeds(app func(string, http.HandlerFunc)) {
	if h.teamFeeds == nil {
		return
	}
	app("GET /app/feed/equipe/{slug}", h.signed(h.teamFeedPage))
	app("GET /app/equipe/feeds", h.signed(h.teamFeedsList))
	app("GET /app/equipe/feeds/nova", h.signed(h.teamFeedNew))
	app("GET /app/equipe/feeds/{slug}", h.signed(h.teamFeedEdit))
	app("POST /app/equipe/feeds/salvar", h.signed(h.teamFeedSave))
	app("POST /app/equipe/feeds/previa", h.signed(h.teamFeedPreview))
}

func (h *handlers) teamFeedPage(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	p, ok, err := h.teamFeeds.TeamFeed(r.Context(), v, r.PathValue("slug"), feedQuery(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	render(w, r, http.StatusOK, view.Feed(p))
}

func (h *handlers) teamFeedsList(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	p, ok, err := h.teamFeeds.TeamFeedsPage(r.Context(), v)
	if err != nil {
		fail(w, r, err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	render(w, r, http.StatusOK, view.TeamFeeds(p))
}

func (h *handlers) teamFeedForm(w http.ResponseWriter, r *http.Request, v *input.Viewer, slug string) {
	f, ok, err := h.teamFeeds.TeamFeedForm(r.Context(), v, slug)
	if err != nil {
		fail(w, r, err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.URL.Query().Get("salvo") == "1" {
		f.Flash = "Versão " + strconv.Itoa(f.Feed.Version) + " salva (" + f.Feed.Status + "). As versões anteriores foram mantidas."
	}
	render(w, r, http.StatusOK, view.TeamFeedEdit(f))
}

func (h *handlers) teamFeedNew(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	h.teamFeedForm(w, r, v, "")
}

func (h *handlers) teamFeedEdit(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	h.teamFeedForm(w, r, v, r.PathValue("slug"))
}

func (h *handlers) teamFeedSave(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	f, prev := parseFeed(r)
	saved, errs, err := h.teamFeeds.SaveTeamFeed(r.Context(), v, f, prev)
	switch {
	case errors.Is(err, domain.ErrNotInTeam):
		http.NotFound(w, r)
		return
	case errors.Is(err, domain.ErrCannotHide):
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	case err != nil:
		fail(w, r, err)
		return
	}
	if len(errs) > 0 {
		form, ok, err := h.teamFeeds.TeamFeedForm(r.Context(), v, prev)
		if err != nil {
			fail(w, r, err)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		f.TeamID, f.CreatedBy, f.Version = form.Feed.TeamID, form.Feed.CreatedBy, form.Feed.Version
		form.Feed, form.Errors = f, errs
		form.Names = h.admin.InstitutionNames(r.Context(), roots(f.Rules))
		render(w, r, http.StatusUnprocessableEntity, view.TeamFeedEdit(form))
		return
	}
	http.Redirect(w, r, "/app/equipe/feeds/"+saved.Slug+"?salvo=1", http.StatusSeeOther)
}

func (h *handlers) teamFeedPreview(w http.ResponseWriter, r *http.Request, v *input.Viewer) {
	if v.Team.TeamID == 0 {
		http.NotFound(w, r)
		return
	}
	f, _ := parseFeed(r)
	if in := f.Rules.Include; !in.Mentions && !in.Registry && !in.DOU && len(in.Eventos) == 0 {
		render(w, r, http.StatusOK, view.PreviewBox(input.Preview{}, domain.FieldErrors{"include": "Escolha ao menos uma opção em \"O que entra\"."}))
		return
	}
	p, err := h.admin.Preview(r.Context(), f)
	if err != nil {
		fail(w, r, err)
		return
	}
	render(w, r, http.StatusOK, view.PreviewBox(p, nil))
}
