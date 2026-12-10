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

var dayKinds = []string{domain.KindComunicado, domain.KindAtoPresident, domain.KindAtoDiretor}

// Home implements input.Pages (§4.3, A5, A29).
func (s *Service) Home(ctx context.Context) (input.HomePage, error) {
	var p input.HomePage
	var err error
	if p.Shell, err = s.Shell(ctx); err != nil {
		return p, err
	}
	reg, err := s.registry(ctx)
	if err != nil {
		return p, err
	}
	day, err := s.d.Reader.LastDocDay(ctx, dayKinds)
	if err != nil {
		return p, err
	}
	if d, ok := domain.ParseDate(day); ok {
		p.Day = d
		docs, err := s.d.Reader.Docs(ctx, output.DocFilter{Kinds: dayKinds, Day: day, Limit: 200})
		if err != nil {
			return p, err
		}
		if p.DayItems, _, err = s.docItems(ctx, reg, docs); err != nil {
			return p, err
		}
		p.DayCounts = map[string]int{}
		for _, it := range p.DayItems {
			p.DayCounts[it.Kind]++
		}
		monday := d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
		if p.WeekNormas, err = s.d.Reader.CountDocs(ctx, output.DocFilter{Kinds: []string{domain.KindNorma},
			Since: monday, Until: monday.AddDate(0, 0, 7)}); err != nil {
			return p, err
		}
	}
	ctDate, ctCount, err := s.d.Reader.LatestCT(ctx)
	if err != nil {
		return p, err
	}
	p.CTDate, _ = domain.ParseDate(ctDate)
	p.CTCount = ctCount
	if m, err := s.d.Reader.LatestUnicad(ctx); err != nil {
		return p, err
	} else if len(m) == 6 {
		p.UnicadMonth = m[4:] + "/" + m[:4]
	}
	rows, err := s.d.Reader.DOUEvents(ctx, output.EventFilter{AllRoots: true, Limit: 300})
	if err != nil {
		return p, err
	}
	ds := domain.GroupDecisions(rows)
	if len(ds) > 0 {
		p.DOUDate = ds[0].Publicacao
		counts := map[string]int{}
		for _, d := range ds {
			if !d.Publicacao.Equal(p.DOUDate) {
				continue
			}
			p.DOUTotal++
			for _, t := range d.Tipos {
				counts[t]++
			}
		}
		for _, t := range domain.DOUTipoOrder {
			if counts[t] > 0 {
				p.DOUCounts = append(p.DOUCounts, input.LabelCount{Key: t, Label: domain.DOUTipoLabels[t], Count: counts[t]})
			}
		}
	}
	if p.Highlights, err = s.highlights(ctx, reg, 8); err != nil {
		return p, err
	}
	return p, nil
}

// highlights are the latest atos/comunicados with a notable classified event,
// with the institutions the event concerns (A34).
func (s *Service) highlights(ctx context.Context, reg *registry, n int) ([]domain.Item, error) {
	evs, err := s.d.Reader.Events(ctx, output.EventQuery{Eventos: domain.NotableEventos, Fonte: "ato_comunicado",
		AllRoots: true, Limit: n * 10})
	if err != nil {
		return nil, err
	}
	var keys []string
	roots := map[string][]string{}
	for _, e := range evs {
		if _, ok := roots[e.DocKey]; !ok {
			if len(keys) == n {
				continue
			}
			keys = append(keys, e.DocKey)
			roots[e.DocKey] = nil
		}
		if e.Raiz != "" && !contains(roots[e.DocKey], e.Raiz) {
			roots[e.DocKey] = append(roots[e.DocKey], e.Raiz)
		}
	}
	if len(keys) == 0 {
		return nil, nil
	}
	docs, err := s.d.Reader.Docs(ctx, output.DocFilter{Keys: keys, Limit: len(keys)})
	if err != nil {
		return nil, err
	}
	items, _, err := s.docItems(ctx, reg, docs)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if rs := roots[items[i].Key]; len(rs) > 0 {
			items[i].Institutions = nil
			for _, r := range rs {
				items[i].Institutions = append(items[i].Institutions, reg.ref(r, r))
			}
		}
	}
	domain.SortItems(items)
	return items, nil
}

