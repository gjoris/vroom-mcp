package vroom

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gjoris/vroom-mcp/internal/devalue"
	"github.com/gjoris/vroom-mcp/internal/geo"
)

const (
	perPage         = 100 // largest page size the site accepts
	defaultMaxPages = 30
	defaultLimit    = 25
	maxLimit        = 100
	brandsTTL       = 24 * time.Hour
	maxSlugs        = 20000
)

// Service implements the MCP tools on top of a Client.
type Service struct {
	C *Client
	// MaxPages caps how many result pages (100 cars each) one search reads.
	MaxPages int

	mu         sync.Mutex
	slugs      map[int]string    // listing id -> slug, learned from searches
	brands     map[string]string // makeKey -> slug
	brandNames map[string]string // slug -> name
	brandsAt   time.Time
}

// SearchParams are the search_cars arguments.
type SearchParams struct {
	Make           string `json:"make,omitempty" jsonschema:"brand, e.g. Kia, Volkswagen, Škoda (case-insensitive)"`
	Model          string `json:"model,omitempty" jsonschema:"model name or part of it, e.g. EV3, ID.3, Enyaq"`
	Fuel           string `json:"fuel,omitempty" jsonschema:"electric (elektrisch), petrol (benzine), diesel, hybrid (hybride, includes plug-ins), cng or hydrogen"`
	Query          string `json:"query,omitempty" jsonschema:"free text matched against make, model and version"`
	PriceMin       int    `json:"price_min,omitempty" jsonschema:"minimum price in EUR incl. VAT"`
	PriceMax       int    `json:"price_max,omitempty" jsonschema:"maximum price in EUR incl. VAT"`
	YearMin        int    `json:"year_min,omitempty" jsonschema:"earliest year of first registration"`
	YearMax        int    `json:"year_max,omitempty" jsonschema:"latest year of first registration"`
	KmMin          int    `json:"km_min,omitempty" jsonschema:"minimum mileage in km"`
	KmMax          int    `json:"km_max,omitempty" jsonschema:"maximum mileage in km"`
	Condition      string `json:"condition,omitempty" jsonschema:"used, new or all (default all)"`
	IncludePrivate bool   `json:"include_private,omitempty" jsonschema:"also return listings without a professional seller (default false: dealers only)"`
	Postcode       string `json:"postcode,omitempty" jsonschema:"Belgian postcode; adds straight-line distance_km to each car"`
	RadiusKm       int    `json:"radius_km,omitempty" jsonschema:"only cars whose dealer is within this straight-line distance of postcode"`
	Sort           string `json:"sort,omitempty" jsonschema:"price, km, year (newest first), distance or newest (default: distance with postcode, else price)"`
	Limit          int    `json:"limit,omitempty" jsonschema:"cars to return, 1-100 (default 25)"`
	Offset         int    `json:"offset,omitempty" jsonschema:"skip this many matching cars (paging)"`
}

// Dealer is the professional seller of a car.
type Dealer struct {
	Name     string  `json:"name"`
	Street   string  `json:"street,omitempty"`
	Postcode string  `json:"postcode,omitempty"`
	City     string  `json:"city,omitempty"`
	Country  string  `json:"country,omitempty"`
	Phone    string  `json:"phone,omitempty"`
	VAT      string  `json:"vat_number,omitempty"`
	Rating   float64 `json:"rating,omitempty"`
	VroomID  int     `json:"vroom_id,omitempty"`
	Located  bool    `json:"located" jsonschema:"false when the seller has no showroom address (e.g. home delivery)"`
}

// DedupKeys help to match the same car on other sites.
type DedupKeys struct {
	VIN       string `json:"vin,omitempty"`
	CarpassID string `json:"carpass_id,omitempty"`
	Key       string `json:"key" jsonschema:"make|model|first registration month|km|price|dealer postcode, lower case"`
	SharedBy  int    `json:"shared_by,omitempty" jsonschema:"set when this many cars read from vroom.be have the same key (identical stock): match on vin or carpass_id instead"`
}

