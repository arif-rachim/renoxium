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