// BannerMonths is how far back an adverse event raises the banner (A33).
const BannerMonths = 24

// banner is the latest adverse classified event of an institution, if recent.
func (s *Service) banner(ctx context.Context, raiz string) (*input.Banner, error) {
	evs, err := s.d.Reader.Events(ctx, output.EventQuery{Roots: []string{raiz}, Polaridade: "adverso",
		Since: monthsAgo(s.d.Clock.Now(), BannerMonths), Limit: 50})
	if err != nil || len(evs) == 0 {
		return nil, err
	}
	// The latest date wins; on that date the most severe event, and the act
	// itself (Ato) over the comunicado that announces it.
	e := evs[0]
	for _, c := range evs[1:] {
		if c.Data != evs[0].Data {
			break
		}
		if severity(c) > severity(e) {
			e = c
		}
	}
	b := &input.Banner{Label: domain.EventoLabel(e.Evento), Stage: stageLabel(e.Estagio)}
	b.Date, _ = domain.ParseDate(e.Data)
	if e.Fonte == "ato_comunicado" {
		b.Doc = domain.DocLabel(e.Tipo, e.Numero)
		if feed, id, ok := strings.Cut(e.DocKey, ":"); ok {
			b.Link = "/app/documentos/" + feed + "/" + id
		}
	}
	return b, nil
}

var severityRank = map[string]int{"liquidacao_extrajudicial": 9, "intervencao": 8, "raet": 7,
	"cancelamento_autorizacao": 6, "indisponibilidade_bens": 5, "inabilitacao": 4, "penalidade": 4,
	"processo_sancionador": 3, "inquerito": 2}

func severity(e output.EventRow) int {
	n := severityRank[e.Evento] * 10
	if strings.HasPrefix(e.Tipo, "Ato") {
		n++
	}
	return n
}

var stageLabels = map[string]string{
	"intencao_pedido": "intenção ou pedido", "consulta_publica": "consulta pública", "aprovado_decretado": "decretado",
	"prorrogado": "prorrogado", "encerrado_cessado": "encerrado", "arquivado": "arquivado", "indeferido": "indeferido",
	"retificacao": "retificado",
}

func stageLabel(s string) string { return stageLabels[s] }

func eventoOptions() []input.LabelCount {
	out := make([]input.LabelCount, 0, len(domain.EventoFilterOrder))
	for _, e := range domain.EventoFilterOrder {
		out = append(out, input.LabelCount{Key: e, Label: domain.EventoLabel(e)})
	}
	return out
}

func douTipoOptions() []input.LabelCount {
	out := make([]input.LabelCount, 0, len(domain.DOUTipoOrder))
	for _, t := range domain.DOUTipoOrder {
		out = append(out, input.LabelCount{Key: t, Label: domain.DOUTipoLabels[t]})
	}
	return out
}

