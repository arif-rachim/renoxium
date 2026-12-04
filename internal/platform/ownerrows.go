package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/arif-rachim/renoxium/internal/tenantdb"
)

// Owner rows: rows a real person added on the preview through the app's
// own pages (the owner signed in as their salesman, checking in and
// counting stock). A change used to rebuild the preview data from the
// definition, which wiped them: Omar did his check-in again four times in
// one lesson, and the assistant once said his count was "preserved". A
// change now keeps the preview's data (previewcarry.go); a preview built
// anew (a template demo) still carries them when their table still fits.

// testToolKey marks a request made by an assistant's test tool.
type testToolKey struct{}

func (p *Platform) initOwnerRows() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS owner_rows (app TEXT NOT NULL, tbl TEXT NOT NULL, row_id INTEGER NOT NULL,
		at TEXT NOT NULL, PRIMARY KEY (app, tbl, row_id))`)
	return err
}

// trackOwnerRows says whether a request's new rows are recorded as the
// owner's: a POST to the preview from a browser, not from a test tool.
func (p *Platform) trackOwnerRows(r *http.Request, st *stage) bool {
	return st.name == Preview && !p.IsDemo(st.app) && r.Method == "POST" && r.Context().Value(testToolKey{}) == nil
}

// recordOwnerRows records the rows added since before.
func (p *Platform) recordOwnerRows(ctx context.Context, st *stage, before map[string]int64) {
	for _, t := range st.def.Tables {
		rows, err := st.db.Query(ctx, "SELECT id FROM "+quote(t.Name)+" WHERE id > ? ORDER BY id LIMIT 200", []any{before[t.Name]})
		if err != nil {
			continue
		}
		for _, r := range rows {
			p.db.Exec(`INSERT OR IGNORE INTO owner_rows (app, tbl, row_id, at) VALUES (?, ?, ?, ?)`, st.app, t.Name, toInt64(r["id"]), now())
		}
	}
}

// PreviewCarry says what a rebuild of the preview data did to the data
// people added while testing.
type PreviewCarry struct {
	Kept         map[string]int
	Lost         []string
	KeptChanges  map[string]int // changes people's preview pages made to existing rows, applied again
	ResetChanges []string       // such changes that could not be applied again: the row is back to its seed value
	UnsavedEdits int            // rows changed with change_preview_row or the admin panel's preview data, which a rebuild drops
	TestRowsGone int
	FromLive     bool

	// A preview whose data was kept and migrated (carryPreview).
	Carried      bool
	SincePublish bool           // built anew from live data: the app was published since the preview's data was built
	Live         bool           // the app is live: seed rows only fill new tables
	TestRowsKept int            // rows your test tools wrote, still there
	Tables       []PreviewTable // per table: kept, reset, dropped
}

// savedOwnerRows reads the owner's rows from the preview before a rebuild.
func (p *Platform) savedOwnerRows(app, path string) []tenantdb.SavedRow {
	rows, err := p.db.Query(`SELECT tbl, row_id FROM owner_rows WHERE app = ? ORDER BY tbl, row_id`, app)
	if err != nil {
		return nil
	}
	ids := map[string][]int64{}
	for rows.Next() {
		var t string
		var id int64
		if rows.Scan(&t, &id) == nil {
			ids[t] = append(ids[t], id)
		}
	}
	rows.Close()
	saved, _ := tenantdb.SaveRows(path, ids)
	return saved
}

// restoreOwnerRows puts them into the rebuilt preview and records their
// new ids.
func (p *Platform) restoreOwnerRows(app, path string, saved []tenantdb.SavedRow, c *PreviewCarry) {
	p.db.Exec(`DELETE FROM owner_rows WHERE app = ?`, app)
	kept, lost, err := tenantdb.RestoreRows(path, saved)
	if err != nil {
		for _, r := range saved {
			c.Lost = append(c.Lost, fmt.Sprintf("%s#%d", r.Table, r.ID))
		}
		return
	}
	c.Lost = append(c.Lost, lost...)
	c.Kept = map[string]int{}
	for t, ids := range kept {
		for _, id := range ids {
			p.db.Exec(`INSERT OR IGNORE INTO owner_rows (app, tbl, row_id, at) VALUES (?, ?, ?, ?)`, app, t, id, now())
			c.Kept[t]++
		}
	}
}

// PreviewKeepRule says which preview rows a change keeps, for the change
// tools' descriptions and results. noor-distribution's assistant refused a
// change, thinking it would wipe the salesman's check-ins, and asked the
// owner to export them first.
const PreviewKeepRule = "A change keeps the preview's data: every row stays with its id (rows people added on the preview's pages, rows your test tools wrote, " +
	"rows changed with change_preview_row or the admin panel's preview data), and so do sign-ins and uploads. " +
	"Before the first publish, seed rows the change adds, changes or removes are applied to the preview, as they will be on the live site; " +
	"once the app is live, seed rows only fill new tables, on the preview as on the live site. " +
	"Only tables and columns the definition no longer has lose their data. The exception: the first change after a publish starts the preview again " +
	"from a copy of the live data, keeping only the rows people added on the preview's pages and their sign-ins. " +
	"The result says per table what was kept, reset or dropped (preview_tables). Nothing needs exporting before a change."

// Sentence says in words what happened to the preview data, for the change
// result: the assistant must not claim rows were kept that were not.
func (c PreviewCarry) Sentence() string {
	if c.Carried {
		return c.carriedSentence()
	}
	var b strings.Builder
	b.WriteString("The preview data was rebuilt from the definition's starting rows")
	if c.FromLive {
		b.WriteString(" and a copy of the live data")
	}
	b.WriteString(".")
	if c.SincePublish {
		b.WriteString(" This is the first change since a publish, so the preview starts again from the live data; the next changes keep the preview's data.")
	}
	total := 0
	var parts []string
	for _, t := range sortedCount(c.Kept) {
		parts = append(parts, fmt.Sprintf("%s %d", t, c.Kept[t]))
		total += c.Kept[t]
	}
	if total > 0 {
		fmt.Fprintf(&b, " Kept %d rows people added while testing on the preview (%s).", total, strings.Join(parts, ", "))
	}
	changed := 0
	for _, n := range c.KeptChanges {
		changed += n
	}
	if changed > 0 {
		fmt.Fprintf(&b, " Kept %d changes people made on the preview to existing rows (%s), such as stock an order took.", changed, strings.Join(countList(c.KeptChanges), ", "))
	}
	if len(c.ResetChanges) > 0 {
		fmt.Fprintf(&b, " Reset to the starting value, so a kept row may no longer match it: %s; tell the user.", strings.Join(c.ResetChanges, "; "))
	}
	if len(c.Lost) > 0 {
		fmt.Fprintf(&b, " Gone: %d rows people added while testing, which no longer fit (%s); tell the user.", len(c.Lost), strings.Join(c.Lost, ", "))
	}
	if c.UnsavedEdits > 0 {
		fmt.Fprintf(&b, " Gone: %d rows changed only in the preview's test data (change_preview_row or the admin panel's preview data), and any rows their on_admin_change made; put such data in seed rows to keep it.", c.UnsavedEdits)
	}
	if c.TestRowsGone > 0 {
		fmt.Fprintf(&b, " The %d test rows of your tests are gone.", c.TestRowsGone)
	}
	if total == 0 && len(c.Lost) == 0 && c.UnsavedEdits == 0 && changed == 0 && len(c.ResetChanges) == 0 {
		b.WriteString(" Nobody had added rows while testing.")
	}
	b.WriteString(" Other changes to the preview's data start again from the live data or the starting rows. ")
	b.WriteString(PreviewKeepRule)
	return b.String()
}

// carriedSentence says what a change did to a preview whose data it kept.
func (c PreviewCarry) carriedSentence() string {
	var b strings.Builder
	b.WriteString("The preview kept its data across this change (same row ids).")
	var kept, reset, fresh, gone, notes []string
	for _, t := range c.Tables {
		if t.Kept > 0 {
			kept = append(kept, fmt.Sprintf("%s %d", t.Table, t.Kept))
		}
		switch {
		case strings.HasPrefix(t.Note, "new table"):
			fresh = append(fresh, fmt.Sprintf("%s (%d starting rows)", t.Table, t.Reset))
		case t.Reset > 0:
			reset = append(reset, fmt.Sprintf("%s %d", t.Table, t.Reset))
		}
		if t.Dropped > 0 {
			gone = append(gone, fmt.Sprintf("%s: %d rows", t.Table, t.Dropped))
		}
		for _, col := range t.DroppedColumns {
			gone = append(gone, fmt.Sprintf("the values of column %s.%s", t.Table, col))
		}
		if t.Note != "" && !strings.HasPrefix(t.Note, "new table") && !strings.HasPrefix(t.Note, "the table is no longer") {
			notes = append(notes, t.Table+": "+t.Note)
		}
	}
	if len(kept) > 0 {
		fmt.Fprintf(&b, " Kept rows: %s.", strings.Join(kept, ", "))
	}
	if len(reset) > 0 {
		fmt.Fprintf(&b, " Took the new seed values of this change: %s.", strings.Join(reset, ", "))
	}
	if len(fresh) > 0 {
		fmt.Fprintf(&b, " New tables: %s.", strings.Join(fresh, ", "))
	}
	if len(gone) > 0 {
		fmt.Fprintf(&b, " Gone, because the definition no longer has them (a removed table or column, or seed rows the change removed): %s; tell the user.", strings.Join(gone, "; "))
	}
	if len(notes) > 0 {
		fmt.Fprintf(&b, " Notes: %s.", strings.Join(notes, "; "))
	}
	if c.TestRowsKept > 0 {
		fmt.Fprintf(&b, " %d of the kept rows were written by your test tools; clear_test_rows removes them.", c.TestRowsKept)
	}
	if c.UnsavedEdits > 0 {
		fmt.Fprintf(&b, " %d rows changed only in the preview's test data (change_preview_row or the admin panel's preview data) are still there; publish does not take them (unsaved_preview_changes).", c.UnsavedEdits)
	}
	b.WriteString(" ")
	b.WriteString(PreviewKeepRule)
	return b.String()
}

func sortedCount(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Owner changes: updates a person's preview POSTs made to rows that were
// already there, usually seed rows (an order taking 10 cartons off
// warehouse_stock). A rebuild seeds those rows again, so the kept order had
// stock it never took; the changes are applied again when the row still
// has the values they changed from.

func (p *Platform) initOwnerChanges() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS owner_changes (app TEXT NOT NULL, tbl TEXT NOT NULL, row_id INTEGER NOT NULL,
		before TEXT NOT NULL, after TEXT NOT NULL, PRIMARY KEY (app, tbl, row_id))`)
	return err
}

