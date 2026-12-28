package vroom

import (
	"context"
	"net/http"
	"strings"
	"testing"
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
	f := detectFlag([]Equipment{{"Exterior", "Zonder trekhaak"}}, nil, towRe, towNegRe)
	if f.Status != "no" {
		t.Fatalf("%+v", f)
	}
	f = detectFlag(nil, []textSource{{"description", "Wagen zonder warmtepomp"}}, heatPumpRe, heatPumpNegRe)
	if f.Status != "no" || f.Source != "description: zonder warmtepomp" {
		t.Fatalf("%+v", f)
	}
	for _, s := range []string{"Surround view", "360° camera", "camera 360", "360-degree camera", "Area View"} {
		if f := detectFlag(nil, []textSource{{"t", s}}, camRe, camNegRe); f.Status != "yes" {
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
