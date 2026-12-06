// Package portal talks to the DOU search portal (pesquisa.in.gov.br/imprensa):
// a session, Seção 3 searches with paging, and page PDFs (spec F1, F2). All
// requests go through the shared rate-limited client, with the app's own
// User-Agent, at least Gap apart (D12).
package portal

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"bacen/features/bacen_dou/domain"
	"bacen/features/bacen_dou/port/output"
)

// Base is the production portal root.
const Base = "https://pesquisa.in.gov.br/imprensa"

// Secao3 is the portal's journal code list for Seção 3 and its extra editions.
const Secao3 = "3,3000,3020,1040,526,530,608,609,610,611,656,657,658,659,660,661,662,663,664,665,666,667,668,669,670,671,672,673,674,675,676,677"

// Client implements output.Portal.
type Client struct {
	http  output.HTTPDoer
	base  string
	sleep func(context.Context, time.Duration) error
	now   func() time.Time

	mu      sync.Mutex
	gap     time.Duration
	last    time.Time
	action  string            // consulta.action path with ;jsessionid=…
	cookies map[string]string // session cookies
}

var _ output.Portal = (*Client)(nil)

// New returns a client on the production portal.
func New(d output.HTTPDoer) *Client { return NewWithBase(d, Base) }

// NewWithBase is for tests.
func NewWithBase(d output.HTTPDoer, base string) *Client {
	return &Client{http: d, base: strings.TrimRight(base, "/"), gap: 3 * time.Second, sleep: sleepCtx, now: time.Now,
		cookies: map[string]string{}}
}

// WithoutWait removes the gap and the clock waits (tests).
func (c *Client) WithoutWait() *Client {
	c.sleep = func(context.Context, time.Duration) error { return nil }
	c.gap = 0
	return c
}

