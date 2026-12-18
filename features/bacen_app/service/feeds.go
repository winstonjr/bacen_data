package service

import (
	"context"
	"sort"
	"strings"
	"time"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
	"bacen/features/bacen_app/port/output"
)

// admitted resolves groups 1 and 2 into the set of institutions a feed
// follows: raiz → the followed raiz whose conglomerado brought it in ("" when
// direct). ok=false means the feed does not filter institutions.
func (s *Service) admitted(ctx context.Context, reg *registry, r domain.Rules) (map[string]string, bool, error) {
	if !r.FiltersInstitutions() {
		return nil, false, nil
	}
	via := map[string]string{}
	direct := map[string]bool{}
	for _, in := range r.Institutions {
		direct[in.Raiz] = true
	}
	for _, in := range r.Institutions {
		if !in.Conglomerado {
			continue
		}
		members, err := s.d.Reader.ConglomeradoMembers(ctx, in.Raiz)
		if err != nil {
			return nil, true, err
		}
		for _, m := range members {
			if !direct[m] && via[m] == "" {
				via[m] = in.Raiz
			}
		}
	}
	var candidates []string
	if len(r.Institutions) > 0 {
		for raiz := range direct {
			candidates = append(candidates, raiz)
		}
		for raiz := range via {
			candidates = append(candidates, raiz)
		}
	} else {
		for _, in := range reg.list {
			candidates = append(candidates, in.Raiz)
		}
	}
	out := map[string]string{}
	for _, raiz := range candidates {
		f := domain.InstFacts{Raiz: raiz, Via: via[raiz]}
		if in := reg.byRaiz[raiz]; in != nil {
			f.CreditoTrabalhador, f.BaaSProvider = in.CreditoTrabalhador, in.BaaSClients > 0
			f.Segment, f.Size = in.Segmento, in.Porte
		}
		if r.Admits(f) {
			out[raiz] = via[raiz]
		}
	}
	return out, true, nil
}

