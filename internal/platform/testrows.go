package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Test rows: rows the assistant's test tools wrote on the preview (orders
// from submit_form, visits a page script records, rows a job makes, the
// accounts of create_test_visitor). They stay in the preview's data, across
// changes too, and got in the owner's way: a test order made a shop
// look already ordered for the day, test counts made a stock plan wrong.
// They are recorded so they can be shown as test rows in the admin panel
// and removed with clear_test_rows.

// realSessionAfter tells a person's sign-in from the test tools' own
// sessions, which last minutes (as_visitor 5, screenshots and checks less):
// a session that lasts longer than this was started in a browser.
const realSessionAfter = 30 * time.Minute

// visitorsTable is how test visitor accounts are recorded in test_rows.
const visitorsTable = "rx_users"

func (p *Platform) initTestRows() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS test_rows (app TEXT NOT NULL, tbl TEXT NOT NULL, row_id INTEGER NOT NULL,
		at TEXT NOT NULL, PRIMARY KEY (app, tbl, row_id))`)
	if err == nil {
		_, err = p.db.Exec(`CREATE TABLE IF NOT EXISTS test_changes (app TEXT NOT NULL, tbl TEXT NOT NULL, row_id INTEGER NOT NULL,
			before TEXT NOT NULL, after TEXT, PRIMARY KEY (app, tbl, row_id))`)
	}
	if err == nil {
		// Which test tool wrote the row, so clear_test_rows can say it.
		if _, aerr := p.db.Exec(`ALTER TABLE test_rows ADD COLUMN tool TEXT NOT NULL DEFAULT ''`); aerr != nil && !strings.Contains(aerr.Error(), "duplicate column") {
			err = aerr
		}
	}
	return err
}

// maxIDs is the highest row id of every table of the preview.
func (p *Platform) maxIDs(ctx context.Context, st *stage) map[string]int64 {
	out := map[string]int64{}
	for _, t := range st.def.Tables {
		rows, err := st.db.Query(ctx, "SELECT coalesce(max(id), 0) AS n FROM "+quote(t.Name), nil)
		if err == nil && len(rows) == 1 {
			out[t.Name] = toInt64(rows[0]["n"])
		}
	}
	return out
}

func toInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	case int:
		return int64(x)
	}
	return 0
}

// recordTestRows runs a test on the preview and records the rows it added,
// returned as table#id. Rows someone else adds to the preview at the same
// moment are recorded too; the preview is the owner's alone, so that is rare.
func (p *Platform) recordTestRows(ctx context.Context, app, tool string, test func() error) ([]string, error) {
	st, err := p.loadStage(app, Preview)
	if err != nil || st == nil {
		return nil, test()
	}
	before := p.maxIDs(ctx, st)
	snap := p.snapshotRows(ctx, st)
	err = test()
	var added []string
	for _, t := range st.def.Tables {
		rows, qerr := st.db.Query(ctx, "SELECT id FROM "+quote(t.Name)+" WHERE id > ? ORDER BY id LIMIT 200", []any{before[t.Name]})
		if qerr != nil {
			continue
		}
		for _, r := range rows {
			id := toInt64(r["id"])
			p.db.Exec(`INSERT OR IGNORE INTO test_rows (app, tbl, row_id, at, tool) VALUES (?, ?, ?, ?, ?)`, app, t.Name, id, now(), tool)
			added = append(added, fmt.Sprintf("%s#%d", t.Name, id))
		}
	}
	if snap != nil {
		p.recordTestChanges(app, snap, p.snapshotRows(ctx, st))
	}
	return added, err
}

// markTestVisitor records a visitor create_test_visitor made.
func (p *Platform) markTestVisitor(app string, id int64) {
	p.db.Exec(`INSERT OR IGNORE INTO test_rows (app, tbl, row_id, at, tool) VALUES (?, ?, ?, ?, ?)`, app, visitorsTable, id, now(), "create_test_visitor")
}

// TestRowIDs are the recorded test rows of one preview table.
func (p *Platform) TestRowIDs(app, table string) map[int64]bool {
	out := map[int64]bool{}
	rows, err := p.db.Query(`SELECT row_id FROM test_rows WHERE app = ? AND tbl = ?`, app, table)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out
}

// TestRowsNote is said with the rows a test wrote.
func TestRowsNote(rows []string) string {
	if len(rows) == 0 {
		return ""
	}
	return "this test wrote rows " + strings.Join(rows, ", ") + " to the preview's data; they stay there, across changes too (until the first change after a publish), and can change what the owner sees " +
		"when testing (an order already booked, wrong totals) until you remove them with clear_test_rows"
}

// ClearedTestRows says what ClearTestRows removed.
type ClearedTestRows struct {
	Removed      map[string]int `json:"removed" jsonschema:"rows removed per table (rx_users: test visitor accounts)"`
	KeptVisitors []string       `json:"kept_visitors,omitempty" jsonschema:"test visitor accounts that were not removed because a person is signed in as them in a browser (same phone or email); their rows from your tests were removed, their sign-in stays"`
	Restored     map[string]int `json:"restored,omitempty" jsonschema:"rows your tests changed or deleted, put back as they were, per table (e.g. stock an order took)"`
	NotRestored  []string       `json:"not_restored,omitempty" jsonschema:"rows your tests changed that were not put back, and why (changed again since); change_preview_row can fix them, otherwise the user needs to know"`
	RemovedBy    []string       `json:"removed_by,omitempty" jsonschema:"per table, how many rows were removed and which test tool wrote them; if the owner asked for any of them (e.g. made-up orders to see a chart), tell them they are gone"`
	Note         string         `json:"note"`
	Messages     []string       `json:"problems,omitempty"`
}

// ClearTestRows deletes the rows recorded as test rows from the preview,
// and test visitor accounts with their sessions. Rows of the business's
// data, the owner's own testing and everything on live are not touched.
func (p *Platform) ClearTestRows(ctx context.Context, app string) (ClearedTestRows, error) {
	out := ClearedTestRows{Removed: map[string]int{}}
	if _, err := p.Info(app); err != nil {
		return out, err
	}
	st, err := p.loadStage(app, Preview)
	if err != nil || st == nil {
		return out, err
	}
	rows, err := p.db.Query(`SELECT tbl, row_id, tool FROM test_rows WHERE app = ? ORDER BY tbl, row_id DESC`, app)
	if err != nil {
		return out, err
	}
	byTable := map[string][]int64{}
	toolOf := map[string]string{}
	for rows.Next() {
		var t, tool string
		var id int64
		if rows.Scan(&t, &id, &tool) == nil {
			byTable[t] = append(byTable[t], id)
			toolOf[fmt.Sprintf("%s#%d", t, id)] = tool
		}
	}
	by := map[string]map[string]int{} // table -> tool -> rows
	rows.Close()
	tables := make([]string, 0, len(byTable))
	for t := range byTable {
		tables = append(tables, t)
	}
	sort.Strings(tables)
	known := map[string]bool{visitorsTable: true}
	for _, t := range st.def.Tables {
		known[t.Name] = true
	}
	for _, t := range tables {
		if !known[t] {
			continue
		}
		for _, id := range byTable[t] {
			var n int64
			if t == visitorsTable {
				// A person signed in as this visitor in a browser (the owner
				// testing as Khalid, with a real code): keep the account and
				// their sign-in; only the rows tests wrote go.
				var who string
				var live int
				st.admin.QueryRowContext(ctx, `SELECT coalesce(phone, email, '') FROM rx_users WHERE id = ?`, id).Scan(&who)
				st.admin.QueryRowContext(ctx, `SELECT count(*) FROM rx_sessions WHERE user_id = ? AND expires_at > ?`, id, time.Now().Add(realSessionAfter).Unix()).Scan(&live)
				if live > 0 {
					st.admin.ExecContext(ctx, `DELETE FROM rx_test_visitors WHERE user_id = ?`, id)
					out.KeptVisitors = append(out.KeptVisitors, who)
					continue
				}
				st.admin.ExecContext(ctx, `DELETE FROM rx_sessions WHERE user_id = ?`, id)
				st.admin.ExecContext(ctx, `DELETE FROM rx_test_visitors WHERE user_id = ?`, id)
				res, err := st.admin.ExecContext(ctx, `DELETE FROM rx_users WHERE id = ?`, id)
				if err == nil {
					n, _ = res.RowsAffected()
				}
			} else {
				var derr error
				n, _, derr = st.db.Exec(ctx, "DELETE FROM "+quote(t)+" WHERE id = ?", []any{id})
				if derr != nil {
					out.Messages = append(out.Messages, fmt.Sprintf("%s#%d: %v", t, id, friendly(derr)))
					continue
				}
			}
			if n > 0 {
				out.Removed[t]++
				tool := toolOf[fmt.Sprintf("%s#%d", t, id)]
				if tool == "" {
					tool = "a test tool"
				}
				if by[t] == nil {
					by[t] = map[string]int{}
				}
				by[t][tool]++
			}
		}
	}
	p.db.Exec(`DELETE FROM test_rows WHERE app = ?`, app)
	out.Restored, out.NotRestored = p.restoreTestChanges(ctx, st)
	if len(out.Restored) == 0 {
		out.Restored = nil
	}
	p.event(st, "admin", "info", "", "test rows removed from the preview")
	for _, t := range tables {
		var parts []string
		for _, tool := range sortedCount(by[t]) {
			parts = append(parts, fmt.Sprintf("%d by %s", by[t][tool], tool))
		}
		if len(parts) > 0 {
			out.RemovedBy = append(out.RemovedBy, t+": "+strings.Join(parts, ", "))
		}
	}
	out.Note = "The preview's test rows are gone and the rows your tests changed are back as they were (see not_restored); the business's data and the owner's own rows are as they were. " +
		"Test rows are the rows submit_form, view_page, upload_as_visitor, try_page, try_scheduled_jobs and create_test_visitor wrote (removed_by), across changes too; rows added with change_preview_row are not removed. " +
		"If the owner asked for any removed rows (made-up history to see a chart), tell them they are gone and offer to add them again; when the owner wants rows a test wrote, do not call clear_test_rows."
	return out, nil
}

// forgetTestRows is called when the preview's data is built anew (a
// template demo): its rows are gone, and only test visitor accounts are
// carried over.
func (p *Platform) forgetTestRows(app string) {
	p.db.Exec(`DELETE FROM test_rows WHERE app = ? AND tbl != ?`, app, visitorsTable)
	p.db.Exec(`DELETE FROM test_changes WHERE app = ?`, app)
}

// maxSnapshotRows is the most preview rows read before a test call to
// tell which rows it changed; a bigger preview is not looked at.
const maxSnapshotRows = 20000

// rowSnapshot is every row of the preview's tables, as JSON by id.
type rowSnapshot map[string]map[int64]string

func (p *Platform) snapshotRows(ctx context.Context, st *stage) rowSnapshot {
	out := rowSnapshot{}
	total := 0
	for _, t := range st.def.Tables {
		rows, err := st.db.Query(ctx, "SELECT * FROM "+quote(t.Name)+" ORDER BY id LIMIT ?", []any{maxSnapshotRows - total + 1})
		if err != nil {
			continue
		}
		total += len(rows)
		if total > maxSnapshotRows {
			return nil
		}
		m := map[int64]string{}
		for _, r := range rows {
			raw, _ := json.Marshal(r)
			m[toInt64(r["id"])] = string(raw)
		}
		out[t.Name] = m
	}
	return out
}

// recordTestChanges records the rows a test call changed or deleted
// (before and after), so clear_test_rows can put them back: a test order
// took 2 cartons off warehouse_stock, and clearing the order left 418.
func (p *Platform) recordTestChanges(app string, before, after rowSnapshot) {
	for table, rows := range before {
		for id, was := range rows {
			now, still := after[table][id]
			if still && now == was {
				continue
			}
			var known int
			p.db.QueryRow(`SELECT count(*) FROM test_rows WHERE app = ? AND tbl = ? AND row_id = ?`, app, table, id).Scan(&known)
			if known > 0 {
				continue // a test row: clearing deletes it anyway
			}
			p.db.Exec(`INSERT INTO test_changes (app, tbl, row_id, before, after) VALUES (?, ?, ?, ?, ?)
				ON CONFLICT (app, tbl, row_id) DO UPDATE SET after = excluded.after`, app, table, id, was, nullIfEmpty(now))
		}
	}
}

// restoreTestChanges puts rows tests changed back as they were, when
// nothing else changed them since; it returns how many per table and the
// rows it could not restore.
func (p *Platform) restoreTestChanges(ctx context.Context, st *stage) (map[string]int, []string) {
	restored := map[string]int{}
	var skipped []string
	rows, err := p.db.Query(`SELECT tbl, row_id, before, coalesce(after, '') FROM test_changes WHERE app = ? ORDER BY tbl, row_id`, st.app)
	if err != nil {
		return restored, nil
	}
	type change struct {
		table, before, after string
		id                   int64
	}
	var list []change
	for rows.Next() {
		var c change
		if rows.Scan(&c.table, &c.id, &c.before, &c.after) == nil {
			list = append(list, c)
		}
	}
	rows.Close()
	for _, c := range list {
		cur, err := st.db.Query(ctx, "SELECT * FROM "+quote(c.table)+" WHERE id = ?", []any{c.id})
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("%s#%d (the table is gone)", c.table, c.id))
			continue
		}
		now := ""
		if len(cur) == 1 {
			raw, _ := json.Marshal(cur[0])
			now = string(raw)
		}
		if now != c.after {
			skipped = append(skipped, fmt.Sprintf("%s#%d (changed again since the test)", c.table, c.id))
			continue
		}
		var was map[string]any
		json.Unmarshal([]byte(c.before), &was)
		cols := make([]string, 0, len(was))
		for k := range was {
			cols = append(cols, k)
		}
		sort.Strings(cols)
		var args []any
		var stmt string
		if now == "" { // deleted by the test: put it back
			marks := strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",")
			quoted := make([]string, len(cols))
			for i, k := range cols {
				quoted[i], args = quote(k), append(args, was[k])
			}
			stmt = "INSERT INTO " + quote(c.table) + " (" + strings.Join(quoted, ",") + ") VALUES (" + marks + ")"
		} else {
			var sets []string
			for _, k := range cols {
				if k != "id" {
					sets, args = append(sets, quote(k)+" = ?"), append(args, was[k])
				}
			}
			stmt, args = "UPDATE "+quote(c.table)+" SET "+strings.Join(sets, ", ")+" WHERE id = ?", append(args, c.id)
		}
		if _, _, err := st.db.Exec(ctx, stmt, args); err != nil {
			skipped = append(skipped, fmt.Sprintf("%s#%d (%v)", c.table, c.id, friendly(err)))
			continue
		}
		restored[c.table]++
	}
	p.db.Exec(`DELETE FROM test_changes WHERE app = ?`, st.app)
	return restored, skipped
}
