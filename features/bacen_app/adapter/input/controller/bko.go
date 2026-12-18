package controller

import (
	"bacen/features/common"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"bacen/features/bacen_app/adapter/input/view"
	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
)

func (h *handlers) bkoList(w http.ResponseWriter, r *http.Request) {
	list, err := h.admin.List(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	render(w, r, http.StatusOK, view.BkoFeeds(list))
}

func (h *handlers) form(r *http.Request, f domain.CustomFeed, prev string, isNew bool) view.FeedForm {
	roots := make([]string, len(f.Rules.Institutions))
	for i, in := range f.Rules.Institutions {
		roots[i] = in.Raiz
	}
	return view.FeedForm{Feed: f, PrevSlug: prev, IsNew: isNew, Names: h.admin.InstitutionNames(r.Context(), roots),
		Segments: h.admin.Segments(r.Context())}
}

func (h *handlers) bkoNew(w http.ResponseWriter, r *http.Request) {
	f := domain.CustomFeed{Status: domain.StatusRascunho, Rules: domain.Rules{Include: domain.Include{Mentions: true, Registry: true}}}
	render(w, r, http.StatusOK, view.BkoFeedEdit(h.form(r, f, "", true)))
}

func (h *handlers) bkoEdit(w http.ResponseWriter, r *http.Request) {
	f, ok, err := h.admin.Get(r.Context(), r.PathValue("slug"))
	if err != nil {
		fail(w, r, err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	form := h.form(r, f, f.Slug, false)
	if r.URL.Query().Get("salvo") == "1" {
		form.Saved = "Versão " + strconv.Itoa(f.Version) + " salva (" + f.Status + "). As versões anteriores foram mantidas."
	}
	render(w, r, http.StatusOK, view.BkoFeedEdit(form))
}

// parseFeed reads the editor form.
func parseFeed(r *http.Request) (domain.CustomFeed, string) {
	_ = r.ParseForm()
	v := r.PostForm
	pos, _ := strconv.Atoi(v.Get("position"))
	f := domain.CustomFeed{Name: v.Get("name"), Slug: strings.ToLower(strings.TrimSpace(v.Get("slug"))),
		Description: v.Get("description"), Position: pos, Status: domain.StatusRascunho}
	if v.Get("slug") != strings.ToLower(strings.TrimSpace(v.Get("slug"))) {
		f.Slug = strings.TrimSpace(v.Get("slug")) // keep it as typed so validation reports it
	}
	f.Rules = parseRules(v)
	switch v.Get("acao") {
	case "publicar":
		f.Status = domain.StatusPublicado
	case "ocultar":
		f.Status = domain.StatusOculto
	}
	return f, v.Get("prev_slug")
}

// parseRules reads the four rule groups shared by the feed and alert editors.
func parseRules(v url.Values) domain.Rules {
	var r domain.Rules
	seen := map[string]bool{}
	for _, raiz := range v["inst"] {
		if seen[raiz] {
			continue
		}
		seen[raiz] = true
		r.Institutions = append(r.Institutions, domain.InstRule{Raiz: raiz, Conglomerado: v.Get("congl_"+raiz) == "1"})
	}
	r.Attrs = domain.Attrs{CreditoTrabalhador: v.Get("attr_ct") == "1", BaaSProvider: v.Get("attr_baas") == "1",
		Segments: v["attr_segmento"], Sizes: v["attr_porte"]}
	r.Include = domain.Include{Mentions: v.Get("inc_mencoes") == "1", Registry: v.Get("inc_cadastro") == "1",
		DOU: v.Get("inc_dou") == "1", DOUTipos: v["dou_tipo"], Eventos: v["evento"]}
	for _, k := range strings.Split(v.Get("keywords"), "\n") {
		if k = strings.TrimSpace(k); k != "" {
			r.Keywords = append(r.Keywords, k)
		}
	}
	return r
}

func (h *handlers) bkoSave(w http.ResponseWriter, r *http.Request) {
	f, prev := parseFeed(r)
	saved, errs, err := h.admin.Save(r.Context(), f, prev)
	if err != nil {
		fail(w, r, err)
		return
	}
	if len(errs) > 0 {
		form := h.form(r, f, prev, prev == "")
		form.Errors = errs
		render(w, r, http.StatusUnprocessableEntity, view.BkoFeedEdit(form))
		return
	}
	common.SetAuditObject(r.Context(), saved.Slug)
	http.Redirect(w, r, "/bko/feeds-personalizados/"+saved.Slug+"?salvo=1", http.StatusSeeOther)
}

func (h *handlers) bkoPreview(w http.ResponseWriter, r *http.Request) {
	common.SkipAudit(r.Context())
	f, _ := parseFeed(r)
	errs := domain.FieldErrors{}
	if in := f.Rules.Include; !in.Mentions && !in.Registry && !in.DOU && len(in.Eventos) == 0 {
		errs["include"] = "Escolha ao menos uma opção em \"O que entra\"."
	}
	if len(errs) > 0 {
		render(w, r, http.StatusOK, view.PreviewBox(inputPreview(), errs))
		return
	}
	p, err := h.admin.Preview(r.Context(), f)
	if err != nil {
		fail(w, r, err)
		return
	}
	render(w, r, http.StatusOK, view.PreviewBox(p, nil))
}

func (h *handlers) bkoPick(w http.ResponseWriter, r *http.Request) {
	list, err := h.admin.Pick(r.Context(), r.URL.Query().Get("picker_q"))
	if err != nil {
		fail(w, r, err)
		return
	}
	render(w, r, http.StatusOK, view.PickerResults(pickerBase(r), list))
}

func (h *handlers) bkoChip(w http.ResponseWriter, r *http.Request) {
	raiz, ok := domain.NormalizeRaiz(r.URL.Query().Get("raiz"))
	if !ok {
		http.Error(w, "CNPJ raiz inválido", http.StatusBadRequest)
		return
	}
	names := h.admin.InstitutionNames(r.Context(), []string{raiz})
	render(w, r, http.StatusOK, view.InstChip(pickerBase(r), raiz, names[raiz], false))
}

// pickerBase is where the picker's chip routes live for this request: the
// /app editors must not call /bko routes, which only operators reach.
func pickerBase(r *http.Request) string {
	if strings.HasPrefix(r.URL.Path, "/app/") {
		return appPickerBase
	}
	return "/bko/feeds-personalizados"
}

// appPickerBase holds the picker routes of the /app editors (alerts and team
// feeds), for any signed-in user.
const appPickerBase = "/app/alertas"

func inputPreview() (p input.Preview) { return p }
