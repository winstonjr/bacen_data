// Package wayback lists and reads archived copies of a page from the Internet
// Archive's Wayback Machine (spec cadastro_credito_trabalhador §4.6).
package wayback

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"

	"bacen/features/bacen_cadastro/port/output"
)

// Base is the production Wayback Machine root.
const Base = "https://web.archive.org"

// maxPage caps a decompressed capture.
const maxPage = 16 << 20

// Client implements output.WaybackClient.
type Client struct {
	http output.Getter
	base string
}

var _ output.WaybackClient = (*Client)(nil)

// New returns a client on the production service.
func New(g output.Getter) *Client { return NewWithBase(g, Base) }

// NewWithBase is for tests.
func NewWithBase(g output.Getter, base string) *Client {
	return &Client{http: g, base: strings.TrimRight(base, "/")}
}

// Captures implements output.WaybackClient: the CDX API, exact URL, status
// 200, one entry per distinct content digest.
func (c *Client) Captures(ctx context.Context, pageURL string) ([]string, error) {
	q := url.Values{
		"url":      {strings.TrimPrefix(strings.TrimPrefix(pageURL, "https://"), "http://")},
		"output":   {"json"},
		"fl":       {"timestamp,statuscode"},
		"filter":   {"statuscode:200"},
		"collapse": {"digest"},
	}
	u := c.base + "/cdx/search/cdx?" + q.Encode()
	body, status, err := c.http.Get(ctx, u, "application/json")
	if err != nil {
		return nil, &output.FetchError{URL: u, Status: status, Err: err}
	}
	out := []string{}
	if len(bytes.TrimSpace(body)) == 0 {
		return out, nil // no capture at all
	}
	var rows [][]string
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, &output.FetchError{URL: u, Status: status, Err: fmt.Errorf("decode CDX: %w", err)}
	}
	for i, r := range rows {
		if i == 0 && len(r) > 0 && r[0] == "timestamp" {
			continue // header row
		}
		if len(r) < 1 || !isTimestamp(r[0]) {
			return nil, &output.FetchError{URL: u, Status: status, Err: fmt.Errorf("CDX row %d: bad timestamp %v", i, r)}
		}
		out = append(out, r[0])
	}
	sort.Strings(out)
	return out, nil
}

// Capture implements output.WaybackClient. The "id_" form returns the page as
// originally served; a gzip body (as on the 2026-11 capture) is decompressed.
func (c *Client) Capture(ctx context.Context, timestamp, pageURL string) ([]byte, string, error) {
	if !isTimestamp(timestamp) {
		return nil, "", fmt.Errorf("wayback: bad timestamp %q", timestamp)
	}
	u := c.base + "/web/" + timestamp + "id_/" + pageURL
	body, status, err := c.http.Get(ctx, u, "text/html")
	if err != nil {
		return nil, u, &output.FetchError{URL: u, Status: status, Err: err}
	}
	if bytes.HasPrefix(body, []byte{0x1f, 0x8b}) {
		r, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, u, &output.FetchError{URL: u, Status: status, Err: fmt.Errorf("gunzip: %w", err)}
		}
		body, err = io.ReadAll(io.LimitReader(r, maxPage+1))
		if err != nil {
			return nil, u, &output.FetchError{URL: u, Status: status, Err: fmt.Errorf("gunzip: %w", err)}
		}
	}
	if len(body) > maxPage {
		return nil, u, &output.FetchError{URL: u, Status: status, Err: fmt.Errorf("capture larger than %d bytes", maxPage)}
	}
	return body, u, nil
}

func isTimestamp(s string) bool {
	if len(s) != 14 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
