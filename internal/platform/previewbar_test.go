package platform_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/examples"
	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/applog"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// pickGet asks a host for a page, with the rx_pick cookie when pick is set.
// The test platform serves https, so the cookie has the __Host- prefix.
func pickGet(p *platform.Platform, host, path string, pick bool) response {
	r := httptest.NewRequest("GET", "http://"+host+path, nil)
	if pick {
		r.AddCookie(&http.Cookie{Name: "__Host-rx_pick", Value: "1"})
	}
	w := httptest.NewRecorder()
	if !p.ServeApp(w, r) {
		return response{status: -1}
	}
	return response{status: w.Code, body: w.Body.String(), header: w.Header()}
}

func pickApp(page string) *appdef.App {
	return &appdef.App{
		Templates: map[string]string{"home": page},
		Routes:    []appdef.Route{{Method: "GET", Path: "/", Template: "home"}},
	}
}

func TestExamplesParseWithSource(t *testing.T) {
	for _, e := range examples.All() {
		var def appdef.App
		if err := json.Unmarshal(e.JSON, &def); err != nil {
			t.Fatalf("%s: %v", e.Name, err)
		}
		if _, err := def.ParseTemplatesWithSource(); err != nil {
			t.Errorf("%s: %v", e.Name, err)
		}
	}
}

func TestPreviewMarksSourceForOwner(t *testing.T) {
	p := newPlatform(t)
	if _, err := p.CreateApp("usr_test", "pick"); err != nil {
		t.Fatal(err)
	}
	app := pickApp("<!doctype html><html><head></head><body><p>hi</p></body></html>")
	if res, err := p.ApplyChange(context.Background(), "pick", app); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	if _, err := p.Publish("pick", 0); err != nil {
		t.Fatal(err)
	}
	const preview, live = "pick--preview.renoxium.test", "pick.renoxium.test"
	if r := pickGet(p, preview, "/", true); r.status != 200 || !strings.Contains(r.body, `<p data-rx="home:1:41">`) {
		t.Fatalf("owner preview: %d %s", r.status, r.body)
	}
	if r := pickGet(p, preview, "/", false); r.status != 200 || strings.Contains(r.body, "data-rx") {
		t.Fatalf("preview without the cookie: %d %s", r.status, r.body)
	}
	if r := pickGet(p, live, "/", true); r.status != 200 || strings.Contains(r.body, "data-rx") {
		t.Fatalf("live: %d %s", r.status, r.body)
	}
	res, err := p.TestRequest(context.Background(), "pick", platform.TestRequestInput{Path: "/"})
	if err != nil || strings.Contains(res.Body, "data-rx") || !strings.Contains(res.Body, "<p>") {
		t.Fatalf("view_page: %v %+v", err, res)
	}
	// The picker can turn marking on itself.
	r := pickGet(p, preview, "/_rx/pick/on?next=/x", false)
	if r.status != 303 || r.header.Get("Location") != "/x" || !strings.Contains(r.header.Get("Set-Cookie"), "rx_pick=1") {
		t.Fatalf("pick/on: %d %v", r.status, r.header)
	}
}

func TestMarkedPageFallsBackWhenTooLarge(t *testing.T) {
	p := newPlatform(t)
	if _, err := p.CreateApp("usr_test", "big"); err != nil {
		t.Fatal(err)
	}
	// "<i></i>" is 7 bytes; each mark adds 18 more. 4 MB of plain page
	// fits, a marked one does not.
	const maxPage = 4 << 20
	app := pickApp(`<!doctype html><html><head></head><body>{{range .n}}<i></i>{{end}}</body></html>`)
	app.Scripts = map[string]string{"pg": `function handle(req) { var n = []; for (var i = 0; i < 580000; i++) n.push(i); return {template: "home", data: {n: n}} }`}
	app.Routes = []appdef.Route{{Method: "GET", Path: "/", Script: "pg"}}
	if res, err := p.ApplyChange(context.Background(), "big", app); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	if _, err := p.Publish("big", 0); err != nil {
		t.Fatal(err)
	}
	const preview = "big--preview.renoxium.test"
	plain := pickGet(p, preview, "/", false)
	if plain.status != 200 || len(plain.body) > maxPage || len(plain.body) < maxPage-300000 {
		t.Fatalf("plain page: %d, %d bytes", plain.status, len(plain.body))
	}
	r := pickGet(p, preview, "/", true)
	if r.status != 200 || strings.Contains(r.body, "data-rx") {
		t.Fatalf("marked page too large: %d, %d bytes", r.status, len(r.body))
	}
	logs, _ := p.Logs("big", applog.Filter{Level: "warn"})
	found := false
	for _, e := range logs {
		found = found || strings.Contains(e.Message, "page shown without picker marks")
	}
	if !found {
		t.Fatalf("logs: %+v", logs)
	}
}

