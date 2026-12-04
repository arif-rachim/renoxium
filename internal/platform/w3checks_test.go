package platform_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/examples"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

// allWarnings joins a change's warnings and its route checks' warnings.
func allWarnings(res platform.ApplyResult) string {
	all := append([]string{}, res.Warnings...)
	for _, c := range res.Checks {
		for _, w := range c.Warnings {
			all = append(all, c.Route+": "+w)
		}
	}
	return strings.Join(all, "\n")
}

// Save-time checks of scripts a change adds or edits: SQL columns the
// schema lacks ("no such column" showed visitors "Something went wrong"),
// Intl and toLocale…String with options (the runtime has no Intl), and
// new RegExp("\d+"), whose backslash the string drops.
func TestScriptSaveChecks(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-code")
	def := catalog(t)
	def.Tables = append(def.Tables, appdef.Table{Name: "visits", Columns: []appdef.Column{{Name: "item_id", Type: "integer"}, {Name: "note", Type: "text"}, {Name: "done", Type: "integer"}}})
	def.Scripts["visit"] = `function handle(req) {
  db.exec("INSERT INTO visits (item_id, notes, done) VALUES (?, ?, 0)", Number(req.form.item), req.form.note);
  db.exec("UPDATE visits SET done = 1, closed_at = ? WHERE id = ?", Date.now(), 1);
  const rows = db.query("SELECT id, note, COUNT(*) AS n, upper(note) AS big FROM visits WHERE item_ref = ? AND n > 0 AND big = ?", 1, "X");
  const joined = db.query("SELECT v.id, v.whatever FROM visits v JOIN products p ON p.id = v.item_id");
  const all = db.query(` + "`SELECT * FROM visits WHERE done = ${1} ORDER BY created_at`" + `);
  const label = new Date().toLocaleDateString("en-GB", {day: "numeric", month: "short"});
  const money = new Intl.NumberFormat("en").format(3);
  const digits = new RegExp("^\d+$");
  const ok = new RegExp("^\\d+$");
  return {redirect: "/"};
}`
	def.Routes = append(def.Routes, appdef.Route{Method: "POST", Path: "/visit", Script: "visit"})
	res, err := p.ApplyChange(ctx, "t-code", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	got := strings.Join(res.Warnings, "\n")
	for _, want := range []string{
		`script visit: its SQL uses the column visits.notes`, `no such column: notes`, `visits has `,
		`the column visits.closed_at`, `the column visits.item_ref`,
		`script visit uses Intl`, `Intl is not defined`, `Dates section`,
		`script visit calls toLocaleDateString with a locale or options`,
		`script visit builds a regular expression from a string, RegExp("^\d+$")`, `/\d+/`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("warnings lack %q:\n%s", want, got)
		}
	}
	for _, not := range []string{"visits.note,", "visits.n,", "visits.big", "whatever", "visits.done", "visits.created_at"} {
		if strings.Contains(got, not) {
			t.Errorf("false positive %q:\n%s", not, got)
		}
	}
	if n := strings.Count(got, "regular expression"); n != 1 {
		t.Errorf("regexp warnings: %d", n)
	}
	// An unchanged script is not looked at again.
	def.Templates["home"] += " "
	if res, _ := p.ApplyChange(ctx, "t-code", def); strings.Contains(strings.Join(res.Warnings, " "), "script visit") {
		t.Fatalf("unchanged script warned again: %q", res.Warnings)
	}
}

