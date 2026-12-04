package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// applyDef creates an app and applies a definition to its preview, without
// publishing it.
func (e *env) applyDef(c *http.Client, app string, def *appdef.App) {
	e.t.Helper()
	raw, _ := json.Marshal(def)
	var defMap map[string]any
	json.Unmarshal(raw, &defMap)
	sess := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	for _, step := range []struct {
		tool string
		args map[string]any
	}{
		{"create_app", map[string]any{"app": app}},
		{"apply_change", map[string]any{"app": app, "definition": defMap}},
	} {
		if _, errText := call(e.t, sess, step.tool, step.args); errText != "" {
			e.t.Fatalf("%s: %s", step.tool, errText)
		}
	}
}

// The Payments page lists payments with what each paid for (the row its
// reference names and the items), the preview's simulated payments in
// preview data, and says where they are from live data. Owner only.
func TestPaymentsListShowsWhatEachPaidFor(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	owner := e.browser()
	e.signup(owner, "lina@shop.ae")
	e.applyDef(owner, "lina-shop", &appdef.App{
		Tables: []appdef.Table{{Name: "orders", Columns: []appdef.Column{{Name: "item", Type: "text"}}}},
		Scripts: map[string]string{"buy": `function handle(req) {
			const id = db.exec("INSERT INTO orders (item) VALUES ('Cake')").lastInsertId;
			return {redirect: payments.checkout({items: [{name: "Cake", price: 40, quantity: 2}], reference: "order-" + id}).url} }`},
		Templates: map[string]string{"t": "x"},
		Routes:    []appdef.Route{{Method: "GET", Path: "/", Template: "t"}, {Method: "POST", Path: "/buy", Script: "buy"}},
	})
	res, err := e.p.TestRequest(ctx, "lina-shop", platform.TestRequestInput{Method: "POST", Path: "/buy"})
	if err != nil || !strings.HasPrefix(res.Location, platform.PayPrefix) {
		t.Fatalf("buy: %v %+v", err, res)
	}
	if res, err := e.p.TestRequest(ctx, "lina-shop", platform.TestRequestInput{Method: "POST", Path: res.Location, Form: map[string]string{"decision": "pay"}}); err != nil || res.Status >= 400 {
		t.Fatalf("pay: %v %+v", err, res)
	}

	// Live data has none yet: the page says where the simulated one is.
	r, _ := owner.Get(e.base + "/apps/lina-shop/payments")
	page := read(t, r)
	if r.StatusCode != 200 || !strings.Contains(page, "1 simulated payment(s) from tests of the preview") ||
		!strings.Contains(page, "/apps/lina-shop/data-stage?stage=preview&amp;back=/apps/lina-shop/payments") {
		t.Fatalf("payments page on live data: %d %s", r.StatusCode, page)
	}
	owner.Get(e.base + "/apps/lina-shop/data-stage?stage=preview&back=/apps/lina-shop/payments")
	r, _ = owner.Get(e.base + "/apps/lina-shop/payments")
	page = read(t, r)
	for _, want := range []string{"<th>Date</th>", "<th>Paid for</th>", "order-1", `href="/apps/lina-shop/t/orders/1"`, "orders #1", "2 × Cake", "80.00", "paid",
		"Simulated payments from tests of the preview"} {
		if !strings.Contains(page, want) {
			t.Fatalf("payments page on preview data lacks %q: %s", want, page)
		}
	}
	if strings.Contains(page, "/refund\"") {
		t.Fatal("a simulated payment offers a refund")
	}

	// Staff do not see payments.
	owner.PostForm(e.base+"/apps/lina-shop/staff", map[string][]string{"csrf": {e.csrf(owner, "/apps/lina-shop/staff")}, "email": {"omar@shop.ae"}})
	staff := e.browser()
	e.signup(staff, "omar@shop.ae")
	http.Get(linkRE.FindString(e.mail.last(t, "omar@shop.ae", "verify_email").Text))
	if r, _ := staff.Get(e.base + "/apps/lina-shop/payments"); r.StatusCode != 404 {
		t.Fatalf("staff payments page: %d", r.StatusCode)
	}
}

