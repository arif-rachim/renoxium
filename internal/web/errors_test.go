package web_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// The dashboard's figures open what they count, an app with errors says so on
// its card, and the errors page lists every live error with its app.
func TestDashboardFiguresOpenWhatTheyCount(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "omar@shop.ae")
	broken := &appdef.App{
		Templates: map[string]string{"t": "home"},
		Scripts:   map[string]string{"boom": "function handle(req) { throw new Error('the oven caught fire') }"},
		Routes:    []appdef.Route{{Method: "GET", Path: "/", Template: "t"}, {Method: "GET", Path: "/boom", Script: "boom"}},
	}
	e.publishDef(c, "omar-bakery", broken)
	e.publishShop(c, "omar-shop")
	for i := 0; i < 3; i++ {
		if w := e.appGet("omar-bakery.renoxium.test", "/boom"); w.Code != 500 {
			t.Fatalf("broken route: %d", w.Code)
		}
	}

	r, _ := c.Get(e.base + "/")
	page := read(t, r)
	for _, want := range []string{
		`href="/?show=live#apps"`, `href="/?show=waiting#apps"`, `href="/?show=customers#apps"`, `href="/?show=sales#apps"`, `href="/errors"`,
		"Waiting for you", "Card sales", "Needs attention", // the errors figure asks for attention
		`<b class="cbadge bad">3 errors</b>`, `href="/apps/omar-bakery/status"><strong>3 recent errors</strong>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("dashboard is missing %q", want)
		}
	}
	if strings.Count(page, "cbadge bad") != 1 {
		t.Error("only the app with errors gets the error badge")
	}

	// An app's overview: each figure and chart opens its detail.
	r, _ = c.Get(e.base + "/apps/omar-shop")
	if page := read(t, r); !strings.Contains(page, `<a class="kpi" href="/apps/omar-shop/sales?days=30">`) ||
		!strings.Contains(page, `<a class="kpi" href="/apps/omar-shop/payments">`) || !strings.Contains(page, `<a class="kpi" href="/apps/omar-shop/visitors">`) ||
		!strings.Contains(page, `data-href="/apps/omar-shop/payments"`) {
		t.Errorf("overview figures must be links: %s", page)
	}

	// A figure filters the apps; an unknown filter shows them all.
	r, _ = c.Get(e.base + "/?show=errors")
	if page := read(t, r); !strings.Contains(page, "Showing 1 apps with recent errors") || strings.Contains(page, `<a href="/apps/omar-shop">omar-shop`) {
		t.Errorf("errors filter: %s", page)
	}
	r, _ = c.Get(e.base + "/?show=waiting")
	if page := read(t, r); !strings.Contains(page, "Showing 0 apps waiting") || !strings.Contains(page, "None right now.") {
		t.Error("both apps are live: nothing waits")
	}
	r, _ = c.Get(e.base + "/?show=nonsense")
	if page := read(t, r); strings.Contains(page, "Showing") || !strings.Contains(page, `<a href="/apps/omar-shop">omar-shop`) {
		t.Error("an unknown filter shows every app")
	}

	// The errors page: every error, with its app, and a filter per app.
	r, _ = c.Get(e.base + "/errors")
	page = read(t, r)
	if r.StatusCode != 200 || strings.Count(page, "the oven caught fire") != 3 || !strings.Contains(page, `href="/errors?app=omar-bakery"`) ||
		!strings.Contains(page, "Check the Renoxium logs for my app") {
		t.Fatalf("errors page: %d %s", r.StatusCode, page)
	}
	r, _ = c.Get(e.base + "/errors?app=omar-shop")
	if page := read(t, r); strings.Contains(page, "the oven caught fire") {
		t.Error("filtered to another app, the bakery's errors must not show")
	}
	r, _ = c.Get(e.base + "/errors?app=omar-bakery")
	if page := read(t, r); !strings.Contains(page, "Check the Renoxium logs for omar-bakery") {
		t.Error("filtered to one app, the advice names it")
	}

	// Signed out: sign in first. Another owner sees none of these errors.
	if r, _ := e.browser().Get(e.base + "/errors"); r.StatusCode != 303 || !strings.HasPrefix(r.Header.Get("Location"), "/login") {
		t.Errorf("signed out: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	other := e.browser()
	e.signup(other, "zara@shop.ae")
	r, _ = other.Get(e.base + "/errors")
	if page := read(t, r); strings.Contains(page, "the oven caught fire") || !strings.Contains(page, "No errors") {
		t.Error("another owner must not see these errors")
	}
}

// Errors of an older version no longer raise alerts once a newer version is
// live: "Your apps" and the overview count only the live version's errors,
// while the Status tab and /errors still list them with their version.
func TestOldVersionErrorsDoNotAlert(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "lina@bakery.ae")
	broken := &appdef.App{
		Templates: map[string]string{"t": "home"},
		Scripts:   map[string]string{"boom": "function handle(req) { throw new Error('the oven caught fire') }"},
		Routes:    []appdef.Route{{Method: "GET", Path: "/", Template: "t"}, {Method: "GET", Path: "/boom", Script: "boom"}},
	}
	e.publishDef(c, "lina-bakery", broken)
	if w := e.appGet("lina-bakery.renoxium.test", "/boom"); w.Code != 500 {
		t.Fatalf("broken route: %d", w.Code)
	}
	r, _ := c.Get(e.base + "/")
	if page := read(t, r); !strings.Contains(page, `<b class="cbadge bad">1 error</b>`) {
		t.Fatalf("an error of the live version counts as 1: %s", page)
	}

	// Publish a newer version: the old error stops alerting.
	sess := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	fixed := map[string]any{"templates": map[string]any{"t": "home again"}, "routes": []any{map[string]any{"method": "GET", "path": "/", "template": "t"}}}
	if _, errText := call(t, sess, "apply_change", map[string]any{"app": "lina-bakery", "definition": fixed}); errText != "" {
		t.Fatal(errText)
	}
	pub, errText := call(t, sess, "publish", map[string]any{"app": "lina-bakery"})
	if errText != "" {
		t.Fatal(errText)
	}
	e.confirmPublish(c, pub)
	r, _ = c.Get(e.base + "/")
	if page := read(t, r); strings.Contains(page, "cbadge bad") {
		t.Fatalf("an old version's error still shows on Your apps: %s", page)
	}
	r, _ = c.Get(e.base + "/apps/lina-bakery")
	if page := read(t, r); strings.Contains(page, "Recent errors:") {
		t.Fatalf("an old version's error still shows the red banner: %s", page)
	}
	r, _ = c.Get(e.base + "/apps/lina-bakery/status")
	if page := read(t, r); !strings.Contains(page, "the oven caught fire") || !strings.Contains(page, "· version 1</span>") {
		t.Fatalf("the Status tab must still list the old error with its version: %s", page)
	}
	r, _ = c.Get(e.base + "/errors")
	if page := read(t, r); !strings.Contains(page, "<span>version 1</span>") {
		t.Fatalf("/errors must still list the old error: %s", page)
	}
}

// Error pages say what to do next: a signed-in 404 keeps the dashboard
// header, an expired reset link offers a new one, and an app without API
// routes gets a styled page back to its API settings.
func TestErrorPagesOfferANextStep(t *testing.T) {
	e := newEnv(t)
	anon := e.browser()
	r, _ := anon.Get(e.base + "/no-such-page")
	if page := read(t, r); r.StatusCode != http.StatusNotFound || !strings.Contains(page, "Start free") {
		t.Fatalf("a signed-out 404 keeps the public header: %d %s", r.StatusCode, page)
	}
	r, _ = anon.Get(e.base + "/reset?token=nonsense")
	if page := read(t, r); !strings.Contains(page, `href="/forgot"`) || !strings.Contains(page, "Get a new link") {
		t.Fatalf("an expired reset link offers a new one: %s", page)
	}

	c := e.browser()
	e.signup(c, "yara@shop.ae")
	r, _ = c.Get(e.base + "/no-such-page")
	if page := read(t, r); r.StatusCode != http.StatusNotFound || strings.Contains(page, "Start free") || !strings.Contains(page, "Go to your apps") {
		t.Fatalf("a signed-in 404 keeps the dashboard header: %d %s", r.StatusCode, page)
	}
	e.publishShop(c, "yara-shop")
	r, _ = c.Get(e.base + "/apps/yara-shop/api/docs")
	page := read(t, r)
	if r.StatusCode != http.StatusNotFound || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/html") ||
		!strings.Contains(page, "This app has no API routes yet.") || !strings.Contains(page, `href="/apps/yara-shop/api"`) {
		t.Fatalf("api docs without routes: %d %s %s", r.StatusCode, r.Header.Get("Content-Type"), page)
	}
}
