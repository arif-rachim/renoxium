package web

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// The admin panel's row form picks a field for each column: from the column's input when the app sets one,
// else from its type and name. docs/design/ui-standard.md lists them; the look is in uikit.go.

// hasWord is true when the column name has one of the words as a whole part (price, unit_price, price_aed).
func hasWord(name string, words ...string) bool {
	parts := strings.Split(strings.ToLower(name), "_")
	for _, w := range words {
		for _, p := range parts {
			if p == w {
				return true
			}
		}
	}
	return false
}

var (
	moneyWords    = []string{"price", "amount", "cost", "total", "subtotal", "fee", "fees", "salary", "aed", "budget", "deposit", "paid", "balance", "tip", "rent", "charge"}
	percentWords  = []string{"percent", "pct", "percentage", "discount", "margin", "vat", "tax", "commission"}
	stepperWords  = []string{"qty", "quantity", "stock", "count", "units", "guests", "people", "pax", "seats", "persons", "adults", "children", "kids", "rooms", "nights", "pieces", "items"}
	ratingWords   = []string{"rating", "stars", "score"}
	durationWords = []string{"duration", "minutes", "mins"}
	latWords      = []string{"latitude", "lat"}
	lngWords      = []string{"longitude", "lng", "lon", "long"}
)

// latLngPair finds a latitude and a longitude column of t, both real, with the same prefix (lat/lng,
// pickup_lat/pickup_lng).
func latLngPair(t appdef.Table, c appdef.Column) (lat, lng string, ok bool) {
	if c.Type != "real" {
		return "", "", false
	}
	swap := func(name string, from, to []string) []string {
		var out []string
		parts := strings.Split(name, "_")
		for i, p := range parts {
			for _, f := range from {
				if p == f {
					for _, w := range to {
						q := append([]string{}, parts...)
						q[i] = w
						out = append(out, strings.Join(q, "_"))
					}
				}
			}
		}
		return out
	}
	find := func(names []string) string {
		for _, n := range names {
			for _, o := range t.Columns {
				if o.Name == n && o.Type == "real" {
					return n
				}
			}
		}
		return ""
	}
	if hasWord(c.Name, latWords...) {
		if o := find(swap(c.Name, latWords, lngWords)); o != "" {
			return c.Name, o, true
		}
	}
	if hasWord(c.Name, lngWords...) {
		if o := find(swap(c.Name, lngWords, latWords)); o != "" {
			return o, c.Name, true
		}
	}
	return "", "", false
}

// rangePartner is the other end of a start/end pair of datetime columns (starts_at/ends_at,
// check_in/check_out, date_from/date_to), and whether c is the start.
func rangePartner(t appdef.Table, c appdef.Column) (string, bool) {
	if c.Type != "datetime" {
		return "", false
	}
	pairs := [][2]string{{"start", "end"}, {"starts", "ends"}, {"from", "to"}, {"in", "out"}, {"begin", "finish"}, {"pickup", "dropoff"}}
	parts := strings.Split(c.Name, "_")
	for i, p := range parts {
		for _, pr := range pairs {
			for side, w := range pr {
				if p != w {
					continue
				}
				q := append([]string{}, parts...)
				q[i] = pr[1-side]
				other := strings.Join(q, "_")
				for _, o := range t.Columns {
					if o.Name == other && o.Type == "datetime" {
						return other, side == 0
					}
				}
			}
		}
	}
	return "", false
}

