package vroom

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/gjoris/vroom-mcp/internal/devalue"
)

func TestParseNumber(t *testing.T) {
	if n, ok := parseNumber("36 990"); !ok || n != 36990 {
		t.Fatal(n)
	}
	if n, ok := parseNumber("48.024 km"); !ok || n != 48024 {
		t.Fatal(n)
	}
	if _, ok := parseNumber("n/a"); ok {
		t.Fatal("expected failure")
	}
}

func TestCleanText(t *testing.T) {
	in := "  Lijn 1\\\\Lijn\t2\r\n\n\n\x07Lijn\u200b 3\ufeff\u0085  "
	if got := cleanText(in, 100); got != "Lijn 1\nLijn 2\n\nLijn 3" {
		t.Fatalf("%q", got)
	}
	if got := cleanText("None", 10); got != "" {
		t.Fatalf("%q", got)
	}
	if got := cleanText("abcdefghij", 4); got != "abcd…" {
		t.Fatalf("%q", got)
	}
	if got := cleanText(`a\nb`, 10); got != "a\nb" {
		t.Fatalf("%q", got)
	}
}

func TestParseOptions(t *testing.T) {
	if parseOptions("") != nil || parseOptions("{bad") != nil {
		t.Fatal("expected nil")
	}
	eq := parseOptions(`{"Comfort":[{"name":"X"}],"Exterior":[{"name":"Towbar"},{"name":"towbar"}]}`)
	if len(eq) != 2 || eq[0].Name != "Towbar" || eq[1].Category != "Comfort" {
		t.Fatalf("%+v", eq)
	}
}

func TestDetectFlagNegatedEquipment(t *testing.T) {
	f := detectFlag([]Equipment{{"Exterior", "Zonder trekhaak"}}, nil, towFeature)
	if f.Status != "no" {
		t.Fatalf("%+v", f)
	}
	f = detectFlag(nil, []textSource{{"description", "Wagen zonder warmtepomp"}}, heatPumpFeature)
	if f.Status != "no" || f.Source != "description: zonder warmtepomp" {
		t.Fatalf("%+v", f)
	}
	for _, s := range []string{"Surround view", "360° camera", "camera 360", "360-degree camera", "Area View"} {
		if f := detectFlag(nil, []textSource{{"t", s}}, camFeature); f.Status != "yes" {
			t.Errorf("%q: %+v", s, f)
		}
	}
}

func TestDetectBattery(t *testing.T) {
	if detectBattery([]textSource{{"v", "1.5 TSI"}}) != nil {
		t.Fatal("expected nil")
	}
	b := detectBattery([]textSource{{"v", "Pro 5 kWh"}, {"d", "Batterijgezondheid: 93,5%"}})
	if b == nil || b.CapacityKWh != 0 || b.StateOfHealthPercent != 93.5 {
		t.Fatalf("%+v", b)
	}
	b = detectBattery([]textSource{{"d", "SoH 30 %"}, {"v", "77 kWh"}})
	if b == nil || b.CapacityKWh != 77 || b.StateOfHealthPercent != 0 {
		t.Fatalf("%+v", b)
	}
}

func TestDetectWarranty(t *testing.T) {
	cases := map[string]int{
		"2 jaar garantie":           24,
		"24 maanden Renew garantie": 24,
		"warranty of 3 years":       36,
		"Garantie: 6 maanden":       6,
	}
	for text, want := range cases {
		w := detectWarranty(0, "", []textSource{{"d", text}})
		if w == nil || w.Months != want {
			t.Errorf("%q: %+v", text, w)
		}
	}
	if w := detectWarranty(0, "My Way", nil); w == nil || w.Months != 0 || !strings.Contains(w.Source, "My Way") {
		t.Fatalf("%+v", w)
	}
	if detectWarranty(0, "", nil) != nil {
		t.Fatal("expected nil")
	}
}

func TestDetailsHelpers(t *testing.T) {
	d := details(&siteListing{ID: 1, Slug: "x", Title: "Een titel"})
	if d.Title != "Een titel" || d.Equipment == nil {
		t.Fatalf("%+v", d)
	}
	if dateOnly("2026") != "2026" {
		t.Fatal("dateOnly")
	}
	if r, y := regDate("abcd-01-01T00:00:00Z"); r != "" || y != 0 {
		t.Fatal("regDate")
	}
	if dealer(nil).Name != "" || sellerType(&siteCompany{}) != "private" || condition(0, true) != "new" {
		t.Fatal("helpers")
	}
	s := &Service{}
	s.remember(1, "")
	if _, ok := s.slugFor(1); ok {
		t.Fatal("empty slug remembered")
	}
}

func TestServiceReportsChangedPageData(t *testing.T) {
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`<html>`)) })
	s := &Service{C: c}
	if _, err := s.Search(context.Background(), SearchParams{}); err == nil || !strings.Contains(err.Error(), "changed or unreadable") {
		t.Fatalf("%v", err)
	}
	if _, err := s.Search(context.Background(), SearchParams{Make: "Kia"}); err == nil {
		t.Fatal("brand lookup: expected error")
	}
}

