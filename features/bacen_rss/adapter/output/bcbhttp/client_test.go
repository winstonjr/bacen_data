package bcbhttp_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_rss/adapter/output/bcbhttp"
	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
)

func settings(rps float64, retries int) domain.Settings {
	s := domain.DefaultSettings()
	s.RateLimitPerSec, s.MaxRetries, s.HTTPTimeout = rps, retries, 5*time.Second
	return s
}

func fast(s domain.Settings) *bcbhttp.Client {
	return bcbhttp.New(s, bcbhttp.WithBackoff(time.Millisecond, 5*time.Millisecond))
}

func TestTransientErrorsAreRetried(t *testing.T) { // S26
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) <= 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("<feed/>"))
	}))
	defer srv.Close()

	body, status, err := fast(settings(1000, 3)).Get(context.Background(), srv.URL, "")
	require.NoError(t, err)
	assert.Equal(t, 200, status)
	assert.Equal(t, "<feed/>", string(body))
	assert.EqualValues(t, 3, hits.Load())
}

func TestPersistentFailureReturnsFetchErrorWithBody(t *testing.T) { // S27, S28
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="pt-br"?><html>erro</html>`))
	}))
	defer srv.Close()

	_, status, err := fast(settings(1000, 3)).Get(context.Background(), srv.URL, "")
	require.Error(t, err)
	var fe *output.FetchError
	require.True(t, errors.As(err, &fe))
	assert.Equal(t, 500, status)
	assert.Equal(t, 500, fe.Status)
	assert.Contains(t, string(fe.Body), "erro")
	assert.EqualValues(t, 4, hits.Load(), "1 attempt + 3 retries")
}

func TestClientErrorsAreNotRetried(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	_, status, err := fast(settings(1000, 3)).Get(context.Background(), srv.URL, "")
	require.Error(t, err)
	assert.Equal(t, 400, status)
	assert.EqualValues(t, 1, hits.Load())
}

func TestPerHostRateLimit(t *testing.T) { // S29
	var (
		mu    sync.Mutex
		times = map[string][]time.Time{}
	)
	handler := func(name string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			times[name] = append(times[name], time.Now())
			mu.Unlock()
		})
	}
	a := httptest.NewServer(handler("a"))
	defer a.Close()
	b := httptest.NewServer(handler("b"))
	defer b.Close()

	const rps = 20.0 // 50ms spacing keeps the test fast
	c := fast(settings(rps, 0))
	var wg sync.WaitGroup
	for range 4 {
		for _, u := range []string{a.URL, b.URL} {
			wg.Add(1)
			go func() { defer wg.Done(); _, _, _ = c.Get(context.Background(), u, "") }()
		}
	}
	wg.Wait()

	for _, name := range []string{"a", "b"} {
		ts := times[name]
		require.Len(t, ts, 4)
		sort.Slice(ts, func(i, j int) bool { return ts[i].Before(ts[j]) })
		for i := 1; i < len(ts); i++ {
			gap := ts[i].Sub(ts[i-1])
			assert.GreaterOrEqual(t, gap, 40*time.Millisecond, "host %s request %d came %v after the previous", name, i, gap)
		}
	}
	// The two hosts are limited independently, so they interleave.
	first := func(n string) time.Time { return times[n][0] }
	assert.Less(t, absDur(first("a").Sub(first("b"))), 40*time.Millisecond)
}

func TestUserAgentAndAcceptAreSent(t *testing.T) {
	var ua, accept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua, accept = r.UserAgent(), r.Header.Get("Accept")
	}))
	defer srv.Close()
	_, _, err := fast(settings(1000, 0)).Get(context.Background(), srv.URL, "application/json")
	require.NoError(t, err)
	assert.Equal(t, bcbhttp.DefaultUserAgent, ua)
	assert.Equal(t, "application/json", accept)
}

func TestCancelledContextStopsRetries(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	c := bcbhttp.New(settings(1000, 10), bcbhttp.WithBackoff(time.Hour, time.Hour))
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	start := time.Now()
	_, _, err := c.Get(ctx, srv.URL, "")
	require.Error(t, err)
	assert.Less(t, time.Since(start), 2*time.Second)
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func TestDoSendsOnceWithHeadersAndSharesTheLimiter(t *testing.T) {
	var hits atomic.Int32
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = r.ParseForm()
		mu.Lock()
		got = append(got, r.Method+" "+r.Header.Get("User-Agent")+" "+r.Header.Get("Cookie")+" "+r.PostForm.Get("q"))
		mu.Unlock()
		w.Header().Set("Set-Cookie", "JSESSIONID=abc; Path=/")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("busy"))
	}))
	defer srv.Close()
	c := fast(settings(1000, 3))
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/consulta", strings.NewReader("q=capital"))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", "JSESSIONID=old")
	status, hdr, body, err := c.Do(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, http.StatusServiceUnavailable, status)
	assert.Equal(t, "busy", string(body))
	assert.Contains(t, hdr.Get("Set-Cookie"), "JSESSIONID=abc")
	assert.Equal(t, int32(1), hits.Load(), "no retries")
	assert.Equal(t, []string{"POST " + bcbhttp.DefaultUserAgent + " JSESSIONID=old capital"}, got)

	// Do waits for the same per-host limiter as Get.
	slow := bcbhttp.New(settings(5, 0))
	start := time.Now()
	for i := 0; i < 3; i++ {
		r, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
		_, _, _, err := slow.Do(context.Background(), r)
		require.NoError(t, err)
	}
	assert.GreaterOrEqual(t, time.Since(start), 300*time.Millisecond)
}
