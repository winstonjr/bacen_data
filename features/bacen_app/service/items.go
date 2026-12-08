package service

import (
	"context"
	"strings"
	"time"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/output"
)

// PageSize is the number of feed items per page (§4.4).
const PageSize = 50

// docItems turns document rows into feed items with the institutions they
// cite (up to 3 shown).
func (s *Service) docItems(ctx context.Context, reg *registry, docs []output.DocRow) ([]domain.Item, map[string][]output.MentionRow, error) {
	keys := make([]string, len(docs))
	for i, d := range docs {
		keys[i] = d.Key
	}
	ms, err := s.d.Reader.Mentions(ctx, keys)
	if err != nil {
		return nil, nil, err
	}
	byDoc := map[string][]output.MentionRow{}
	for _, m := range ms {
		byDoc[m.DocKey] = append(byDoc[m.DocKey], m)
	}
	tags, err := s.eventTags(ctx, keys)
	if err != nil {
		return nil, nil, err
	}
	items := make([]domain.Item, len(docs))
	for i, d := range docs {
		items[i] = docItem(d)
		items[i].Events = tags[d.Key]
		for j, m := range byDoc[d.Key] {
			if j == 3 {
				break
			}
			items[i].Institutions = append(items[i].Institutions, reg.ref(m.Raiz, m.Name))
		}
	}
	return items, byDoc, nil
}

// eventTags returns the classified events of documents (A32), market and
// rates codes left out (they would label half the corpus without saying much).
func (s *Service) eventTags(ctx context.Context, keys []string) (map[string][]domain.EventTag, error) {
	rows, err := s.d.Reader.DocEvents(ctx, keys)
	if err != nil {
		return nil, err
	}
	out := map[string][]domain.EventTag{}
	for _, r := range rows {
		if marketEvento[r.Evento] {
			continue
		}
		out[r.DocKey] = append(out[r.DocKey], domain.EventTag{Code: r.Evento, Label: domain.EventoLabel(r.Evento),
			Adverse: r.Polaridade == "adverso"})
	}
	return out, nil
}

var marketEvento = map[string]bool{"resultado_leilao": true, "leilao_swap": true, "leilao_cambio": true,
	"oferta_publica_titulos": true, "divulgacao_taxa": true, "decisao_copom": true}

func docItem(d output.DocRow) domain.Item {
	it := domain.Item{Kind: d.Kind, Key: d.Key, Date: d.PublishedAt, Title: d.Ementa}
	if d.Kind == domain.KindRSS {
		it.Label = d.Titulo
		it.Title = ""
		it.Link, it.External = d.Link, true
		return it
	}
	it.Label = domain.DocLabel(d.Tipo, d.Numero)
	if it.Title == "" {
		it.Title = d.Titulo
	}
	if d.Snippet != "" {
		it.Detail = d.Snippet
	}
	it.Link = "/app/documentos/" + d.Feed + "/" + d.ID
	return it
}

func eventItem(reg *registry, e output.RegistryEvent) domain.Item {
	t, _ := domain.ParseDate(e.Date)
	ref := reg.ref(e.Raiz, e.Name)
	name := ref.Short
	if name == "" {
		name = e.Name
	}
	it := domain.Item{Kind: domain.KindCadastro, Key: "cad:" + itoa(e.ID), Date: t,
		Label: domain.RegistryEventLabel(e.Evento), Title: domain.RegistryEventText(e.Evento, name, e.Detail),
		Institutions: []domain.InstRef{ref}}
	if ref.Raiz != "" {
		it.Link = "/app/instituicoes/" + ref.Raiz
	}
	return it
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func decisionItems(reg *registry, rows []domain.DOURow) []domain.Item {
	ds := domain.GroupDecisions(rows)
	out := make([]domain.Item, 0, len(ds))
	for _, d := range ds {
		raiz := d.CNPJRaiz
		if d.CNPJUnknown {
			raiz = ""
		}
		out = append(out, d.Item(reg.ref(raiz, d.Instituicao)))
	}
	return out
}

// keywordMatch reports whether any keyword (folded) appears in the texts.
func keywordMatch(keywords []string, texts ...string) bool {
	if len(keywords) == 0 {
		return true
	}
	all := " " + domain.Fold(strings.Join(texts, " ")) + " "
	for _, k := range keywords {
		if f := domain.Fold(k); f != "" && strings.Contains(all, " "+f) {
			return true
		}
	}
	return false
}

// page slices merged, sorted items for page n (1-based).
func page(items []domain.Item, n int) ([]domain.Item, bool) {
	domain.SortItems(items)
	from, to := (n-1)*PageSize, n*PageSize
	if from >= len(items) {
		return nil, false
	}
	return items[from:min(to, len(items))], len(items) > to
}

func monthsAgo(t time.Time, n int) time.Time { return t.AddDate(0, -n, 0) }
