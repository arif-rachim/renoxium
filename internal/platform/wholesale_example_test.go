package platform_test

import (
	"context"
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// The B2B wholesale example: prices stay hidden until the owner approves a trade account, the tier discount and volume price
// apply in the cart, the minimum order, stock and credit limit are enforced, an order on account gets an invoice paid later by
// card, a card order is paid at checkout and refunded when cancelled, dispatch moves an order to delivered, reorder refills the
// cart, unpaid card orders lapse and give their stock back, overdue invoices are reminded, and the owner cancelling restocks.
func TestWholesaleOrderingFlow(t *testing.T) {
	e := newExampleEnv(t, "wholesale-uae", nil)
	home := e.get("/", "").Body
	for _, want := range []string{"Souq Supply Co.", "The pantry behind Dubai kitchens", "Trade price", "Extra virgin olive oil", "Open a trade account"} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	if strings.Contains(home, "AED\u00a0420") {
		t.Error("price shown signed out")
	}
	if ar := e.get("/?lang=ar", "").Body; !strings.Contains(ar, `dir="rtl"`) || !strings.Contains(ar, "سوق للتوريد") {
		t.Error("Arabic home")
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.01 }
	e.exec(`UPDATE business SET auto_approve = 0`)
	u := "chef@bistro.ae"
	e.signup(u)
	if r := e.get("/cart", u); !strings.HasPrefix(r.Location, "/apply") {
		t.Fatalf("cart before approval: %+v", r)
	}
	if r := e.post("/apply", u, map[string]string{"company": "Bistro 21", "contact": "Omar"}); !strings.Contains(r.Location, "error_details") {
		t.Errorf("missing phone: %s", r.Location)
	}
	e.post("/apply", u, map[string]string{"company": "Bistro 21", "kind": "restaurant", "emirate": "Dubai", "contact": "Omar", "phone": "+971500000002", "address": "JLT Cluster D"})
	if k := e.row(`SELECT status, tier_id FROM accounts WHERE id = 1`); k["status"] != "pending" || num(k["tier_id"]) != 1 {
		t.Fatalf("applied: %v", k)
	}
	if r := e.post("/cart/add", u, map[string]string{"product": "1", "qty": "1"}); !strings.HasPrefix(r.Location, "/apply") {
		t.Errorf("add before approval: %s", r.Location)
	}
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "accounts", ID: 1,
		Values: map[string]any{"status": "approved", "tier_id": 3, "credit_enabled": 1, "credit_limit": 5000, "net_days": 30}}}); err != nil {
		t.Fatal(err)
	}
	if h := e.get("/", u).Body; !strings.Contains(h, "AED\u00a0386.40") || !strings.Contains(h, "Add to cart") {
		t.Fatalf("gold price on home: %s", visibleText(h)[:600])
	}

	// Ten tins reach the volume price; dates are raised to their two-carton minimum; too much spice is refused.
	e.post("/cart/add", u, map[string]string{"product": "1", "qty": "10"})
	e.post("/cart/add", u, map[string]string{"product": "2", "qty": "1"})
	if r := e.post("/cart/add", u, map[string]string{"product": "4", "qty": "20"}); !strings.Contains(r.Location, "error_stock") {
		t.Errorf("stock: %s", r.Location)
	}
	cart := e.get("/cart", u).Body
	if !strings.Contains(cart, "AED\u00a04318.02") {
		t.Fatalf("cart total: %s", visibleText(cart))
	}
	day := regexp.MustCompile(`name="date" value="([0-9-]+)"`).FindStringSubmatch(cart)
	if day == nil {
		t.Fatal("no delivery day")
	}
	r := e.post("/checkout", u, map[string]string{"date": day[1], "pay": "account"})
	if !strings.HasPrefix(r.Location, "/orders/1?saved=placed") {
		t.Fatalf("on account: %+v %s", r, logText(r))
	}
	if k := e.row(`SELECT o.status, o.code, o.total, o.due_date, p.stock, (SELECT COUNT(*) FROM cart_items) AS c FROM orders o, products p WHERE o.id = 1 AND p.id = 1`); k["status"] != "placed" || k["code"] != "SS-1001" ||
		!near(num(k["total"]), 4318.02) || k["due_date"] == "" || num(k["stock"]) != 110 || num(k["c"]) != 0 {
		t.Fatalf("order 1: %v", k)
	}

	// Honey: one jar carton is below the minimum order; two are over the credit left, so they are paid by card, then cancelled.
	e.post("/cart/add", u, map[string]string{"product": "5", "qty": "1"})
	if r := e.post("/checkout", u, map[string]string{"date": day[1], "pay": "card"}); !strings.Contains(r.Location, "error_min") {
		t.Errorf("minimum: %s", r.Location)
	}
	e.post("/cart/5", u, map[string]string{"qty": "2"})
	if r := e.post("/checkout", u, map[string]string{"date": day[1], "pay": "account"}); !strings.Contains(r.Location, "error_credit") {
		t.Errorf("credit: %s", r.Location)
	}
	r = e.post("/checkout", u, map[string]string{"date": day[1], "pay": "card"})
	if !strings.HasPrefix(r.Location, "/_rx/pay/") || !near(e.payAmount(r.Location, ""), 1090.53) {
		t.Fatalf("card order: %+v %s", r, logText(r))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if k := e.row(`SELECT status, paid FROM orders WHERE id = 2`); k["status"] != "placed" || !near(num(k["paid"]), 1090.53) {
		t.Fatalf("paid: %v", k)
	}
	e.post("/orders/2/cancel", u, nil)
	if k := e.row(`SELECT o.status, o.paid, p.stock, (SELECT refunded FROM order_payments WHERE order_id = 2) AS r FROM orders o, products p WHERE o.id = 2 AND p.id = 5`); k["status"] != "cancelled" || num(k["paid"]) != 0 || num(k["stock"]) != 40 || num(k["r"]) != 1 {
		t.Fatalf("cancel refund: %v", k)
	}

	// Dispatch takes order 1 to delivered; the invoice is then paid by card.
	if d := e.get("/desk?date="+day[1], u).Body; !strings.Contains(d, "SS-1001") || !strings.Contains(d, "Bistro 21") {
		t.Fatalf("desk: %s", visibleText(d))
	}
	for _, s := range []string{"packed", "out", "delivered"} {
		e.post("/desk/1/status", u, map[string]string{"status": s})
	}
	if k := e.row(`SELECT status FROM orders WHERE id = 1`); k["status"] != "delivered" {
		t.Fatalf("dispatch: %v", k)
	}
	r = e.post("/orders/1/pay", u, nil)
	if !strings.HasPrefix(r.Location, "/_rx/pay/") || !near(e.payAmount(r.Location, ""), 4318.02) {
		t.Fatalf("invoice: %+v %s", r, logText(r))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if k := e.row(`SELECT paid FROM orders WHERE id = 1`); !near(num(k["paid"]), 4318.02) {
		t.Fatalf("invoice paid: %v", k)
	}

	// Reorder fills the cart again; an unpaid card order lapses and gives its stock back.
	e.post("/orders/1/reorder", u, nil)
	if k := e.row(`SELECT COUNT(*) AS n, sum(qty) AS q FROM cart_items`); num(k["n"]) != 2 || num(k["q"]) != 12 {
		t.Fatalf("reorder: %v", k)
	}
	r = e.post("/checkout", u, map[string]string{"date": day[1], "pay": "card"})
	if !strings.HasPrefix(r.Location, "/_rx/pay/") {
		t.Fatalf("order 3: %+v", r)
	}
	e.exec(`UPDATE orders SET created_at = datetime('now', '-2 hours') WHERE id = 3`)
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Job: "hourly"}); err != nil {
		t.Fatal(err)
	}
	if k := e.row(`SELECT o.status, p.stock FROM orders o, products p WHERE o.id = 3 AND p.id = 1`); k["status"] != "expired" || num(k["stock"]) != 110 {
		t.Fatalf("lapsed: %v", k)
	}

	// An order on account that is overdue gets a reminder; the owner cancelling it puts the stock back.
	e.post("/orders/1/reorder", u, nil)
	if r := e.post("/checkout", u, map[string]string{"date": day[1], "pay": "account"}); !strings.HasPrefix(r.Location, "/orders/4") {
		t.Fatalf("order 4: %+v %s", r, logText(r))
	}
	e.exec(`UPDATE orders SET due_date = '2020-01-01' WHERE id = 4`)
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Job: "daily"}); err != nil {
		t.Fatal(err)
	}
	if k := e.row(`SELECT reminded FROM orders WHERE id = 4`); num(k["reminded"]) != 2 {
		t.Fatalf("overdue reminder: %v", k)
	}
	if o := e.get("/orders", u).Body; !strings.Contains(o, "Overdue") {
		t.Errorf("orders page lacks overdue: %s", visibleText(o))
	}
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "orders", ID: 4, Values: map[string]any{"status": "cancelled"}}}); err != nil {
		t.Fatal(err)
	}
	if k := e.row(`SELECT p.stock FROM products p WHERE p.id = 1`); num(k["stock"]) != 110 {
		t.Fatalf("owner cancel restock: %v", k)
	}

	// With automatic approval a new account sees Standard prices at once, but cannot order on account.
	e.exec(`UPDATE business SET auto_approve = 1`)
	v := "cafe@marina.ae"
	e.signup(v)
	e.post("/apply", v, map[string]string{"company": "Marina Café", "contact": "Lina", "phone": "+971500000003", "lang": "en"})
	if k := e.row(`SELECT status, credit_enabled FROM accounts WHERE id = 2`); k["status"] != "approved" || num(k["credit_enabled"]) != 0 {
		t.Fatalf("auto approval: %v", k)
	}
	if h := e.get("/products/1", v).Body; !strings.Contains(h, "AED\u00a0420") {
		t.Errorf("standard price: %s", visibleText(h))
	}
}
