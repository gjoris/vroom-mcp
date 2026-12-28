package main_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gjoris/vroom-mcp/internal/devalue"
	"github.com/gjoris/vroom-mcp/internal/mcpserver"
	"github.com/gjoris/vroom-mcp/internal/vroom"
)

// TestFeatures runs the Gherkin scenarios in features/ against the real MCP
// server, wired to a fake vroom.be that serves testdata/api.
func TestFeatures(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: initScenario,
		Options: &godog.Options{
			Format:   "pretty",
			Paths:    []string{"features"},
			Strict:   true,
			TestingT: t,
		},
	}
	if suite.Run() != 0 {
		t.Fatal("feature scenarios failed")
	}
}

func loadFixture(name string, out any) {
	b, err := os.ReadFile("testdata/api/" + name)
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(b, out); err != nil {
		panic(fmt.Sprintf("%s: %v", name, err))
	}
}

// fakeSite imitates the __data.json pages of www.vroom.be: it filters and
// pages testdata/api/listings.json the way the site does.
type fakeSite struct {
	mu       sync.Mutex
	requests []string
	status   int
	listings []map[string]any
	brands   []any
}

func envelope(page any) []byte {
	flat, err := devalue.Flatten(page)
	if err != nil {
		panic(err)
	}
	layout, _ := devalue.Flatten(map[string]any{"lang": "nl"})
	b, _ := json.Marshal(map[string]any{"type": "data", "nodes": []any{
		map[string]any{"type": "data", "data": layout}, nil,
		map[string]any{"type": "data", "data": flat},
	}})
	return b
}

func num(m map[string]any, path ...string) float64 {
	var cur any = m
	for _, p := range path {
		mm, _ := cur.(map[string]any)
		cur = mm[p]
	}
	f, _ := cur.(float64)
	return f
}

func digits(s any) int {
	str, _ := s.(string)
	n, _ := strconv.Atoi(strings.ReplaceAll(str, " ", ""))
	return n
}

func (f *fakeSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.URL.RequestURI())
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	path := r.URL.Path
	if slug, ok := strings.CutPrefix(path, "/nl/tweedehands-autos/"); ok {
		slug = strings.TrimSuffix(slug, "/__data.json")
		b, err := os.ReadFile("testdata/api/cars/" + slug + ".json")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		var page any
		_ = json.Unmarshal(b, &page)
		_, _ = w.Write(envelope(page))
		return
	}
	rest, ok := strings.CutPrefix(path, "/nl/aanbod")
	if !ok || !strings.HasSuffix(rest, "__data.json") {
		http.NotFound(w, r)
		return
	}
	brand := strings.Trim(strings.TrimSuffix(rest, "__data.json"), "/")
	q := r.URL.Query()
	var hits []any
	for _, it := range f.listings {
		b, _ := it["brand"].(map[string]any)
		if brand != "" && b["slug"] != brand {
			continue
		}
		if v := q.Get("fuel_type"); v != "" && !strings.Contains(","+v+",", ","+strconv.Itoa(int(num(it, "fuel_type", "id")))+",") {
			continue
		}
		if v := q.Get("vehicle_status"); v != "" && v != strconv.Itoa(int(num(it, "vehicle_status", "id"))) {
			continue
		}
		price, km := digits(it["price_f"]), digits(it["mileage_f"])
		if v, _ := strconv.Atoi(q.Get("budget_min")); v > 0 && price < v {
			continue
		}
		if v, _ := strconv.Atoi(q.Get("budget_max")); v > 0 && price > v {
			continue
		}
		if v, _ := strconv.Atoi(q.Get("mileage_min")); v > 0 && km < v {
			continue
		}
		if v, _ := strconv.Atoi(q.Get("mileage_max")); v > 0 && km > v {
			continue
		}
		hits = append(hits, it)
	}
	per, _ := strconv.Atoi(q.Get("per_page"))
	if per <= 0 {
		per = 20
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page <= 0 {
		page = 1
	}
	start, end := min((page-1)*per, len(hits)), min(page*per, len(hits))
	items := hits[start:end]
	if items == nil {
		items = []any{}
	}
	_, _ = w.Write(envelope(map[string]any{
		"listings": map[string]any{"items": items, "_meta": map[string]any{
			"page": page, "per_page": per, "total_items": len(hits), "total_pages": (len(hits) + per - 1) / per,
		}},
		"availableFilters": map[string]any{"brands": f.brands},
	}))
}

