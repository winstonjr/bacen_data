// Package servico implements history strategies on BCB's site content API
// (/api/servico/sitebcb/...), the JSON behind the site's own list pages:
//
//   - servico_list: one request returns the whole list the site exposes
//     (Notícias and Notas à imprensa: the latest 100 only; Resenha do
//     Mercado Aberto: every weekly report since 2003).
//   - servico_ano: "<id>/Anos" lists the years that have items and
//     "<id>?ano=YYYY" returns one year; walked newest year first.
package servico

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
)

// BaseURL is the content API root.
const BaseURL = domain.BCBBaseURL + "/api/servico/sitebcb"

var brt = time.FixedZone("BRT", -3*3600)

// Getter is the subset of bcbhttp.Client needed here.
type Getter interface {
	Get(ctx context.Context, url, accept string) ([]byte, int, error)
}

func getConteudo(ctx context.Context, g Getter, u string) ([]json.RawMessage, error) {
	body, _, err := g.Get(ctx, u, "application/json")
	if err != nil {
		return nil, err
	}
	var resp struct {
		Conteudo []json.RawMessage `json:"conteudo"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, &output.FetchError{URL: u, Status: 200, Body: body, Err: fmt.Errorf("decode: %w", err)}
	}
	return resp.Conteudo, nil
}

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// ---------- servico_list ----------

type listFeed struct {
	path       string
	compatible bool
	convert    func(raw json.RawMessage) (domain.Candidate, error)
}

var listFeeds = map[string]listFeed{
	"noticias":             {path: "noticias?quantidade=100", compatible: true, convert: newsItem("noticia")},
	"notasimprensa":        {path: "notasImprensa?quantidade=100", compatible: false, convert: newsItem("nota")},
	"resenhamercadoaberto": {path: "resenhamercadoaberto?quantidade=100000", compatible: true, convert: resenhaItem},
}

// ListSource implements servico_list.
type ListSource struct {
	http Getter
	base string
}

// NewList builds a ListSource against production.
func NewList(g Getter) *ListSource { return &ListSource{http: g, base: BaseURL} }

// NewListWithBase is used by tests.
func NewListWithBase(g Getter, base string) *ListSource { return &ListSource{http: g, base: base} }

var _ output.HistorySource = (*ListSource)(nil)

// HashCompatible: Notícias carry the same title and body as the feed (checked
// against fixtures); Notas à imprensa have no body in JSON; Resenha keys never
// collide with its Atom entries.
func (s *ListSource) HashCompatible(f domain.Feed) bool { return listFeeds[f.Slug].compatible }

// Page implements output.HistorySource. The whole list is a single page.
func (s *ListSource) Page(ctx context.Context, f domain.Feed, _ string) (output.HistoryPage, error) {
	lf, ok := listFeeds[f.Slug]
	if !ok {
		return output.HistoryPage{}, fmt.Errorf("servico_list: no list for feed %q", f.Slug)
	}
	u := s.base + "/" + lf.path
	rows, err := getConteudo(ctx, s.http, u)
	if err != nil {
		return output.HistoryPage{}, err
	}
	items := make([]domain.Candidate, 0, len(rows))
	for _, r := range rows {
		c, err := lf.convert(r)
		if err != nil {
			return output.HistoryPage{}, &output.FetchError{URL: u, Status: 200, Err: err}
		}
		items = append(items, c)
	}
	return output.HistoryPage{Items: items, Next: `{"done":true}`, Done: true}, nil
}

func newsItem(kind string) func(json.RawMessage) (domain.Candidate, error) {
	return func(raw json.RawMessage) (domain.Candidate, error) {
		var r struct {
			ID     json.Number `json:"Id"`
			Titulo string      `json:"titulo"`
			Corpo  string      `json:"corpo"`
			Data   string      `json:"dataPublicacao"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return domain.Candidate{}, err
		}
		key, err := domain.NumericKey(r.ID.String())
		if err != nil {
			return domain.Candidate{}, err
		}
		return domain.Candidate{
			Key: key, Title: r.Titulo, Body: r.Corpo,
			PublishedAt: parseTime(r.Data), PublishedRaw: r.Data,
			Link:      fmt.Sprintf("%s/detalhenoticia/%s/%s", domain.BCBBaseURL, key, kind),
			RawFormat: domain.RawJSON, Raw: string(raw),
		}, nil
	}
}

