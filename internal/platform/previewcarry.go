package platform

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/tenantdb"
)

// Carrying the preview forward: a change keeps the preview's database and
// migrates it, so every row stays with its id (rows people added on the
// preview's pages, rows the test tools wrote, rows changed with
// change_preview_row or the admin panel), and so do visitors, sessions and
// uploads. Rebuilding it from the starting rows on every change lost a job
// made for testing (re-made in a loop), reset parent rows to their seed
// values while child rows pointing at them were kept (a reserved unit
// "available" again), and silently dropped made-up history the owner had
// asked for. Only what the schema makes impossible goes: tables and columns
// the definition no longer has. Before the first publish, seed rows the
// change itself added, changed or removed take effect on the preview, as
// they will on the live site; once the app is live, seed rows only fill new
// tables, on the preview as on live. Template demos still reset, and the
// first change after a publish starts from a copy of live data (below).

// PreviewTable says what a change did to one table of the preview's data.
type PreviewTable struct {
	Table          string   `json:"table"`
	Kept           int      `json:"kept" jsonschema:"rows kept as they were, with the same ids (rows added on the preview's pages, by your test tools, with change_preview_row or the admin panel)"`
	Reset          int      `json:"reset,omitempty" jsonschema:"rows that took the starting (seed) values this change gave them: seed rows it added or changed, or the starting rows of a new table"`
	Dropped        int      `json:"dropped,omitempty" jsonschema:"rows gone: the table is no longer in the definition, or the change removed them from the seed rows; tell the owner"`
	DroppedColumns []string `json:"dropped_columns,omitempty" jsonschema:"columns no longer in the definition, whose values are gone from the preview; tell the owner"`
	TestRows       int      `json:"test_rows,omitempty" jsonschema:"how many of the kept rows your test tools wrote (clear_test_rows removes them)"`
	Note           string   `json:"note,omitempty"`
}

// previewDefinition is the definition the preview's data was last built for.
func (p *Platform) previewDefinition(name string) *appdef.App {
	info, err := p.Info(name)
	if err != nil || info.PreviewVersion == 0 {
		return nil
	}
	def, _, err := p.Definition(name, info.PreviewVersion)
	if err != nil {
		return nil
	}
	return def
}

// carryPreview migrates the preview's database to def, keeping its rows.
// The caller holds the app's change lock.
func (p *Platform) carryPreview(name string, prev, def *appdef.App) (migrations []string, carry PreviewCarry, problem string, err error) {
	p.dropStage(name, Preview)
	carry.Carried = true
	info, _ := p.Info(name)
	carry.Live = info.LiveVersion > 0
	path := p.dbPath(name, Preview)

	plan := tenantdb.CarryPlan{Tables: def.Tables, Seed: def.Seed, DropColumns: map[string][]string{}}
	now := map[string]map[string]bool{}
	for _, t := range def.Tables {
		cols := map[string]bool{}
		for _, c := range t.Columns {
			cols[c.Name] = true
		}
		now[t.Name] = cols
	}
	for _, t := range prev.Tables {
		cols, ok := now[t.Name]
		if !ok {
			plan.DropTables = append(plan.DropTables, t.Name)
			continue
		}
		for _, c := range t.Columns {
			if !cols[c.Name] {
				plan.DropColumns[t.Name] = append(plan.DropColumns[t.Name], c.Name)
			}
		}
	}
	var seedChanged []string
	if !carry.Live {
		plan.SeedRows = seedPlan(prev, def, p.previewInserts(name))
	} else {
		for _, t := range def.Tables {
			if hasTable(prev, t.Name) && fmt.Sprint(prev.Seed[t.Name]) != fmt.Sprint(def.Seed[t.Name]) {
				seedChanged = append(seedChanged, t.Name)
			}
		}
	}
	res, err := tenantdb.Carry(path, plan)
	if err != nil {
		return nil, carry, "database migration failed on preview: " + err.Error(), nil
	}
	p.setPreviewBase(name) // a preview from before the base was recorded follows live as it is now
	p.dropCheckVisitors(path)

	// The platform's records of preview rows follow the rows.
	for t := range res.DroppedTables {
		p.forgetPreviewRows(name, t, nil)
	}
	for t, ids := range res.Deleted {
		p.forgetPreviewRows(name, t, ids)
	}
	if !carry.Live {
		p.resolvePreviewEdits(name, def)
	}
	carry.UnsavedEdits = len(p.UnsavedPreviewChanges(name))
	p.db.QueryRow(`SELECT count(*) FROM test_rows WHERE app = ? AND tbl != ?`, name, visitorsTable).Scan(&carry.TestRowsKept)

	tests := map[string]int{}
	if rows, qerr := p.db.Query(`SELECT tbl, count(*) FROM test_rows WHERE app = ? GROUP BY tbl`, name); qerr == nil {
		for rows.Next() {
			var t string
			var n int
			if rows.Scan(&t, &n) == nil {
				tests[t] = n
			}
		}
		rows.Close()
	}
	for _, t := range plan.DropTables {
		n, ok := res.DroppedTables[t]
		if !ok {
			if probs := res.Problems[t]; len(probs) > 0 {
				carry.Tables = append(carry.Tables, PreviewTable{Table: t, Note: strings.Join(probs, "; ")})
			}
			continue
		}
		carry.Tables = append(carry.Tables, PreviewTable{Table: t, Dropped: n, Note: "the table is no longer in the definition: its rows are gone from the preview"})
	}
	for _, t := range def.Tables {
		pt := PreviewTable{Table: t.Name, TestRows: tests[t.Name]}
		if res.Created[t.Name] {
			pt.Reset = res.After[t.Name]
			pt.Note = "new table"
			if pt.Reset > 0 {
				pt.Note = "new table, filled with its starting rows"
			}
			carry.Tables = append(carry.Tables, pt)
			continue
		}
		pt.Reset = len(res.Updated[t.Name]) + len(res.Inserted[t.Name])
		pt.Dropped = len(res.Deleted[t.Name])
		pt.Kept = res.After[t.Name] - pt.Reset
		pt.DroppedColumns = res.DroppedColumns[t.Name]
		var notes []string
		if pt.Dropped > 0 {
			notes = append(notes, fmt.Sprintf("%d seed rows the change removed are gone", pt.Dropped))
		}
		if slices.Contains(seedChanged, t.Name) {
			notes = append(notes, "its seed rows changed, but the app is live: seed rows only fill new tables, so the preview keeps its rows, as the live site does")
		}
		notes = append(notes, res.Problems[t.Name]...)
		pt.Note = strings.Join(notes, "; ")
		carry.Tables = append(carry.Tables, pt)
	}
	return res.Migrations, carry, "", nil
}