// Feed implements input.Pages (§4.4, A6–A8, A25, A26).
func (s *Service) Feed(ctx context.Context, q input.FeedQuery) (input.FeedPage, error) {
	if q.Page < 1 {
		q.Page = 1
	}
	p := input.FeedPage{Query: q, Filter: domain.FilterByKey(q.Tipo), DOUTipos: douTipoOptions(), Eventos: eventoOptions()}
	p.Query.Tipo = p.Filter.Key
	if p.Filter.Key != "dou" {
		p.Query.Decisao = ""
	}
	if !domain.ValidEvento(q.Evento) {
		p.Query.Evento = ""
	}
	evento := p.Query.Evento
	var err error
	if p.Shell, err = s.Shell(ctx); err != nil {
		return p, err
	}
	reg, err := s.registry(ctx)
	if err != nil {
		return p, err
	}
	want := q.Page*PageSize + 1
	kinds := p.Filter.Kinds
	has := func(k string) bool { return len(kinds) == 0 || contains(kinds, k) }
	words := domain.Tokens(q.Q)
	var items []domain.Item

	var docKinds []string
	for _, k := range []string{domain.KindNorma, domain.KindComunicado, domain.KindAtoPresident, domain.KindAtoDiretor, domain.KindRSS} {
		// Only atos and comunicados are classified (A31).
		if has(k) && (evento == "" || k == domain.KindComunicado || k == domain.KindAtoPresident || k == domain.KindAtoDiretor) {
			docKinds = append(docKinds, k)
		}
	}
	if len(docKinds) > 0 {
		docs, err := s.d.Reader.Docs(ctx, output.DocFilter{Kinds: docKinds, FTS: domain.Query{Words: words}.FTSMatch(),
			Evento: evento, Limit: want})
		if err != nil {
			return p, err
		}
		its, _, err := s.docItems(ctx, reg, docs)
		if err != nil {
			return p, err
		}
		items = append(items, its...)
	}
	if has(domain.KindCadastro) && evento == "" {
		evs, err := s.d.Reader.RegistryEvents(ctx, output.EventFilter{AllRoots: true, Limit: wantFiltered(want, words)})
		if err != nil {
			return p, err
		}
		for _, e := range evs {
			it := eventItem(reg, e)
			if len(words) == 0 || keywordMatch([]string{q.Q}, it.Title, e.Name) {
				items = append(items, it)
			}
		}
	}
	if has(domain.KindDOU) {
		var tipos []string
		if q.Decisao != "" {
			if _, ok := domain.DOUTipoLabels[q.Decisao]; ok {
				tipos = []string{q.Decisao}
			} else {
				p.Query.Decisao = ""
			}
		}
		limit := wantFiltered(want, words)
		var keep map[string]bool
		if evento != "" {
			// DOU decisions with that event, through ref_eventos.
			evs, err := s.d.Reader.Events(ctx, output.EventQuery{Eventos: []string{evento}, Fonte: "dou", AllRoots: true})
			if err != nil {
				return p, err
			}
			keep = map[string]bool{}
			for _, e := range evs {
				keep[e.DocKey] = true
			}
			limit = 0
		}
		rows, err := s.d.Reader.DOUEvents(ctx, output.EventFilter{AllRoots: true, Tipos: tipos, Limit: limit})
		if err != nil {
			return p, err
		}
		for _, it := range decisionItems(reg, rows) {
			if keep != nil && !keep[it.Key] {
				continue
			}
			if len(words) == 0 || keywordMatch([]string{q.Q}, it.Title, it.Label, instNames(it)) {
				items = append(items, it)
			}
		}
	}
	pg, more := page(items, q.Page)
	p.Days = domain.GroupByDay(pg)
	p.HasMore, p.NextPage = more, q.Page+1
	return p, nil
}

// wantFiltered widens the fetch when rows are filtered in Go afterwards.
func wantFiltered(want int, words []string) int {
	if len(words) > 0 {
		return 0 // no limit: filter everything (events and decisions are a few thousand rows)
	}
	return want
}

func instNames(it domain.Item) string {
	var b []string
	for _, r := range it.Institutions {
		b = append(b, r.Name)
	}
	return strings.Join(b, " ")
}

