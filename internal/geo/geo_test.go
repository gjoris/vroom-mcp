package geo

import (
	"math"
	"testing"
)

func TestLookupExactAndFallback(t *testing.T) {
	p, ok := Lookup("2800")
	if !ok || p.Place != "Mechelen" || math.Abs(p.Lat-51.0257) > 1e-3 {
		t.Fatalf("2800: %+v %v", p, ok)
	}
	// 2805 does not exist: falls back to the nearest lower code in the same hundred.
	if p, ok := Lookup(" 2805 "); !ok || p.Postcode != "2801" {
		t.Fatalf("2805 fallback: %+v %v", p, ok)
	}
	for _, bad := range []string{"", "abcd", "123", "0999", "99999"} {
		if _, ok := Lookup(bad); ok {
			t.Errorf("%q should not resolve", bad)
		}
	}
}

func TestDistanceKm(t *testing.T) {
	a, _ := Lookup("2800") // Mechelen
	b, _ := Lookup("2500") // Lier
	d := DistanceKm(a.Lat, a.Lon, b.Lat, b.Lon)
	if d < 10 || d > 15 {
		t.Fatalf("Mechelen-Lier = %.1f km", d)
	}
	if DistanceKm(1, 1, 1, 1) != 0 {
		t.Fatal("same point")
	}
}

func TestParseRejectsBadRows(t *testing.T) {
	for _, data := range []string{
		"postcode\tplace\tlat\tlon\n1000\tX\tbad\t4\n",
		"postcode\tplace\tlat\tlon\n1000\tX\t50\tbad\n",
		"postcode\tplace\tlat\tlon\n1000\tX\n",
	} {
		if _, err := parse(data); err == nil {
			t.Errorf("expected error for %q", data)
		}
	}
	m, err := parse("postcode\tplace\tlat\tlon\n\n1000\tX\t50\t4\n")
	if err != nil || len(m) != 1 {
		t.Fatalf("%v %v", m, err)
	}
}

func TestMustParsePanicsOnBrokenData(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	mustParse("h\n1000\tX\n")
}
