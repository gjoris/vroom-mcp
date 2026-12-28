package vroom

import (
	"regexp"
	"strconv"
	"strings"
)

// Flag is a tri-state answer for one piece of equipment.
type Flag struct {
	Status string `json:"status" jsonschema:"yes, no or unknown"`
	Basis  string `json:"basis" jsonschema:"listing (equipment or dealer text) or model rule (standard or optional on this model, not confirmed by the dealer)"`
	Source string `json:"source,omitempty" jsonschema:"where the answer comes from"`
	Note   string `json:"note,omitempty"`
}

// feature holds the patterns for one piece of equipment.
type feature struct {
	pos      *regexp.Regexp // the item is named
	negPre   *regexp.Regexp // "zonder trekhaak"
	negPost  *regexp.Regexp // "trekhaak: nee", "warmtepomp niet aanwezig"
	prepared *regexp.Regexp // "voorbereiding trekhaak", "trekhaakvoorbereiding"
}

const (
	// A negation may sit up to two words before the item, but not across
	// punctuation ("Geen schade, trekhaak" is not a negation).
	negBefore = `\b(?:zonder|geen|sans|ohne|without|no|kein(?:e)?|pas\s+de)\s+(?:[^\s,.;:!?]+\s+){0,2}?`
	negAfter  = `\s*[:=-]?\s*(?:nee|neen|no|non|nein|niet\s+(?:aanwezig|voorzien|inbegrepen)|not\s+(?:included|available|fitted|present)|absent|ontbreekt)\b`
	prepWords = `(?:voorbereid\w*|voorbereiding|prepar\w*|pr[ée]par\w*|pr[ée]-?[ée]quip\w*|vorbereit\w*)`
)

func newFeature(words string) feature {
	w := `\b` + words + `\b`
	return feature{
		pos:      regexp.MustCompile(`(?i)` + w),
		negPre:   regexp.MustCompile(`(?i)` + negBefore + w),
		negPost:  regexp.MustCompile(`(?i)` + w + negAfter),
		prepared: regexp.MustCompile(`(?i)` + prepWords + `\s+(?:[^\s,.;:!?]+\s+){0,2}?` + w + `|` + `\b` + words + `\s*-?\s*` + prepWords),
	}
}

var (
	heatPumpFeature = newFeature(`(?:warmtepomp|heat[\s-]?pump|w[äa]rmepumpe|pompe\s+[àa]\s+chaleur)`)
	towFeature      = newFeature(`(?:trekhaak|towbar|tow\s*(?:bar|hitch)|trailer\s+hitch|attelage|crochet\s+d'attelage|anh[äa]ngerkupplung|anhängevorrichtung)`)
	camFeature      = newFeature(`(?:360\s*(?:°|graden|degrees?|-degree|degr[ée]s)?[\s-]*(?:camera|cam[ée]ra|view|kamera)|surround\s*view|area\s*view|top\s*view\s*camera|vision\s*360|camera\s*360)`)
)

type textSource struct{ source, text string }

// detectFlag looks for a feature in the equipment list first, then in the
// listing texts. An explicit negation ("zonder trekhaak", "trekhaak: nee")
// gives "no"; a prepared-only item stays "unknown" with a note; nothing
// found gives "unknown", because the site's equipment list is often
// incomplete.
func detectFlag(eq []Equipment, texts []textSource, f feature) Flag {
	all := make([]textSource, 0, len(eq)+len(texts))
	for _, e := range eq {
		all = append(all, textSource{"equipment", e.Name})
	}
	all = append(all, texts...)
	for _, t := range all {
		src := func(m string) string { return t.source + ": " + strings.TrimSpace(m) }
		if m := f.prepared.FindString(t.text); m != "" {
			return Flag{Status: "unknown", Basis: "listing", Source: src(m), Note: "only prepared for it; ask the dealer whether it is fitted"}
		}
		if m := f.negPre.FindString(t.text); m != "" {
			return Flag{Status: "no", Basis: "listing", Source: src(m)}
		}
		if m := f.negPost.FindString(t.text); m != "" {
			return Flag{Status: "no", Basis: "listing", Source: src(m)}
		}
		if m := f.pos.FindString(t.text); m != "" {
			if t.source == "equipment" {
				m = t.text
			}
			return Flag{Status: "yes", Basis: "listing", Source: src(m)}
		}
	}
	return Flag{Status: "unknown", Basis: "listing", Source: "not mentioned in the equipment list or the listing text"}
}

