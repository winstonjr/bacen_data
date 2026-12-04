// Package ptax implements the ptax_olinda history strategy for the "cambio"
// feed using BCB's PTAX OData service (CotacaoMoedaPeriodo, all bulletins).
//
// Key mapping (spec §5.3, confirmed against 2026-12-03 data):
//   - Fechamento bulletins are the PTAX rate the feed publishes as
//     DOLAR_PTAX / EURO_PTAX, so they use the same key
//     "<SERIES>_PTAX@<UTC second>" and dedupe against Atom rows.
//   - Abertura and Intermediário bulletins get their own series
//     ("DOLAR_ABERTURA", "DOLAR_INTERMEDIARIO", …) keyed by the full
//     timestamp, because historical bulletins can share a minute and the
//     feed's own intraday entries are truncated to the hour.
//
// The walk goes one calendar year at a time, newest first, USD then EUR,
// and ends for a currency after domain.WindowWalk says it is exhausted.
package ptax

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
)

// BaseURL is the PTAX OData service root.
const BaseURL = "https://olinda.bcb.gov.br/olinda/servico/PTAX/versao/v1/odata"

var brt = time.FixedZone("BRT", -3*3600)

type currency struct {
	Code   string // PTAX code
	Series string // Atom series prefix
	Label  string // Atom title label
}

var currencies = []currency{
	{Code: "USD", Series: "DOLAR", Label: "Dólar"},
	{Code: "EUR", Series: "EURO", Label: "Euro"},
}

// Getter is the subset of bcbhttp.Client needed here.
type Getter interface {
	Get(ctx context.Context, url, accept string) ([]byte, int, error)
}

// Source implements output.HistorySource.
type Source struct {
	http Getter
	base string
	now  func() time.Time
}

// New builds a Source against the production service.
func New(g Getter, now func() time.Time) *Source { return &Source{http: g, base: BaseURL, now: now} }

// NewWithBase is used by tests.
func NewWithBase(g Getter, base string, now func() time.Time) *Source {
	return &Source{http: g, base: base, now: now}
}

var _ output.HistorySource = (*Source)(nil)

// HashCompatible: Fechamento candidates rebuild the Atom title and body
// exactly (checked against fixtures); other bulletins never share a key
// with Atom rows.
func (s *Source) HashCompatible(domain.Feed) bool { return true }

type cursor struct {
	Currency int               `json:"currency"`
	Year     int               `json:"year"`
	Walk     domain.WindowWalk `json:"walk"`
}

type quote struct {
	Compra    float64 `json:"cotacaoCompra"`
	Venda     float64 `json:"cotacaoVenda"`
	DataHora  string  `json:"dataHoraCotacao"`
	Boletim   string  `json:"tipoBoletim"`
	ParCompra float64 `json:"paridadeCompra"`
	ParVenda  float64 `json:"paridadeVenda"`
}

// Page implements output.HistorySource. One page is one currency-year.
func (s *Source) Page(ctx context.Context, _ domain.Feed, raw string) (output.HistoryPage, error) {
	c := cursor{Year: s.now().In(brt).Year()}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return output.HistoryPage{}, fmt.Errorf("ptax_olinda: bad cursor %q: %w", raw, err)
		}
	}
	if c.Currency >= len(currencies) {
		return output.HistoryPage{Done: true, Next: raw}, nil
	}
	cur := currencies[c.Currency]

	u := fmt.Sprintf("%s/CotacaoMoedaPeriodo(moeda=@moeda,dataInicial=@dataInicial,dataFinalCotacao=@dataFinalCotacao)"+
		"?@moeda='%s'&@dataInicial='01-01-%d'&@dataFinalCotacao='12-31-%d'&$format=json", s.base, cur.Code, c.Year, c.Year)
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
	items, err := Candidates(cur.Code, resp.Value)
	if err != nil {
		return output.HistoryPage{}, &output.FetchError{URL: u, Status: 200, Body: body, Err: err}
	}

	next := c
	if next.Walk.Observe(len(resp.Value)) {
		next = cursor{Currency: c.Currency + 1, Year: s.now().In(brt).Year()}
	} else {
		next.Year--
	}
	nb, _ := json.Marshal(next)
	return output.HistoryPage{Items: items, Next: string(nb), Done: next.Currency >= len(currencies)}, nil
}

// Candidates converts PTAX rows of one currency, newest first.
func Candidates(code string, rows []json.RawMessage) ([]domain.Candidate, error) {
	var cur *currency
	for i := range currencies {
		if currencies[i].Code == code {
			cur = &currencies[i]
		}
	}
	if cur == nil {
		return nil, fmt.Errorf("ptax_olinda: unsupported currency %q", code)
	}
	out := make([]domain.Candidate, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- { // API returns oldest first
		var q quote
		if err := json.Unmarshal(rows[i], &q); err != nil {
			return nil, fmt.Errorf("decode quote: %w", err)
		}
		ts, err := time.ParseInLocation("2006-01-02 15:04:05.999999999", q.DataHora, brt)
		if err != nil {
			return nil, fmt.Errorf("quote time %q: %w", q.DataHora, err)
		}
		c := domain.Candidate{RawFormat: domain.RawJSON, Raw: string(rows[i]), PublishedRaw: q.DataHora}
		if q.Boletim == "Fechamento" {
			sec := ts.Truncate(time.Second)
			c.Key, _ = domain.SeriesTimestampKey(cur.Series+"_PTAX", sec)
			c.PublishedAt = sec
			c.Title = "BC - Taxas de Câmbio - " + cur.Label + " (PTAX)"
			c.Body = fmt.Sprintf("Compra %s Venda %s em %s", br(q.Compra), br(q.Venda), sec.UTC().Format("02/01/2006 15:04:05"))
		} else {
			c.Key = domain.ItemKey(cur.Series + "_" + boletimSeries(q.Boletim) + "@" + ts.UTC().Format(time.RFC3339Nano))
			c.PublishedAt = ts
			c.Title = "BC - Taxas de Câmbio - " + cur.Label + " (" + q.Boletim + ")"
			c.Body = fmt.Sprintf("Compra %s Venda %s em %s", br(q.Compra), br(q.Venda), ts.UTC().Format("02/01/2006 15:04:05"))
		}
		out = append(out, c)
	}
	return out, nil
}

// br formats like the feed: decimal comma, no trailing zeros.
func br(f float64) string {
	return strings.Replace(strconv.FormatFloat(f, 'f', -1, 64), ".", ",", 1)
}

// boletimSeries turns "Intermediário" into "INTERMEDIARIO".
func boletimSeries(b string) string {
	var sb strings.Builder
	for _, r := range norm.NFD.String(strings.ToUpper(b)) {
		if r < 0x300 || r > 0x36f { // drop combining accents
			sb.WriteRune(r)
		}
	}
	return strings.ReplaceAll(sb.String(), " ", "_")
}
