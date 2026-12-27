package platform

import (
	"bytes"
	"strings"

	"github.com/arif-rachim/renoxium/examples"
	"github.com/arif-rachim/renoxium/internal/appdef"
)

// What an owner's copy of an example gets besides the example itself (see
// CreateForBusiness).

// samplePhoto is one demo photo for one seed row's image column.
type samplePhoto struct {
	table string
	row   int
	col   string
	file  string
}

// samplePhotos finds the seed rows of def that the example's demo shows
// with a photo. They are matched on the example's own values, so it runs
// before the business's name replaces the example's.
func samplePhotos(def *appdef.App, example string) []samplePhoto {
	var out []samplePhoto
	for _, set := range examples.DemoImages(example) {
		for i, row := range def.Seed[set.Table] {
			key, _ := row[set.Key].(string)
			for col, file := range set.Rows[key] {
				out = append(out, samplePhoto{table: set.Table, row: i, col: col, file: file})
			}
		}
	}
	return out
}

// givePhotos uploads the sample photos to the new app and puts their
// addresses in its seed rows, in each definition given (they have the same
// rows). The template's gallery promises its photos stay until the owner
// changes them; without them a copy looks bare next to its demo. A photo
// that fails to upload is left out.
func (p *Platform) givePhotos(app string, photos []samplePhoto, defs ...*appdef.App) {
	urls := map[string]string{}
	for _, ph := range photos {
		u, ok := urls[ph.file]
		if !ok {
			b, err := examples.DemoImage(ph.file)
			if err != nil {
				continue
			}
			fi, err := p.AddFile(app, bytes.NewReader(b))
			if err != nil {
				continue
			}
			u = fi.URL
			urls[ph.file] = u
		}
		for _, def := range defs {
			if def == nil {
				continue
			}
			if rows := def.Seed[ph.table]; ph.row < len(rows) {
				rows[ph.row][ph.col] = u
			}
		}
	}
}

// ownStaff gives the staff pages of an owner's copy to the owner: a staff
// row with email "*" (anyone signed in, for trying the example out) gets the
// owner's email, or is left out when the owner has none (a WhatsApp-only
// account); the owner then adds their team by email.
func ownStaff(def *appdef.App, ownerEmail string) {
	if def == nil {
		return
	}
	for _, t := range emailTables(def) {
		rows := def.Seed[t]
		kept := rows[:0:0]
		for _, r := range rows {
			if !isWildcard(r["email"]) {
				kept = append(kept, r)
				continue
			}
			if ownerEmail == "" {
				continue
			}
			r["email"] = ownerEmail
			if _, ok := r["name"]; ok {
				r["name"] = "Owner"
			}
			kept = append(kept, r)
		}
		if len(rows) > 0 {
			def.Seed[t] = kept
		}
	}
}

// renameExample puts business in place of the example business's name in
// every text of def's seed rows: its full name in English and Arabic and
// the short forms its texts use ("Welcome to Reyan"). The example's legal
// name and contacts are cleared elsewhere (Customize.leftovers).
func renameExample(def *appdef.App, example, business string) {
	if def.Brand == nil || len(def.Seed[def.Brand.Table]) == 0 {
		return
	}
	brand := def.Seed[def.Brand.Table][0]
	var old []string
	if s, _ := brand[def.Brand.Name].(string); strings.TrimSpace(s) != "" {
		old = append(old, s)
	}
	if def.Brand.NameAr != "" {
		if s, _ := brand[def.Brand.NameAr].(string); strings.TrimSpace(s) != "" {
			old = append(old, s)
		}
	}
	old = append(old, examples.BrandAliases(example)...)
	if len(old) == 0 {
		return
	}
	pairs := make([]string, 0, 2*len(old))
	for _, o := range old {
		pairs = append(pairs, o, business)
	}
	r := strings.NewReplacer(pairs...) // full names come first, so they win over a short form
	for _, rows := range def.Seed {
		for _, row := range rows {
			for k, v := range row {
				if s, ok := v.(string); ok {
					row[k] = r.Replace(s)
				}
			}
		}
	}
}