// recordOwnerChanges records the rows a person's request changed (not the
// rows it added, which are carried whole, nor rows it deleted).
func (p *Platform) recordOwnerChanges(st *stage, before, after rowSnapshot) {
	for table, rows := range before {
		for id, was := range rows {
			now, still := after[table][id]
			if !still || now == was {
				continue
			}
			var added int
			p.db.QueryRow(`SELECT count(*) FROM owner_rows WHERE app = ? AND tbl = ? AND row_id = ?`, st.app, table, id).Scan(&added)
			if added > 0 {
				continue // a row they added: it is carried whole
			}
			p.db.Exec(`INSERT INTO owner_changes (app, tbl, row_id, before, after) VALUES (?, ?, ?, ?, ?)
				ON CONFLICT (app, tbl, row_id) DO UPDATE SET after = excluded.after`, st.app, table, id, was, now)
		}
	}
}

// reapplyOwnerChanges applies recorded changes to the rebuilt preview: each
// changed column is set again when the row has the value it changed from.
func (p *Platform) reapplyOwnerChanges(ctx context.Context, app string, c *PreviewCarry) {
	st, err := p.loadStage(app, Preview)
	if err != nil || st == nil {
		return
	}
	rows, err := p.db.Query(`SELECT tbl, row_id, before, after FROM owner_changes WHERE app = ? ORDER BY tbl, row_id`, app)
	if err != nil {
		return
	}
	type change struct {
		table, before, after string
		id                   int64
	}
	var list []change
	for rows.Next() {
		var ch change
		if rows.Scan(&ch.table, &ch.id, &ch.before, &ch.after) == nil {
			list = append(list, ch)
		}
	}
	rows.Close()
	for _, ch := range list {
		var was, now map[string]any
		json.Unmarshal([]byte(ch.before), &was)
		json.Unmarshal([]byte(ch.after), &now)
		cur, qerr := st.db.Query(ctx, "SELECT * FROM "+quote(ch.table)+" WHERE id = ?", []any{ch.id})
		var cols []string
		for k, v := range now {
			if k != "id" && k != "created_at" && fmt.Sprint(v) != fmt.Sprint(was[k]) {
				cols = append(cols, k)
			}
		}
		sort.Strings(cols)
		describe := func() string {
			var parts []string
			for _, k := range cols {
				parts = append(parts, fmt.Sprintf("%s: the owner had changed it from %v to %v", k, was[k], now[k]))
			}
			return fmt.Sprintf("%s#%d (%s)", ch.table, ch.id, strings.Join(parts, ", "))
		}
		forget := func() {
			p.db.Exec(`DELETE FROM owner_changes WHERE app = ? AND tbl = ? AND row_id = ?`, app, ch.table, ch.id)
		}
		if qerr != nil || len(cur) != 1 || len(cols) == 0 {
			c.ResetChanges = append(c.ResetChanges, describe())
			forget()
			continue
		}
		fits := true
		var sets []string
		var args []any
		for _, k := range cols {
			v, ok := cur[0][k]
			if !ok || fmt.Sprint(v) != fmt.Sprint(was[k]) {
				fits = false
				break
			}
			sets, args = append(sets, quote(k)+" = ?"), append(args, now[k])
		}
		if !fits {
			c.ResetChanges = append(c.ResetChanges, describe())
			forget()
			continue
		}
		if _, _, err := st.db.Exec(ctx, "UPDATE "+quote(ch.table)+" SET "+strings.Join(sets, ", ")+" WHERE id = ?", append(args, ch.id)); err != nil {
			c.ResetChanges = append(c.ResetChanges, describe())
			forget()
			continue
		}
		if c.KeptChanges == nil {
			c.KeptChanges = map[string]int{}
		}
		c.KeptChanges[ch.table]++
	}
}

func countList(m map[string]int) []string {
	var out []string
	for _, k := range sortedCount(m) {
		out = append(out, fmt.Sprintf("%s %d", k, m[k]))
	}
	return out
}