func hasTable(def *appdef.App, name string) bool {
	for _, t := range def.Tables {
		if t.Name == name {
			return true
		}
	}
	return false
}

// seedIDs gives each seed row the id it gets when the table is created:
// its own id, else one more than the highest so far.
func seedIDs(rows []map[string]any) []int64 {
	out := make([]int64, len(rows))
	var top int64
	for i, r := range rows {
		id := toInt64(r["id"])
		if id <= 0 {
			id = top + 1
		}
		if id > top {
			top = id
		}
		out[i] = id
	}
	return out
}

// seedPlan lists the seed rows def added, changed or removed compared with
// prev, by the id each has in the table. merge are the ids, per table, of
// rows added on the preview with change_preview_row or the admin panel: a
// seed row added with the same id is taken to be that row, saved.
func seedPlan(prev, def *appdef.App, merge map[string]map[int64]bool) []tenantdb.SeedRow {
	var out []tenantdb.SeedRow
	for _, t := range def.Tables {
		if !hasTable(prev, t.Name) {
			continue
		}
		was := map[int64]map[string]any{}
		for i, id := range seedIDs(prev.Seed[t.Name]) {
			was[id] = prev.Seed[t.Name][i]
		}
		is := map[int64]bool{}
		for i, id := range seedIDs(def.Seed[t.Name]) {
			row := def.Seed[t.Name][i]
			is[id] = true
			old, ok := was[id]
			if !ok {
				_, explicit := row["id"]
				out = append(out, tenantdb.SeedRow{Table: t.Name, ID: id, Explicit: explicit, Insert: row, Merge: merge[t.Name][id]})
				continue
			}
			set := map[string]any{}
			for k, v := range row {
				if ov, had := old[k]; k != "id" && (!had || fmt.Sprint(ov) != fmt.Sprint(v)) {
					set[k] = v
				}
			}
			if len(set) > 0 {
				out = append(out, tenantdb.SeedRow{Table: t.Name, ID: id, Set: set})
			}
		}
		ids := make([]int64, 0, len(was))
		for id := range was {
			if !is[id] {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			out = append(out, tenantdb.SeedRow{Table: t.Name, ID: id, Delete: true})
		}
	}
	return out
}

// previewInserts are the rows added on the preview with change_preview_row
// or the admin panel, by table.
func (p *Platform) previewInserts(app string) map[string]map[int64]bool {
	out := map[string]map[int64]bool{}
	for _, e := range p.UnsavedPreviewChanges(app) {
		if e.Action == "insert" {
			if out[e.Table] == nil {
				out[e.Table] = map[int64]bool{}
			}
			out[e.Table][e.Row] = true
		}
	}
	return out
}

// resolvePreviewEdits forgets the preview edits def's seed rows now hold:
// the assistant copied the owner's values into the seed, as asked.
func (p *Platform) resolvePreviewEdits(app string, def *appdef.App) {
	for _, e := range p.UnsavedPreviewChanges(app) {
		seed := map[int64]map[string]any{}
		for i, id := range seedIDs(def.Seed[e.Table]) {
			seed[id] = def.Seed[e.Table][i]
		}
		row, inSeed := seed[e.Row]
		saved := false
		switch e.Action {
		case "delete":
			saved = !inSeed
		default:
			saved = inSeed
			for _, f := range e.Fields {
				v, ok := row[f]
				if (!ok && e.Values[f] != nil) || sameValue(v) != sameValue(e.Values[f]) {
					saved = false
					break
				}
			}
		}
		if saved {
			p.db.Exec(`DELETE FROM preview_edits WHERE app = ? AND tbl = ? AND row_id = ?`, app, e.Table, e.Row)
		}
	}
}

// sameValue compares a seed value with a stored one: an empty text and no
// value are the same (the admin panel saves an empty field as no value).
func sameValue(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// forgetPreviewRows forgets the platform's records of preview rows that
// are gone: ids of one table, or the whole table when ids is nil.
func (p *Platform) forgetPreviewRows(app, table string, ids []int64) {
	for _, tbl := range []string{"test_rows", "owner_rows", "owner_changes", "test_changes", "preview_edits"} {
		if ids == nil {
			p.db.Exec(`DELETE FROM `+tbl+` WHERE app = ? AND tbl = ?`, app, table)
			continue
		}
		for _, id := range ids {
			p.db.Exec(`DELETE FROM `+tbl+` WHERE app = ? AND tbl = ? AND row_id = ?`, app, table, id)
		}
	}
}

// dropCheckVisitors removes the visitors the platform's own route checks
// made; people's and test visitors' accounts stay.
func (p *Platform) dropCheckVisitors(path string) {
	db, err := tenantdb.OpenAdmin(path)
	if err != nil {
		return
	}
	defer db.Close()
	const who = `SELECT id FROM rx_users WHERE email LIKE 'check-%@example.com' AND name = 'Check Visitor'`
	db.Exec(`DELETE FROM rx_sessions WHERE user_id IN (` + who + `)`)
	db.Exec(`DELETE FROM rx_users WHERE id IN (` + who + `)`)
}

// freshTables describes a preview built anew, for the change result.
func freshTables(path string, def *appdef.App, fromLive bool) []PreviewTable {
	names := make([]string, len(def.Tables))
	for i, t := range def.Tables {
		names[i] = t.Name
	}
	counts := tenantdb.CountRows(path, names)
	note := "built from the starting rows"
	if fromLive {
		note = "built from a copy of the live data and the starting rows"
	}
	out := make([]PreviewTable, 0, len(names))
	for _, n := range names {
		out = append(out, PreviewTable{Table: n, Reset: counts[n], Note: note})
	}
	return out
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// The preview base: the live version an app's preview data was last built
// from a copy of. After a publish, live data is where the business is, so
// the first change after it builds the preview anew from a copy of it
// (carrying people's rows and sign-ins, as before); the changes after that
// keep the preview's data.

func (p *Platform) initPreviewBase() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS preview_base (app TEXT PRIMARY KEY, live_version INTEGER NOT NULL)`)
	return err
}

// keptPreview returns the definition of the preview data a change keeps,
// or nil when it is built anew; published says it is built anew because
// the app was published since.
func (p *Platform) keptPreview(name string) (prev *appdef.App, published bool) {
	if p.IsDemo(name) || !fileExists(p.dbPath(name, Preview)) {
		return nil, false
	}
	info, err := p.Info(name)
	if err != nil {
		return nil, false
	}
	var base int
	if p.db.QueryRow(`SELECT live_version FROM preview_base WHERE app = ?`, name).Scan(&base) == nil && base != info.LiveVersion {
		return nil, true
	}
	return p.previewDefinition(name), false
}

// setPreviewBase records the live version the preview's data now follows.
func (p *Platform) setPreviewBase(name string) {
	if info, err := p.Info(name); err == nil {
		p.db.Exec(`INSERT OR REPLACE INTO preview_base (app, live_version) VALUES (?, ?)`, name, info.LiveVersion)
	}
}
