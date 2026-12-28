package vroom

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(t *testing.T, h http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewClient()
	c.BaseURL = srv.URL
	c.HTTP.CheckRedirect = c.sameHost
	return c, srv
}

func TestGetSendsHeadersCachesAndThrottles(t *testing.T) {
	var hits atomic.Int32
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("User-Agent") != DefaultUserAgent || r.Header.Get("Accept") != "application/json" {
			t.Errorf("headers %v", r.Header)
		}
		_, _ = w.Write([]byte(r.URL.RequestURI()))
	})
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	var slept []time.Duration
	c.sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }

	ctx := context.Background()
	b, err := c.Get(ctx, "/a", url.Values{"x": {"1"}})
	if err != nil || string(b) != "/a?x=1" {
		t.Fatalf("%s %v", b, err)
	}
	if _, err := c.Get(ctx, "/a", url.Values{"x": {"1"}}); err != nil || hits.Load() != 1 {
		t.Fatalf("cache miss: hits=%d err=%v", hits.Load(), err)
	}
	now = now.Add(300 * time.Millisecond)
	if _, err := c.Get(ctx, "/b", nil); err != nil {
		t.Fatal(err)
	}
	if len(slept) != 1 || slept[0] != 800*time.Millisecond {
		t.Fatalf("slept %v", slept)
	}
	now = now.Add(16 * time.Minute) // cache expired
	if _, err := c.Get(ctx, "/a", url.Values{"x": {"1"}}); err != nil || hits.Load() != 3 {
		t.Fatalf("expired entry not refetched: hits=%d", hits.Load())
	}
}

func TestGetWithoutCache(t *testing.T) {
	var hits atomic.Int32
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1) })
	c.CacheTTL = 0
	c.MinInterval = 0
	for i := 0; i < 2; i++ {
		if _, err := c.Get(context.Background(), "/a", nil); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("hits %d", hits.Load())
	}
}

func TestGetStopsWhenContextEndsDuringThrottle(t *testing.T) {
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {})
	c.MinInterval = time.Hour
	if _, err := c.Get(context.Background(), "/a", nil); err != nil {
		t.Fatal(err)
	}
	// Cancel only once the client holds the lock and waits in the throttle,
	// so the lock wait cannot see the cancellation first.
	ctx, cancel := context.WithCancel(context.Background())
	c.sleep = func(ctx context.Context, d time.Duration) error {
		cancel()
		return sleepCtx(ctx, d)
	}
	if _, err := c.Get(ctx, "/b", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestSleepCtx(t *testing.T) {
	if err := sleepCtx(context.Background(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepCtx(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestGetErrors(t *testing.T) {
	c, srv := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/404":
			http.NotFound(w, r)
		case "/redirect-away":
			http.Redirect(w, r, "https://example.com/", http.StatusFound)
		case "/big":
			_, _ = w.Write([]byte(strings.Repeat("x", maxResponseBytes+1)))
		case "/short":
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte("x"))
		}
	})
	c.MinInterval = 0
	ctx := context.Background()

	_, err := c.Get(ctx, "/404", nil)
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 404 || !strings.Contains(err.Error(), "HTTP 404") {
		t.Errorf("404: %v", err)
	}
	if _, err := c.Get(ctx, "/redirect-away", nil); err == nil || !strings.Contains(err.Error(), "refusing redirect") {
		t.Errorf("redirect: %v", err)
	}
	if _, err := c.Get(ctx, "/big", nil); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("big: %v", err)
	}
	if _, err := c.Get(ctx, "/short", nil); err == nil || !strings.Contains(err.Error(), "reading") {
		t.Errorf("short: %v", err)
	}
	c.BaseURL = "http://bad host"
	if _, err := c.Get(ctx, "/x", nil); err == nil {
		t.Error("bad url: expected error")
	}
	srv.Close()
	c.BaseURL = srv.URL
	if _, err := c.Get(ctx, "/gone", nil); err == nil {
		t.Error("closed server: expected error")
	}
}

func TestSameHostAllowsLocalRedirects(t *testing.T) {
	c := NewClient()
	req := httptest.NewRequest("GET", "https://www.vroom.be/nl/aanbod", nil)
	if err := c.sameHost(req, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.sameHost(req, make([]*http.Request, 6)); err == nil {
		t.Fatal("too many redirects accepted")
	}
}

func TestConcurrentGetsShareOneRequest(t *testing.T) {
	var hits atomic.Int32
	started := make(chan struct{}, 1)
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		started <- struct{}{}
		time.Sleep(200 * time.Millisecond) // the second caller queues on the lock meanwhile
	})
	done := make(chan error, 2)
	go func() { _, err := c.Get(context.Background(), "/same", nil); done <- err }()
	<-started
	go func() { _, err := c.Get(context.Background(), "/same", nil); done <- err }()
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("hits %d", hits.Load())
	}
}

func TestRedirectToPlainHTTPIsRefused(t *testing.T) {
	c := NewClient()
	req := httptest.NewRequest("GET", "http://www.vroom.be/nl/aanbod", nil)
	if err := c.sameHost(req, nil); err == nil {
		t.Fatal("https to http redirect accepted")
	}
}

func TestWaitingForTheLockStopsOnCancel(t *testing.T) {
	release := make(chan struct{})
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) { <-release })
	go func() { _, _ = c.Get(context.Background(), "/slow", nil) }()
	time.Sleep(100 * time.Millisecond) // the first request holds the lock
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.Get(ctx, "/other", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	close(release)
}

func TestCacheIsBounded(t *testing.T) {
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {})
	c.MinInterval = 0
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	for i := 0; i < maxCacheEntries+10; i++ {
		if _, err := c.Get(context.Background(), "/p", url.Values{"i": {strconv.Itoa(i)}}); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Millisecond)
	}
	if n := len(c.cache); n > maxCacheEntries {
		t.Fatalf("cache holds %d entries", n)
	}
	if _, ok := c.cached(c.BaseURL + "/p?i=" + strconv.Itoa(maxCacheEntries+9)); !ok {
		t.Fatal("newest entry was evicted")
	}
	now = now.Add(time.Hour) // all expired: the next store purges them
	if _, err := c.Get(context.Background(), "/fresh", nil); err != nil {
		t.Fatal(err)
	}
	if n := len(c.cache); n != 1 {
		t.Fatalf("expired entries kept: %d", n)
	}
}
