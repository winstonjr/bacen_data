// Package normativos implements the normativos_search history strategy on
// BCB's normativos search API (a SharePoint search proxy).
//
// Both normativos feeds come from one index (ContentType:normativo, 61,176
// rows on 2026-12-04) and are split by document type with an exact
// refinement filter: Atos and Comunicados go to "atosecomunicados", every
// other type (Resoluções, INs, Circulares, Cartas Circulares, …) to
// "normativos". Rows are walked newest → oldest with startrow paging.
package normativos

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
)

// SearchURL is the search endpoint.
const SearchURL = domain.BCBBaseURL + "/api/search/app/normativos/buscanormativos"

// PageSize is the rows per request (the API accepts at least 500).
const PageSize = 500

const atosTypes = `"Comunicado","Comunicado Conjunto","Ato do Presidente","Ato de Diretor","Ato Normativo Conjunto"`

// filters maps a feed slug to its refinement filter.
var filters = map[string]string{
	"atosecomunicados": `TipodoNormativoOWSCHCS:or(` + atosTypes + `)`,
	"normativos":       `TipodoNormativoOWSCHCS:not(or(` + atosTypes + `))`,
}

var brt = time.FixedZone("BRT", -3*3600)

// Getter is the subset of bcbhttp.Client needed here.
type Getter interface {
	Get(ctx context.Context, url, accept string) ([]byte, int, error)
}

// Source implements output.HistorySource.
type Source struct {
	http     Getter
	base     string
	pageSize int
}

// New builds a Source against the production endpoint.
func New(g Getter) *Source { return &Source{http: g, base: SearchURL, pageSize: PageSize} }

// NewWithBase is used by tests.
func NewWithBase(g Getter, base string, pageSize int) *Source {
	return &Source{http: g, base: base, pageSize: pageSize}
}

var _ output.HistorySource = (*Source)(nil)

// HashCompatible: the rebuilt title and the ementa match the Atom entries
// byte for byte after normalisation (checked against fixtures).
func (s *Source) HashCompatible(domain.Feed) bool { return true }

type cursor struct {
	StartRow int `json:"startrow"`
}

type response struct {
	TotalRows int               `json:"TotalRows"`
	Rows      []json.RawMessage `json:"Rows"`
}

type row struct {
	ListItemID string `json:"listItemId"`
	Title      string `json:"title"`
	Data       string `json:"data"`
	DateLocal  string `json:"RefinableString01"`
	Tipo       string `json:"TipodoNormativoOWSCHCS"`
	Numero     string `json:"NumeroOWSNMBR"`
	Assunto    string `json:"AssuntoNormativoOWSMTXT"`
}

// Page implements output.HistorySource.
func (s *Source) Page(ctx context.Context, f domain.Feed, raw string) (output.HistoryPage, error) {
	filter, ok := filters[f.Slug]
	if !ok {
		return output.HistoryPage{}, fmt.Errorf("normativos_search: no filter for feed %q", f.Slug)
	}
	var c cursor
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return output.HistoryPage{}, fmt.Errorf("normativos_search: bad cursor %q: %w", raw, err)
		}
	}

	q := url.Values{}
	q.Set("querytext", "ContentType:normativo")
	q.Set("rowlimit", strconv.Itoa(s.pageSize))
	q.Set("startrow", strconv.Itoa(c.StartRow))
	q.Set("sortlist", "Data1OWSDATE:descending")
	q.Set("refinementfilters", filter)
	body, _, err := s.http.Get(ctx, s.base+"?"+q.Encode(), "application/json")
	if err != nil {
		return output.HistoryPage{}, err
	}

	var resp response
	if err := json.Unmarshal(body, &resp); err != nil {
		return output.HistoryPage{}, &output.FetchError{URL: s.base, Status: 200, Body: body, Err: fmt.Errorf("decode: %w", err)}
	}
	items, err := Candidates(resp.Rows)
	if err != nil {
		return output.HistoryPage{}, &output.FetchError{URL: s.base, Status: 200, Body: body, Err: err}
	}

	next := c.StartRow + len(resp.Rows)
	nb, _ := json.Marshal(cursor{StartRow: next})
	return output.HistoryPage{
		Items: items,
		Next:  string(nb),
		Done:  len(resp.Rows) == 0 || len(resp.Rows) < s.pageSize || next >= resp.TotalRows,
	}, nil
}

// Candidates converts raw search rows into candidates shaped like the
// feeds' Atom entries.
func Candidates(rows []json.RawMessage) ([]domain.Candidate, error) {
	out := make([]domain.Candidate, 0, len(rows))
	for _, rawRow := range rows {
		var r row
		if err := json.Unmarshal(rawRow, &r); err != nil {
			return nil, fmt.Errorf("decode row: %w", err)
		}
		key, err := domain.NumericKey(r.ListItemID)
		if err != nil {
			return nil, err
		}
		published := parseLocal(r.DateLocal)
		if published.IsZero() {
			published, _ = time.Parse(time.RFC3339, r.Data)
		}
		title := strings.TrimSpace(r.Title)
		if !published.IsZero() {
			title = "BC - " + title + " de " + published.In(brt).Format("02/01/2006")
		}
		out = append(out, domain.Candidate{
			Key:          key,
			Title:        title,
			Link:         link(r.Tipo, r.Numero),
			PublishedAt:  published,
			PublishedRaw: r.Data,
			Body:         r.Assunto,
			RawFormat:    domain.RawJSON,
			Raw:          string(rawRow),
		})
	}
	return out, nil
}

// parseLocal reads "string;#3/12/2026 18:00" (Brasília time).
func parseLocal(s string) time.Time {
	s = strings.TrimPrefix(strings.TrimSpace(s), "string;#")
	t, err := time.ParseInLocation("2/1/2006 15:04", s, brt)
	if err != nil {
		return time.Time{}
	}
	return t
}

func link(tipo, numero string) string {
	if tipo == "" || numero == "" {
		return ""
	}
	n := numero
	if f, err := strconv.ParseFloat(numero, 64); err == nil {
		n = strconv.FormatInt(int64(f), 10)
	}
	return domain.BCBBaseURL + "/estabilidadefinanceira/exibenormativo?tipo=" + url.QueryEscape(tipo) + "&numero=" + n
}
