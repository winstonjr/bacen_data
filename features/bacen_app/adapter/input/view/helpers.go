// Package view renders the /app pages and the custom feed back office.
package view

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
	common "bacen/features/common/view"
)

// menu is the Feed submenu: the global feeds, then the viewer's team feeds
// under "Equipe <nome>" (equipes §3.4).
func menu(sh input.Shell) []common.AppMenuFeed {
	out := make([]common.AppMenuFeed, 0, len(sh.Feeds)+len(sh.TeamFeeds))
	for _, f := range sh.Feeds {
		out = append(out, common.AppMenuFeed{Slug: f.Slug, Name: f.Name, Path: "/app/feed/" + f.Slug})
	}
	for _, f := range sh.TeamFeeds {
		out = append(out, common.AppMenuFeed{Slug: f.Slug, Name: f.Name, Path: "/app/feed/equipe/" + f.Slug,
			Group: "Equipe " + team(sh).TeamName})
	}
	return out
}

func date(t time.Time) string { return domain.FormatDate(t) }

// dateTime is a date and time in Brasília time.
func dateTime(t time.Time) string { return t.In(domain.BRT).Format("02/01/2006 15:04") }

// isSelf: the account is the signed-in operator's own (bko_acesso K5).
func isSelf(ctx context.Context, accountID int64) bool {
	op := common.OperatorFrom(ctx)
	return op != nil && op.AccountID == accountID
}

func dayHeading(t time.Time) string {
	wd := [...]string{"domingo", "segunda-feira", "terça-feira", "quarta-feira", "quinta-feira", "sexta-feira", "sábado"}
	return domain.FormatDate(t) + " · " + wd[t.In(domain.BRT).Weekday()]
}

func itoa(n int) string { return strconv.Itoa(n) }

func thousands(n int) string { return domain.Thousands(strconv.Itoa(n)) }

func raiz(r string) string { return domain.FormatRaiz(r) }

func instURL(r string) string { return "/app/instituicoes/" + r }

// feedURL builds a Feed URL keeping the current filters, with changes.
func feedURL(base string, q input.FeedQuery, tipo, decisao string, page int) string {
	v := url.Values{}
	if tipo != "" {
		v.Set("tipo", tipo)
	}
	if decisao != "" {
		v.Set("decisao", decisao)
	}
	if q.Q != "" {
		v.Set("q", q.Q)
	}
	if q.Evento != "" {
		v.Set("evento", q.Evento)
	}
	if page > 1 {
		v.Set("pagina", strconv.Itoa(page))
	}
	if len(v) == 0 {
		return base
	}
	return base + "?" + v.Encode()
}

// eventoURL is the Feed URL with another event filter ("" clears it).
func eventoURL(q input.FeedQuery, evento string) string {
	q.Evento = evento
	return feedURL("/app/feed", q, q.Tipo, q.Decisao, 1)
}

func feedBase(p input.FeedPage) string {
	if p.Custom != nil {
		return p.Custom.Base
	}
	return "/app/feed"
}

func normasURL(q input.NormasQuery, page int) string {
	v := url.Values{}
	if q.Tipo != "" {
		v.Set("tipo", q.Tipo)
	}
	if q.Vigente {
		v.Set("vigentes", "1")
	}
	if q.Q != "" {
		v.Set("q", q.Q)
	}
	if page > 1 {
		v.Set("pagina", strconv.Itoa(page))
	}
	return "/app/normas?" + v.Encode()
}

func instListURL(q input.InstQuery, page int) string {
	v := url.Values{}
	if q.Status != "" {
		v.Set("status", q.Status)
	}
	if q.Porte != "" {
		v.Set("porte", q.Porte)
	}
	if q.CT {
		v.Set("ct", "1")
	}
	if q.BaaS {
		v.Set("baas", "1")
	}
	if q.Segmento != "" {
		v.Set("segmento", q.Segmento)
	}
	if q.Q != "" {
		v.Set("q", q.Q)
	}
	if page > 1 {
		v.Set("pagina", strconv.Itoa(page))
	}
	return "/app/instituicoes?" + v.Encode()
}

func segURL(q input.InstQuery, seg string) string {
	q.Segmento = seg
	q.Status = "operando"
	return instListURL(q, 1)
}

func monthText(yyyymm string) string {
	if len(yyyymm) != 6 {
		return yyyymm
	}
	return yyyymm[4:] + "/" + yyyymm[:4]
}

func isoDate(s string) string {
	if t, ok := domain.ParseDate(s); ok {
		return domain.FormatDate(t)
	}
	return s
}

func status(in input.InstitutionPage) string {
	if in.Inst.EmFuncionamento {
		return "Em funcionamento (Unicad " + monthText(in.Inst.UnicadUltimo) + ")"
	}
	if in.Inst.UnicadUltimo != "" {
		return "Fora do Unicad desde " + monthText(in.Inst.UnicadUltimo)
	}
	return "Somente IF.data"
}

func cityUF(m, uf string) string {
	if m == "" {
		return ""
	}
	if uf == "" {
		return titleCase(m)
	}
	return titleCase(m) + "/" + uf
}