type world struct {
	site    *fakeSite
	srv     *httptest.Server
	svc     *vroom.Service
	session *mcp.ClientSession
	result  map[string]any
	errText string
	tools   []string
}

func initScenario(sc *godog.ScenarioContext) {
	w := &world{}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w.site = &fakeSite{}
		loadFixture("listings.json", &w.site.listings)
		loadFixture("brands.json", &w.site.brands)
		w.srv = httptest.NewServer(w.site)
		c := vroom.NewClient()
		c.BaseURL = w.srv.URL
		c.MinInterval = time.Millisecond
		w.svc = &vroom.Service{C: c}
		ct, st := mcp.NewInMemoryTransports()
		server := mcpserver.New(w.svc)
		if _, err := server.Connect(ctx, st, nil); err != nil {
			return ctx, err
		}
		client := mcp.NewClient(&mcp.Implementation{Name: "bdd", Version: "0"}, nil)
		sess, err := client.Connect(ctx, ct, nil)
		if err != nil {
			return ctx, err
		}
		w.session = sess
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		w.session.Close()
		w.srv.Close()
		return ctx, nil
	})

	sc.Step(`^the site answers HTTP (\d+)$`, func(code int) { w.site.status = code })
	sc.Step(`^searches read at most (\d+) pages? of results$`, func(n int) { w.svc.MaxPages = n })
	sc.Step(`^the site has (\d+) extra electric cars from "([^"]*)" in (\d+)$`, w.extraCars)
	sc.Step(`^the site has a car "([^"]*)" "([^"]*)" with version "([^"]*)"$`, func(mk, model, version string) {
		w.site.listings = append(w.site.listings, map[string]any{
			"id": 4000.0, "slug": "title-test", "version": version, "price_f": "20 000", "mileage_f": "1 000",
			"brand": map[string]any{"name": mk}, "car_model": map[string]any{"name": model},
			"fuel_type": map[string]any{"id": 2.0}, "vehicle_status": map[string]any{"id": 2.0},
			"company": map[string]any{"name": "Dealer", "postal_code": "2500"},
		})
	})
	sc.Step(`^I list the tools$`, w.listTools)
	sc.Step(`^the tools are "([^"]*)"$`, func(want string) error {
		if got := strings.Join(w.tools, ","); got != want {
			return fmt.Errorf("tools %s, want %s", got, want)
		}
		return nil
	})
	sc.Step(`^the server reports name "([^"]*)" and version "([^"]*)"$`, func(name, version string) error {
		info := w.session.InitializeResult().ServerInfo
		if info.Name != name || info.Version != version {
			return fmt.Errorf("server %s %s", info.Name, info.Version)
		}
		return nil
	})
	sc.Step(`^the server instructions mention "([^"]*)"$`, func(s string) error {
		if !strings.Contains(w.session.InitializeResult().Instructions, s) {
			return fmt.Errorf("instructions lack %q", s)
		}
		return nil
	})
	sc.Step(`^I call "([^"]*)" with:$`, w.call)
	sc.Step(`^I call "([^"]*)" again with:$`, w.call)
	sc.Step(`^the call succeeds$`, func() error {
		if w.errText != "" {
			return fmt.Errorf("call failed: %s", w.errText)
		}
		return nil
	})
	sc.Step(`^the call fails with "([^"]*)"$`, func(s string) error {
		if !strings.Contains(w.errText, s) {
			return fmt.Errorf("error %q does not contain %q", w.errText, s)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" is "([^"]*)"$`, w.fieldIs)
	sc.Step(`^"([^"]*)" is absent$`, func(path string) error {
		if v, ok := lookup(w.result, path); ok {
			return fmt.Errorf("%s = %v, want absent", path, v)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" contains "([^"]*)"$`, func(path, want string) error {
		v, ok := lookup(w.result, path)
		if !ok || !strings.Contains(fmt.Sprint(v), want) {
			return fmt.Errorf("%s = %v, want it to contain %q", path, v, want)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" does not contain "([^"]*)"$`, func(path, bad string) error {
		v, _ := lookup(w.result, path)
		if strings.Contains(fmt.Sprint(v), bad) {
			return fmt.Errorf("%s = %v contains %q", path, v, bad)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" has no control characters$`, func(path string) error {
		v, _ := lookup(w.result, path)
		for _, r := range fmt.Sprint(v) {
			if r < 0x20 && r != '\n' {
				return fmt.Errorf("%s contains control character %U", path, r)
			}
		}
		return nil
	})
	sc.Step(`^"([^"]*)" has (\d+) items?$`, func(path string, n int) error {
		v, _ := lookup(w.result, path)
		arr, _ := v.([]any)
		if len(arr) != n {
			return fmt.Errorf("%s has %d items, want %d: %v", path, len(arr), n, v)
		}
		return nil
	})
	sc.Step(`^the car ids are "([^"]*)"$`, func(want string) error {
		v, _ := lookup(w.result, "cars")
		arr, _ := v.([]any)
		var ids []string
		for _, c := range arr {
			ids = append(ids, fmt.Sprint(c.(map[string]any)["id"]))
		}
		if got := strings.Join(ids, ","); got != want {
			return fmt.Errorf("car ids %s, want %s", got, want)
		}
		return nil
	})
	sc.Step(`^the site was asked for "([^"]*)"$`, func(want string) error {
		w.site.mu.Lock()
		defer w.site.mu.Unlock()
		for _, r := range w.site.requests {
			if r == want {
				return nil
			}
		}
		return fmt.Errorf("requests %v lack %s", w.site.requests, want)
	})
	sc.Step(`^the site received (\d+) requests?$`, func(n int) error {
		w.site.mu.Lock()
		defer w.site.mu.Unlock()
		if len(w.site.requests) != n {
			return fmt.Errorf("site received %d requests, want %d: %v", len(w.site.requests), n, w.site.requests)
		}
		return nil
	})
	sc.Step(`^the result does not contain "([^"]*)"$`, func(bad string) error {
		b, _ := json.Marshal(w.result)
		if strings.Contains(string(b), bad) {
			return fmt.Errorf("result contains %q", bad)
		}
		return nil
	})
}

func (w *world) extraCars(n int, dealer, postcode string) {
	for i := 0; i < n; i++ {
		id := 5000 + i
		w.site.listings = append(w.site.listings, map[string]any{
			"id": float64(id), "slug": fmt.Sprintf("extra-%d", id), "version": "Extra", "price_f": "20 000", "mileage_f": "1 000",
			"first_registration_date": "2024-01-01T00:00:00Z",
			"brand":                   map[string]any{"id": 1.0, "name": "Kia", "slug": "kia"}, "car_model": map[string]any{"id": 1.0, "name": "Niro"},
			"fuel_type": map[string]any{"id": 2.0, "name": "Electric"}, "vehicle_status": map[string]any{"id": 2.0, "name": "Second hand"},
			"company": map[string]any{"id": 77.0, "name": dealer, "postal_code": postcode, "city": "X"},
		})
	}
}

func (w *world) listTools(ctx context.Context) error {
	res, err := w.session.ListTools(ctx, nil)
	if err != nil {
		return err
	}
	w.tools = nil
	for _, t := range res.Tools {
		if t.Annotations == nil || !t.Annotations.ReadOnlyHint {
			return fmt.Errorf("tool %s is not marked read-only", t.Name)
		}
		w.tools = append(w.tools, t.Name)
	}
	return nil
}

func (w *world) call(ctx context.Context, name string, args *godog.DocString) error {
	var in map[string]any
	if err := json.Unmarshal([]byte(args.Content), &in); err != nil {
		return err
	}
	w.result, w.errText = nil, ""
	res, err := w.session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: in})
	if err != nil {
		w.errText = err.Error()
		return nil
	}
	if res.IsError {
		for _, c := range res.Content {
			if t, ok := c.(*mcp.TextContent); ok {
				w.errText += t.Text
			}
		}
		return nil
	}
	b, _ := json.Marshal(res.StructuredContent)
	return json.Unmarshal(b, &w.result)
}

func lookup(v any, path string) (any, bool) {
	cur := v
	for _, p := range strings.Split(path, ".") {
		switch t := cur.(type) {
		case map[string]any:
			x, ok := t[p]
			if !ok {
				return nil, false
			}
			cur = x
		case []any:
			i, err := strconv.Atoi(p)
			if err != nil || i < 0 || i >= len(t) {
				return nil, false
			}
			cur = t[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

func (w *world) fieldIs(path, want string) error {
	v, ok := lookup(w.result, path)
	if !ok {
		return fmt.Errorf("%s missing in %v", path, w.result)
	}
	got := fmt.Sprint(v)
	if f, isNum := v.(float64); isNum {
		got = strconv.FormatFloat(f, 'f', -1, 64)
	}
	if got != want {
		return fmt.Errorf("%s = %q, want %q", path, got, want)
	}
	return nil
}
