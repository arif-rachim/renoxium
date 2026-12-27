package platform

import (
	"fmt"
	"slices"
	"strings"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/tenantdb"
)

// Two things a template sets up for trying it out must never reach a live
// site unchanged:
//
//   - a staff row whose email is "*", which lets every signed-in visitor
//     use the staff pages (a kitchen screen, a front desk) on the demo and
//     the preview;
//   - card payments switched on (the settings row's card_enabled) before
//     the owner can take card payments: every live checkout would fail.
//
// Publishing leaves the first out of the live site and takes it off a live
// site that has it, and switches card payments off until Stripe or Ziina can
// charge, when they switch back on by themselves (resumeCards).

// isWildcard says whether an email value lets everyone in.
func isWildcard(v any) bool {
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) == "*"
}

// wildcardTables names the tables of def with an email column.
func emailTables(def *appdef.App) []string {
	var out []string
	for _, t := range def.Tables {
		for _, c := range t.Columns {
			if c.Name == "email" {
				out = append(out, t.Name)
				break
			}
		}
	}
	return out
}

// seedWithoutWildcards is seed without its rows whose email is "*", and the
// tables they were left out of.
func seedWithoutWildcards(def *appdef.App, seed map[string][]map[string]any) (map[string][]map[string]any, []string) {
	var dropped []string
	out := make(map[string][]map[string]any, len(seed))
	for t, rows := range seed {
		if !slices.Contains(emailTables(def), t) {
			out[t] = rows
			continue
		}
		kept := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			if isWildcard(r["email"]) {
				if !slices.Contains(dropped, t) {
					dropped = append(dropped, t)
				}
				continue
			}
			kept = append(kept, r)
		}
		out[t] = kept
	}
	slices.Sort(dropped)
	return out, dropped
}

// hasCardSwitch says whether def's settings row has a card_enabled column.
func hasCardSwitch(def *appdef.App) bool {
	if def == nil || def.Brand == nil {
		return false
	}
	for _, t := range def.Tables {
		if t.Name == def.Brand.Table {
			for _, c := range t.Columns {
				if c.Name == "card_enabled" {
					return true
				}
			}
		}
	}
	return false
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case int:
		return x != 0
	case int64:
		return x != 0
	case string:
		return x == "1" || strings.EqualFold(x, "true")
	}
	return false
}

// PublishWarnings says, before the owner confirms, what publishing version
// will change about staff access and card payments on the live site.
func (p *Platform) PublishWarnings(app string, version int) []string {
	def, _, err := p.Definition(app, version)
	if err != nil || def == nil {
		return nil
	}
	info, _ := p.Info(app)
	var out []string
	wild := false
	if info.LiveVersion == 0 {
		_, dropped := seedWithoutWildcards(def, def.Seed)
		wild = len(dropped) > 0
	} else if st, err := p.loadStage(app, Live); err == nil && st != nil {
		for _, t := range emailTables(def) {
			var n int
			if st.admin.QueryRow(`SELECT count(*) FROM "`+t+`" WHERE trim(email) = '*'`).Scan(&n) == nil && n > 0 {
				wild = true
			}
		}
	}
	if wild {
		out = append(out, `Staff: the row "anyone signed in" (email *) is for trying the app out and does not go live. On the live site only the staff you list by email (staff table) open the staff pages; add your own email there to use them.`)
	}
	if hasCardSwitch(def) && !p.PaymentStatus(app).CanCharge {
		on := false
		if info.LiveVersion == 0 {
			if rows := def.Seed[def.Brand.Table]; len(rows) > 0 {
				on = truthy(rows[0]["card_enabled"])
			}
		} else if st, err := p.loadStage(app, Live); err == nil && st != nil {
			var n int
			on = st.admin.QueryRow(`SELECT count(*) FROM "`+def.Brand.Table+`" WHERE card_enabled`).Scan(&n) == nil && n > 0
		}
		if on {
			out = append(out, "Card payments: you have not connected Stripe or Ziina yet, so card payments are switched off on the live site and customers pay in cash or at your place. They switch on by themselves once you connect at "+p.cfg.SiteURL+"/apps/"+app+"/payments.")
		}
	}
	return out
}

// afterPublish takes "anyone signed in" staff rows off the live site and
// switches card payments off while the app cannot charge. It returns what
// it did, for the owner.
func (p *Platform) afterPublish(app string, def *appdef.App) []string {
	st, err := p.loadStage(app, Live)
	if err != nil || st == nil {
		return nil
	}
	var notes []string
	for _, t := range emailTables(def) {
		if res, err := st.admin.Exec(`DELETE FROM "` + t + `" WHERE trim(email) = '*'`); err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				notes = append(notes, fmt.Sprintf(`removed the "anyone signed in" row (email *) from %s on the live site: only staff listed by email open the staff pages`, t))
			}
		}
	}
	if hasCardSwitch(def) && !p.PaymentStatus(app).CanCharge {
		if res, err := st.admin.Exec(`UPDATE "` + def.Brand.Table + `" SET card_enabled = 0 WHERE card_enabled`); err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				p.db.Exec(`UPDATE apps SET card_paused = 1 WHERE name = ?`, app)
				notes = append(notes, "switched card payments off on the live site until Stripe or Ziina is connected; they switch back on by themselves then")
			}
		}
	}
	for _, n := range notes {
		p.Note(app, "Publish "+n+".")
	}
	return notes
}

// resumeCards switches card payments back on for an app whose publish
// switched them off, once it can charge.
func (p *Platform) resumeCards(app string) {
	var paused int
	if p.db.QueryRow(`SELECT card_paused FROM apps WHERE name = ?`, app).Scan(&paused) != nil || paused == 0 || !p.PaymentStatus(app).CanCharge {
		return
	}
	st, err := p.loadStage(app, Live)
	if err != nil || st == nil || !hasCardSwitch(st.def) {
		return
	}
	if _, err := st.admin.Exec(`UPDATE "` + st.def.Brand.Table + `" SET card_enabled = 1`); err != nil {
		return
	}
	p.db.Exec(`UPDATE apps SET card_paused = 0 WHERE name = ?`, app)
	p.Note(app, "Card payments switched back on: the app can take card payments now.")
}

// resumeCardsForStripe is resumeCards for the app of a Stripe account.
func (p *Platform) resumeCardsForStripe(account string) {
	var app string
	if p.db.QueryRow(`SELECT app FROM payment_accounts WHERE stripe_account = ?`, account).Scan(&app) == nil {
		p.resumeCards(app)
	}
}

// previewCardsOn switches card payments back on in a preview copied from a
// live site whose card payments a publish switched off: the preview's
// payments are simulated, so the owner can still try them there.
func (p *Platform) previewCardsOn(app, path string, def *appdef.App) {
	var paused int
	if p.db.QueryRow(`SELECT card_paused FROM apps WHERE name = ?`, app).Scan(&paused) != nil || paused == 0 || !hasCardSwitch(def) {
		return
	}
	db, err := tenantdb.OpenAdmin(path)
	if err != nil {
		return
	}
	defer db.Close()
	db.Exec(`UPDATE "` + def.Brand.Table + `" SET card_enabled = 1`)
}
