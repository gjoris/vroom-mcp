package vroom

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Raw shapes of the vroom.be page data. Only the fields the server uses are
// declared; everything else (internal scores, CRM settings, uploader
// accounts) is dropped while decoding.

type named struct {
	ID   num    `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type siteCompany struct {
	ID           num    `json:"id"`
	Name         string `json:"name"`
	Slug         string `json:"slug"`
	Street       string `json:"street"`
	StreetNumber string `json:"street_number"`
	PostalCode   string `json:"postal_code"`
	City         string `json:"city"`
	Country      string `json:"country"`
	Phone        string `json:"phone"`
	PhoneVisible bool   `json:"phone_visible"`
	VATNumber    string `json:"finance_vat_number"`
	Rating       num    `json:"rating"`
}

type siteImage struct {
	URL string `json:"url"`
}

type siteListItem struct {
	ID                    num          `json:"id"`
	Slug                  string       `json:"slug"`
	Version               string       `json:"version"`
	PriceF                string       `json:"price_f"`
	LastPrice             *num         `json:"last_price"`
	MileageF              string       `json:"mileage_f"`
	FirstRegistrationDate string       `json:"first_registration_date"`
	EnginePowerKW         num          `json:"engine_power_kw"`
	EnginePowerHP         num          `json:"engine_power_hp"`
	CarpassURL            string       `json:"carpass_url"`
	IsNew                 bool         `json:"is_new"`
	PriceIsDropping       bool         `json:"price_is_dropping"`
	Brand                 named        `json:"brand"`
	CarModel              named        `json:"car_model"`
	Label                 *named       `json:"label"`
	FuelType              named        `json:"fuel_type"`
	BodyType              named        `json:"body_type"`
	Transmission          named        `json:"transmission"`
	VehicleStatus         named        `json:"vehicle_status"`
	ExtColor              named        `json:"ext_main_color"`
	Images                []siteImage  `json:"images"`
	Company               *siteCompany `json:"company"`
}

type listMeta struct {
	Page       num `json:"page"`
	PerPage    num `json:"per_page"`
	TotalItems num `json:"total_items"`
	TotalPages num `json:"total_pages"`
}

type listPage struct {
	Listings struct {
		Items []siteListItem `json:"items"`
		Meta  listMeta       `json:"_meta"`
	} `json:"listings"`
	AvailableFilters struct {
		Brands []struct {
			named
			Count int `json:"listings_count"`
		} `json:"brands"`
	} `json:"availableFilters"`
}

type siteDescription struct {
	Language  string `json:"language"`
	Text      string `json:"text"`
	CreatedAt string `json:"created_at"`
}

type sitePrice struct {
	Price     num    `json:"price"`
	CreatedAt string `json:"created_at"`
}

type siteListing struct {
	ID                    num               `json:"id"`
	Slug                  string            `json:"slug"`
	Title                 string            `json:"title"`
	Version               string            `json:"version"`
	Price                 num               `json:"price"`
	PriceExclTax          num               `json:"price_excl_tax"`
	LastPrice             *num              `json:"last_price"`
	VATDeductible         bool              `json:"is_vat_deductible"`
	Description           string            `json:"description"`
	Descriptions          []siteDescription `json:"description_translated"`
	Images                []siteImage       `json:"images"`
	ListingURL            string            `json:"listing_url"`
	ExternalRef           string            `json:"external_ref_id"`
	FirstRegistrationDate string            `json:"first_registration_date"`
	Mileage               num               `json:"mileage"`
	EnginePowerKW         num               `json:"engine_power_kw"`
	EnginePowerHP         num               `json:"engine_power_hp"`
	Doors                 num               `json:"number_of_doors"`
	CarpassURL            string            `json:"carpass_url"`
	VIN                   string            `json:"vin"`
	Options               string            `json:"options"`
	Created               string            `json:"created"`
	LastModified          string            `json:"last_modified"`
	WarrantyMonths        num               `json:"warranty_months"`
	CO2                   *num              `json:"co2_emissions"`
	IsNew                 bool              `json:"is_new"`
	IsPublished           bool              `json:"is_published"`
	DaysOnline            num               `json:"days_online"`
	PriceHistory          []sitePrice       `json:"price_history"`
	Company               *siteCompany      `json:"company"`
	Brand                 named             `json:"brand"`
	CarModel              named             `json:"car_model"`
	Label                 *named            `json:"label"`
	FuelType              named             `json:"fuel_type"`
	BodyType              named             `json:"body_type"`
	Transmission          named             `json:"transmission"`
	Drivetrain            named             `json:"drivetrain"`
	VehicleStatus         named             `json:"vehicle_status"`
	ExtColor              named             `json:"ext_main_color"`
	IntColor              named             `json:"int_main_color"`
}

type detailPage struct {
	Listing *siteListing `json:"listing"`
}

// num is a number field of the site. It also accepts a numeric string
// ("0", "15 990", "26033.06"), and reads null, "", booleans or anything else
// as 0, so one odd field cannot make a whole page unreadable.
type num float64

func (n *num) UnmarshalJSON(b []byte) error {
	var v any
	_ = json.Unmarshal(b, &v) // the outer document already parsed
	switch t := v.(type) {
	case float64:
		*n = num(t)
	case string:
		clean := strings.NewReplacer(" ", "", "\u00a0", "", "\u202f", "").Replace(t)
		f, _ := strconv.ParseFloat(clean, 64)
		*n = num(f)
	default:
		*n = 0
	}
	return nil
}

// Int rounds to the nearest whole number.
func (n num) Int() int {
	if n < 0 {
		return int(n - 0.5)
	}
	return int(n + 0.5)
}

// ptrInt turns a nullable site number into a nullable int.
func ptrInt(n *num) *int {
	if n == nil {
		return nil
	}
	v := n.Int()
	return &v
}

// parseNumber reads display numbers such as "36 990" or "48.024".
func parseNumber(s string) (int, bool) {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	n, err := strconv.Atoi(b.String())
	return n, err == nil
}

// siteOptions is the JSON string in listing.options: category -> items.
func parseOptions(s string) []Equipment {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var raw map[string][]struct {
		Name string `json:"name"`
	}
	if json.Unmarshal([]byte(s), &raw) != nil {
		return nil
	}
	var out []Equipment
	seen := map[string]bool{}
	for _, cat := range []string{"Exterior", "Interior", "Technology", "Security", "Assistance"} {
		out = appendOptions(out, seen, cat, raw[cat])
		delete(raw, cat)
	}
	for cat, items := range raw { // categories added later by the site
		out = appendOptions(out, seen, cat, items)
	}
	return out
}

func appendOptions(out []Equipment, seen map[string]bool, cat string, items []struct {
	Name string `json:"name"`
}) []Equipment {
	for _, it := range items {
		name := cleanText(it.Name, 120)
		key := cat + "\x00" + strings.ToLower(name)
		if name == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, Equipment{Category: cat, Name: name})
	}
	return out
}

// cleanText drops control characters and the site's literal "\\" line
// markers, collapses blank runs and truncates to max runes.
func cleanText(s string, max int) string {
	s = strings.ReplaceAll(s, `\\`, "\n")
	s = strings.ReplaceAll(s, `\n`, "\n")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteRune('\n')
		case r == '\t' || r == '\r':
			b.WriteRune(' ')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == '\u200b' || r == '\ufeff':
		default:
			b.WriteRune(r)
		}
	}
	lines := strings.Split(b.String(), "\n")
	out := lines[:0]
	for _, l := range lines {
		l = strings.Join(strings.Fields(l), " ")
		if l == "" && (len(out) == 0 || out[len(out)-1] == "") {
			continue
		}
		out = append(out, l)
	}
	res := strings.TrimSpace(strings.Join(out, "\n"))
	if res == "None" {
		return ""
	}
	if r := []rune(res); len(r) > max {
		res = strings.TrimSpace(string(r[:max])) + "…"
	}
	return res
}