// titleCase turns "SAO PAULO" into "Sao Paulo" (keeps accents as stored).
func titleCase(s string) string {
	if strings.ToUpper(s) != s {
		return s
	}
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		if i > 0 && (w == "de" || w == "da" || w == "do" || w == "das" || w == "dos" || w == "e") {
			continue
		}
		r := []rune(w)
		r[0] = []rune(strings.ToUpper(string(r[0])))[0]
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

func kindCount(m map[string]int, kinds ...string) int {
	n := 0
	for _, k := range kinds {
		n += m[k]
	}
	return n
}

func has(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func paragraphs(t string) []string { return strings.Split(t, "\n") }

func itemBadges(it domain.Item) []string {
	switch it.Kind {
	case domain.KindDOU:
		return it.Labels
	case domain.KindNorma:
		return []string{"Norma"}
	case domain.KindComunicado:
		return []string{"Comunicado"}
	case domain.KindAtoPresident:
		return []string{"Ato do Presidente"}
	case domain.KindAtoDiretor:
		return []string{"Ato de Diretor"}
	case domain.KindRSS:
		return []string{"Nota/relatório"}
	}
	return []string{it.Label}
}

func itemHeadline(it domain.Item) string {
	if it.Kind == domain.KindCadastro || it.Kind == "nome" || it.Kind == "unicad" {
		return it.Title
	}
	return it.Label
}

func joinReasons(r []string) string { return strings.Join(r, "; ") }

func feedTitle(p input.FeedPage) string {
	if p.Custom != nil {
		return p.Custom.Name
	}
	return "Feed"
}

// feedSlug is the active entry of the Feed submenu: the feed's address.
func feedSlug(p input.FeedPage) string {
	if p.Custom != nil {
		return p.Custom.Base
	}
	return ""
}

func urlQuery(s string) string { return url.QueryEscape(s) }

func joinLines(s []string) string { return strings.Join(s, "\n") }

func joinNames(s []string) string { return strings.Join(s, "; ") }

func previewLabel(it domain.Item) string {
	if it.Kind == domain.KindDOU && len(it.Institutions) > 0 {
		return it.Label + " · " + it.Institutions[0].Short
	}
	return itemHeadline(it)
}

func display(n string) string { return domain.DisplayCase(n) }

func user(sh input.Shell) *common.AppUser {
	if sh.Viewer == nil {
		return nil
	}
	return &common.AppUser{Name: sh.Viewer.Name, Unread: sh.Viewer.Unread, Team: sh.Viewer.Team.TeamID != 0}
}

func i64(n int64) string { return strconv.FormatInt(n, 10) }

func freqLabel(f string) string {
	switch f {
	case domain.FreqDiario:
		return "diário"
	case domain.FreqSemanal:
		return "semanal"
	}
	return "imediato"
}

func hitStyle(read bool) string {
	if read {
		return "opacity:.7"
	}
	return "border-left:3px solid #2779bd"
}

// FollowFlash is the result of "Acompanhar" shown on the institution page
// after the redirect: Result is "criado" or "existe".
type FollowFlash struct {
	Result  string
	AlertID int64
}

// splitChange cuts the detail line around the capital change so the view can
// highlight it (§12, A41).
func splitChange(it domain.Item) (before, after string, ok bool) {
	if it.Change == "" {
		return "", "", false
	}
	return strings.Cut(it.Detail, it.Change)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// team is the viewer's active team (zero TeamID = none).
func team(sh input.Shell) domain.Membership {
	if sh.Viewer == nil {
		return domain.Membership{}
	}
	return sh.Viewer.Team
}

// canDelete shows "Excluir" only to who may delete (equipes E10).
func canDelete(sh input.Shell, a domain.Alert) bool {
	return sh.Viewer != nil && domain.CanDeleteAlert(a, sh.Viewer.AccountID, sh.Viewer.Team)
}

// canShare: the creator of a personal alert, while in a team (E13).
func canShare(sh input.Shell, a domain.Alert) bool {
	return a.ID != 0 && a.TeamID == 0 && sh.Viewer != nil && sh.Viewer.Team.TeamID != 0 && a.AccountID == sh.Viewer.AccountID
}

// ownedBy splits the alerts list: personal (team false) or the team's.
func ownedBy(list []domain.Alert, team bool) []domain.Alert {
	var out []domain.Alert
	for _, a := range list {
		if (a.TeamID != 0) == team {
			out = append(out, a)
		}
	}
	return out
}

// alertsURL is /app/alertas filtered by a tag ("" = all), at a page.
func alertsURL(tag string, page int) string {
	v := url.Values{}
	if tag != "" {
		v.Set("tag", tag)
	}
	if page > 1 {
		v.Set("pagina", strconv.Itoa(page))
	}
	if len(v) == 0 {
		return "/app/alertas"
	}
	return "/app/alertas?" + v.Encode()
}

// sameTag compares tags as the filter does (equipes §3.5).
func sameTag(a, b string) bool { return domain.TagKey(a) == domain.TagKey(b) }

// tagInputs pads the alert's tags to the five inputs of the editor.
func tagInputs(tags []string) []string {
	out := append([]string(nil), tags...)
	for len(out) < domain.MaxTags {
		out = append(out, "")
	}
	return out
}