// widgetFor is the field the form shows for c.
func widgetFor(t appdef.Table, c appdef.Column) string {
	if c.Input != "" {
		switch c.Input {
		case "photo":
			return "image"
		case "text":
			if len(c.Options) > 0 {
				return "select"
			}
		}
		return c.Input
	}
	n := strings.ToLower(c.Name)
	switch c.Type {
	case "boolean":
		return "checkbox"
	case "integer":
		switch {
		case c.Ref != "":
			return "refselect"
		case hasWord(n, ratingWords...):
			return "rating"
		case hasWord(n, percentWords...):
			return "percent"
		case hasWord(n, durationWords...):
			return "duration"
		case hasWord(n, moneyWords...):
			return "money"
		case hasWord(n, stepperWords...):
			return "stepper"
		}
		return "number"
	case "real":
		if lat, lng, ok := latLngPair(t, c); ok {
			if c.Name == lat {
				return "location"
			}
			_ = lng
			return "skip" // shown inside the latitude's location field
		}
		switch {
		case hasWord(n, moneyWords...):
			return "money"
		case hasWord(n, percentWords...):
			return "percent"
		}
		return "number"
	case "datetime":
		return "datetime"
	case "json":
		return "textarea"
	case "image":
		if hasWord(n, "signature", "sign", "signed") {
			return "signature"
		}
		return "image"
	case "file":
		return "file"
	}
	// text
	switch {
	case len(c.Options) > 0 && len(c.Options) <= 6:
		return "chips"
	case len(c.Options) > 0:
		return "select"
	case hasWord(n, "email", "mail"):
		return "email"
	case hasWord(n, "url", "website", "site", "link", "web", "homepage"):
		return "url"
	case hasWord(n, "instagram", "ig", "insta"):
		return "instagram"
	case hasWord(n, "barcode", "sku", "ean", "upc", "qr", "asset", "serial", "imei"):
		return "barcode"
	case hasWord(n, "color", "colour"):
		return "color"
	case hasWord(n, "password", "secret", "pin", "passcode"):
		return "secret"
	case phoneColumn(n):
		return "phone"
	case longText(c.Name):
		return "textarea"
	}
	return "text"
}

// numberOr is f's value, else def.
func numberOr(f *float64, def float64) float64 {
	if f == nil {
		return def
	}
	return *f
}

