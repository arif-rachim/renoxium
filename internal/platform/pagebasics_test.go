package platform_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
)

func applyJSON(t *testing.T, p *platform.Platform, app, src string) platform.ApplyResult {
	t.Helper()
	def, problems := appdef.Parse([]byte(src))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	if _, err := p.CreateApp("usr_test", app); err != nil {
		t.Fatal(err)
	}
	res, err := p.ApplyChange(context.Background(), app, def)
	if err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	return res
}

// Scripts got "ReferenceError: Intl is not defined": dates.* shows a
// stored instant on the app's clock, the time zone of its settings row
// (or its jobs), Asia/Dubai by default.
func TestScriptDatesUseTheAppTimeZone(t *testing.T) {
	p := newPlatform(t)
	applyJSON(t, p, "t-dates", `{
		"tables": [{"name": "settings", "columns": [{"name": "name", "type": "text"}, {"name": "timezone", "type": "text"}]}],
		"seed": {"settings": [{"name": "Shop", "timezone": "Asia/Kolkata"}]},
		"brand": {"table": "settings", "name": "name"},
		"scripts": {"when": "function handle(req) { return {text: dates.zone + ' ' + dates.format('2026-12-04T23:47:51.511Z', 'YYYY-MM-DD HH:mm') + ' ' + dates.today()} }"},
		"routes": [{"method": "GET", "path": "/when", "script": "when"}]
	}`)
	r, err := p.TestRequest(context.Background(), "t-dates", platform.TestRequestInput{Method: "GET", Path: "/when"})
	if err != nil {
		t.Fatal(err)
	}
	kolkata, _ := time.LoadLocation("Asia/Kolkata")
	want := "Asia/Kolkata 2026-12-05 05:17 " + time.Now().In(kolkata).Format(time.DateOnly)
	if r.Status != 200 || r.Body != want {
		t.Fatalf("got %d %q, want %q\n%s", r.Status, r.Body, want, logText(r))
	}
}

// A rule such as .card{display:block} kept every card with the hidden
// attribute on screen: full pages get [hidden]{display:none!important}
// first in <head>; fragments are left as they are.
func TestPagesGetHiddenRule(t *testing.T) {
	p := newPlatform(t)
	applyJSON(t, p, "t-hidden", `{
		"templates": {
			"page": "<!doctype html><html><head><title>x</title><style>.card{display:block}</style></head><body><div class=\"card\" hidden>secret</div></body></html>",
			"frag": "<div class=\"card\" hidden>part</div>"
		},
		"routes": [{"method": "GET", "path": "/", "template": "page"}, {"method": "GET", "path": "/frag", "template": "frag"}]
	}`)
	page := do(t, p, "GET", "t-hidden--preview.renoxium.test", "/", nil)
	head := page.body[:strings.Index(page.body, "<title>")]
	if page.status != 200 || !strings.Contains(head, "[hidden]{display:none!important}") {
		t.Fatalf("full page head lacks the hidden rule: %d %s", page.status, head)
	}
	frag := do(t, p, "GET", "t-hidden--preview.renoxium.test", "/frag", nil)
	if frag.status != 200 || frag.body != `<div class="card" hidden>part</div>` {
		t.Fatalf("fragment changed: %d %q", frag.status, frag.body)
	}
	// view_page shows the page as the template wrote it.
	r, err := p.TestRequest(context.Background(), "t-hidden", platform.TestRequestInput{Method: "GET", Path: "/"})
	if err != nil || strings.Contains(r.Body, "display:none!important") {
		t.Fatalf("view_page body: %v %s", err, r.Body)
	}
}

// href="/?c={{.value}}{{$.amp}}" with amp "&lang=ar" became
// /?c=Amber%26lang%3dar (an English page, "nothing in this category"). The
// checks of a change render the page's other language too and say so;
// view_page says it in page_checks. A next= address is not reported.
func TestChecksFindEscapedQueryValues(t *testing.T) {
	p := newPlatform(t)
	res := applyJSON(t, p, "t-amp", `{
		"templates": {"home": "<!doctype html><html><head><title>x</title></head><body><a href=\"{{.switch}}\">AR</a>{{range .cats}}<a href=\"/?c={{.}}{{$.amp}}#items\">{{.}}</a>{{end}}<a href=\"/_rx/auth/login?next={{.next}}\">in</a></body></html>"},
		"scripts": {"home": "function handle(req) { const ar = req.query.lang === 'ar'; return {template: 'home', data: {cats: ['Amber', 'Oud'], amp: ar ? '&lang=ar' : '', switch: ar ? '/' : '/?lang=ar', next: '/?c=Oud&lang=ar'}} }"},
		"routes": [{"method": "GET", "path": "/", "script": "home"}]
	}`)
	var warned []string
	for _, c := range res.Checks {
		if c.Route == "GET /" {
			warned = c.Warnings
		}
	}
	if len(warned) != 1 || !strings.Contains(warned[0], "on /?lang=ar: the link \"/?c=Amber%26lang%3dar#items\" (and 1 more like it) puts \"&lang=ar\" inside the value of c") ||
		!strings.Contains(warned[0], "Build the whole href in the script") {
		t.Fatalf("checks of GET /: %q", warned)
	}
	r, err := p.TestRequest(context.Background(), "t-amp", platform.TestRequestInput{Method: "GET", Path: "/?lang=ar"})
	if err != nil || len(r.PageChecks) != 1 || !strings.Contains(r.PageChecks[0], "inside the value of c") {
		t.Fatalf("view_page: %v %q", err, r.PageChecks)
	}
	r, _ = p.TestRequest(context.Background(), "t-amp", platform.TestRequestInput{Method: "GET", Path: "/"})
	if len(r.PageChecks) != 0 {
		t.Fatalf("English page: %q", r.PageChecks)
	}
}
