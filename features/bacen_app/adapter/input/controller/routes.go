// Package controller serves the /app pages and the custom feed back office.
package controller

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"bacen/features/bacen_app/adapter/input/view"
	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
)

// Deps are the use cases the routes serve.
type Deps struct {
	Pages    input.Pages
	Admin    input.FeedAdmin
	Auth     input.Auth
	Alerts   input.Alerts
	Accounts input.AccountsAdmin
	Teams    input.TeamsAdmin // /bko/equipes
	MyTeam   input.MyTeam     // /app/equipe
	// TeamFeeds are the team feeds (/app/equipe/feeds, /app/feed/equipe/*).
	TeamFeeds input.TeamFeeds
	// SecureCookie marks the session cookie Secure (APP_BASE_URL is https).
	SecureCookie bool
}

// RegisterRoutes mounts /app/*, /bko/feeds-personalizados*, /bko/contas* and /bko/equipes*.
func RegisterRoutes(mux *http.ServeMux, d Deps) {
	h := &handlers{pages: d.Pages, admin: d.Admin, auth: d.Auth, alerts: d.Alerts, accounts: d.Accounts, teams: d.Teams,
		myTeam: d.MyTeam, teamFeeds: d.TeamFeeds, secure: d.SecureCookie}
	app := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, h.withViewer(fn)) }
	app("GET /app", h.home)
	app("GET /app/{$}", h.home)
	app("GET /app/busca", h.search)
	app("GET /app/feed", h.feed)
	app("GET /app/feed/{slug}", h.customFeed)
	app("GET /app/documentos/{feed}/{id}", h.document)
	app("GET /app/normas", h.normas)
	app("GET /app/instituicoes", h.institutions)
	app("GET /app/instituicoes/{raiz}", h.institution)
	h.registerAlertas(mux, app)
	h.registerEquipes(mux, app)
	h.registerTeamFeeds(app)

	mux.HandleFunc("GET /bko/feeds-personalizados", h.bkoList)
	mux.HandleFunc("GET /bko/feeds-personalizados/novo", h.bkoNew)
	mux.HandleFunc("GET /bko/feeds-personalizados/instituicoes", h.bkoPick)
	mux.HandleFunc("GET /bko/feeds-personalizados/chip", h.bkoChip)
	mux.HandleFunc("GET /bko/feeds-personalizados/vazio", func(w http.ResponseWriter, _ *http.Request) {})
	mux.HandleFunc("POST /bko/feeds-personalizados/previa", h.bkoPreview)
	mux.HandleFunc("POST /bko/feeds-personalizados/salvar", h.bkoSave)
	mux.HandleFunc("GET /bko/feeds-personalizados/{slug}", h.bkoEdit)
}

type handlers struct {
	pages     input.Pages
	admin     input.FeedAdmin
	auth      input.Auth
	alerts    input.Alerts
	accounts  input.AccountsAdmin
	teams     input.TeamsAdmin
	myTeam    input.MyTeam
	teamFeeds input.TeamFeeds
	secure    bool
}

func render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := c.Render(r.Context(), w); err != nil {
		slog.Error("bacen_app: render", "path", r.URL.Path, "err", err)
	}
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("bacen_app: page failed", "path", r.URL.Path, "err", err)
	http.Error(w, "erro interno", http.StatusInternalServerError)
}

func pageParam(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("pagina"))
	if n < 1 {
		return 1
	}
	return n
}

func (h *handlers) home(w http.ResponseWriter, r *http.Request) {
	p, err := h.pages.Home(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	render(w, r, http.StatusOK, view.Home(p))
}

func (h *handlers) search(w http.ResponseWriter, r *http.Request) {
	p, err := h.pages.Search(r.Context(), r.URL.Query().Get("q"), pageParam(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	if p.Redirect != "" {
		http.Redirect(w, r, p.Redirect, http.StatusFound)
		return
	}
	render(w, r, http.StatusOK, view.Search(p))
}

func feedQuery(r *http.Request) input.FeedQuery {
	q := r.URL.Query()
	return input.FeedQuery{Tipo: q.Get("tipo"), Decisao: q.Get("decisao"), Evento: q.Get("evento"),
		Q: strings.TrimSpace(q.Get("q")), Page: pageParam(r)}
}

func (h *handlers) feed(w http.ResponseWriter, r *http.Request) {
	p, err := h.pages.Feed(r.Context(), feedQuery(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	render(w, r, http.StatusOK, view.Feed(p))
}

func (h *handlers) customFeed(w http.ResponseWriter, r *http.Request) {
	p, ok, err := h.pages.CustomFeed(r.Context(), r.PathValue("slug"), feedQuery(r))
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

func (h *handlers) shell(ctx context.Context) input.Shell {
	sh, _ := h.pages.Shell(ctx)
	return sh
}

func (h *handlers) document(w http.ResponseWriter, r *http.Request) {
	p, ok, err := h.pages.Document(r.Context(), r.PathValue("feed"), r.PathValue("id"))
	if err != nil {
		fail(w, r, err)
		return
	}
	if !ok {
		render(w, r, http.StatusNotFound, view.DocNotFound(h.shell(r.Context())))
		return
	}
	render(w, r, http.StatusOK, view.Document(p))
}

func (h *handlers) normas(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p, err := h.pages.Normas(r.Context(), input.NormasQuery{Tipo: q.Get("tipo"), Vigente: q.Get("vigentes") == "1",
		Q: strings.TrimSpace(q.Get("q")), Page: pageParam(r)})
	if err != nil {
		fail(w, r, err)
		return
	}
	render(w, r, http.StatusOK, view.Normas(p))
}

func (h *handlers) institutions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p, err := h.pages.Institutions(r.Context(), input.InstQuery{Status: q.Get("status"), Porte: q.Get("porte"),
		CT: q.Get("ct") == "1", BaaS: q.Get("baas") == "1", Segmento: q.Get("segmento"),
		Q: strings.TrimSpace(q.Get("q")), Page: pageParam(r)})
	if err != nil {
		fail(w, r, err)
		return
	}
	render(w, r, http.StatusOK, view.Institutions(p))
}

func (h *handlers) institution(w http.ResponseWriter, r *http.Request) {
	raw := r.PathValue("raiz")
	raiz, ok := domain.NormalizeRaiz(raw)
	if !ok {
		http.Error(w, "CNPJ raiz inválido", http.StatusBadRequest)
		return
	}
	if raiz != raw {
		target := "/app/instituicoes/" + raiz
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
		return
	}
	p, found, err := h.pages.Institution(r.Context(), raiz, r.URL.Query().Get("aba"))
	if err != nil {
		fail(w, r, err)
		return
	}
	if !found {
		render(w, r, http.StatusNotFound, view.InstitutionNotFound(h.shell(r.Context())))
		return
	}
	q := r.URL.Query()
	var flash view.FollowFlash
	if id, err := strconv.ParseInt(q.Get("alerta"), 10, 64); err == nil && id > 0 {
		switch q.Get("acompanhar") {
		case "criado", "existe":
			flash = view.FollowFlash{Result: q.Get("acompanhar"), AlertID: id}
		}
	}
	render(w, r, http.StatusOK, view.Institution(p, flash))
}