// CarSummary is one search result.
type CarSummary struct {
	ID                string    `json:"id"`
	URL               string    `json:"url"`
	Title             string    `json:"title"`
	Make              string    `json:"make"`
	Model             string    `json:"model"`
	Version           string    `json:"version,omitempty"`
	PriceEUR          int       `json:"price_eur"`
	PreviousPriceEUR  int       `json:"previous_price_eur,omitempty"`
	MileageKm         int       `json:"mileage_km"`
	FirstRegistration string    `json:"first_registration,omitempty" jsonschema:"YYYY-MM-DD"`
	Year              int       `json:"year,omitempty"`
	PowerKW           int       `json:"power_kw,omitempty"`
	PowerHP           int       `json:"power_hp,omitempty"`
	Fuel              string    `json:"fuel,omitempty"`
	Body              string    `json:"body,omitempty"`
	Transmission      string    `json:"transmission,omitempty"`
	Color             string    `json:"color,omitempty"`
	Condition         string    `json:"condition" jsonschema:"used or new"`
	Programme         string    `json:"programme,omitempty" jsonschema:"certified used-car label, e.g. My Way, Audi Approved :plus"`
	SellerType        string    `json:"seller_type" jsonschema:"dealer or private"`
	Dealer            Dealer    `json:"dealer"`
	DistanceKm        *float64  `json:"distance_km,omitempty"`
	Image             string    `json:"image,omitempty"`
	CarpassURL        string    `json:"carpass_url,omitempty"`
	Dedup             DedupKeys `json:"dedup"`
}

// SearchResult is the search_cars answer.
type SearchResult struct {
	Total          int          `json:"total" jsonschema:"cars matching all filters"`
	Returned       int          `json:"returned"`
	Offset         int          `json:"offset"`
	Cars           []CarSummary `json:"cars"`
	Scanned        int          `json:"scanned" jsonschema:"listings read from the site"`
	SiteTotal      int          `json:"site_total" jsonschema:"listings matching the server-side filters"`
	Truncated      bool         `json:"truncated,omitempty" jsonschema:"true when not all site results were read"`
	WithoutAddress int          `json:"excluded_without_address,omitempty" jsonschema:"cars left out of a radius search because the seller has no address"`
	Origin         *geo.Place   `json:"origin,omitempty"`
	Notes          []string     `json:"notes,omitempty"`
}

var fuelIDs = map[string]string{
	"electric": "2", "elektrisch": "2", "ev": "2", "bev": "2", "électrique": "2", "electrique": "2",
	"petrol": "3", "benzine": "3", "gasoline": "3", "essence": "3",
	"diesel": "1",
	"hybrid": "12,4,5", "hybride": "12,4,5", "phev": "12,4,5", "plug-in": "12,4,5", "plugin": "12,4,5",
	"cng": "7", "aardgas": "7",
	"hydrogen": "11", "waterstof": "11", "hydrogène": "11",
}

