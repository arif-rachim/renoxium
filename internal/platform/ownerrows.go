package platform

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/arif-rachim/renoxium/internal/tenantdb"
)

// Owner rows: rows a real person added on the preview through the app's
// own pages (the owner signed in as their salesman, checking in and
// counting stock). Every change rebuilds the preview data from the
// definition, which wiped them: Omar did his check-in again four times in
// one lesson, and the assistant once said his count was "preserved". They
// are carried into the rebuilt preview when their table still fits, and
// each change says what was kept and what was not.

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
	UnsavedEdits int // rows changed with change_preview_row or the admin panel's preview data, which a rebuild drops
	TestRowsGone int
	FromLive     bool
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

// Sentence says in words what happened to the preview data, for the change
// result: the assistant must not claim rows were kept that were not.
func (c PreviewCarry) Sentence() string {
	var b strings.Builder
	b.WriteString("The preview data was rebuilt from the definition's starting rows")
	if c.FromLive {
		b.WriteString(" and a copy of the live data")
	}
	b.WriteString(".")
	total := 0
	var parts []string
	for _, t := range sortedCount(c.Kept) {
		parts = append(parts, fmt.Sprintf("%s %d", t, c.Kept[t]))
		total += c.Kept[t]
	}
	if total > 0 {
		fmt.Fprintf(&b, " Kept %d rows people added while testing on the preview (%s).", total, strings.Join(parts, ", "))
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
	if total == 0 && len(c.Lost) == 0 && c.UnsavedEdits == 0 {
		b.WriteString(" Nobody had added rows while testing.")
	}
	b.WriteString(" Other changes made on the preview (for example stock that an order took) start again from the starting rows.")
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
