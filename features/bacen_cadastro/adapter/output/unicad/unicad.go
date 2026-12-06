// Package unicad lists and downloads the monthly Unicad files ("Relação de
// instituições em funcionamento no país") from www.bcb.gov.br (spec C5).
package unicad

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// Site is the production base URL.
const Site = "https://www.bcb.gov.br"

// Page identifiers. The list GUID is read from the page's content entry and
// falls back to the value seen on 2026-12-06.
const (
	identificador = "relacao_instituicoes_funcionamento"
	defaultTronco = "estabilidadefinanceira"
	defaultGUID   = "65fec4aa-6e59-417f-818d-03896b8f134b"
	filesPrefix   = "/content/estabilidadefinanceira/relacao_instituicoes_funcionamento/"
)

// Client implements output.UnicadLister and output.Downloader.
type Client struct {
	http output.Getter
	site string

	mu     sync.Mutex
	tronco string
	guid   string
}

var (
	_ output.UnicadLister = (*Client)(nil)
	_ output.Downloader   = (*Client)(nil)
)

// New returns a client on the production site.
func New(g output.Getter) *Client { return NewWithBase(g, Site) }

// NewWithBase is for tests.
func NewWithBase(g output.Getter, site string) *Client {
	return &Client{http: g, site: strings.TrimRight(site, "/")}
}

// listID returns the tronco and list GUID, resolving them from the page's
// content entry once (and again after a failed listing).
func (c *Client) listID(ctx context.Context, refresh bool) (string, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.guid != "" && !refresh {
		return c.tronco, c.guid
	}
	c.tronco, c.guid = defaultTronco, defaultGUID
	u := c.site + "/api/servico/sitebcb/conteudosite?identificador=" + url.QueryEscape(identificador)
	body, _, err := c.http.Get(ctx, u, "application/json")
	if err != nil {
		return c.tronco, c.guid
	}
	var r struct {
		Conteudo []struct {
			Tronco    string `json:"tronco"`
			GUIDLista string `json:"guidLista"`
		} `json:"conteudo"`
	}
	if json.Unmarshal(body, &r) == nil && len(r.Conteudo) > 0 && r.Conteudo[0].GUIDLista != "" {
		c.guid = r.Conteudo[0].GUIDLista
		if r.Conteudo[0].Tronco != "" {
			c.tronco = r.Conteudo[0].Tronco
		}
	}
	return c.tronco, c.guid
}

// ListURL builds the listing request of one folder.
func (c *Client) ListURL(tronco, guid, pasta string) string {
	q := url.Values{}
	q.Set("tronco", tronco)
	q.Set("guidLista", guid)
	q.Set("ordem", "DataDocumento desc")
	q.Set("pasta", pasta)
	return c.site + "/api/servico/sitebcb/Documentos/byListGuid?" + q.Encode()
}

type listing struct {
	Conteudo []struct {
		URL            string `json:"Url"`
		Nome           string `json:"Nome"`
		Tamanho        string `json:"Tamanho"`
		DataPublicacao string `json:"DataPublicacao"`
		DataDocumento  string `json:"DataDocumento"`
	} `json:"conteudo"`
}

// List implements output.UnicadLister. Every item must carry a file URL under
// the Unicad folder, a size and both dates, or the whole listing is rejected:
// a half-understood listing must not make files look removed or changed.
func (c *Client) List(ctx context.Context, pasta string) ([]domain.ListItem, error) {
	if pasta == "" {
		return nil, errors.New("unicad: empty pasta")
	}
	items, err := c.list(ctx, pasta, false)
	if err == nil {
		return items, nil
	}
	var fe *output.FetchError
	if errors.As(err, &fe) && fe.Status >= 400 && fe.Status < 500 {
		// The list GUID may have changed: resolve it again and retry once.
		return c.list(ctx, pasta, true)
	}
	return nil, err
}

func (c *Client) list(ctx context.Context, pasta string, refresh bool) ([]domain.ListItem, error) {
	tronco, guid := c.listID(ctx, refresh)
	u := c.ListURL(tronco, guid, pasta)
	body, status, err := c.http.Get(ctx, u, "application/json")
	if err != nil {
		return nil, &output.FetchError{URL: u, Status: status, Err: err}
	}
	bad := func(format string, a ...any) error {
		return &output.FetchError{URL: u, Status: status, Err: fmt.Errorf(format, a...)}
	}
	var l listing
	if err := json.Unmarshal(body, &l); err != nil {
		return nil, bad("decode listing: %w", err)
	}
	if l.Conteudo == nil {
		return nil, bad("listing has no conteudo")
	}
	out := make([]domain.ListItem, 0, len(l.Conteudo))
	seen := map[string]string{}
	for i, it := range l.Conteudo {
		if !strings.HasPrefix(it.URL, filesPrefix+pasta+"/") || !strings.HasSuffix(strings.ToLower(it.URL), ".zip") {
			return nil, bad("item %d: unexpected file URL %q", i, it.URL)
		}
		size, err := strconv.ParseInt(strings.TrimSpace(it.Tamanho), 10, 64)
		if err != nil || size <= 0 {
			return nil, bad("item %d (%s): invalid Tamanho %q", i, it.Nome, it.Tamanho)
		}
		pub, err := time.Parse(time.RFC3339, it.DataPublicacao)
		if err != nil {
			return nil, bad("item %d (%s): invalid DataPublicacao %q", i, it.Nome, it.DataPublicacao)
		}
		period, err := domain.MonthFromDataDocumento(it.DataDocumento)
		if err != nil {
			return nil, bad("item %d (%s): %w", i, it.Nome, err)
		}
		if prev, dup := seen[period]; dup {
			return nil, bad("period %s listed twice (%s and %s)", period, prev, it.Nome)
		}
		seen[period] = it.Nome
		name := it.Nome
		if name == "" {
			name = it.URL[strings.LastIndex(it.URL, "/")+1:]
		}
		out = append(out, domain.ListItem{URL: c.site + it.URL, Name: name, Size: size, PublishedAt: pub.UTC(), Period: period})
	}
	return out, nil
}

// Download implements output.Downloader.
func (c *Client) Download(ctx context.Context, rawURL string) ([]byte, error) {
	if !strings.HasPrefix(rawURL, c.site+filesPrefix) {
		return nil, fmt.Errorf("unicad: refusing to download %q (not a Unicad file URL)", rawURL)
	}
	body, status, err := c.http.Get(ctx, rawURL, "application/zip, application/octet-stream")
	if err != nil {
		return nil, &output.FetchError{URL: rawURL, Status: status, Err: err}
	}
	if len(body) == 0 {
		return nil, &output.FetchError{URL: rawURL, Status: status, Err: errors.New("empty body")}
	}
	return body, nil
}