// Search implements search_cars.
func (s *Service) Search(ctx context.Context, p SearchParams) (*SearchResult, error) {
	q := url.Values{}
	if p.Fuel != "" {
		id, ok := fuelIDs[strings.ToLower(strings.TrimSpace(p.Fuel))]
		if !ok {
			return nil, fmt.Errorf("unknown fuel %q: use electric, petrol, diesel, hybrid, cng or hydrogen", p.Fuel)
		}
		q.Set("fuel_type", id)
	}
	switch strings.ToLower(p.Condition) {
	case "", "all":
	case "used", "tweedehands", "occasion":
		q.Set("vehicle_status", "2")
	case "new", "nieuw", "neuf":
		q.Set("vehicle_status", "1")
	default:
		return nil, fmt.Errorf("unknown condition %q: use used, new or all", p.Condition)
	}
	if p.PriceMin < 0 || p.PriceMax < 0 || p.KmMin < 0 || p.KmMax < 0 || p.RadiusKm < 0 || p.Offset < 0 || p.Limit < 0 {
		return nil, errors.New("numeric filters must not be negative")
	}
	setInt(q, "budget_min", p.PriceMin)
	setInt(q, "budget_max", p.PriceMax)
	setInt(q, "mileage_min", p.KmMin)
	setInt(q, "mileage_max", p.KmMax)

	var origin *geo.Place
	if p.Postcode != "" {
		o, ok := geo.Lookup(p.Postcode)
		if !ok {
			return nil, fmt.Errorf("unknown Belgian postcode %q", p.Postcode)
		}
		origin = &o
	} else if p.RadiusKm > 0 {
		return nil, errors.New("radius_km needs a postcode")
	}
	sortBy := strings.ToLower(p.Sort)
	switch sortBy {
	case "":
		sortBy = "price"
		if origin != nil {
			sortBy = "distance"
		}
	case "price", "km", "year", "newest":
	case "distance":
		if origin == nil {
			return nil, errors.New("sort=distance needs a postcode")
		}
	default:
		return nil, fmt.Errorf("unknown sort %q: use price, km, year, distance or newest", p.Sort)
	}
	limit := p.Limit
	if limit == 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}

	path := "/nl/aanbod/__data.json"
	if p.Make != "" {
		slug, err := s.brandSlug(ctx, p.Make)
		if err != nil {
			return nil, err
		}
		path = "/nl/aanbod/" + slug + "/__data.json"
	}

	items, meta, truncated, err := s.scan(ctx, path, q)
	if err != nil {
		return nil, err
	}

	res := &SearchResult{Offset: p.Offset, Scanned: len(items), SiteTotal: meta.TotalItems.Int(), Truncated: truncated, Origin: origin, Cars: []CarSummary{}}
	model := strings.ToLower(strings.TrimSpace(p.Model))
	words := strings.Fields(strings.ToLower(p.Query))
	var matches []CarSummary
	for _, it := range items {
		c := summarize(it)
		s.remember(it.ID.Int(), it.Slug)
		if model != "" && !strings.Contains(strings.ToLower(c.Model), model) && !strings.Contains(strings.ToLower(c.Model+" "+c.Version), model) {
			continue
		}
		if !containsAll(strings.ToLower(c.Make+" "+c.Model+" "+c.Version), words) {
			continue
		}
		if (p.YearMin > 0 && c.Year < p.YearMin && !(c.Year == 0 && c.Condition == "new")) || (p.YearMax > 0 && (c.Year == 0 || c.Year > p.YearMax)) {
			continue
		}
		if c.SellerType == "private" && !p.IncludePrivate {
			continue
		}
		if origin != nil {
			if pl, ok := geo.Lookup(c.Dealer.Postcode); ok && c.Dealer.Located {
				d := round1(geo.DistanceKm(origin.Lat, origin.Lon, pl.Lat, pl.Lon))
				c.DistanceKm = &d
			}
			if p.RadiusKm > 0 {
				if c.DistanceKm == nil {
					res.WithoutAddress++
					continue
				}
				if *c.DistanceKm > float64(p.RadiusKm) {
					continue
				}
			}
		}
		matches = append(matches, c)
	}
	markSharedKeys(matches, items)
	sortCars(matches, sortBy)
	res.Total = len(matches)
	if p.Offset < len(matches) {
		end := min(p.Offset+limit, len(matches))
		res.Cars = matches[p.Offset:end]
	}
	res.Returned = len(res.Cars)
	if truncated {
		res.Notes = append(res.Notes, fmt.Sprintf("only the first %d of %d listings were read; add fuel, make, price or km filters", len(items), meta.TotalItems.Int()))
	}
	if origin != nil {
		res.Notes = append(res.Notes, "distance_km is a straight line from the postcode centroid to the dealer's postcode centroid")
	}
	for _, c := range matches {
		if c.Dedup.SharedBy > 0 {
			res.Notes = append(res.Notes, "some dedup keys are shared by several cars (identical stock at one dealer): prefer vin or carpass_id from get_car to match those")
			break
		}
	}
	if res.WithoutAddress > 0 {
		res.Notes = append(res.Notes, fmt.Sprintf("%d cars were left out because the seller has no showroom address (home delivery, e.g. Autohero)", res.WithoutAddress))
	}
	return res, nil
}

// markSharedKeys sets SharedBy on cars whose dedup key occurs more than once
// among all listings read, not only the matches.
func markSharedKeys(cs []CarSummary, items []siteListItem) {
	count := map[string]int{}
	for _, it := range items {
		count[summarize(it).Dedup.Key]++
	}
	for i := range cs {
		if n := count[cs[i].Dedup.Key]; n > 1 {
			cs[i].Dedup.SharedBy = n
		}
	}
}

func setInt(q url.Values, key string, v int) {
	if v > 0 {
		q.Set(key, strconv.Itoa(v))
	}
}

func containsAll(s string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(s, w) {
			return false
		}
	}
	return true
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }

// scan reads result pages until all are read or MaxPages is reached.
func (s *Service) scan(ctx context.Context, path string, q url.Values) ([]siteListItem, listMeta, bool, error) {
	maxPages := s.MaxPages
	if maxPages <= 0 {
		maxPages = defaultMaxPages
	}
	var items []siteListItem
	var meta listMeta
	for page := 1; ; page++ {
		pq := url.Values{}
		for k, v := range q {
			pq[k] = v
		}
		pq.Set("per_page", strconv.Itoa(perPage))
		pq.Set("page", strconv.Itoa(page))
		var lp listPage
		if err := s.getData(ctx, path, pq, &lp); err != nil {
			return nil, meta, false, err
		}
		if page == 1 {
			meta = lp.Listings.Meta
		}
		items = append(items, lp.Listings.Items...)
		if len(lp.Listings.Items) == 0 || page >= meta.TotalPages.Int() {
			return items, meta, false, nil
		}
		if page >= maxPages {
			return items, meta, true, nil
		}
	}
}