// An app never published is deleted by its signed-in owner after a simple
// confirm, without the password; a published app still needs it.
func TestDeleteNeverPublishedAppWithoutPassword(t *testing.T) {
	e := newEnv(t)
	owner := e.browser()
	e.signup(owner, "lina@shop.ae")
	def := &appdef.App{Templates: map[string]string{"t": "x"}, Routes: []appdef.Route{{Method: "GET", Path: "/", Template: "t"}}}
	e.applyDef(owner, "lina-test", def)
	e.publishDef(owner, "lina-live", def)

	r, _ := owner.Get(e.base + "/apps/lina-test/delete")
	page := read(t, r)
	if r.StatusCode != 200 || !strings.Contains(page, "was never published") || strings.Contains(page, `name="password"`) {
		t.Fatalf("delete page of a test app: %d %s", r.StatusCode, page)
	}
	r, _ = owner.Get(e.base + "/apps/lina-live/delete")
	if page := read(t, r); !strings.Contains(page, `name="password"`) || strings.Contains(page, "was never published") {
		t.Fatalf("delete page of a published app: %s", page)
	}
	post := func(c *http.Client, app string) int {
		r, _ := c.PostForm(e.base+"/apps/"+app+"/delete", url.Values{"csrf": {e.csrf(c, "/account")}, "confirm": {app}})
		read(t, r)
		return r.StatusCode
	}
	// Someone else cannot, and a published app still asks for the password.
	stranger := e.browser()
	e.signup(stranger, "sam@other.ae")
	if code := post(stranger, "lina-test"); code != 404 {
		t.Fatalf("stranger: %d", code)
	}
	if code := post(owner, "lina-live"); code != 401 {
		t.Fatalf("published app without password: %d", code)
	}
	if code := post(owner, "lina-test"); code != 200 {
		t.Fatalf("test app without password: %d", code)
	}
	if _, err := e.p.Info("lina-test"); err == nil {
		t.Fatal("the test app still exists")
	}
	if _, err := e.p.Info("lina-live"); err != nil {
		t.Fatalf("the published app was touched: %v", err)
	}
}

// The Status page lists scheduled jobs with their next run in the job's
// own time zone, and an app not published yet lists its preview's jobs as
// starting after publishing.
func TestStatusListsScheduledJobs(t *testing.T) {
	e := newEnv(t)
	owner := e.browser()
	e.signup(owner, "lina@shop.ae")
	def := &appdef.App{
		Scripts:   map[string]string{"r": `function handle(req) { return {text: "done"} }`},
		Templates: map[string]string{"t": "x"},
		Routes:    []appdef.Route{{Method: "GET", Path: "/", Template: "t"}},
		Jobs:      []appdef.Job{{Name: "nightly_summary", Script: "r", DailyAt: "21:15"}},
	}
	e.applyDef(owner, "lina-jobs", def)
	r, _ := owner.Get(e.base + "/apps/lina-jobs/status")
	page := read(t, r)
	if r.StatusCode != 200 || !strings.Contains(page, "nightly_summary") || !strings.Contains(page, "after publishing") ||
		!strings.Contains(page, "Jobs run only on the live app") {
		t.Fatalf("status before publishing: %d %s", r.StatusCode, page)
	}
	sess := e.mcpSession(e.connect(owner, e.registerClient()).AccessToken)
	out, errText := call(t, sess, "publish", map[string]any{"app": "lina-jobs"})
	if errText != "" {
		t.Fatal(errText)
	}
	e.confirmPublish(owner, out)
	r, _ = owner.Get(e.base + "/apps/lina-jobs/status")
	page = read(t, r)
	if !strings.Contains(page, "<th>Next run</th>") || !strings.Contains(page, `21:15 <span class="muted">(Asia/Dubai)</span>`) ||
		strings.Contains(page, "after publishing") || !strings.Contains(page, "not yet") {
		t.Fatalf("status after publishing: %s", page)
	}
}