// Battery data is never a structured field on vroom.be; it is read from the
// version name and the dealer's description.
var (
	kwhRe = regexp.MustCompile(`(?i)\b(\d{2,3}(?:[.,]\d{1,2})?)\s?kwh\b`)
	sohRe = regexp.MustCompile(`(?i)\b(?:soh|state\s+of\s+health|battery\s+health|batterij[\s-]?(?:gezondheid|status|capaciteit|conditie|health)|[ée]tat\s+de\s+sant[ée]|sant[ée]\s+(?:de\s+la\s+)?batterie)\b[^0-9%\n]{0,25}(\d{2,3}(?:[.,]\d)?)\s?%`)
)

func detectBattery(texts []textSource) *Battery {
	var b Battery
	for _, t := range texts {
		if b.CapacityKWh == 0 {
			if m := kwhRe.FindStringSubmatch(t.text); m != nil {
				if v, ok := parseDecimal(m[1]); ok && v >= 10 && v <= 250 {
					b.CapacityKWh, b.CapacitySource = v, t.source+": "+m[0]
				}
			}
		}
		if b.StateOfHealthPercent == 0 {
			if m := sohRe.FindStringSubmatch(t.text); m != nil {
				if v, ok := parseDecimal(m[1]); ok && v >= 50 && v <= 100 {
					b.StateOfHealthPercent, b.StateOfHealthSource = v, t.source+": "+strings.TrimSpace(m[0])
				}
			}
		}
	}
	if b.CapacityKWh == 0 && b.StateOfHealthPercent == 0 {
		return nil
	}
	return &b
}

var (
	warrantyMonthsRe = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(?:maanden|maand|months?|mois)\s+(?:\S+\s+){0,3}?(?:garantie|waarborg|warranty)`)
	warrantyYearsRe  = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(?:jaar|jaren|years?|ans?)\s+(?:\S+\s+){0,3}?(?:garantie|waarborg|warranty)`)
	warrantyLeadRe   = regexp.MustCompile(`(?i)\b(?:garantie|waarborg|warranty)\s*(?:van\s+|of\s+|de\s+|:\s*)?(\d{1,2})\s*(maanden|maand|months?|mois|jaar|jaren|years?|ans?)\b`)
)

func detectWarranty(structured int, label string, texts []textSource) *Warranty {
	if structured > 0 {
		return &Warranty{Months: structured, Source: "listing field warranty_months"}
	}
	for _, t := range texts {
		if m := warrantyMonthsRe.FindStringSubmatch(t.text); m != nil {
			n, _ := strconv.Atoi(m[1])
			return &Warranty{Months: n, Source: t.source + ": " + m[0]}
		}
		if m := warrantyYearsRe.FindStringSubmatch(t.text); m != nil {
			n, _ := strconv.Atoi(m[1])
			return &Warranty{Months: 12 * n, Source: t.source + ": " + m[0]}
		}
		if m := warrantyLeadRe.FindStringSubmatch(t.text); m != nil {
			n, _ := strconv.Atoi(m[1])
			if u := strings.ToLower(m[2]); strings.HasPrefix(u, "ja") || strings.HasPrefix(u, "y") || strings.HasPrefix(u, "an") {
				n *= 12
			}
			return &Warranty{Months: n, Source: t.source + ": " + m[0]}
		}
	}
	if label != "" {
		return &Warranty{Source: "certified programme " + label + ": warranty terms are set by the programme; ask the dealer"}
	}
	return nil
}

func parseDecimal(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
	return v, err == nil
}
