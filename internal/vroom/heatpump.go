package vroom

import (
	"regexp"
	"strings"
)

// heatPumpRule says whether a heat pump is standard or optional on a model.
// Rules come from manufacturer price lists or press material (researched
// 2026-12-28); a rule only says "standard" with a clear source. Skoda is
// optional in Belgium even where German lists say standard.
type heatPumpRule struct {
	make     string         // folded make name
	model    *regexp.Regexp // matched against folded "model version"
	from, to int            // first-registration years, 0 = open
	standard bool
	source   string
}

const (
	renault5List = "https://cdn.group.renault.com/ren/nl/brochures-en-prijslijsten/prijslijsten/renault5-prijslijst.pdf.asset.pdf/38160bb885.pdf"
	renault4List = "https://cdn.group.renault.com/ren/nl/brochures-en-prijslijsten/prijslijsten/renault4-prijslijst.pdf.asset.pdf/7751fd6ff2.pdf"
)

var heatPumpRules = []heatPumpRule{
	{"audi", regexp.MustCompile(`^e tron gt\b|\be tron gt\b`), 2021, 0, true,
		"Audi press release: https://www.audi.com/de/medieninformationen/der-neue-audi-e-tron-gtein-meisterwerk-das-elektrisiert-16054"},
	{"audi", regexp.MustCompile(`^s?q6\b`), 2024, 0, true,
		"Audi Benelux price list: https://media.audi.com/is/content/audi/country/nl/assets/pdf/prijslijsten/Prijslijst-Audi-Q6-e-tron-2508b.pdf"},
	{"audi", regexp.MustCompile(`^s?q8\b`), 2023, 0, true,
		"Audi DE price list: https://media.audi.com/is/content/audi/nemo/models/misc/pdf/my-2025/preislisten/preisliste_q8-suv-etron_q8-sportback-e-tron_sq8-suv-e-tron_sq8-sportback-e-tron.pdf"},
	{"audi", regexp.MustCompile(`^e tron\b`), 2020, 2022, true,
		"ADAC (standard 03/2020-07/2022): https://www.adac.de/rund-ums-fahrzeug/autokatalog/marken-modelle/audi/e-tron/ge/308817/"},
	{"audi", regexp.MustCompile(`^[as]6\b`), 2025, 0, true,
		"Audi DE price list (Belgian list not checked): https://emea-dam.audi.com/adobe/assets/urn:aaid:aem:cc182a26-a1cf-4198-a2ab-2eab8229dcdd/original/as/Audi_A6_e-tron_Preisliste_MJ26_ab_01.01.2026_DE.pdf"},
	{"volkswagen", regexp.MustCompile(`^e transporter\b`), 2025, 0, true,
		"VW NL price list (Belgian list not checked): https://www.vwbedrijfswagens.nl/idhub/content/dam/onehub_nfz/importers/nl/downloads/prijslijsten-en-brochures/nieuwe-e-transporter/Prijslijst-nieuwe-e-Transporter.pdf"},
	{"renault", regexp.MustCompile(`^r? ?5\b.*\b(?:techno|iconic|roland garros)\b`), 2024, 0, true,
		"Renault price list, standard on techno, iconic cinq and Roland-Garros: " + renault5List},
	{"renault", regexp.MustCompile(`^r? ?4\b.*\b(?:evolution|techno|iconic)\b`), 2025, 0, true,
		"Renault price list, standard on every Renault 4 trim: " + renault4List},
	{"volkswagen", regexp.MustCompile(`^id\.`), 0, 0, false, ""},
	{"audi", regexp.MustCompile(`^(?:q4|a2)\b`), 0, 0, false, ""},
	{"skoda", regexp.MustCompile(`^(?:enyaq|elroq|epiq|peaq)\b`), 0, 0, false, ""},
	{"cupra", regexp.MustCompile(`^(?:born|tavascan|raval)\b`), 0, 0, false, ""},
}

func (r heatPumpRule) matches(carMake, text string, year int) bool {
	if r.make != carMake || !r.model.MatchString(text) {
		return false
	}
	if r.from == 0 && r.to == 0 {
		return true
	}
	return year != 0 && year >= r.from && (r.to == 0 || year <= r.to)
}

// heatPumpFlag decides the heat_pump flag. What the listing says wins (a
// negation first); otherwise a model rule for electric cars may say it is
// standard, or that it is optional and must be asked.
func heatPumpFlag(carMake, model, version string, year int, fuel string, eq []Equipment, texts []textSource) Flag {
	f := detectFlag(eq, texts, heatPumpRe, heatPumpNegRe)
	if f.Status != "unknown" || !strings.EqualFold(fuel, "electric") {
		return f
	}
	mk := fold(carMake)
	text := strings.ReplaceAll(fold(model+" "+version), "e-tron", "e tron")
	for _, r := range heatPumpRules {
		if !r.matches(mk, text, year) {
			continue
		}
		if r.standard {
			return Flag{Status: "yes", Basis: "model rule", Source: "standard on this model and year (not confirmed by the dealer): " + r.source}
		}
		return Flag{Status: "unknown", Basis: "model rule", Source: f.Source, Note: "a heat pump is optional on this model; ask the dealer"}
	}
	return f
}
