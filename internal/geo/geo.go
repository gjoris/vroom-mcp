// Package geo maps Belgian postcodes to approximate coordinates and computes
// straight-line distances.
//
// be_postcodes.tsv is derived from the GeoNames postal code dump for Belgium
// (https://download.geonames.org/export/zip/, CC BY 4.0): one centroid per
// postcode.
package geo

import (
	_ "embed"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
)

//go:embed be_postcodes.tsv
var tsv string

// Place is a postcode centroid.
type Place struct {
	Postcode string  `json:"postcode"`
	Place    string  `json:"place"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
}

var table = sync.OnceValue(func() map[string]Place { return mustParse(tsv) })

// mustParse panics on a broken embedded file; the tests load the real one.
func mustParse(data string) map[string]Place {
	m, err := parse(data)
	if err != nil {
		panic(err)
	}
	return m
}

func parse(data string) (map[string]Place, error) {
	m := map[string]Place{}
	for n, line := range strings.Split(data, "\n")[1:] {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			return nil, fmt.Errorf("geo: line %d: want 4 fields", n+2)
		}
		lat, err := strconv.ParseFloat(f[2], 64)
		if err != nil {
			return nil, fmt.Errorf("geo: line %d: %w", n+2, err)
		}
		lon, err := strconv.ParseFloat(f[3], 64)
		if err != nil {
			return nil, fmt.Errorf("geo: line %d: %w", n+2, err)
		}
		m[f[0]] = Place{Postcode: f[0], Place: f[1], Lat: lat, Lon: lon}
	}
	return m, nil
}

// Lookup returns the centroid of a 4-digit Belgian postcode. Company and PO
// box postcodes are missing from GeoNames; they fall back to the nearest
// lower postcode in the same hundred, which is usually the same area.
func Lookup(postcode string) (Place, bool) {
	pc := strings.TrimSpace(postcode)
	n, err := strconv.Atoi(pc)
	if err != nil || len(pc) != 4 {
		return Place{}, false
	}
	t := table()
	for c := n; c >= n/100*100; c-- {
		if p, ok := t[strconv.Itoa(c)]; ok {
			return p, true
		}
	}
	return Place{}, false
}

// DistanceKm is the great-circle (haversine) distance in kilometres.
func DistanceKm(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	rad := math.Pi / 180
	p1, p2 := lat1*rad, lat2*rad
	dp, dl := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Sin(dp/2)*math.Sin(dp/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}
