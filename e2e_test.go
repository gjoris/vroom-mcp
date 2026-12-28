package main_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestLiveStdio builds the server, talks to it over stdio and queries the
// real vroom.be: used electric cars up to 35,000 EUR from dealers within
// 50 km of a postcode (VROOM_LIVE_POSTCODE, default 2800 Mechelen).
// Run with: VROOM_LIVE=1 go test -run TestLiveStdio -v .
func TestLiveStdio(t *testing.T) {
	if os.Getenv("VROOM_LIVE") == "" {
		t.Skip("set VROOM_LIVE=1 to hit www.vroom.be")
	}
	bin := t.TempDir() + "/vroom-mcp"
	if out, err := exec.Command("go", "build", "-o", bin, "./cmd/vroom-mcp").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	client := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "0"}, nil)
	sess, err := client.Connect(ctx, &mcp.CommandTransport{Command: exec.Command(bin)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	tools, err := sess.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tl := range tools.Tools {
		names[tl.Name] = true
	}
	for _, n := range []string{"search_cars", "get_car"} {
		if !names[n] {
			t.Fatalf("tool %s missing", n)
		}
	}

	call := func(name string, args map[string]any, out any) {
		t.Helper()
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("%s error: %v", name, res.Content)
		}
		b, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatal(err)
		}
	}

	var search struct {
		Total     int `json:"total"`
		SiteTotal int `json:"site_total"`
		Cars      []struct {
			ID         string   `json:"id"`
			URL        string   `json:"url"`
			Title      string   `json:"title"`
			PriceEUR   int      `json:"price_eur"`
			MileageKm  int      `json:"mileage_km"`
			Fuel       string   `json:"fuel"`
			SellerType string   `json:"seller_type"`
			DistanceKm *float64 `json:"distance_km"`
			Dealer     struct {
				Name     string `json:"name"`
				Postcode string `json:"postcode"`
			} `json:"dealer"`
			Dedup struct {
				Key string `json:"key"`
			} `json:"dedup"`
		} `json:"cars"`
	}
	postcode := os.Getenv("VROOM_LIVE_POSTCODE")
	if postcode == "" {
		postcode = "2800"
	}
	call("search_cars", map[string]any{"fuel": "electric", "postcode": postcode, "radius_km": 50, "price_max": 35000, "condition": "used", "limit": 10}, &search)
	t.Logf("site_total=%d within 50 km=%d", search.SiteTotal, search.Total)
	if search.Total == 0 || len(search.Cars) == 0 {
		t.Fatalf("expected electric cars from dealers within 50 km of %s", postcode)
	}
	for _, c := range search.Cars {
		t.Logf("%s | %s | €%d | %d km | %.1f km | %s (%s) | %s", c.ID, c.Title, c.PriceEUR, c.MileageKm, *c.DistanceKm, c.Dealer.Name, c.Dealer.Postcode, c.URL)
		if c.DistanceKm == nil || *c.DistanceKm > 50 || c.SellerType != "dealer" || c.Fuel != "Electric" || c.PriceEUR > 35000 || c.Dedup.Key == "" {
			t.Errorf("car violates the filters: %+v", c)
		}
	}

	var car struct {
		ID       string `json:"id"`
		VIN      string `json:"vin"`
		HeatPump struct {
			Status string `json:"status"`
			Source string `json:"source"`
		} `json:"heat_pump"`
		TowHitch  struct{ Status string } `json:"tow_hitch"`
		Camera360 struct{ Status string } `json:"camera_360"`
		Equipment []any                   `json:"equipment"`
		Dealer    struct {
			Name, Street, Postcode, City, Phone string
		} `json:"dealer"`
	}
	call("get_car", map[string]any{"car": search.Cars[0].URL}, &car)
	t.Logf("get_car: %+v", car)
	if car.ID != search.Cars[0].ID || car.Dealer.Name == "" || car.HeatPump.Status == "" {
		t.Fatalf("incomplete details: %+v", car)
	}
	// The numeric id works once a search has seen it.
	call("get_car", map[string]any{"car": search.Cars[0].ID}, &car)
}
