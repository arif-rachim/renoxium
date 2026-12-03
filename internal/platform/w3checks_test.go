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