// Document implements input.Pages (§4.10, A21, A22).
func (s *Service) Document(ctx context.Context, feed, id string) (input.DocPage, bool, error) {
	var p input.DocPage
	var err error
	if p.Shell, err = s.Shell(ctx); err != nil {
		return p, false, err
	}
	d, ok, err := s.d.Reader.Doc(ctx, feed, id)
	if err != nil || !ok {
		return p, ok, err
	}
	reg, err := s.registry(ctx)
	if err != nil {
		return p, false, err
	}
	p.Doc = d.DocRow
	p.Label = domain.DocLabel(d.Tipo, d.Numero)
	switch {
	case d.Cancelado:
		p.Status = "cancelada"
	case d.Revogado:
		p.Status = "revogada"
	default:
		p.Status = "vigente"
	}
	p.Texto = domain.PlainText(d.Texto)
	p.PDFLink = d.PDFURL
	ms, err := s.d.Reader.Mentions(ctx, []string{d.Key})
	if err != nil {
		return p, false, err
	}
	for _, m := range ms {
		p.Institutions = append(p.Institutions, reg.ref(m.Raiz, m.Name))
	}
	return p, true, nil
}

// Normas implements input.Pages (§4.10, A21).
func (s *Service) Normas(ctx context.Context, q input.NormasQuery) (input.NormasPage, error) {
	if q.Page < 1 {
		q.Page = 1
	}
	p := input.NormasPage{Query: q}
	var err error
	if p.Shell, err = s.Shell(ctx); err != nil {
		return p, err
	}
	if p.Tipos, err = s.d.Reader.NormaTipos(ctx); err != nil {
		return p, err
	}
	reg, err := s.registry(ctx)
	if err != nil {
		return p, err
	}
	f := output.DocFilter{Kinds: []string{domain.KindNorma}, OnlyActive: q.Vigente,
		FTS: domain.Query{Words: domain.Tokens(q.Q)}.FTSMatch()}
	if q.Tipo != "" {
		f.Tipos = []string{q.Tipo}
	}
	if p.Total, err = s.d.Reader.CountDocs(ctx, f); err != nil {
		return p, err
	}
	f.Offset, f.Limit = (q.Page-1)*PageSize, PageSize
	docs, err := s.d.Reader.Docs(ctx, f)
	if err != nil {
		return p, err
	}
	if p.Items, _, err = s.docItems(ctx, reg, docs); err != nil {
		return p, err
	}
	p.HasMore, p.NextPage = q.Page*PageSize < p.Total, q.Page+1
	return p, nil
}

// Institutions implements input.Pages (§4.6, A16).
func (s *Service) Institutions(ctx context.Context, q input.InstQuery) (input.InstitutionsPage, error) {
	if q.Page < 1 {
		q.Page = 1
	}
	p := input.InstitutionsPage{Query: q}
	var err error
	if p.Shell, err = s.Shell(ctx); err != nil {
		return p, err
	}
	reg, err := s.registry(ctx)
	if err != nil {
		return p, err
	}
	segs := map[string]int{}
	words := domain.Tokens(q.Q)
	var rows []output.Institution
	for _, in := range reg.list {
		p.KPIs.Total++
		if in.EmFuncionamento {
			p.KPIs.Operando++
			if in.Segmento != "" {
				segs[in.Segmento]++
			}
		}
		if in.CreditoTrabalhador {
			p.KPIs.CT++
		}
		if in.BaaSClients > 0 {
			p.KPIs.BaaSProviders++
		}
		if !instPasses(reg, in, q, words) {
			continue
		}
		rows = append(rows, in)
	}
	for k, v := range segs {
		p.Segments = append(p.Segments, input.LabelCount{Key: k, Label: k, Count: v})
	}
	sort.Slice(p.Segments, func(i, j int) bool {
		if p.Segments[i].Count != p.Segments[j].Count {
			return p.Segments[i].Count > p.Segments[j].Count
		}
		return p.Segments[i].Label < p.Segments[j].Label
	})
	sortInstitutions(rows)
	p.Total = len(rows)
	from := (q.Page - 1) * PageSize
	if from < len(rows) {
		p.Rows = rows[from:min(len(rows), from+PageSize)]
	}
	p.HasMore, p.NextPage = from+PageSize < len(rows), q.Page+1
	return p, nil
}

