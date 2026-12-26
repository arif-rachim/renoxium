package platform_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// The laundry example: the price list, pickup windows, orders priced on the server (cash, card with express),
// the staff board moving an order on, cancelling with refunds, and a monthly bag plan paying bag items.
func TestLaundryOrderFlow(t *testing.T) {
	e := newExampleEnv(t, "laundry-uae", nil)
	tomorrow := time.Now().UTC().Add(4*time.Hour).AddDate(0, 0, 1).Format("2006-01-02")
	home := e.get("/", "").Body
	for _, want := range []string{"Fold &amp; Co.", "Laundry, handled.", "We pick up. You relax.", "AED\u00a075", "Kandura", "AED 18.00", "per item",
		`data-item="1"`, "Express: back the next day for &#43;50%"} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	if ar := e.get("/?lang=ar", "").Body; !strings.Contains(ar, `dir="rtl"`) || !strings.Contains(ar, "غسيلك، علينا.") || !strings.Contains(ar, "كندورة") {
		t.Error("Arabic home")
	}
	var slots struct {
		Windows []struct {
			Start string `json:"start"`
			Left  int    `json:"left"`
		} `json:"windows"`
	}
	if err := json.Unmarshal([]byte(e.get("/api/slots?date="+tomorrow, "").Body), &slots); err != nil || len(slots.Windows) != 7 || slots.Windows[0].Start != "08:00" || slots.Windows[0].Left != 6 {
		t.Fatalf("windows: %v %+v", err, slots)
	}
	if s := e.get("/plans", "").Body; !strings.Contains(s, "Monthly bag plans") || !strings.Contains(s, "AED\u00a0259") || !strings.Contains(s, "Sign in to start") {
		t.Error("plans page")
	}
	if s := e.get("/order", "").Body; !strings.Contains(s, "Dubai Marina") || !strings.Contains(s, "Sign in to book") || !strings.Contains(s, `id="order-data"`) {
		t.Error("order page signed out")
	}

	u := "maya@mail.ae"
	e.signup(u)
	order := func(basket, zone, slot, payment string, extra map[string]string) platform.TestResponse {
		f := map[string]string{"basket": basket, "zone": zone, "date": tomorrow, "slot": slot, "name": "Maya", "phone": "+971501112233", "address": "Marina Gate 2", "flat": "1204", "payment": payment, "lang": "en"}
		for k, v := range extra {
			f[k] = v
		}
		return e.post("/order", u, f)
	}
	// Prices come from the database: 2 bags and 3 shirts are AED 186, over AED 150 so pickup is free.
	r := order(`[{"id":1,"qty":2},{"id":4,"qty":3}]`, "1", "08:00", "cash", nil)
	if !strings.Contains(r.Location, "/orders/1?placed=1") {
		t.Fatalf("cash order: %+v", r)
	}
	if o := e.row(`SELECT status, total, delivery_fee, bag_code, delivery_date, items_count FROM orders WHERE id = 1`); o["status"] != "scheduled" || num(o["total"]) != 186 || num(o["delivery_fee"]) != 0 || o["bag_code"] != "FC-1001" || num(o["items_count"]) != 5 {
		t.Fatalf("order 1: %v", o)
	}
	if s := e.get("/orders/1?placed=1", u).Body; !strings.Contains(s, "FC-1001") || !strings.Contains(s, "Pickup booked") || !strings.Contains(s, "2 × Wash &amp; fold bag") || !strings.Contains(s, "AED 186.00") {
		t.Errorf("order page: %s", visibleText(s))
	}
	for _, bad := range []struct{ basket, err string }{{`[{"id":4,"qty":1}]`, "error_minimum"}, {`[{"id":99,"qty":1}]`, "error_basket"}, {`[{"id":4,"qty":0}]`, "error_basket"}, {`nope`, "error_basket"}} {
		if r := order(bad.basket, "1", "08:00", "cash", nil); !strings.Contains(r.Location, bad.err) {
			t.Errorf("%s: %s", bad.basket, r.Location)
		}
	}
	if r := order(`[{"id":1,"qty":1}]`, "1", "07:00", "cash", nil); !strings.Contains(r.Location, "error_slot") {
		t.Errorf("unknown window: %s", r.Location)
	}
	// Card with express: 2 kanduras + a bag = 111, express +50% = 55.50, Marina AED 10 = 176.50.
	r = order(`[{"id":6,"qty":2},{"id":1,"qty":1}]`, "1", "10:00", "card", map[string]string{"express": "1"})
	if !strings.HasPrefix(r.Location, "/_rx/pay/") {
		t.Fatalf("card order: %+v", r)
	}
	if got := e.payAmount(r.Location, ""); got != 176.5 {
		t.Fatalf("charged %v", got)
	}
	if o := e.row(`SELECT status FROM orders WHERE id = 2`); o["status"] != "pending" {
		t.Fatalf("before paying: %v", o)
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if o := e.row(`SELECT status, paid, express, delivery_date, pickup_date FROM orders WHERE id = 2`); o["status"] != "scheduled" || num(o["paid"]) != 1 || num(o["express"]) != 1 || o["delivery_date"] == o["pickup_date"] {
		t.Fatalf("order 2 paid: %v", o)
	}
	// The staff board moves order 1 on; the customer sees it.
	if b := e.get("/board", u).Body; !strings.Contains(b, "FC-1001") || !strings.Contains(b, `action="/board/1/next"`) {
		t.Fatalf("board: %s", visibleText(b))
	}
	e.post("/board/1/next", u, map[string]string{"from": "scheduled"})
	e.post("/board/1/next", u, map[string]string{"from": "scheduled"}) // a second click from an old screen does nothing
	if o := e.row(`SELECT status FROM orders WHERE id = 1`); o["status"] != "picked_up" {
		t.Fatalf("after the board: %v", o)
	}
	if s := e.get("/orders/1", u).Body; !strings.Contains(s, `id="status">Picked up<`) || strings.Contains(s, "Cancel pickup") {
		t.Error("customer sees the new step, and can no longer cancel")
	}
	if r := e.post("/orders/1/cancel", u, nil); r.Status != 303 {
		t.Fatalf("cancel after pickup: %d", r.Status)
	}
	if o := e.row(`SELECT status FROM orders WHERE id = 1`); o["status"] != "picked_up" {
		t.Fatalf("cancelled after pickup: %v", o)
	}
	// Cancelling the paid card order refunds it.
	e.post("/orders/2/cancel", u, nil)
	if o := e.row(`SELECT status, refunded FROM orders WHERE id = 2`); o["status"] != "cancelled" || num(o["refunded"]) != 176.5 {
		t.Fatalf("card order cancelled: %v", o)
	}
	// Someone else's order is not shown.
	e.signup("other@mail.ae")
	if s := e.get("/orders/1", "other@mail.ae"); s.Status != 404 {
		t.Errorf("other customer's order: %d", s.Status)
	}

	// A monthly plan of 4 bags.
	sub := e.post("/plans/1/subscribe", u, map[string]string{"lang": "en"})
	if !strings.HasPrefix(sub.Location, "/_rx/pay/rxs_") {
		t.Fatalf("subscribe: %+v", sub)
	}
	e.post(sub.Location, "", map[string]string{"decision": "pay"})
	if s := e.row(`SELECT status, bags_left FROM subscriptions WHERE id = 1`); s["status"] != "active" || num(s["bags_left"]) != 4 {
		t.Fatalf("plan after paying: %v", s)
	}
	if s := e.get("/order", u).Body; !strings.Contains(s, "Use my plan bags") || !strings.Contains(s, "4 of 4 bags left this month") {
		t.Error("order page offers the plan")
	}
	// Three bags with the plan: all covered, nothing to pay and no fee.
	r = order(`[{"id":1,"qty":3}]`, "6", "12:00", "card", map[string]string{"plan": "1"})
	if !strings.Contains(r.Location, "/orders/3?placed=1") {
		t.Fatalf("plan order: %+v", r)
	}
	if o := e.row(`SELECT payment_method, total, bags_used, status FROM orders WHERE id = 3`); o["payment_method"] != "plan" || num(o["total"]) != 0 || num(o["bags_used"]) != 3 || o["status"] != "scheduled" {
		t.Fatalf("plan order: %v", o)
	}
	// Two more bags than are left: one from the plan, one paid in cash (75 + Ranches fee 20).
	r = order(`[{"id":1,"qty":2}]`, "6", "12:00", "cash", map[string]string{"plan": "1"})
	if o := e.row(`SELECT payment_method, total, bags_used FROM orders WHERE id = 4`); o["payment_method"] != "cash" || num(o["total"]) != 95 || num(o["bags_used"]) != 1 {
		t.Fatalf("partly from the plan: %v %+v", o, r)
	}
	if r := order(`[{"id":1,"qty":1}]`, "6", "12:00", "cash", map[string]string{"plan": "1"}); !strings.Contains(r.Location, "error_plan") {
		t.Fatalf("no bags left: %s", r.Location)
	}
	// Cancelling gives the plan bags back; the owner cancelling in the admin panel too.
	e.post("/orders/3/cancel", u, nil)
	if s := e.row(`SELECT bags_left FROM subscriptions WHERE id = 1`); num(s["bags_left"]) != 3 {
		t.Fatalf("bags after cancelling: %v", s)
	}
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "orders", ID: 4, Values: map[string]any{"status": "cancelled"}}}); err != nil {
		t.Fatal(err)
	}
	if s := e.row(`SELECT bags_left FROM subscriptions WHERE id = 1`); num(s["bags_left"]) != 4 {
		t.Fatalf("bags after the owner cancelled: %v", s)
	}
	// A new month refills the bags.
	e.exec(`UPDATE subscriptions SET bags_left = 1`)
	e.post(sub.Location, "", map[string]string{"decision": "renew"})
	if s := e.get("/plans/mine", u).Body; !strings.Contains(s, "4 of 4 bags left this month") || !strings.Contains(s, "Renews on") {
		t.Errorf("plan page after renewal: %s", visibleText(s))
	}
	e.post("/plans/mine/cancel", u, map[string]string{"lang": "en"})
	if s := e.row(`SELECT ending, status FROM subscriptions WHERE id = 1`); num(s["ending"]) != 1 || s["status"] != "active" {
		t.Fatalf("plan stopping at month end: %v", s)
	}
	if s := e.get("/orders/1/receipt", u).Body; !strings.Contains(s, "Fold and Co Laundry LLC") || !strings.Contains(s, "FC-1001") {
		t.Error("receipt")
	}
}
