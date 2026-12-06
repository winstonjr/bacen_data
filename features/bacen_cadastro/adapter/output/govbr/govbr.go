// Package govbr reads the Crédito do Trabalhador page on www.gov.br
// (spec cadastro_credito_trabalhador F1).
package govbr

import (
	"context"
	"fmt"
	"net/url"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// maxPage caps the page body (the real page is ~250 KB).
const maxPage = 16 << 20

// Client implements output.PageFetcher.
type Client struct {
	http output.Getter
	url  string
}

var _ output.PageFetcher = (*Client)(nil)

// New returns a client on the production page.
func New(g output.Getter) *Client { return &Client{http: g, url: domain.CTrabURL} }

// NewWithURL is for tests; only http(s) URLs are accepted.
func NewWithURL(g output.Getter, pageURL string) *Client { return &Client{http: g, url: pageURL} }

// CTrabPage implements output.PageFetcher.
func (c *Client) CTrabPage(ctx context.Context) ([]byte, string, error) {
	u, err := url.Parse(c.url)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, c.url, fmt.Errorf("govbr: invalid page URL %q", c.url)
	}
	body, status, err := c.http.Get(ctx, c.url, "text/html")
	if err != nil {
		return nil, c.url, &output.FetchError{URL: c.url, Status: status, Err: err}
	}
	if len(body) > maxPage {
		return nil, c.url, &output.FetchError{URL: c.url, Status: status, Err: fmt.Errorf("page larger than %d bytes", maxPage)}
	}
	return body, c.url, nil
}