func TestHeatPumpRules(t *testing.T) {
	cases := []struct {
		make, model, version string
		year                 int
		fuel                 string
		status, basis, note  string
	}{
		{"Audi", "Q6", "e-tron quattro", 2025, "Electric", "yes", "model rule", ""},
		{"Audi", "SQ8", "Sportback e-tron", 2023, "Electric", "yes", "model rule", ""},
		{"Audi", "e-tron", "55 quattro", 2021, "Electric", "unknown", "listing", ""},
		{"Audi", "e-tron", "55 quattro", 2023, "Electric", "unknown", "listing", ""},
		{"Audi", "e-tron GT", "quattro", 2022, "Electric", "yes", "model rule", ""},
		{"Audi", "A6", "Avant e-tron", 2025, "Electric", "yes", "model rule", ""},
		{"Audi", "A6", "Avant 40 TDI", 2025, "Diesel", "unknown", "listing", ""},
		{"Audi", "Q4", "45 e-tron", 2024, "Electric", "unknown", "model rule", "optional"},
		{"Volkswagen", "ID.3", "Pro", 2023, "Electric", "unknown", "model rule", "optional"},
		{"Volkswagen", "e-Transporter", "", 2025, "Electric", "yes", "model rule", ""},
		{"Škoda", "Elroq", "85", 2025, "Electric", "unknown", "model rule", "optional"},
		{"CUPRA", "Born", "58 kWh", 2024, "Electric", "unknown", "model rule", "optional"},
		{"Renault", "R 5", "Iconic Cinq", 2025, "Electric", "yes", "model rule", ""},
		{"Renault", "R 5", "Evolution", 2025, "Electric", "unknown", "listing", ""},
		{"Renault", "R 4", "Evolution", 2025, "Electric", "yes", "model rule", ""},
		{"Renault", "Megane", "E-Tech", 2023, "Electric", "unknown", "listing", ""},
		{"Kia", "EV3", "Earth", 2025, "Electric", "unknown", "listing", ""},
		{"Audi", "Q6", "e-tron", 0, "Electric", "unknown", "listing", ""},
	}
	for _, c := range cases {
		f := heatPumpFlag(c.make, c.model, c.version, c.year, c.fuel, nil, nil)
		if f.Status != c.status || f.Basis != c.basis || !strings.Contains(f.Note, c.note) {
			t.Errorf("%s %s %s %d: %+v", c.make, c.model, c.version, c.year, f)
		}
	}
	// A listing that says otherwise wins over a rule.
	f := heatPumpFlag("Audi", "Q6", "e-tron", 2025, "Electric", nil, []textSource{{"description", "zonder warmtepomp"}})
	if f.Status != "no" || f.Basis != "listing" {
		t.Fatalf("%+v", f)
	}
}

func TestNumAcceptsStringsAndNull(t *testing.T) {
	var v struct{ A, B, C, D, E, F num }
	if err := json.Unmarshal([]byte(`{"A":12.6,"B":"15 990","C":null,"D":"","E":true,"F":-2.6}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.A.Int() != 13 || v.B.Int() != 15990 || v.C != 0 || v.D != 0 || v.E != 0 || v.F.Int() != -3 {
		t.Fatalf("%+v", v)
	}
	if ptrInt(nil) != nil {
		t.Fatal("ptrInt(nil)")
	}
}

func TestFlagsHandlePreparedAndTrailingNegations(t *testing.T) {
	cases := []struct {
		eq, text string
		f        feature
		status   string
	}{
		{"Trekhaakvoorbereiding", "", towFeature, "unknown"},
		{"Voorbereiding trekhaak", "", towFeature, "unknown"},
		{"Towbar preparation", "", towFeature, "unknown"},
		{"", "Trekhaak: nee", towFeature, "no"},
		{"", "Trekhaak - niet aanwezig", towFeature, "no"},
		{"", "warmtepomp niet aanwezig", heatPumpFeature, "no"},
		{"", "Heat pump: not included", heatPumpFeature, "no"},
		{"", "Geen schade, trekhaak", towFeature, "yes"},
		{"", "zonder trekhaak", towFeature, "no"},
		{"", "met trekhaak", towFeature, "yes"},
		{"", "360 camera: neen", camFeature, "no"},
	}
	for _, c := range cases {
		var eq []Equipment
		if c.eq != "" {
			eq = []Equipment{{"Exterior", c.eq}}
		}
		f := detectFlag(eq, []textSource{{"description", c.text}}, c.f)
		if f.Status != c.status {
			t.Errorf("%q/%q: %+v", c.eq, c.text, f)
		}
		if c.status == "unknown" && !strings.Contains(f.Note, "prepared") {
			t.Errorf("%q: missing prepared note: %+v", c.eq, f)
		}
	}
}

func TestSlugsFromTheSiteAreChecked(t *testing.T) {
	s := &Service{}
	s.remember(7, "../../admin")
	if _, ok := s.slugFor(7); ok {
		t.Fatal("bad slug remembered")
	}
	for i := 0; i < maxSlugs+5; i++ {
		s.remember(i+100, "car-"+strconv.Itoa(i))
	}
	if len(s.slugs) > maxSlugs {
		t.Fatalf("slug map holds %d", len(s.slugs))
	}
}

func TestBrandSlugsFromTheSiteAreChecked(t *testing.T) {
	page := map[string]any{"availableFilters": map[string]any{"brands": []any{
		map[string]any{"name": "Evil", "slug": "../x"}, map[string]any{"name": "Kia", "slug": "kia"},
	}}}
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		flat, _ := devalue.Flatten(page)
		b, _ := json.Marshal(map[string]any{"type": "data", "nodes": []any{map[string]any{"type": "data", "data": flat}}})
		_, _ = w.Write(b)
	})
	s := &Service{C: c}
	if _, err := s.brandSlug(context.Background(), "Evil"); err == nil {
		t.Fatal("unsafe brand slug accepted")
	}
	if slug, err := s.brandSlug(context.Background(), "kia"); err != nil || slug != "kia" {
		t.Fatalf("%q %v", slug, err)
	}
}
