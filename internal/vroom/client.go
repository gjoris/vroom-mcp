// Package vroom reads public car listings from www.vroom.be.
//
// vroom.be is a SvelteKit site: every page has a __data.json twin that holds
// the page data in the devalue format. Everything the site returns is
// treated as untrusted data: it is decoded as JSON into fixed structs and
// never interpreted or executed.
package vroom

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultBaseURL is the site root.
	DefaultBaseURL = "https://www.vroom.be"
	// DefaultUserAgent is a plain browser User-Agent without personal data.
	DefaultUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"

	maxResponseBytes = 16 << 20
	maxCacheEntries  = 500
)

// Client is a throttled, caching HTTP client for __data.json pages.
type Client struct {
	BaseURL     string
	UserAgent   string
	MinInterval time.Duration
	CacheTTL    time.Duration
	HTTP        *http.Client

	lock    chan struct{} // one request at a time (throttle); waiting honours ctx
	last    time.Time
	cacheMu sync.Mutex
	cache   map[string]cacheEntry
	now     func() time.Time
	sleep   func(context.Context, time.Duration) error
}

type cacheEntry struct {
	body    []byte
	expires time.Time
}

// NewClient returns a client with polite defaults: at least 1 s between
// requests and a 15 minute response cache.
func NewClient() *Client {
	c := &Client{
		BaseURL:     DefaultBaseURL,
		UserAgent:   DefaultUserAgent,
		MinInterval: 1100 * time.Millisecond,
		CacheTTL:    15 * time.Minute,
		lock:        make(chan struct{}, 1),
		cache:       map[string]cacheEntry{},
		now:         time.Now,
		sleep:       sleepCtx,
	}
	c.HTTP = &http.Client{Timeout: 30 * time.Second, CheckRedirect: c.sameHost}
	return c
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

// sameHost refuses redirects away from the site.
func (c *Client) sameHost(req *http.Request, via []*http.Request) error {
	base, _ := url.Parse(c.BaseURL)
	if req.URL.Host != base.Host || req.URL.Scheme != base.Scheme || len(via) > 5 {
		return fmt.Errorf("vroom: refusing redirect to %s", req.URL.Redacted())
	}
	return nil
}

// HTTPError is a non-200 answer from the site.
type HTTPError struct {
	Status int
	URL    string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("vroom: %s answered HTTP %d", e.URL, e.Status)
}

// Get fetches path (with query) relative to BaseURL and returns the body.
// Answers are cached for CacheTTL; live requests are spaced MinInterval apart.
func (c *Client) Get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	u := strings.TrimRight(c.BaseURL, "/") + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	if b, ok := c.cached(u); ok {
		return b, nil
	}

	select {
	case c.lock <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-c.lock }()
	if b, ok := c.cached(u); ok { // filled while we waited
		return b, nil
	}
	if wait := c.MinInterval - c.now().Sub(c.last); !c.last.IsZero() && wait > 0 {
		if err := c.sleep(ctx, wait); err != nil {
			return nil, err
		}
	}
	defer func() { c.last = c.now() }()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("vroom: %w", err)
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "nl-BE,nl;q=0.9")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("vroom: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &HTTPError{Status: resp.StatusCode, URL: u}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("vroom: reading %s: %w", u, err)
	}
	if len(body) > maxResponseBytes {
		return nil, errors.New("vroom: response too large")
	}
	c.store(u, body)
	return body, nil
}

func (c *Client) cached(u string) ([]byte, bool) {
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	e, ok := c.cache[u]
	if !ok || c.now().After(e.expires) {
		delete(c.cache, u)
		return nil, false
	}
	return e.body, true
}

func (c *Client) store(u string, body []byte) {
	if c.CacheTTL <= 0 {
		return
	}
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	now := c.now()
	if len(c.cache) >= maxCacheEntries {
		oldest := ""
		for k, e := range c.cache {
			if now.After(e.expires) {
				delete(c.cache, k)
			} else if oldest == "" || e.expires.Before(c.cache[oldest].expires) {
				oldest = k
			}
		}
		if len(c.cache) >= maxCacheEntries {
			delete(c.cache, oldest)
		}
	}
	c.cache[u] = cacheEntry{body: body, expires: now.Add(c.CacheTTL)}
}