// evaluate returns the items of a custom feed, newest first: at most limit
// items (0 = all) published since `since` (zero = ever) (§4.5, A9–A11, A28).
func (s *Service) evaluate(ctx context.Context, f domain.CustomFeed, since time.Time, limit int) ([]domain.Item, error) {
	reg, err := s.registry(ctx)
	if err != nil {
		return nil, err
	}
	adm, filtering, err := s.admitted(ctx, reg, f.Rules)
	if err != nil {
		return nil, err
	}
	roots := make([]string, 0, len(adm))
	for r := range adm {
		roots = append(roots, r)
	}
	sort.Strings(roots)
	if filtering && len(roots) == 0 {
		return nil, nil
	}
	r := f.Rules
	var items []domain.Item
	if r.Include.Mentions {
		df := output.DocFilter{Roots: roots, FTS: domain.FTSMatchAny(r.Keywords), Since: since, Limit: limit}
		if df.Limit == 0 {
			df.Limit = 100000
		}
		if !filtering {
			// Without an institution filter the feed takes every document
			// (publications only, no RSS items) that matches the keywords.
			df.Kinds = []string{domain.KindNorma, domain.KindComunicado, domain.KindAtoPresident, domain.KindAtoDiretor}
		}
		docs, err := s.d.Reader.Docs(ctx, df)
		if err != nil {
			return nil, err
		}
		its, byDoc, err := s.docItems(ctx, reg, docs)
		if err != nil {
			return nil, err
		}
		for i := range its {
			its[i].Reasons = docReasons(reg, byDoc[its[i].Key], adm, filtering, r.Keywords)
			if filtering {
				its[i].Institutions = admittedRefs(reg, byDoc[its[i].Key], adm, its[i].Institutions)
			}
		}
		items = append(items, its...)
	}
	ef := output.EventFilter{Roots: roots, AllRoots: !filtering, Since: since}
	if r.Include.Registry {
		evs, err := s.d.Reader.RegistryEvents(ctx, ef)
		if err != nil {
			return nil, err
		}
		for _, e := range evs {
			it := eventItem(reg, e)
			if !keywordMatch(r.Keywords, it.Title) {
				continue
			}
			it.Reasons = append(viaReason(reg, adm, e.Raiz), domain.ReasonRegistry())
			items = append(items, it)
		}
	}
	if r.Include.DOU {
		ef.Tipos = r.Include.DOUTipos
		rows, err := s.d.Reader.DOUEvents(ctx, ef)
		if err != nil {
			return nil, err
		}
		for _, it := range decisionItems(reg, rows) {
			if !keywordMatch(r.Keywords, it.Title, it.Label, instNames(it)) {
				continue
			}
			raiz := ""
			if len(it.Institutions) > 0 {
				raiz = it.Institutions[0].Raiz
			}
			it.Reasons = append(viaReason(reg, adm, raiz), domain.ReasonDOU())
			items = append(items, it)
		}
	}
	if len(r.Include.Eventos) > 0 {
		evItems, err := s.eventItems(ctx, reg, r, adm, roots, filtering, since, limit)
		if err != nil {
			return nil, err
		}
		items = mergeItems(items, evItems)
	}
	domain.SortItems(items)
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

// eventItems selects the atos/comunicados and DOU decisions with one of the
// feed's classified events, about an admitted institution when groups 1–2
// filter (A35).
func (s *Service) eventItems(ctx context.Context, reg *registry, r domain.Rules, adm map[string]string, roots []string,
	filtering bool, since time.Time, limit int) ([]domain.Item, error) {
	q := output.EventQuery{Eventos: r.Include.Eventos, Roots: roots, AllRoots: !filtering, Since: since}
	if limit > 0 {
		q.Limit = limit * 5
	}
	evs, err := s.d.Reader.Events(ctx, q)
	if err != nil {
		return nil, err
	}
	codes := map[string][]string{}
	evRoots := map[string][]string{}
	var docKeys []string
	douKeys := map[string]bool{}
	for _, e := range evs {
		if _, ok := codes[e.DocKey]; !ok {
			if e.Fonte == "dou" {
				douKeys[e.DocKey] = true
			} else {
				docKeys = append(docKeys, e.DocKey)
			}
		}
		if !contains(codes[e.DocKey], e.Evento) {
			codes[e.DocKey] = append(codes[e.DocKey], e.Evento)
		}
		if e.Raiz != "" && !contains(evRoots[e.DocKey], e.Raiz) {
			evRoots[e.DocKey] = append(evRoots[e.DocKey], e.Raiz)
		}
	}
	reasons := func(key string) []string {
		var out []string
		for _, rz := range evRoots[key] {
			for _, v := range viaReason(reg, adm, rz) {
				if !contains(out, v) {
					out = append(out, v)
				}
			}
		}
		for _, c := range codes[key] {
			out = append(out, domain.ReasonEvento(c))
		}
		return out
	}
	var items []domain.Item
	if len(docKeys) > 0 {
		docs, err := s.d.Reader.Docs(ctx, output.DocFilter{Keys: docKeys, Limit: len(docKeys)})
		if err != nil {
			return nil, err
		}
		its, _, err := s.docItems(ctx, reg, docs)
		if err != nil {
			return nil, err
		}
		for i := range its {
			its[i].Reasons = reasons(its[i].Key)
			if filtering && len(evRoots[its[i].Key]) > 0 {
				its[i].Institutions = nil
				for _, rz := range evRoots[its[i].Key] {
					its[i].Institutions = append(its[i].Institutions, reg.ref(rz, rz))
				}
			}
		}
		items = append(items, its...)
	}
	if len(douKeys) > 0 {
		rows, err := s.d.Reader.DOUEvents(ctx, output.EventFilter{Roots: roots, AllRoots: !filtering, Since: since})
		if err != nil {
			return nil, err
		}
		for _, it := range decisionItems(reg, rows) {
			if douKeys[it.Key] {
				it.Reasons = reasons(it.Key)
				items = append(items, it)
			}
		}
	}
	return items, nil
}

// mergeItems adds items not already present and joins the reasons of the ones
// that are.
func mergeItems(items, more []domain.Item) []domain.Item {
	idx := map[string]int{}
	for i, it := range items {
		idx[it.Key] = i
	}
	for _, it := range more {
		if i, ok := idx[it.Key]; ok {
			for _, r := range it.Reasons {
				if !contains(items[i].Reasons, r) {
					items[i].Reasons = append(items[i].Reasons, r)
				}
			}
			continue
		}
		idx[it.Key] = len(items)
		items = append(items, it)
	}
	return items
}

func viaReason(reg *registry, adm map[string]string, raiz string) []string {
	if v := adm[raiz]; v != "" {
		return []string{domain.ReasonVia(reg.ref(v, v).Short)}
	}
	return nil
}

// docReasons explains why a document is in the feed (the "por que aparece"
// column).
func docReasons(reg *registry, ms []output.MentionRow, adm map[string]string, filtering bool, keywords []string) []string {
	var out []string
	if filtering {
		for _, m := range ms {
			v, ok := adm[m.Raiz]
			if !ok {
				continue
			}
			var reason string
			switch {
			case v != "":
				reason = domain.ReasonVia(reg.ref(v, v).Short)
			case m.How == "cnpj":
				reason = domain.ReasonCNPJ(m.Raiz)
			default:
				reason = domain.ReasonNome()
			}
			reason += " (" + reg.ref(m.Raiz, m.Name).Short + ")"
			if !contains(out, reason) {
				out = append(out, reason)
			}
		}
	}
	if len(keywords) > 0 {
		out = append(out, domain.ReasonKeyword(strings.Join(keywords, "\", \"")))
	}
	return out
}

// admittedRefs shows the followed institutions a document cites first.
func admittedRefs(reg *registry, ms []output.MentionRow, adm map[string]string, def []domain.InstRef) []domain.InstRef {
	var out []domain.InstRef
	for _, m := range ms {
		if _, ok := adm[m.Raiz]; ok {
			out = append(out, reg.ref(m.Raiz, m.Name))
		}
	}
	if len(out) == 0 {
		return def
	}
	return out
}

// CustomFeed implements input.Pages: a published custom feed (A9–A12).
func (s *Service) CustomFeed(ctx context.Context, slug string, q input.FeedQuery) (input.FeedPage, bool, error) {
	if q.Page < 1 {
		q.Page = 1
	}
	p := input.FeedPage{Query: q}
	var err error
	if p.Shell, err = s.Shell(ctx); err != nil {
		return p, false, err
	}
	f, ok, err := s.d.Feeds.CurrentFeed(ctx, 0, slug)
	if err != nil || !ok || f.Status != domain.StatusPublicado {
		return p, false, err
	}
	return s.customFeedPage(ctx, p, f, "/app/feed/"+f.Slug)
}

// customFeedPage fills a published custom feed's page (global or a team's).
func (s *Service) customFeedPage(ctx context.Context, p input.FeedPage, f domain.CustomFeed, base string) (input.FeedPage, bool, error) {
	q := p.Query
	reg, err := s.registry(ctx)
	if err != nil {
		return p, false, err
	}
	info := &input.CustomFeedInfo{Slug: f.Slug, Name: f.Name, Description: f.Description, Base: base, Rules: ruleTexts(reg, f.Rules)}
	for _, in := range f.Rules.Institutions {
		info.Institutions = append(info.Institutions, reg.ref(in.Raiz, in.Raiz))
	}
	p.Custom = info
	items, err := s.evaluate(ctx, f, time.Time{}, q.Page*PageSize+1)
	if err != nil {
		return p, false, err
	}
	pg, more := page(items, q.Page)
	p.Days = domain.GroupByDay(pg)
	p.HasMore, p.NextPage = more, q.Page+1
	return p, true, nil
}

// ruleTexts describes a feed's rules for its page.
func ruleTexts(reg *registry, r domain.Rules) []string {
	var out []string
	if len(r.Institutions) > 0 {
		var names []string
		for _, in := range r.Institutions {
			n := reg.ref(in.Raiz, in.Raiz).Short
			if in.Conglomerado {
				n += " (com o conglomerado)"
			}
			names = append(names, n)
		}
		out = append(out, "Instituições: "+strings.Join(names, ", "))
	}
	var attrs []string
	if r.Attrs.CreditoTrabalhador {
		attrs = append(attrs, "habilitada no Crédito do Trabalhador")
	}
	if r.Attrs.BaaSProvider {
		attrs = append(attrs, "provedora de BaaS")
	}
	attrs = append(attrs, r.Attrs.Segments...)
	attrs = append(attrs, r.Attrs.Sizes...)
	if len(attrs) > 0 {
		out = append(out, "Atributos: "+strings.Join(attrs, " ou "))
	}
	var inc []string
	if r.Include.Mentions {
		inc = append(inc, "publicações que citam")
	}
	if r.Include.Registry {
		inc = append(inc, "eventos do cadastro")
	}
	if r.Include.DOU {
		d := "decisões do BCB no DOU"
		if len(r.Include.DOUTipos) > 0 {
			var ls []string
			for _, t := range r.Include.DOUTipos {
				ls = append(ls, strings.ToLower(domain.DOUTipoLabels[t]))
			}
			d += " (" + strings.Join(ls, ", ") + ")"
		}
		inc = append(inc, d)
	}
	if len(r.Include.Eventos) > 0 {
		var ls []string
		for _, e := range r.Include.Eventos {
			ls = append(ls, strings.ToLower(domain.EventoLabel(e)))
		}
		inc = append(inc, "eventos classificados ("+strings.Join(ls, ", ")+")")
	}
	out = append(out, "O que entra: "+strings.Join(inc, ", "))
	if len(r.Keywords) > 0 {
		out = append(out, "Palavras-chave: "+strings.Join(r.Keywords, ", "))
	}
	return out
}

// List implements input.FeedAdmin: the global feeds only (E17).
func (s *Service) List(ctx context.Context) ([]input.FeedSummary, error) {
	return s.feedSummaries(ctx, 0)
}

func (s *Service) feedSummaries(ctx context.Context, teamID int64) ([]input.FeedSummary, error) {
	feeds, err := s.d.Feeds.CurrentFeeds(ctx, teamID)
	if err != nil {
		return nil, err
	}
	out := make([]input.FeedSummary, 0, len(feeds))
	for _, f := range feeds {
		n, err := s.d.Feeds.FeedVersions(ctx, teamID, f.Slug)
		if err != nil {
			return nil, err
		}
		out = append(out, input.FeedSummary{CustomFeed: f, Versions: n})
	}
	return out, nil
}

// Get implements input.FeedAdmin.
func (s *Service) Get(ctx context.Context, slug string) (domain.CustomFeed, bool, error) {
	return s.d.Feeds.CurrentFeed(ctx, 0, slug)
}

// Save implements input.FeedAdmin: validates and appends a new version (A13,
// A14) of a global feed. prevSlug is the slug being edited ("" for a new feed).
func (s *Service) Save(ctx context.Context, f domain.CustomFeed, prevSlug string) (domain.CustomFeed, domain.FieldErrors, error) {
	f.TeamID, f.CreatedBy = 0, 0
	return s.saveFeed(ctx, f, prevSlug)
}

// saveFeed validates and appends a version in f.TeamID's feeds; slugs are
// unique per owner (E16).
func (s *Service) saveFeed(ctx context.Context, f domain.CustomFeed, prevSlug string) (domain.CustomFeed, domain.FieldErrors, error) {
	f.Name, f.Slug, f.Description = strings.TrimSpace(f.Name), strings.TrimSpace(f.Slug), strings.TrimSpace(f.Description)
	var kws []string
	for _, k := range f.Rules.Keywords {
		if k = strings.TrimSpace(k); k != "" && !contains(kws, k) {
			kws = append(kws, k)
		}
	}
	f.Rules.Keywords = kws
	var lookupErr error
	taken := func(slug string) bool {
		if slug == prevSlug && prevSlug != "" {
			return false
		}
		_, ok, err := s.d.Feeds.CurrentFeed(ctx, f.TeamID, slug)
		if err != nil {
			lookupErr = err
		}
		return ok
	}
	if errs := domain.Validate(f, taken); len(errs) > 0 || lookupErr != nil {
		return f, errs, lookupErr
	}
	saved, err := s.d.Feeds.SaveFeed(ctx, f, prevSlug, s.d.Clock.Now())
	return saved, nil, err
}

// PreviewMonths is the window of the back-office preview (§4.9).
const PreviewMonths = 6

// Preview implements input.FeedAdmin with the same evaluation as /app (A15).
func (s *Service) Preview(ctx context.Context, f domain.CustomFeed) (input.Preview, error) {
	items, err := s.evaluate(ctx, f, monthsAgo(s.d.Clock.Now(), PreviewMonths), 0)
	if err != nil {
		return input.Preview{}, err
	}
	return input.Preview{Count: len(items), Latest: items[:min(5, len(items))]}, nil
}

// Pick implements input.FeedAdmin: the institution picker searches current
// name, old names and CNPJ, and shows the old names (A13).
func (s *Service) Pick(ctx context.Context, q string) ([]input.PickerResult, error) {
	words := domain.Tokens(q)
	if len(words) == 0 {
		return nil, nil
	}
	reg, err := s.registry(ctx)
	if err != nil {
		return nil, err
	}
	if r, ok := domain.QueryRaiz(q); ok {
		words = []string{r}
	}
	var list []output.Institution
	for _, in := range reg.list {
		if reg.match(in.Raiz, words) {
			list = append(list, in)
		}
	}
	sortInstitutions(list)
	out := make([]input.PickerResult, 0, min(20, len(list)))
	for _, in := range list[:min(20, len(list))] {
		out = append(out, input.PickerResult{Raiz: in.Raiz, Nome: in.Nome, OldNames: reg.oldNames[in.Raiz], Segmento: in.Segmento})
	}
	return out, nil
}

// InstitutionNames implements input.FeedAdmin (names for the editor chips).
func (s *Service) InstitutionNames(ctx context.Context, roots []string) map[string]string {
	out := map[string]string{}
	reg, err := s.registry(ctx)
	if err != nil {
		return out
	}
	for _, r := range roots {
		out[r] = reg.ref(r, r).Name
	}
	return out
}

// Segments implements input.FeedAdmin: segments with operating institutions.
func (s *Service) Segments(ctx context.Context) []string {
	reg, err := s.registry(ctx)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, in := range reg.list {
		if in.Segmento != "" && in.EmFuncionamento && !seen[in.Segmento] {
			seen[in.Segmento] = true
			out = append(out, in.Segmento)
		}
	}
	sort.Strings(out)
	return out
}