// A value encoded as JSON in an address made requests like
// /_rx/live/%22name%22?token=%22...%22; a raw ISO timestamp and a 999-day
// stand-in were shown to people. Route checks and view_page name them.
func TestPageValueChecks(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-shown")
	def := catalog(t)
	def.Templates["board"] = `<head></head><h1>Board</h1><p>Updated {{.updated}}</p><p>Last order: {{.gap}} days ago</p>
<script>const channel = {{.channel}}; const es = new EventSource('/_rx/live/' + channel);</script>`
	def.Templates["links"] = `<head></head><a href="/item/{{.name}}">Item</a>`
	def.Templates["build"] = `<head></head><script>const c = "x"; fetch("/api/items/" + JSON.stringify(c));</script>`
	def.Scripts["board"] = `function handle(req) { return {template: "board", data: {updated: "2026-12-04T23:47:51.511Z", gap: 999, channel: JSON.stringify("orders")}}; }`
	def.Scripts["links"] = `function handle(req) { return {template: "links", data: {name: JSON.stringify("a")}}; }`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/board", Script: "board"}, appdef.Route{Method: "GET", Path: "/links", Script: "links"},
		appdef.Route{Method: "GET", Path: "/build", Template: "build"})
	def.Templates["home"] += `<a href="/board">b</a><a href="/links">l</a><a href="/build">x</a>`
	res, err := p.ApplyChange(ctx, "t-shown", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	got := allWarnings(res)
	for _, want := range []string{
		"GET /board: the page /board shows a raw timestamp (2026-12-04T23:47:51.511Z)", "Dates section",
		`GET /board: the page /board shows "999 days"`,
		`GET /board: an inline script gets a value that already has quotes`, "data attribute",
		`GET /links: the href address "/item/%22a%22" holds a value in quotes`,
		`GET /build: an inline script puts JSON.stringify(...) into an address`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("checks lack %q:\n%s", want, got)
		}
	}
	r, err := p.TestRequest(ctx, "t-shown", platform.TestRequestInput{Path: "/board"})
	if pc := strings.Join(r.PageChecks, "\n"); err != nil || !strings.Contains(pc, "raw timestamp") || !strings.Contains(pc, "999 days") {
		t.Fatalf("view_page page_checks: %v %q", err, r.PageChecks)
	}
}

// The bundled examples raise none of these warnings.
func TestExamplesRaiseNoW3Warnings(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	markers := []string{"no such column", "Intl", "toLocale", "regular expression from a string", "in quotes", "already has quotes",
		"JSON.stringify(...) into an address", "raw timestamp", "stand-in number", "inside {{range", "behaviour changed"}
	for i, e := range examples.All() {
		_, res, err := p.CreateFromExample(ctx, "usr_test", fmt.Sprintf("ex-%d-w3", i), e.Name)
		if err != nil || !res.OK {
			t.Fatalf("%s: %v %v", e.Name, err, res.Problems)
		}
		got := allWarnings(res)
		for _, m := range markers {
			if strings.Contains(got, m) {
				t.Errorf("%s raises %q:\n%s", e.Name, m, got)
			}
		}
	}
}

