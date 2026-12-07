// Package bcbhttp is the single HTTP client used for every request to BCB:
// per-host rate limiting, retries with exponential backoff and a descriptive
// User-Agent. Its knobs come from the `settings` table and can change at
// runtime through Configure.
package bcbhttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
)

// DefaultUserAgent identifies the client without personal data.
const DefaultUserAgent = "bacen-rss-sync/0.1 (raw ingestion of public BCB feeds)"

// maxBody caps a response body (the largest real feed is ~230 KB; history
// pages are bigger but far below this).
const maxBody = 64 << 20

// Client performs rate-limited GETs with retries.
type Client struct {
	hc        *http.Client
	userAgent string
	baseDelay time.Duration
	maxDelay  time.Duration
	sleep     func(context.Context, time.Duration) error

	mu         sync.Mutex
	rps        float64
	maxRetries int
	timeout    time.Duration
	limiters   map[string]*rate.Limiter
}

// Option customises a Client (mostly for tests).
type Option func(*Client)

// WithHTTPClient replaces the underlying *http.Client.
func WithHTTPClient(hc *http.Client) Option { return func(c *Client) { c.hc = hc } }

// WithBackoff sets the base and max retry delays.
func WithBackoff(base, maxDelay time.Duration) Option {
	return func(c *Client) { c.baseDelay, c.maxDelay = base, maxDelay }
}

// WithUserAgent overrides the User-Agent header.
func WithUserAgent(ua string) Option { return func(c *Client) { c.userAgent = ua } }

// New builds a client configured from settings.
func New(s domain.Settings, opts ...Option) *Client {
	c := &Client{
		hc:        &http.Client{},
		userAgent: DefaultUserAgent,
		baseDelay: time.Second,
		maxDelay:  30 * time.Second,
		sleep:     sleepCtx,
		limiters:  map[string]*rate.Limiter{},
	}
	for _, o := range opts {
		o(c)
	}
	c.Configure(s)
	return c
}

// Configure applies new settings; existing per-host limiters are updated in place.
func (c *Client) Configure(s domain.Settings) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rps, c.maxRetries, c.timeout = s.RateLimitPerSec, s.MaxRetries, s.HTTPTimeout
	for _, l := range c.limiters {
		l.SetLimit(rate.Limit(c.rps))
	}
}

// RequestInterval is the time between two requests to one host at the
// current rate limit (used by other features for ETAs).
func (c *Client) RequestInterval() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rps <= 0 {
		return 0
	}
	return time.Duration(float64(time.Second) / c.rps)
}

func (c *Client) limiter(host string) *rate.Limiter {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.limiters[host]
	if !ok {
		l = rate.NewLimiter(rate.Limit(c.rps), 1)
		c.limiters[host] = l
	}
	return l
}

func (c *Client) knobs() (int, time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.maxRetries, c.timeout
}

// Get fetches rawURL. Every attempt waits for the host's rate limiter (S29).
// 5xx, 429 and network errors are retried up to max_retries times with
// exponential backoff and jitter (S26); other statuses fail immediately.
// Failures are returned as *output.FetchError carrying status and body.
func (c *Client) Get(ctx context.Context, rawURL, accept string) ([]byte, int, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, 0, &output.FetchError{URL: rawURL, Err: err}
	}
	lim := c.limiter(u.Host)
	retries, timeout := c.knobs()

	var last *output.FetchError
	for attempt := 0; attempt <= retries; attempt++ {
		if attempt > 0 {
			if err := c.sleep(ctx, c.backoff(attempt)); err != nil {
				return nil, 0, &output.FetchError{URL: rawURL, Err: err}
			}
		}
		if err := lim.Wait(ctx); err != nil {
			return nil, 0, &output.FetchError{URL: rawURL, Err: err}
		}
		body, status, err := c.once(ctx, rawURL, accept, timeout)
		if err == nil && status >= 200 && status < 300 {
			return body, status, nil
		}
		if err == nil {
			err = fmt.Errorf("unexpected status %s", http.StatusText(status))
		}
		last = &output.FetchError{URL: rawURL, Status: status, Body: body, Err: err}
		if ctx.Err() != nil || !retryable(status, err) {
			break
		}
	}
	return last.Body, last.Status, last
}

func (c *Client) once(ctx context.Context, rawURL, accept string, timeout time.Duration) ([]byte, int, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	return body, resp.StatusCode, err
}

func retryable(status int, err error) bool {
	switch {
	case status >= 500, status == http.StatusTooManyRequests:
		return true
	case status != 0:
		return false
	}
	var ne net.Error
	return errors.As(err, &ne) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.ErrUnexpectedEOF)
}

func (c *Client) backoff(attempt int) time.Duration {
	d := c.baseDelay << (attempt - 1)
	if d > c.maxDelay || d <= 0 {
		d = c.maxDelay
	}
	jitter := time.Duration(rand.Int64N(int64(d)/4 + 1))
	return d + jitter
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Do sends req once through the host's rate limiter, with the client's
// User-Agent and timeout, and returns status, headers and body (capped like
// Get). There are no retries: callers that need POSTs, cookies or custom
// headers (bacen_dou's DOU portal session) decide what to do on failure. A
// transport error is returned as is; any HTTP status is returned without
// error.
func (c *Client) Do(ctx context.Context, req *http.Request) (int, http.Header, []byte, error) {
	if err := c.limiter(req.URL.Host).Wait(ctx); err != nil {
		return 0, nil, nil, err
	}
	_, timeout := c.knobs()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	req = req.WithContext(ctx)
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	return resp.StatusCode, resp.Header, body, err
}
