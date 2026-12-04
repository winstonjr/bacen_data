// Package discovery reads BCB's RSS index page (an Angular page whose
// content comes from a JSON API) and lists the feeds it links to.
package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strings"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
)

// IndexURL is the JSON behind https://www.bcb.gov.br/acessoinformacao/rss.
const IndexURL = domain.BCBBaseURL + "/api/paginasite/sitebcb/acessoinformacao/rss"

// Getter is the subset of bcbhttp.Client needed here.
type Getter interface {
	Get(ctx context.Context, url, accept string) ([]byte, int, error)
}

// Fetcher implements output.IndexFetcher.
type Fetcher struct {
	http Getter
	url  string
}

// New builds a Fetcher for the production index URL.
func New(g Getter) *Fetcher { return &Fetcher{http: g, url: IndexURL} }

var _ output.IndexFetcher = (*Fetcher)(nil)

// FetchIndex implements output.IndexFetcher.
func (f *Fetcher) FetchIndex(ctx context.Context) ([]output.IndexFeed, error) {
	body, _, err := f.http.Get(ctx, f.url, "application/json")
	if err != nil {
		return nil, err
	}
	return ParseIndex(body)
}

var (
	rowRe      = regexp.MustCompile(`(?s)<tr[^>]*>(.*?)</tr>`)
	categoryRe = regexp.MustCompile(`(?s)class="bg-light"[^>]*>\s*<strong>(.*?)</strong>`)
	linkRe     = regexp.MustCompile(`(?s)<a href="([^"]+)"[^>]*>([^<]+)</a>`)
)

// ParseIndex extracts {category, name, url} from the page JSON.
func ParseIndex(body []byte) ([]output.IndexFeed, error) {
	var page struct {
		Conteudo string `json:"conteudo"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, fmt.Errorf("discovery: decode page: %w", err)
	}
	var (
		out      []output.IndexFeed
		seen     = map[string]bool{}
		category string
	)
	for _, row := range rowRe.FindAllStringSubmatch(page.Conteudo, -1) {
		if m := categoryRe.FindStringSubmatch(row[1]); m != nil {
			category = clean(m[1])
			continue
		}
		for _, l := range linkRe.FindAllStringSubmatch(row[1], -1) {
			href := html.UnescapeString(strings.TrimSpace(l[1]))
			if !strings.Contains(href, "/api/feed/") {
				continue
			}
			if strings.HasPrefix(href, "/") {
				href = domain.BCBBaseURL + href
			}
			if seen[href] {
				continue
			}
			seen[href] = true
			out = append(out, output.IndexFeed{Category: category, Name: clean(l[2]), URL: href})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("discovery: no feeds found in index page")
	}
	return out, nil
}

func clean(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(s)), " ")
}
