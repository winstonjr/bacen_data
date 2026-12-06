// Package content calls BCB's full-text endpoints (spec F1, F2):
// /api/conteudo/app/normativos/{exibeoutrasnormas|exibenormativo}?p1=<Tipo>&p2=<Número>.
package content

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/output"
)

// BaseURL is the parent of both endpoints.
const BaseURL = "https://www.bcb.gov.br/api/conteudo/app/normativos"

// Client implements output.ContentFetcher.
type Client struct {
	http output.Getter
	base string
}

// New returns a client on the production base URL.
func New(g output.Getter) *Client { return NewWithBase(g, BaseURL) }

// NewWithBase is for tests.
func NewWithBase(g output.Getter, base string) *Client {
	return &Client{http: g, base: strings.TrimRight(base, "/")}
}

var _ output.ContentFetcher = (*Client)(nil)

// URL builds the request URL. Spaces are sent as %20, as the BCB site does.
func (c *Client) URL(ep domain.Endpoint, tipo, numero string) string {
	q := url.Values{"p1": {tipo}, "p2": {numero}}
	return c.base + "/" + string(ep) + "?" + strings.ReplaceAll(q.Encode(), "+", "%20")
}

// Fetch implements output.ContentFetcher. A nil Content with a nil error
// means the endpoint answered with an empty conteudo (S10, S12).
func (c *Client) Fetch(ctx context.Context, ep domain.Endpoint, tipo, numero string) (*domain.Content, error) {
	if ep != domain.EndpointOutrasNormas && ep != domain.EndpointNormativo {
		return nil, fmt.Errorf("content: unknown endpoint %q", ep)
	}
	u := c.URL(ep, tipo, numero)
	body, status, err := c.http.Get(ctx, u, "application/json")
	if err != nil {
		return nil, &output.FetchError{URL: u, Status: status, Body: body, Err: err}
	}
	doc, err := domain.DecodeContent(body)
	if err != nil {
		return nil, &output.FetchError{URL: u, Status: status, Body: body, Err: err}
	}
	return doc, nil
}