func instPasses(reg *registry, in output.Institution, q input.InstQuery, words []string) bool {
	switch q.Status {
	case "operando":
		if !in.EmFuncionamento {
			return false
		}
	case "nao-operando":
		if in.EmFuncionamento {
			return false
		}
	case "LE", "LO", "F":
		if in.SituacaoIFData != q.Status {
			return false
		}
	}
	if q.Porte != "" && in.Porte != q.Porte {
		return false
	}
	if q.CT && !in.CreditoTrabalhador {
		return false
	}
	if q.BaaS && in.BaaSClients == 0 {
		return false
	}
	if q.Segmento != "" && in.Segmento != q.Segmento {
		return false
	}
	return reg.match(in.Raiz, words)
}

// Institution implements input.Pages (§4.7, A17, A18, A27).
func (s *Service) Institution(ctx context.Context, raiz, tab string) (input.InstitutionPage, bool, error) {
	var p input.InstitutionPage
	var err error
	if p.Shell, err = s.Shell(ctx); err != nil {
		return p, false, err
	}
	reg, err := s.registry(ctx)
	if err != nil {
		return p, false, err
	}
	in := reg.byRaiz[raiz]
	if in == nil {
		return p, false, nil
	}
	p.Inst = *in
	if p.HasConglomerado, err = s.hasConglomerado(ctx, raiz); err != nil {
		return p, false, err
	}
	if p.Banner, err = s.banner(ctx, raiz); err != nil {
		return p, false, err
	}
	switch tab {
	case "documentos", "baas", "nomes":
		p.Tab = tab
	default:
		p.Tab = "linha-do-tempo"
	}
	if p.DocCount, err = s.d.Reader.CountMentions(ctx, raiz); err != nil {
		return p, false, err
	}
	douRows, err := s.d.Reader.DOUEvents(ctx, output.EventFilter{Roots: []string{raiz}})
	if err != nil {
		return p, false, err
	}
	decisions := domain.GroupDecisions(douRows)
	p.DOUCount = len(decisions)
	for _, d := range decisions {
		if d.CapitalPara != nil {
			p.LastCapital = domain.FormatBRL(*d.CapitalPara) + " em " + domain.FormatDate(d.Publicacao)
			break
		}
	}
	if p.Names, err = s.d.Reader.Names(ctx, raiz); err != nil {
		return p, false, err
	}
	switch p.Tab {
	case "documentos":
		docs, err := s.d.Reader.Docs(ctx, output.DocFilter{Roots: []string{raiz}, Limit: 500})
		if err != nil {
			return p, false, err
		}
		if p.Docs, _, err = s.docItems(ctx, reg, docs); err != nil {
			return p, false, err
		}
	case "baas":
		if p.BaaS, err = s.d.Reader.BaaSClients(ctx, raiz); err != nil {
			return p, false, err
		}
	case "linha-do-tempo":
		var items []domain.Item
		docs, err := s.d.Reader.Docs(ctx, output.DocFilter{Roots: []string{raiz}, Limit: 500})
		if err != nil {
			return p, false, err
		}
		its, _, err := s.docItems(ctx, reg, docs)
		if err != nil {
			return p, false, err
		}
		items = append(items, its...)
		evs, err := s.d.Reader.RegistryEvents(ctx, output.EventFilter{Roots: []string{raiz}})
		if err != nil {
			return p, false, err
		}
		for _, e := range evs {
			items = append(items, eventItem(reg, e))
		}
		items = append(items, decisionItems(reg, douRows)...)
		items = append(items, nameChangeItems(raiz, p.Names)...)
		if t, ok := monthDate(in.UnicadPrimeiro); ok {
			items = append(items, domain.Item{Kind: "unicad", Key: "unicad:" + raiz, Date: t,
				Label: "Cadastro", Title: "Primeira aparição no Unicad (" + monthText(in.UnicadPrimeiro) + ")"})
		}
		domain.SortItems(items)
		for _, it := range items {
			y := it.Date.In(domain.BRT).Year()
			if n := len(p.Timeline); n == 0 || p.Timeline[n-1].Year != y {
				p.Timeline = append(p.Timeline, input.TimelineYear{Year: y})
			}
			p.Timeline[len(p.Timeline)-1].Items = append(p.Timeline[len(p.Timeline)-1].Items, it)
		}
	}
	return p, true, nil
}