// fmtNum writes a number without trailing zeros.
func fmtNum(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// fillWidget sets the parts of f a widget needs.
func (s *Site) fillWidget(r *http.Request, t appdef.Table, c appdef.Column, f *field, values map[string]string) {
	f.Unit, f.MaxLen = c.Unit, c.MaxLength
	f.Dir = "auto" // Arabic typed into any text box reads right to left
	if arabicColumn(c) {
		f.Dir = "rtl"
	}
	if c.Min != nil {
		f.Min = fmtNum(*c.Min)
	}
	if c.Max != nil {
		f.Max = fmtNum(*c.Max)
	}
	f.Mask = "int"
	if c.Type == "real" {
		f.Mask = "dec"
	}
	switch f.Input {
	case "money":
		if f.Unit == "" {
			f.Unit = "AED"
		}
		f.Mask = "dec"
	case "percent":
		if f.Unit == "" {
			f.Unit = "%"
		}
		if f.Min == "" {
			f.Min = "0"
		}
		if f.Max == "" {
			f.Max = "100"
		}
	case "slider":
		f.Min, f.Max = fmtNum(numberOr(c.Min, 0)), fmtNum(numberOr(c.Max, 100))
		if c.Type == "real" {
			f.Step = "any"
		} else {
			f.Step = "1"
		}
	case "stepper":
		if f.Min == "" {
			f.Min = "0"
		}
	case "rating":
		f.Stars = []int{1, 2, 3, 4, 5}
	case "duration":
		if m, err := strconv.Atoi(strings.ReplaceAll(f.Value, ",", "")); err == nil {
			f.Hours, f.Minutes = strconv.Itoa(m/60), strconv.Itoa(m%60)
		}
		if v := r.PostFormValue(c.Name + "__h"); v != "" || r.PostFormValue(c.Name+"__m") != "" {
			f.Hours, f.Minutes = v, r.PostFormValue(c.Name+"__m")
		}
	case "chips", "tags":
		f.Options = c.Options
		if f.Value != "" && !contains(c.Options, f.Value) && f.Input == "chips" {
			f.Options = append([]string{f.Value}, c.Options...)
		}
		f.Picked = map[string]bool{}
		for _, v := range strings.Split(f.Value, ",") {
			f.Picked[strings.TrimSpace(v)] = true
		}
	case "url":
		f.Value = strings.TrimPrefix(f.Value, "https://")
	case "instagram":
		f.Value = strings.TrimPrefix(f.Value, "@")
	case "location":
		lat, lng, _ := latLngPair(t, c)
		f.Pair = &field{Name: lng, Label: columnLabelByName(t, lng), Value: values[lng]}
		f.Label = columnLabelByName(t, lat)
		f.Mask = "dec"
	case "datetime", "date":
		if f.Input == "date" {
			f.DateOnly, f.Input = true, "datetime"
		}
		f.Date, f.Time = splitDateTime(f.Value)
		if other, start := rangePartner(t, c); other != "" {
			if start {
				f.RangeEnd = "f-" + other
			} else {
				f.RangeStart = "f-" + other
			}
		}
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// columnLabelByName is the label of t's column name.
func columnLabelByName(t appdef.Table, name string) string {
	for _, c := range t.Columns {
		if c.Name == name {
			return columnLabel(c)
		}
	}
	return label(name)
}

var (
	igURL  = regexp.MustCompile(`(?i)^(https?://)?(www\.)?instagram\.com/`)
	hexRGB = regexp.MustCompile(`^#?([0-9a-fA-F]{6}|[0-9a-fA-F]{3})$`)
)

// readWidget turns what a widget posted into the column's value; msg says what is wrong, if anything.
func readWidget(r *http.Request, t appdef.Table, c appdef.Column, raw string) (v, msg string) {
	v = raw
	switch widgetFor(t, c) {
	case "duration":
		if r.PostForm.Has(c.Name+"__h") || r.PostForm.Has(c.Name+"__m") {
			h, m := strings.TrimSpace(r.PostFormValue(c.Name+"__h")), strings.TrimSpace(r.PostFormValue(c.Name+"__m"))
			if h == "" && m == "" {
				return "", ""
			}
			hi, err1 := strconv.Atoi(orZero(h))
			mi, err2 := strconv.Atoi(orZero(m))
			if err1 != nil || err2 != nil || hi < 0 || mi < 0 {
				return h + ":" + m, "Write the hours and minutes as whole numbers."
			}
			v = strconv.Itoa(hi*60 + mi)
		}
	case "tags":
		if r.PostForm.Has(c.Name + "__tags") {
			var picked []string
			for _, x := range r.PostForm[c.Name] {
				if x = strings.TrimSpace(x); x != "" {
					picked = append(picked, x)
				}
			}
			v = strings.Join(picked, ", ")
		}
	case "email":
		v = strings.ToLower(strings.TrimSpace(v))
		if v != "" && (!strings.Contains(v, "@") || strings.ContainsAny(v, " ,;")) {
			msg = "Write an email address like name@example.com."
		}
	case "url":
		v = strings.TrimSpace(v)
		if v != "" && !strings.Contains(v, "://") {
			v = "https://" + v
		}
	case "instagram":
		v = strings.TrimSpace(v)
		v = igURL.ReplaceAllString(v, "")
		v = strings.TrimSuffix(strings.TrimPrefix(v, "@"), "/")
		if i := strings.IndexAny(v, "/?"); i >= 0 {
			v = v[:i]
		}
	case "color":
		v = strings.TrimSpace(v)
		if v != "" {
			if !hexRGB.MatchString(v) {
				return v, "Write the colour like #1B2F5B."
			}
			v = "#" + strings.ToUpper(strings.TrimPrefix(v, "#"))
		}
	}
	if (c.Type == "integer" || c.Type == "real") && v != "" && (c.Min != nil || c.Max != nil) {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			lo, hi := numberOr(c.Min, n), numberOr(c.Max, n)
			if n < lo || n > hi {
				switch {
				case c.Min != nil && c.Max != nil:
					msg = fmt.Sprintf("Use a number from %s to %s.", fmtNum(*c.Min), fmtNum(*c.Max))
				case c.Min != nil:
					msg = fmt.Sprintf("Use %s or more.", fmtNum(*c.Min))
				default:
					msg = fmt.Sprintf("Use %s or less.", fmtNum(*c.Max))
				}
			}
		}
	}
	if c.MaxLength > 0 && utf8.RuneCountInString(v) > c.MaxLength {
		msg = fmt.Sprintf("Keep it to %d characters or fewer.", c.MaxLength)
	}
	return v, msg
}

func orZero(s string) string {
	if s == "" {
		return "0"
	}
	return strings.ReplaceAll(s, ",", "")
}

// arabicColumn is a text column meant for Arabic: name_ar, title_arabic, or a label that says Arabic.
func arabicColumn(c appdef.Column) bool {
	n := strings.ToLower(c.Name)
	return strings.HasSuffix(n, "_ar") || strings.HasSuffix(n, "_arabic") || strings.Contains(strings.ToLower(c.Label), "arabic") || strings.Contains(c.Label, "عربي")
}