// A save that showed nothing was missed: the page /my-route had several
// forms posting to /my-route itself, told apart by a hidden intent field;
// the script added a row and went back to /my-route, which looked the same.
func TestSaveThatShowsNothingSamePathIntentForms(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-intent")
	def := catalog(t)
	def.Tables = append(def.Tables, appdef.Table{Name: "leads", Columns: []appdef.Column{{Name: "name", Type: "text"}, {Name: "note", Type: "text"}}})
	def.Templates["route"] = `<h1>My page</h1>{{if .query.saved}}<p>Saved</p>{{end}}
<form method="post" action="/my-route"><input type="hidden" name="intent" value="rename"><input name="title"><button>Rename</button></form>
<form method="post"><input type="hidden" name="intent" value="add_item"><input type="hidden" name="csrf" value="abc"><input name="name"><textarea name="note"></textarea><button>Add</button></form>
<form method="post" action="/my-route"><input type="hidden" name="intent" value="remove"><input type="hidden" name="id" value="1"><button>Remove</button></form>`
	def.Scripts["route_post"] = `function handle(req) {
  if (req.form.intent === "add_item") { db.exec("INSERT INTO leads (name, note) VALUES (?, ?)", req.form.name, req.form.note || ""); }
  return {redirect: req.form.confirm ? "/my-route?saved=1" : "/my-route"};
}`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/my-route", Template: "route"}, appdef.Route{Method: "POST", Path: "/my-route", Script: "route_post"})
	if res, err := p.ApplyChange(ctx, "t-intent", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	for _, follow := range []bool{true, false} {
		r, err := p.TestRequest(ctx, "t-intent", platform.TestRequestInput{Method: "POST", Path: "/my-route", FromPage: "/my-route",
			Form: map[string]string{"intent": "add_item", "name": "Test"}, Follow: follow})
		if err != nil || len(r.PageChecks) != 1 || !strings.Contains(r.PageChecks[0], "shows nothing about it") {
			t.Fatalf("follow=%v: silent save not reported: %v %q %q", follow, err, r.PageChecks, r.SentAs)
		}
		if !follow && r.Status != 303 && r.Status != 302 {
			t.Fatalf("without follow_redirects the answer stays the redirect: %d", r.Status)
		}
	}
	// Sent directly (no from_page) to the path that is also the page.
	r, err := p.TestRequest(ctx, "t-intent", platform.TestRequestInput{Method: "POST", Path: "/my-route",
		Form: map[string]string{"intent": "add_item", "name": "Test"}, Follow: true})
	if err != nil || len(r.PageChecks) != 1 {
		t.Fatalf("direct send: silent save not reported: %v %q", err, r.PageChecks)
	}
	// A confirmation clears it.
	r, _ = p.TestRequest(ctx, "t-intent", platform.TestRequestInput{Method: "POST", Path: "/my-route",
		Form: map[string]string{"intent": "add_item", "name": "Test", "confirm": "1"}})
	if len(r.PageChecks) != 0 {
		t.Fatalf("confirmed save reported: %q", r.PageChecks)
	}
	// The form sent is the one whose hidden intent matches.
	r, err = p.TestRequest(ctx, "t-intent", platform.TestRequestInput{Method: "POST", Path: "/my-route", FromPage: "/my-route",
		Form: map[string]string{"intent": "remove"}, Follow: true})
	if err != nil || !strings.Contains(r.SentAs, "2 fields") {
		t.Fatalf("remove form: %v %q", err, r.SentAs)
	}
}

// A change replaced a shortest-route loop that used a helper length(); the
// helper stayed defined, so "no longer defines" said nothing. Helpers a
// script still has but no longer calls are listed, also when defined as an
// object's method or in lib, and script logic comes first in removed.
func TestRemovedHelperStillDefinedButUnused(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-helper")
	def := catalog(t)
	def.Tables = append(def.Tables, appdef.Table{Name: "stops", Columns: []appdef.Column{{Name: "lat", Type: "real"}, {Name: "visit_order", Type: "integer"}}})
	def.Lib = map[string]string{"geo": "function km(a, b) { return Math.hypot(a.lat - b.lat, 0) * 111 }"}
	def.Scripts["plan"] = `function length(a, b) { return Math.abs(a.lat - b.lat) }
const geo = { gap(a, b) { return km(a, b) } };
function handle(req) {
  let left = db.query("SELECT id, lat FROM stops"); let at = {lat: 0}; let order = [];
  while (left.length) {
    let best = left[0];
    for (const s of left) { if (length(at, s) < length(at, best) && geo.gap(at, s) >= 0) best = s }
    order.push(best); left = left.filter(s => s !== best); at = best;
  }
  order.forEach((s, i) => db.exec("UPDATE stops SET visit_order = ? WHERE id = ?", i + 1, s.id));
  return {redirect: "/"};
}`
	def.Templates["home"] += `<p id="plan-note">Plan</p>`
	def.Routes = append(def.Routes, appdef.Route{Method: "POST", Path: "/plan", Script: "plan"})
	if res, err := p.ApplyChange(ctx, "t-helper", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	// The loop is replaced by a plain sort; the helpers stay defined.
	def.Scripts["plan"] = `function length(a, b) { return Math.abs(a.lat - b.lat) }
const geo = { gap(a, b) { return km(a, b) } };
function handle(req) {
  const rows = db.query("SELECT id FROM stops ORDER BY id");
  rows.forEach((s, i) => db.exec("UPDATE stops SET visit_order = ? WHERE id = ?", i + 1, s.id));
  return {redirect: "/"};
}`
	def.Templates["home"] = strings.Replace(def.Templates["home"], `<p id="plan-note">Plan</p>`, "", 1)
	res, err := p.ApplyChange(ctx, "t-helper", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	if len(res.Removed) == 0 || !strings.HasPrefix(res.Removed[0], "behaviour changed: script plan: no longer calls ") {
		t.Fatalf("script logic not listed first: %q", res.Removed)
	}
	got := strings.Join(res.Removed, "\n")
	if !strings.Contains(res.Removed[0], "length()") || strings.Contains(got, "defines length()") || strings.Contains(got, "gap()") {
		t.Fatalf("removed: %q", res.Removed)
	}
	// A method of an object literal that is no longer there is listed.
	def.Scripts["plan"] = strings.Replace(def.Scripts["plan"], `gap(a, b) { return km(a, b) } `, "", 1)
	res, _ = p.ApplyChange(ctx, "t-helper", def)
	if got := strings.Join(res.Removed, "\n"); !strings.Contains(got, "behaviour changed: script plan: no longer defines gap()") {
		t.Fatalf("object method removal not listed: %q", res.Removed)
	}
}

// Inside a nested range the dot is the inner element: a field of the outer
// element or of the top level printed nothing ("Available:"), silently.
func TestOuterValueInNestedRange(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-nested")
	def := catalog(t)
	def.Templates["stock"] = `<h1>Stock</h1>{{range .items}}<h2>{{.name}}</h2>{{range .lots}}<p>Lot {{.code}} Available: {{.available}} {{.currency}}</p>{{if gt .qty 0}}in stock{{end}}{{if .open}}open{{end}}{{end}}{{end}}`
	def.Scripts["stock"] = `function handle(req) { return {template: "stock", data: {currency: "AED", items: [{name: "A", available: 3, open: true, lots: [{code: "L1", qty: 2}]}]}}; }`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/stock", Script: "stock"})
	res, err := p.ApplyChange(ctx, "t-nested", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	var warns []string
	for _, c := range res.Checks {
		if c.Route == "GET /stock" {
			warns = c.Warnings
		}
	}
	all := strings.Join(warns, "\n")
	for _, want := range []string{
		`stock:1:`, `{{.available}} inside {{range .lots}} prints nothing`, `{{$x.available}}`,
		`{{.currency}} inside {{range .lots}}`, `{{$.currency}}`,
		`{{.open}} inside {{range .lots}}`, // in an if it is silently false
	} {
		if !strings.Contains(all, want) {
			t.Fatalf("missing %q in route check warnings:\n%s", want, all)
		}
	}
	// view_page names them too.
	r, err := p.TestRequest(ctx, "t-nested", platform.TestRequestInput{Path: "/stock"})
	if err != nil || !strings.Contains(strings.Join(r.PageChecks, "\n"), `{{$.currency}}`) {
		t.Fatalf("view_page page_checks: %v %q", err, r.PageChecks)
	}
}

// A page script that writes a raw ISO time shows it only in a browser:
// screenshot_preview's page_checks name it.
func TestScreenshotRawTimestamp(t *testing.T) {
	bin := chromium(t)
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", Chromium: bin, ChromiumNoSandbox: true}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-shot-time")
	def := catalog(t)
	def.Templates["when"] = `<!doctype html><html><head><title>w</title></head><body><p id="t"></p><script>document.getElementById("t").textContent = "Saved " + new Date(Date.UTC(2026, 11, 4, 23, 47, 51)).toISOString()</script></body></html>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/when", Template: "when"})
	if res, err := p.ApplyChange(ctx, "t-shot-time", def); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	r, err := p.ScreenshotPreview(ctx, "t-shot-time", platform.ScreenshotInput{Path: "/when"})
	if err != nil || !strings.Contains(strings.Join(r.PageChecks, "\n"), "the page /when shows a raw timestamp (2026-12-04T23:47:51.000Z)") {
		t.Fatalf("screenshot page_checks: %v %q", err, r.PageChecks)
	}
}