const pickerTag = `<script src="/_rx/picker.js" defer></script>`

func TestPickerScriptInjectedOnlyForOwnerPreview(t *testing.T) {
	p := newPlatform(t)
	if _, err := p.CreateApp("usr_test", "pkapp"); err != nil {
		t.Fatal(err)
	}
	app := pickApp("<!doctype html><html><head></head><body><p>hi</p></body></html>")
	if res, err := p.ApplyChange(context.Background(), "pkapp", app); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	if _, err := p.Publish("pkapp", 0); err != nil {
		t.Fatal(err)
	}
	const preview, live = "pkapp--preview.renoxium.test", "pkapp.renoxium.test"
	if r := pickGet(p, preview, "/", true); r.status != 200 || !strings.Contains(r.body, "<head>"+pickerTag) {
		t.Fatalf("owner preview: %d %s", r.status, r.body)
	}
	if r := pickGet(p, preview, "/", false); strings.Contains(r.body, "picker.js") {
		t.Fatalf("preview without the cookie: %s", r.body)
	}
	if r := pickGet(p, live, "/", true); strings.Contains(r.body, "picker.js") {
		t.Fatalf("live: %s", r.body)
	}
	res, err := p.TestRequest(context.Background(), "pkapp", platform.TestRequestInput{Path: "/"})
	if err != nil || strings.Contains(res.Body, "picker.js") {
		t.Fatalf("view_page: %v %+v", err, res)
	}
	// A page that could not be marked still gets the launcher.
	big := pickApp(`<!doctype html><html><head></head><body>{{range .n}}<i></i>{{end}}</body></html>`)
	big.Scripts = map[string]string{"pg": `function handle(req) { var n = []; for (var i = 0; i < 580000; i++) n.push(i); return {template: "home", data: {n: n}} }`}
	big.Routes = []appdef.Route{{Method: "GET", Path: "/", Script: "pg"}}
	if _, err := p.CreateApp("usr_test", "pkbigapp"); err != nil {
		t.Fatal(err)
	}
	if res, err := p.ApplyChange(context.Background(), "pkbigapp", big); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	if _, err := p.Publish("pkbigapp", 0); err != nil {
		t.Fatal(err)
	}
	r := pickGet(p, "pkbigapp--preview.renoxium.test", "/", true)
	if r.status != 200 || strings.Contains(r.body, "data-rx") || !strings.Contains(r.body, pickerTag) {
		t.Fatalf("unmarked page: %d, marks %v, script %v", r.status, strings.Contains(r.body, "data-rx"), strings.Contains(r.body, pickerTag))
	}
}

func TestPickerScriptServed(t *testing.T) {
	p := newPlatform(t)
	if _, err := p.CreateApp("usr_test", "psapp"); err != nil {
		t.Fatal(err)
	}
	app := pickApp("<!doctype html><html><head></head><body></body></html>")
	if res, err := p.ApplyChange(context.Background(), "psapp", app); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	if _, err := p.Publish("psapp", 0); err != nil {
		t.Fatal(err)
	}
	r := pickGet(p, "psapp--preview.renoxium.test", "/_rx/picker.js", false)
	if r.status != 200 || r.header.Get("Content-Type") != "text/javascript; charset=utf-8" || r.header.Get("Cache-Control") != "no-cache" || !strings.Contains(r.body, "rx-picker") {
		t.Fatalf("preview: %d %v", r.status, r.header)
	}
	if l := pickGet(p, "psapp.renoxium.test", "/_rx/picker.js", false); strings.Contains(l.body, "rx-picker") {
		t.Fatalf("live served the picker: %d", l.status)
	}
}
