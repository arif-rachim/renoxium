package web_test

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

func TestOperatorPanel(t *testing.T) {
	e := newEnv(t)
	e.site.Operators = []string{"ops@renoxium.ae"}
	merchant := e.browser()
	e.signup(merchant, "zara@shop.ae")
	e.publishDef(merchant, "zara-shop", &appdef.App{Templates: map[string]string{"t": "shop"}, Routes: []appdef.Route{{Method: "GET", Path: "/", Template: "t"}}})

	ops := e.browser()
	e.signupPassword(ops, "ops@renoxium.ae") // an older account, email not confirmed
	if r, _ := ops.Get(e.base + "/operator"); r.StatusCode != 404 {
		t.Fatalf("unconfirmed operator: %d", r.StatusCode)
	}
	e.signIn(ops, "ops@renoxium.ae", "/") // a sign-in code confirms the email
	if r, _ := merchant.Get(e.base + "/operator"); r.StatusCode != 404 {
		t.Fatalf("merchant: %d", r.StatusCode)
	}

	// An abuse report lands in the panel.
	reporter := e.browser()
	reporter.PostForm(e.base+"/abuse", url.Values{"csrf": {e.csrf(reporter, "/abuse")}, "address": {"zara-shop.renoxium.test"}, "details": {"Sells fake perfume"}})

	// The Platform section is three pages: overview, accounts and apps.
	page := ""
	for _, path := range []string{"/operator", "/operator/accounts", "/operator/apps"} {
		r, _ := ops.Get(e.base + path)
		if r.StatusCode != 200 {
			t.Fatalf("%s: %d", path, r.StatusCode)
		}
		page += read(t, r)
	}
	for _, want := range []string{"Accounts", ">2<", "zara@shop.ae", "zara-shop", "Sells fake perfume", "(1 open)", "AED 0"} {
		if !strings.Contains(page, want) {
			t.Errorf("operator page lacks %q", want)
		}
	}
	// Accounts show the name and WhatsApp number, and search finds them.
	zara, _ := e.acc.UserByEmail("zara@shop.ae")
	if _, err := e.acc.SetName(zara.ID, "Zara", "Haddad"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"", "haddad"} {
		r, _ := ops.Get(e.base + "/operator/accounts?q=" + q)
		body := read(t, r)
		for _, want := range []string{"<th>Name</th>", "<th>WhatsApp</th>", "Zara Haddad", "zara@shop.ae"} {
			if !strings.Contains(body, want) {
				t.Errorf("accounts?q=%s lacks %q", q, want)
			}
		}
	}
	csrf := e.csrf(ops, "/operator")
	post := func(path string, form url.Values) int {
		form.Set("csrf", csrf)
		r, _ := ops.PostForm(e.base+path, form)
		read(t, r)
		return r.StatusCode
	}
	// Grant membership.
	u, _ := e.acc.UserByEmail("zara@shop.ae")
	if code := post("/operator/plan", url.Values{"user": {u.ID}, "plan": {"member"}}); code != 303 {
		t.Fatalf("grant: %d", code)
	}
	if e.acc.Plan(u.ID) != "member" || e.acc.OwnerPlan(u.ID) != "granted" {
		t.Fatal("plan not granted")
	}
	// Suspend and bring back.
	serve := func() int {
		w := httptest.NewRecorder()
		e.p.ServeApp(w, httptest.NewRequest("GET", "http://zara-shop.renoxium.test/", nil))
		return w.Code
	}
	if serve() != 200 {
		t.Fatal("app not live")
	}
	post("/operator/suspend", url.Values{"app": {"zara-shop"}, "action": {"suspend"}, "reason": {"fake goods"}})
	if code := serve(); code == 200 {
		t.Fatal("suspended app still serves")
	}
	if r, _ := ops.Get(e.base + "/operator/apps?q=zara"); !strings.Contains(read(t, r), "suspended: fake goods") {
		t.Fatal("suspension not shown")
	}
	post("/operator/suspend", url.Values{"app": {"zara-shop"}, "action": {"unsuspend"}})
	if serve() != 200 {
		t.Fatal("app not back")
	}
	// Resolve the report; forms without CSRF are refused.
	if code := post("/operator/abuse/1/resolve", url.Values{}); code != 303 {
		t.Fatalf("resolve: %d", code)
	}
	if r, _ := ops.PostForm(e.base+"/operator/plan", url.Values{"user": {u.ID}, "plan": {"free"}}); r.StatusCode != 403 {
		t.Fatalf("plan without csrf: %d", r.StatusCode)
	}
	if r, _ := ops.Get(e.base + "/operator"); !strings.Contains(read(t, r), "(0 open)") {
		t.Fatal("report not resolved")
	}
}

// The figures above the apps on the dashboard are links: to the app list,
// filtered to what the figure counts, or to the errors page.
func TestDashboardFiguresAreLinks(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "zara@shop.ae")
	e.publishDef(c, "zara-shop", &appdef.App{Templates: map[string]string{"t": "shop"}, Routes: []appdef.Route{{Method: "GET", Path: "/", Template: "t"}}})
	r, _ := c.Get(e.base + "/")
	body := read(t, r)
	for _, want := range []string{`<a class="kpi" href="/#apps" aria-current="true"><div class="l">Apps</div>`, `<a class="kpi" href="/?show=live#apps"><div class="l">Live</div>`,
		`<a class="kpi" href="/?show=customers#apps"><div class="l">Customers</div>`, `<a class="kpi" href="/errors"><div class="l">Recent errors</div>`, `id="apps"`} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard lacks %s", want)
		}
	}
}