// nameChangeItems dates each change of name by the first month of the new
// name (Unicad names first, IF.data when there is no Unicad history).
func nameChangeItems(raiz string, names []output.NameRow) []domain.Item {
	var src []output.NameRow
	for _, fonte := range []string{"unicad", "ifdata"} {
		for _, n := range names {
			if n.Fonte == fonte {
				src = append(src, n)
			}
		}
		if len(src) > 0 {
			break
		}
	}
	sort.SliceStable(src, func(i, j int) bool { return src[i].Primeiro < src[j].Primeiro })
	var out []domain.Item
	for i := 1; i < len(src); i++ {
		prev, cur := src[i-1], src[i]
		if strings.Join(domain.NameTokens(prev.Nome), " ") == strings.Join(domain.NameTokens(cur.Nome), " ") {
			continue
		}
		t, ok := monthDate(cur.Primeiro)
		if !ok {
			continue
		}
		out = append(out, domain.Item{Kind: "nome", Key: "nome:" + raiz + ":" + cur.Primeiro, Date: t,
			Label: "Mudança de nome", Title: "De " + prev.Nome + " para " + cur.Nome + " (" + monthText(cur.Primeiro) + ")"})
	}
	return out
}

func monthDate(yyyymm string) (time.Time, bool) {
	if len(yyyymm) != 6 {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("200601", yyyymm, domain.BRT)
	return t, err == nil
}

func monthText(yyyymm string) string {
	if len(yyyymm) != 6 {
		return yyyymm
	}
	return yyyymm[4:] + "/" + yyyymm[:4]
}

// Search implements input.Pages (§4.2, A2–A4).
func (s *Service) Search(ctx context.Context, raw string, pg int) (input.SearchPage, error) {
	if pg < 1 {
		pg = 1
	}
	p := input.SearchPage{Q: strings.TrimSpace(raw), Page: pg}
	var err error
	if p.Shell, err = s.Shell(ctx); err != nil {
		return p, err
	}
	q := domain.ParseQuery(raw)
	if q.Raw == "" {
		return p, nil
	}
	reg, err := s.registry(ctx)
	if err != nil {
		return p, err
	}
	if q.Raiz != "" {
		if reg.byRaiz[q.Raiz] != nil {
			p.Redirect = "/app/instituicoes/" + q.Raiz
			return p, nil
		}
	}
	const per = 20
	var insts []output.Institution
	for _, in := range reg.list {
		if reg.match(in.Raiz, q.Words) {
			insts = append(insts, in)
		}
	}
	sortInstitutions(insts)
	p.InstTotal = len(insts)
	if pg == 1 {
		p.Institutions = insts[:min(len(insts), per)]
	}
	var docs []output.DocRow
	if q.Tipo != "" && pg == 1 {
		if docs, err = s.d.Reader.DocByNumber(ctx, q.Tipo, q.Numero); err != nil {
			return p, err
		}
	}
	if m := q.FTSMatch(); m != "" {
		f := output.DocFilter{FTS: m, Rank: true}
		if p.DocTotal, err = s.d.Reader.CountDocs(ctx, f); err != nil {
			return p, err
		}
		f.Offset, f.Limit = (pg-1)*per, per
		more, err := s.d.Reader.Docs(ctx, f)
		if err != nil {
			return p, err
		}
		seen := map[string]bool{}
		for _, d := range docs {
			seen[d.Key] = true
		}
		for _, d := range more {
			if !seen[d.Key] {
				docs = append(docs, d)
			}
		}
		p.HasMore = pg*per < p.DocTotal
	}
	if p.Docs, _, err = s.docItems(ctx, reg, docs); err != nil {
		return p, err
	}
	return p, nil
}