func resenhaItem(raw json.RawMessage) (domain.Candidate, error) {
	var r struct {
		Inicio string `json:"dataInicio"`
		Fim    string `json:"dataFim"`
		URL    string `json:"url"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return domain.Candidate{}, err
	}
	name := strings.TrimSuffix(path.Base(r.URL), path.Ext(r.URL)) // "W20261123-20261127"
	if name == "" || name == "." || name == "/" {
		return domain.Candidate{}, fmt.Errorf("resenha row without url: %s", raw)
	}
	ini, fim := parseTime(r.Inicio), parseTime(r.Fim)
	return domain.Candidate{
		Key:          domain.ItemKey(name),
		Title:        fmt.Sprintf("Resenha do Mercado Aberto - %s a %s", ini.In(brt).Format("02/01/2006"), fim.In(brt).Format("02/01/2006")),
		Body:         r.URL,
		Link:         r.URL,
		PublishedAt:  fim,
		PublishedRaw: r.Fim,
		RawFormat:    domain.RawJSON,
		Raw:          string(raw),
	}, nil
}

// ---------- servico_ano ----------

// YearSource implements servico_ano.
type YearSource struct {
	http Getter
	base string
}

// NewYear builds a YearSource against production.
func NewYear(g Getter) *YearSource { return &YearSource{http: g, base: BaseURL} }

// NewYearWithBase is used by tests.
func NewYearWithBase(g Getter, base string) *YearSource { return &YearSource{http: g, base: base} }

var _ output.HistorySource = (*YearSource)(nil)

// HashCompatible: the site lists use short titles ("155ª Reunião") that
// differ from the feed's ("BC - Copom Ata - 155ª Reunião - …").
func (s *YearSource) HashCompatible(domain.Feed) bool { return false }

type yearCursor struct {
	Years []int `json:"years"`
	Index int   `json:"i"`
}

// Page implements output.HistorySource. The first call lists the years;
// each page is then one year, newest first.
func (s *YearSource) Page(ctx context.Context, f domain.Feed, raw string) (output.HistoryPage, error) {
	var c yearCursor
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return output.HistoryPage{}, fmt.Errorf("servico_ano: bad cursor %q: %w", raw, err)
		}
	}
	if c.Years == nil {
		years, err := s.years(ctx, f.Slug)
		if err != nil {
			return output.HistoryPage{}, err
		}
		c = yearCursor{Years: years}
	}
	if c.Index >= len(c.Years) {
		b, _ := json.Marshal(c)
		return output.HistoryPage{Done: true, Next: string(b)}, nil
	}

	u := fmt.Sprintf("%s/%s?ano=%d", s.base, f.Slug, c.Years[c.Index])
	rows, err := getConteudo(ctx, s.http, u)
	if err != nil {
		return output.HistoryPage{}, err
	}
	items := make([]domain.Candidate, 0, len(rows))
	for _, r := range rows {
		it, err := yearItem(r)
		if err != nil {
			return output.HistoryPage{}, &output.FetchError{URL: u, Status: 200, Err: err}
		}
		items = append(items, it)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].PublishedAt.After(items[j].PublishedAt) })

	next := yearCursor{Years: c.Years, Index: c.Index + 1}
	b, _ := json.Marshal(next)
	return output.HistoryPage{Items: items, Next: string(b), Done: next.Index >= len(next.Years)}, nil
}

// years returns the distinct years of <id>/Anos, newest first. Each
// reference date contributes both its UTC and Brasília year, since dates
// near midnight on 31 Dec/1 Jan fall in different years in each.
func (s *YearSource) years(ctx context.Context, slug string) ([]int, error) {
	rows, err := getConteudo(ctx, s.http, s.base+"/"+slug+"/Anos")
	if err != nil {
		return nil, err
	}
	set := map[int]bool{}
	for _, r := range rows {
		var v struct {
			Data string `json:"dataReferencia"`
		}
		if err := json.Unmarshal(r, &v); err != nil {
			continue
		}
		if t := parseTime(v.Data); !t.IsZero() {
			set[t.UTC().Year()] = true
			set[t.In(brt).Year()] = true
		}
	}
	years := make([]int, 0, len(set))
	for y := range set {
		years = append(years, y)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(years)))
	return years, nil
}

func yearItem(raw json.RawMessage) (domain.Candidate, error) {
	var r struct {
		ID         json.Number `json:"Id"`
		Titulo     string      `json:"titulo"`
		Descricao  *string     `json:"descricao"`
		URL        string      `json:"Url"`
		Publicacao string      `json:"DataPublicacao"`
		Referencia string      `json:"dataReferencia"`
		Arquivo    *struct {
			Name string `json:"Name"`
		} `json:"arquivo"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return domain.Candidate{}, err
	}
	key, err := domain.NumericKey(r.ID.String())
	if err != nil {
		return domain.Candidate{}, err
	}
	pubRaw := r.Publicacao
	if pubRaw == "" {
		pubRaw = r.Referencia
	}
	body := ""
	if r.Descricao != nil {
		body = *r.Descricao
	}
	if r.Arquivo != nil && r.Arquivo.Name != "" {
		body = strings.TrimSpace(body + " " + r.Arquivo.Name)
	}
	link := r.URL
	if strings.HasPrefix(link, "/") {
		link = domain.BCBBaseURL + link
	}
	return domain.Candidate{
		Key: key, Title: r.Titulo, Body: body, Link: link,
		PublishedAt: parseTime(pubRaw), PublishedRaw: pubRaw,
		RawFormat: domain.RawJSON, Raw: string(raw),
	}, nil
}
