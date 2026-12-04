package platform_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// carryApp is the catalog with seeded units, reservations that point at
// them (a reservation holds its unit) and history rows with no seed.
func carryApp(t *testing.T) *appdef.App {
	def := catalog(t)
	def.Tables = append(def.Tables,
		appdef.Table{Name: "units", Columns: []appdef.Column{{Name: "name", Type: "text"}, {Name: "status", Type: "text"}, {Name: "price", Type: "integer"}}},
		appdef.Table{Name: "reservations", Columns: []appdef.Column{{Name: "unit_id", Type: "integer"}, {Name: "guest", Type: "text"}, {Name: "note", Type: "text"}}},
		appdef.Table{Name: "history", Columns: []appdef.Column{{Name: "label", Type: "text"}}})
	def.Seed["units"] = []map[string]any{
		{"name": "A", "status": "available", "price": 100},
		{"name": "B", "status": "available", "price": 200},
		{"name": "C", "status": "available", "price": 300},
	}
	def.Scripts["reserve"] = `function handle(req) {
	  db.exec("INSERT INTO reservations (unit_id, guest) VALUES (?, ?)", Number(req.form.unit), req.form.guest);
	  db.exec("UPDATE units SET status = 'held' WHERE id = ?", Number(req.form.unit)); return {text: "ok"} }`
	def.Scripts["state"] = `function handle(req) {
	  return {text: db.query("SELECT name, status, price FROM units ORDER BY id").map(r => r.name + ":" + r.status + ":" + r.price).join(",") +
	    " res=" + db.query("SELECT unit_id || '/' || guest AS r FROM reservations ORDER BY id").map(r => r.r).join(",") +
	    " hist=" + db.query("SELECT count(*) AS n FROM history")[0].n} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "POST", Path: "/reserve", Script: "reserve"}, appdef.Route{Method: "GET", Path: "/state", Script: "state"})
	return def
}

func previewTable(res platform.ApplyResult, name string) platform.PreviewTable {
	for _, pt := range res.PreviewTables {
		if pt.Table == name {
			return pt
		}
	}
	return platform.PreviewTable{Table: "(missing " + name + ")"}
}

// A change rebuilt the preview from the starting rows: a job made for
// testing vanished after every change, seeded units went back to
// "available" while the reservations holding them were kept, and made-up
// history the owner asked for disappeared. A change now keeps every row of
// the preview, with its id, so parents and children stay consistent, and
// says per table what it kept; clear_test_rows still works afterwards.
func TestChangeKeepsPreviewRows(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-carry")
	def := carryApp(t)
	if res, err := p.ApplyChange(ctx, "t-carry", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	state := func() string {
		r, _ := p.TestRequest(ctx, "t-carry", platform.TestRequestInput{Path: "/state"})
		return r.Body
	}
	// A test tool reserves unit A; a person on the preview reserves unit B;
	// made-up history is added with change_preview_row.
	if r, _ := p.TestRequest(ctx, "t-carry", platform.TestRequestInput{Method: "POST", Path: "/reserve", Form: map[string]string{"unit": "1", "guest": "test"}}); r.Status != 200 {
		t.Fatalf("test reservation: %d %s", r.Status, r.Body)
	}
	if r := do(t, p, "POST", "t-carry--preview.renoxium.test", "/reserve", url.Values{"unit": {"2"}, "guest": {"person"}}); r.status != 200 {
		t.Fatalf("person's reservation: %d %s", r.status, r.body)
	}
	for range 3 {
		if _, err := p.TestRequest(ctx, "t-carry", platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "insert", Table: "history", Values: map[string]any{"label": "week"}}}); err != nil {
			t.Fatal(err)
		}
	}
	want := "A:held:100,B:held:200,C:available:300 res=1/test,2/person hist=3"
	if got := state(); got != want {
		t.Fatalf("before the change: %s", got)
	}

	def.Scripts["state"] += "\n// v2"
	res, err := p.ApplyChange(ctx, "t-carry", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	if got := state(); got != want {
		t.Fatalf("after the change: %s", got)
	}
	if u, r, h := previewTable(res, "units"), previewTable(res, "reservations"), previewTable(res, "history"); u.Kept != 3 || u.Reset != 0 || u.Dropped != 0 ||
		r.Kept != 2 || r.TestRows != 1 || h.Kept != 3 || h.Dropped != 0 {
		t.Fatalf("preview tables: %+v", res.PreviewTables)
	}
	if !strings.Contains(res.PreviewData, "The preview kept its data across this change") || !strings.Contains(res.PreviewData, "history 3") ||
		!strings.Contains(res.PreviewData, "1 of the kept rows were written by your test tools") || strings.Contains(res.PreviewData, "Gone") {
		t.Fatalf("preview data: %s", res.PreviewData)
	}
	// The test tool's rows are still known: clear_test_rows removes the test
	// reservation and frees the unit it held.
	out, err := p.ClearTestRows(ctx, "t-carry")
	if err != nil || out.Removed["reservations"] != 1 || out.Restored["units"] != 1 {
		t.Fatalf("clear: %v %+v", err, out)
	}
	if got := state(); got != "A:available:100,B:held:200,C:available:300 res=2/person hist=3" {
		t.Fatalf("after clearing: %s", got)
	}
}

// Seed rows the change itself added or changed show on the preview before
// the first publish (a new price), without undoing what people did to the
// other columns of those rows; seed rows it removed go. Once the app is
// live, seed rows only fill new tables, on the preview as on live, and the
// change says so.
func TestChangeAppliesSeedChangesToKeptPreview(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-seed")
	def := carryApp(t)
	if res, err := p.ApplyChange(ctx, "t-seed", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	do(t, p, "POST", "t-seed--preview.renoxium.test", "/reserve", url.Values{"unit": {"2"}, "guest": {"person"}})
	def.Seed["units"] = []map[string]any{
		{"name": "A", "status": "available", "price": 100},
		{"name": "B", "status": "available", "price": 250}, // new price
		{"name": "D", "status": "available", "price": 400}, // C replaced by D
		{"name": "E", "status": "available", "price": 500}, // added
	}
	res, err := p.ApplyChange(ctx, "t-seed", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	r, _ := p.TestRequest(ctx, "t-seed", platform.TestRequestInput{Path: "/state"})
	if r.Body != "A:available:100,B:held:250,D:available:400,E:available:500 res=2/person hist=0" {
		t.Fatalf("after the seed change: %s", r.Body)
	}
	if u := previewTable(res, "units"); u.Kept != 1 || u.Reset != 3 {
		t.Fatalf("units: %+v", u)
	}
	if !strings.Contains(res.PreviewData, "Took the new seed values of this change: units 3") {
		t.Fatalf("preview data: %s", res.PreviewData)
	}
	// Removing a seed row removes it from the preview and says so.
	def.Seed["units"] = def.Seed["units"][:3]
	res, _ = p.ApplyChange(ctx, "t-seed", def)
	if u := previewTable(res, "units"); u.Dropped != 1 || !strings.Contains(res.PreviewData, "units: 1 rows; tell the user") {
		t.Fatalf("removed seed row: %+v %s", u, res.PreviewData)
	}

	// The first change after a publish starts from a copy of live data;
	// after that, the seed of an existing table no longer changes rows.
	if _, err := p.Publish("t-seed", 0); err != nil {
		t.Fatal(err)
	}
	res, _ = p.ApplyChange(ctx, "t-seed", def)
	if !strings.Contains(res.PreviewData, "first change since a publish") || previewTable(res, "units").Reset != 3 {
		t.Fatalf("first change after a publish: %s %+v", res.PreviewData, res.PreviewTables)
	}
	do(t, p, "POST", "t-seed--preview.renoxium.test", "/reserve", url.Values{"unit": {"2"}, "guest": {"person"}})
	def.Seed["units"][0]["price"] = 999
	res, _ = p.ApplyChange(ctx, "t-seed", def)
	r, _ = p.TestRequest(ctx, "t-seed", platform.TestRequestInput{Path: "/state"})
	if !strings.HasPrefix(r.Body, "A:available:100,B:held:250") || !strings.Contains(previewTable(res, "units").Note, "the app is live") {
		t.Fatalf("live app's seed change: %s %+v", r.Body, previewTable(res, "units"))
	}
}

// Only what the schema makes impossible goes: a removed table's rows and a
// removed column's values, each named per table with "tell the user".
func TestChangeReportsDroppedTablesAndColumns(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-drop")
	def := carryApp(t)
	if res, err := p.ApplyChange(ctx, "t-drop", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	p.TestRequest(ctx, "t-drop", platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "insert", Table: "history", Values: map[string]any{"label": "week"}}})
	do(t, p, "POST", "t-drop--preview.renoxium.test", "/reserve", url.Values{"unit": {"1"}, "guest": {"person"}})
	def.Tables = def.Tables[:len(def.Tables)-1] // history
	for i := range def.Tables {
		if def.Tables[i].Name == "reservations" {
			def.Tables[i].Columns = def.Tables[i].Columns[:2] // note
		}
	}
	def.Scripts["state"] = `function handle(req) { return {text: db.query("SELECT count(*) AS n FROM reservations")[0].n + ""} }`
	res, err := p.ApplyChange(ctx, "t-drop", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	h, rv := previewTable(res, "history"), previewTable(res, "reservations")
	if h.Dropped != 1 || rv.Kept != 1 || strings.Join(rv.DroppedColumns, ",") != "note" {
		t.Fatalf("preview tables: %+v", res.PreviewTables)
	}
	if !strings.Contains(res.PreviewData, "history: 1 rows") || !strings.Contains(res.PreviewData, "column reservations.note") || !strings.Contains(res.PreviewData, "tell the user") {
		t.Fatalf("preview data: %s", res.PreviewData)
	}
	if r, _ := p.TestRequest(ctx, "t-drop", platform.TestRequestInput{Path: "/state"}); r.Body != "1" {
		t.Fatalf("reservations: %q", r.Body)
	}
}

// Rows the owner added in the admin panel's preview data now survive a
// change; once the assistant copies them into the seed rows (as
// unsaved_preview_changes asks), they are no longer unsaved, and the seed
// row is not added a second time.
func TestPreviewEditSavedInSeedIsResolved(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-edit")
	def := carryApp(t)
	if res, err := p.ApplyChange(ctx, "t-edit", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	if _, err := p.TestRequest(ctx, "t-edit", platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "insert", Table: "units",
		Values: map[string]any{"name": "Z", "status": "available", "price": 700}}}); err != nil {
		t.Fatal(err)
	}
	def.Scripts["state"] += "\n// v2"
	res, _ := p.ApplyChange(ctx, "t-edit", def)
	if n := len(p.UnsavedPreviewChanges("t-edit")); n != 1 || !strings.Contains(res.PreviewData, "1 rows changed only in the preview's test data") {
		t.Fatalf("unsaved after an unrelated change: %d %s", n, res.PreviewData)
	}
	def.Seed["units"] = append(def.Seed["units"], map[string]any{"name": "Z", "status": "available", "price": 700})
	if res, err := p.ApplyChange(ctx, "t-edit", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	if n := len(p.UnsavedPreviewChanges("t-edit")); n != 0 {
		t.Fatalf("unsaved after saving in the seed: %d", n)
	}
	r, _ := p.TestRequest(ctx, "t-edit", platform.TestRequestInput{Path: "/state"})
	if !strings.HasPrefix(r.Body, "A:available:100,B:available:200,C:available:300,Z:available:700 ") {
		t.Fatalf("units: %s", r.Body)
	}
}
