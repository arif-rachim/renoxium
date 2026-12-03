package web_test

import (
	"context"
	"encoding/json"
	"net/http"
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