func (s *Service) getData(ctx context.Context, path string, q url.Values, out any) error {
	body, err := s.C.Get(ctx, path, q)
	if err != nil {
		return err
	}
	if err := devalue.DecodeLastNode(body, out); err != nil {
		return fmt.Errorf("vroom.be page data changed or unreadable: %w", err)
	}
	return nil
}

// brandSlug maps a brand name to the site's URL slug, using the brand list
// of the offer page (cached for a day). Spelling, accents, spaces and
// punctuation do not matter, and common aliases are accepted.
func (s *Service) brandSlug(ctx context.Context, brand string) (string, error) {
	s.mu.Lock()
	fresh := s.brands != nil && s.C.now().Sub(s.brandsAt) < brandsTTL
	s.mu.Unlock()
	if !fresh {
		var lp listPage
		if err := s.getData(ctx, "/nl/aanbod/__data.json", url.Values{"per_page": {"1"}}, &lp); err != nil {
			return "", err
		}
		m := map[string]string{}
		names := map[string]string{}
		for _, b := range lp.AvailableFilters.Brands {
			if slugRe.MatchString(b.Slug) {
				m[makeKey(b.Name)] = b.Slug
				m[makeKey(b.Slug)] = b.Slug
				names[b.Slug] = b.Name
			}
		}
		s.mu.Lock()
		s.brands, s.brandNames, s.brandsAt = m, names, s.C.now()
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := makeKey(brand)
	if alias, ok := makeAliases[key]; ok {
		key = alias
	}
	if slug, ok := s.brands[key]; ok && key != "" {
		return slug, nil
	}
	var close []string
	for _, name := range s.brandNames {
		k := makeKey(name)
		if len(key) >= 2 && (strings.HasPrefix(k, key) || strings.HasPrefix(key, k)) {
			close = append(close, name)
		}
	}
	if len(close) > 0 {
		sort.Strings(close)
		return "", fmt.Errorf("unknown make %q on vroom.be; did you mean %s?", brand, strings.Join(close, ", "))
	}
	return "", fmt.Errorf("unknown make %q on vroom.be", brand)
}

// makeAliases maps other spellings (as makeKey) to the site's own name.
var makeAliases = map[string]string{
	"mercedesbenz": "mercedes",
	"vw":           "volkswagen",
	"ds":           "dsautomobiles",
	"rangerover":   "landrover",
}

// makeKey folds a make name to lower-case letters and digits only.
func makeKey(s string) string {
	var b strings.Builder
	for _, r := range fold(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var foldReplacer = strings.NewReplacer("š", "s", "ž", "z", "č", "c", "ë", "e", "é", "e", "è", "e", "ê", "e", "ö", "o", "ô", "o", "ü", "u", "û", "u", "ä", "a", "à", "a", "á", "a", "â", "a", "í", "i", "ï", "i", "ç", "c", "-", " ", "_", " ")

func fold(s string) string {
	return strings.Join(strings.Fields(foldReplacer.Replace(strings.ToLower(strings.TrimSpace(s)))), " ")
}

func (s *Service) remember(id int, slug string) {
	if !slugRe.MatchString(slug) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.slugs == nil || len(s.slugs) >= maxSlugs {
		s.slugs = map[int]string{} // start over rather than grow without bound
	}
	s.slugs[id] = slug
}

func (s *Service) slugFor(id int) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	slug, ok := s.slugs[id]
	return slug, ok
}

func listingURL(slug string) string { return DefaultBaseURL + "/nl/tweedehands-autos/" + slug }

func summarize(it siteListItem) CarSummary {
	price, _ := parseNumber(it.PriceF)
	km, _ := parseNumber(it.MileageF)
	reg, year := regDate(it.FirstRegistrationDate)
	c := CarSummary{
		ID:                strconv.Itoa(it.ID.Int()),
		URL:               listingURL(it.Slug),
		Make:              it.Brand.Name,
		Model:             it.CarModel.Name,
		Version:           cleanText(it.Version, 200),
		PriceEUR:          price,
		MileageKm:         km,
		FirstRegistration: reg,
		Year:              year,
		PowerKW:           it.EnginePowerKW.Int(),
		PowerHP:           it.EnginePowerHP.Int(),
		Fuel:              it.FuelType.Name,
		Body:              it.BodyType.Name,
		Transmission:      it.Transmission.Name,
		Color:             it.ExtColor.Name,
		Condition:         condition(it.VehicleStatus.ID.Int(), it.IsNew),
		Programme:         labelName(it.Label),
		CarpassURL:        it.CarpassURL,
		Dealer:            dealer(it.Company),
		SellerType:        sellerType(it.Company),
	}
	c.Title = title(c.Make, c.Model, c.Version)
	if it.LastPrice != nil && it.LastPrice.Int() > price {
		c.PreviousPriceEUR = it.LastPrice.Int()
	}
	if len(it.Images) > 0 {
		c.Image = it.Images[0].URL
	}
	c.Dedup = dedup("", it.CarpassURL, c.Make, c.Model, reg, km, price, c.Dealer.Postcode)
	return c
}

// title joins make, model and version, dropping a make and/or model that
// the dealer already repeated at the start of the version text.
func title(mk, model, version string) string {
	rest := version
	for _, prefix := range []string{mk, model} {
		if p := strings.TrimSpace(prefix); p != "" && len(rest) >= len(p) && strings.EqualFold(rest[:len(p)], p) &&
			(len(rest) == len(p) || rest[len(p)] == ' ') {
			rest = strings.TrimSpace(rest[len(p):])
		}
	}
	return strings.Join(strings.Fields(mk+" "+model+" "+rest), " ")
}

func regDate(s string) (string, int) {
	if len(s) < 10 || strings.HasPrefix(s, "0001") {
		return "", 0
	}
	y, err := strconv.Atoi(s[:4])
	if err != nil {
		return "", 0
	}
	return s[:10], y
}

func condition(statusID int, isNew bool) string {
	if statusID == 1 || (statusID == 0 && isNew) {
		return "new"
	}
	return "used"
}

func labelName(l *named) string {
	if l == nil {
		return ""
	}
	return l.Name
}

func sellerType(c *siteCompany) string {
	if c == nil || c.Name == "" {
		return "private"
	}
	return "dealer"
}

func dealer(c *siteCompany) Dealer {
	if c == nil {
		return Dealer{}
	}
	d := Dealer{
		Name:     cleanText(c.Name, 200),
		Street:   strings.TrimSpace(strings.Trim(strings.TrimSpace(c.Street), ",") + " " + c.StreetNumber),
		Postcode: strings.TrimSpace(c.PostalCode),
		City:     cleanText(c.City, 100),
		Country:  c.Country,
		VAT:      c.VATNumber,
		Rating:   float64(c.Rating),
		VroomID:  c.ID.Int(),
	}
	if c.PhoneVisible {
		d.Phone = c.Phone
	}
	_, d.Located = geo.Lookup(d.Postcode)
	return d
}

var carpassIDRe = regexp.MustCompile(`/vhr/([0-9a-fA-F-]{36})`)

func dedup(vin, carpass, make, model, reg string, km, price int, postcode string) DedupKeys {
	k := DedupKeys{VIN: strings.ToUpper(strings.TrimSpace(vin))}
	if m := carpassIDRe.FindStringSubmatch(carpass); m != nil {
		k.CarpassID = strings.ToLower(m[1])
	}
	month := reg
	if len(month) >= 7 {
		month = month[:7]
	}
	k.Key = strings.ToLower(fmt.Sprintf("%s|%s|%s|%d|%d|%s", fold(make), fold(model), month, km, price, postcode))
	return k
}

func sortCars(cs []CarSummary, by string) {
	less := map[string]func(a, b CarSummary) bool{
		"price": func(a, b CarSummary) bool { return a.PriceEUR < b.PriceEUR },
		"km":    func(a, b CarSummary) bool { return a.MileageKm < b.MileageKm },
		"year":  func(a, b CarSummary) bool { return a.FirstRegistration > b.FirstRegistration },
		"newest": func(a, b CarSummary) bool {
			ai, _ := strconv.Atoi(a.ID)
			bi, _ := strconv.Atoi(b.ID)
			return ai > bi
		},
		"distance": func(a, b CarSummary) bool {
			switch {
			case a.DistanceKm == nil:
				return false
			case b.DistanceKm == nil:
				return true
			default:
				return *a.DistanceKm < *b.DistanceKm
			}
		},
	}[by]
	sort.SliceStable(cs, func(i, j int) bool { return less(cs[i], cs[j]) })
}
