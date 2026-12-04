package platform_test

import (
	"context"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
)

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