// SetGap implements output.Portal.
func (c *Client) SetGap(d time.Duration) {
	c.mu.Lock()
	c.gap = d
	c.mu.Unlock()
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

var (
	actionRx   = regexp.MustCompile(`action="(/imprensa/core/consulta\.action[^"]*)"`)
	totalRx    = regexp.MustCompile(`([\d.]+) itens encontrados`)
	noneRx     = regexp.MustCompile(`Nenhum item encontrado`)
	resultRx   = regexp.MustCompile(`Resultado da Pesquisa`)
	hitRx      = regexp.MustCompile(`href='\.\./jsp/visualiza/index\.jsp\?jornal=(\d+)&(?:amp;)?pagina=(\d+)&(?:amp;)?data=(\d{2}/\d{2}/\d{4})'>([^<]*)</a>`)
	rejectedRx = regexp.MustCompile(`(?i)Request Rejected|Azion - Default error page`)
)

// do sends one request, waiting for the gap since the previous one, keeping
// the session cookies and detecting the firewall.
func (c *Client) do(ctx context.Context, req *http.Request) (int, []byte, error) {
	c.mu.Lock()
	wait := c.gap - c.now().Sub(c.last)
	c.mu.Unlock()
	if err := c.sleep(ctx, wait); err != nil {
		return 0, nil, err
	}
	c.mu.Lock()
	var parts []string
	for k, v := range c.cookies {
		parts = append(parts, k+"="+v)
	}
	c.mu.Unlock()
	if len(parts) > 0 {
		req.Header.Set("Cookie", strings.Join(parts, "; "))
	}
	status, hdr, body, err := c.http.Do(ctx, req)
	c.mu.Lock()
	c.last = c.now()
	for _, sc := range hdr.Values("Set-Cookie") {
		if kv := strings.SplitN(strings.SplitN(sc, ";", 2)[0], "=", 2); len(kv) == 2 {
			c.cookies[strings.TrimSpace(kv[0])] = kv[1]
		}
	}
	c.mu.Unlock()
	if err != nil {
		return 0, nil, &output.FetchError{URL: req.URL.String(), Err: err}
	}
	if rejectedRx.Match(body) {
		// Start over with a fresh session after a firewall answer.
		c.mu.Lock()
		c.action, c.cookies = "", map[string]string{}
		c.mu.Unlock()
		return status, body, &output.FetchError{URL: req.URL.String(), Status: status, Err: output.ErrBlocked}
	}
	return status, body, nil
}

// session opens a session when none is open.
func (c *Client) session(ctx context.Context, force bool) error {
	c.mu.Lock()
	open := c.action != ""
	c.mu.Unlock()
	if open && !force {
		return nil
	}
	c.mu.Lock()
	c.action, c.cookies = "", map[string]string{}
	c.mu.Unlock()
	u := c.base + "/core/start.action"
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/html")
	status, body, err := c.do(ctx, req)
	if err != nil {
		return err
	}
	m := actionRx.FindSubmatch(body)
	if status != http.StatusOK || m == nil {
		return &output.FetchError{URL: u, Status: status, Err: fmt.Errorf("no search form on the start page")}
	}
	c.mu.Lock()
	c.action = string(m[1])
	c.mu.Unlock()
	return nil
}

// Search implements output.Portal. The term must not contain double quotes
// (the edge firewall rejects them).
func (c *Client) Search(ctx context.Context, term string, r domain.SearchRange, page int) (output.SearchPage, error) {
	if strings.ContainsRune(term, '"') {
		return output.SearchPage{}, fmt.Errorf("search term must not contain double quotes")
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := c.session(ctx, attempt > 0); err != nil {
			return output.SearchPage{}, err
		}
		res, expired, err := c.search(ctx, term, r, page)
		if err != nil || !expired {
			return res, err
		}
	}
	return output.SearchPage{}, &output.FetchError{URL: c.base + "/core/consulta.action", Err: fmt.Errorf("session expired twice")}
}

func (c *Client) search(ctx context.Context, term string, r domain.SearchRange, page int) (output.SearchPage, bool, error) {
	c.mu.Lock()
	action := c.action
	c.mu.Unlock()
	u := strings.TrimSuffix(c.base, "/imprensa") + action
	form := url.Values{
		"edicao.jornal_hidden":     {""},
		"edicao.txtPesquisa":       {term},
		"edicao.jornal":            {Secao3},
		"__checkbox_edicao.jornal": {Secao3},
		"edicao.dtInicio":          {r.FromDDMM()},
		"edicao.dtFim":             {r.ToDDMM()},
		"edicao.ano":               {strconv.Itoa(r.Year)},
		"edicao.paginaAtual":       {strconv.Itoa(page)},
	}
	req, err := http.NewRequest(http.MethodPost, u, strings.NewReader(form.Encode()))
	if err != nil {
		return output.SearchPage{}, false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Referer", c.base+"/core/start.action")
	req.Header.Set("Origin", strings.TrimSuffix(c.base, "/imprensa"))
	status, body, err := c.do(ctx, req)
	if err != nil {
		return output.SearchPage{}, false, err
	}
	if status != http.StatusOK {
		return output.SearchPage{}, false, &output.FetchError{URL: u, Status: status, Err: fmt.Errorf("search failed")}
	}
	if !resultRx.Match(body) {
		return output.SearchPage{}, true, nil // back on the start page: the session expired (D13)
	}
	return ParseResults(body)
}

// ParseResults reads a result page.
func ParseResults(body []byte) (output.SearchPage, bool, error) {
	var res output.SearchPage
	if noneRx.Match(body) {
		return res, false, nil
	}
	m := totalRx.FindSubmatch(body)
	if m == nil {
		return res, false, fmt.Errorf("result page without a count")
	}
	res.Total, _ = strconv.Atoi(strings.ReplaceAll(string(m[1]), ".", ""))
	for _, h := range hitRx.FindAllSubmatch(body, -1) {
		d, err := time.ParseInLocation("02/01/2006", string(h[3]), domain.BRT)
		if err != nil {
			continue
		}
		p, _ := strconv.Atoi(string(h[2]))
		res.Hits = append(res.Hits, output.SearchHit{Data: d, Jornal: string(h[1]), Pagina: p,
			Title: strings.TrimSpace(string(h[4]))})
	}
	return res, false, nil
}

// ViewerURL is the public link to a page in the portal's viewer.
func ViewerURL(base string, k domain.PageKey) string {
	d, _ := time.Parse("2006-01-02", k.Data)
	return fmt.Sprintf("%s/jsp/visualiza/index.jsp?jornal=%s&pagina=%d&data=%s", strings.TrimRight(base, "/"), k.Jornal,
		k.Pagina, d.Format("02/01/2006"))
}

// Page implements output.Portal.
func (c *Client) Page(ctx context.Context, k domain.PageKey) ([]byte, error) {
	if err := c.session(ctx, false); err != nil {
		return nil, err
	}
	d, err := time.Parse("2006-01-02", k.Data)
	if err != nil {
		return nil, err
	}
	u := fmt.Sprintf("%s/servlet/INPDFViewer?jornal=%s&pagina=%d&data=%s&captchafield=firstAccess", c.base, k.Jornal,
		k.Pagina, d.Format("02/01/2006"))
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/pdf")
	req.Header.Set("Referer", ViewerURL(c.base, k))
	status, body, err := c.do(ctx, req)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK || !bytes.HasPrefix(body, []byte("%PDF")) {
		return nil, &output.FetchError{URL: u, Status: status, Err: fmt.Errorf("not a PDF (%d bytes)", len(body))}
	}
	return body, nil
}
