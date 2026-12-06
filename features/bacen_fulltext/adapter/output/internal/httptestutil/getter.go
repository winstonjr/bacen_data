// Package httptestutil provides a minimal output.Getter for adapter tests,
// so they do not depend on bacen_rss's HTTP client. It mirrors that client's
// contract: non-2xx statuses return an error together with status and body.
package httptestutil

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
)

// Getter performs plain GETs and records every requested URL.
type Getter struct {
	mu      sync.Mutex
	URLs    []string
	Accepts []string
}

// Get implements output.Getter.
func (g *Getter) Get(ctx context.Context, rawURL, accept string) ([]byte, int, error) {
	g.mu.Lock()
	g.URLs = append(g.URLs, rawURL)
	g.Accepts = append(g.Accepts, accept)
	g.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", accept)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return body, resp.StatusCode, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return body, resp.StatusCode, nil
}

// Last returns the last requested URL.
func (g *Getter) Last() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.URLs) == 0 {
		return ""
	}
	return g.URLs[len(g.URLs)-1]
}
