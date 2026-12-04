// Package sml implements the sml_olinda history strategy for the "sml"
// feed using BCB's SML OData service (CotacaoTaxaSMLBrasil{Argentina,
// Uruguai,Paraguai}). Each pair is paged newest → oldest with $orderby,
// $top and $skip; a short page ends the pair ($count is forbidden).
package sml

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
)

// BaseURL is the SML OData service root.
const BaseURL = "https://olinda.bcb.gov.br/olinda/servico/SML/versao/v1/odata"

// PageSize is the rows per request.
const PageSize = 1000

var brt = time.FixedZone("BRT", -3*3600)

type pair struct {
	Entity string // OData entity set
	Pair   string // feed title pair, also the key prefix
	Field  string // JSON field the feed publishes (BRL per foreign unit)
}

var pairs = []pair{
	{Entity: "CotacaoTaxaSMLBrasilArgentina", Pair: "BRL/ARS", Field: "TaxaSmlRealPeso"},
	{Entity: "CotacaoTaxaSMLBrasilUruguai", Pair: "BRL/UYU", Field: "TaxaSmlRealPeso"},
	{Entity: "CotacaoTaxaSMLBrasilParaguai", Pair: "BRL/PYG", Field: "TaxaSmlRealGuarani"},
}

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

// New builds a Source against the production service.
func New(g Getter) *Source { return &Source{http: g, base: BaseURL, pageSize: PageSize} }

// NewWithBase is used by tests.
func NewWithBase(g Getter, base string, pageSize int) *Source {
	return &Source{http: g, base: base, pageSize: pageSize}
}

var _ output.HistorySource = (*Source)(nil)

// HashCompatible: title, date and value rebuild the Atom entry exactly.
func (s *Source) HashCompatible(domain.Feed) bool { return true }

type cursor struct {
	Pair int `json:"pair"`
	Skip int `json:"skip"`
}

// Page implements output.HistorySource.
func (s *Source) Page(ctx context.Context, _ domain.Feed, raw string) (output.HistoryPage, error) {
	var c cursor
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return output.HistoryPage{}, fmt.Errorf("sml_olinda: bad cursor %q: %w", raw, err)
		}
	}
	if c.Pair >= len(pairs) {
		return output.HistoryPage{Done: true, Next: raw}, nil
	}
	p := pairs[c.Pair]
	u := fmt.Sprintf("%s/%s?$orderby=Data%%20desc&$top=%d&$skip=%d&$format=json", s.base, p.Entity, s.pageSize, c.Skip)
	body, _, err := s.http.Get(ctx, u, "application/json")
	if err != nil {
		return output.HistoryPage{}, err
	}
	var resp struct {
		Value []json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return output.HistoryPage{}, &output.FetchError{URL: u, Status: 200, Body: body, Err: fmt.Errorf("decode: %w", err)}
	}
	items, err := Candidates(p.Pair, resp.Value)
	if err != nil {
		return output.HistoryPage{}, &output.FetchError{URL: u, Status: 200, Body: body, Err: err}
	}

	next := cursor{Pair: c.Pair, Skip: c.Skip + len(resp.Value)}
	if len(resp.Value) < s.pageSize {
		next = cursor{Pair: c.Pair + 1}
	}
	nb, _ := json.Marshal(next)
	return output.HistoryPage{Items: items, Next: string(nb), Done: next.Pair >= len(pairs)}, nil
}

// Candidates converts rows of one pair ("BRL/ARS", …), keeping API order.
func Candidates(pairName string, rows []json.RawMessage) ([]domain.Candidate, error) {
	var p *pair
	for i := range pairs {
		if pairs[i].Pair == pairName {
			p = &pairs[i]
		}
	}
	if p == nil {
		return nil, fmt.Errorf("sml_olinda: unknown pair %q", pairName)
	}
	out := make([]domain.Candidate, 0, len(rows))
	for _, raw := range rows {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("decode row: %w", err)
		}
		date, _ := m["Data"].(string)
		day, err := time.ParseInLocation(time.DateOnly, date, brt)
		if err != nil {
			return nil, fmt.Errorf("sml date %q: %w", date, err)
		}
		// Some days have no rate (null, e.g. holidays in the partner
		// country). The raw row is still stored; the body is just empty.
		body := ""
		if v, ok := m[p.Field].(float64); ok {
			body = strings.Replace(strconv.FormatFloat(v, 'f', -1, 64), ".", ",", 1)
		}
		key, _ := domain.PairDateKey(p.Pair, day)
		out = append(out, domain.Candidate{
			Key:          key,
			Title:        "SML " + p.Pair,
			PublishedAt:  day,
			PublishedRaw: date,
			Body:         body,
			RawFormat:    domain.RawJSON,
			Raw:          string(raw),
		})
	}
	return out, nil
}
