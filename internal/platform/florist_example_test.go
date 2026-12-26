package platform_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// The florist example: a grand bouquet in the paid exact-hour slot is paid by card with an anonymous card, a full slot is refused,
// the studio takes it to delivered, a gift cancelled before the day is refunded, an unpaid order lapses, a saved date is reminded once,
// and the owner cancelling a paid gift refunds it.
func TestFloristOrderFlow(t *testing.T) {
	e := newExampleEnv(t, "florist-uae", nil)
	home := e.get("/", "").Body
	for _, want := range []string{"Violette", "Lilac Dream", "What is the moment?", "Same-day flowers, Dubai"} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	if ar := e.get("/?lang=ar", "").Body; !strings.Contains(ar, `dir="rtl"`) || !strings.Contains(ar, "فيوليت") {
		t.Error("Arabic home")
	}
	if p := e.get("/products/1", "").Body; !strings.Contains(p, "Sign in to send it") || !strings.Contains(p, "AED\u00a0295") {
		t.Fatalf("product signed out: %s", visibleText(p))
	}
	dubai := time.Now().UTC().Add(4 * time.Hour)
	tomorrow := dubai.AddDate(0, 0, 1).Format("2006-01-02")
	u := "sara@mail.ae"
	e.signup(u)
	if p := e.get("/products/1", u).Body; !strings.Contains(p, `value="`+tomorrow+`"`) || !strings.Contains(p, "Exact hour") {
		t.Fatalf("order form: %s", visibleText(p))
	}
	form := map[string]string{"size": "grand", "date": tomorrow, "slot": "4", "recipient": "Noor", "recipient_phone": "+971500000010", "area": "JLT",
		"address": "Cluster D, flat 1204", "message": "Happy birthday!", "card_lang": "en", "anonymous": "1", "sender": "Sara", "sender_phone": "+971500000011"}
	bad := map[string]string{"date": tomorrow, "slot": "1", "recipient": "Noor"}
	if r := e.post("/products/1/order", u, bad); !strings.Contains(r.Location, "error_details") {
		t.Errorf("missing details: %s", r.Location)
	}
	r := e.post("/products/1/order", u, form)
	if !strings.HasPrefix(r.Location, "/_rx/pay/") || e.payAmount(r.Location, "") != 490 {
		t.Fatalf("grand order: %+v %s", r, logText(r))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if k := e.row(`SELECT status, code, paid, anonymous FROM orders WHERE id = 1`); k["status"] != "confirmed" || k["code"] != "VF-1001" || num(k["paid"]) != 490 || num(k["anonymous"]) != 1 {
		t.Fatalf("confirmed: %v", k)
	}
	if o := e.get("/orders/1", u).Body; !strings.Contains(o, "Happy birthday!") || !strings.Contains(o, "Someone who cares") {
		t.Errorf("order page: %s", visibleText(o))
	}
	e.exec(`UPDATE slots SET capacity = 1 WHERE id = 4`)
	if r := e.post("/products/2/order", u, form); !strings.Contains(r.Location, "error_slot") {
		t.Errorf("full slot: %s", r.Location)
	}

	// The studio takes it from confirmed to delivered.
	if d := e.get("/desk?date="+tomorrow, u).Body; !strings.Contains(d, "VF-1001") || !strings.Contains(d, "Happy birthday!") {
		t.Fatalf("desk: %s", visibleText(d))
	}
	for _, s := range []string{"preparing", "out", "delivered"} {
		e.post("/desk/1/status", u, map[string]string{"status": s})
	}
	if k := e.row(`SELECT status FROM orders WHERE id = 1`); k["status"] != "delivered" {
		t.Fatalf("studio: %v", k)
	}

	// A classic gift cancelled the day before is refunded.
	form["size"], form["slot"], form["anonymous"] = "classic", "1", ""
	r = e.post("/products/4/order", u, form)
	if !strings.HasPrefix(r.Location, "/_rx/pay/") || e.payAmount(r.Location, "") != 245 {
		t.Fatalf("classic order: %+v %s", r, logText(r))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	e.post("/orders/2/cancel", u, nil)
	if k := e.row(`SELECT o.status, o.paid, p.refunded FROM orders o JOIN order_payments p ON p.order_id = o.id WHERE o.id = 2`); k["status"] != "cancelled" || num(k["paid"]) != 0 || num(k["refunded"]) != 1 {
		t.Fatalf("cancel refund: %v", k)
	}

	// An unpaid order lapses.
	if r := e.post("/products/3/order", u, form); !strings.HasPrefix(r.Location, "/_rx/pay/") {
		t.Fatalf("order 3: %+v", r)
	}
	e.exec(`UPDATE orders SET created_at = datetime('now', '-2 hours') WHERE id = 3`)
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Job: "hourly"}); err != nil {
		t.Fatal(err)
	}
	if k := e.row(`SELECT status FROM orders WHERE id = 3`); k["status"] != "expired" {
		t.Fatalf("lapsed: %v", k)
	}

	// A date five days ahead is reminded once.
	soon := dubai.AddDate(0, 0, 5)
	if r := e.post("/dates", u, map[string]string{"name": "Mum", "occasion": "birthday", "day": strconv.Itoa(soon.Day()), "month": strconv.Itoa(int(soon.Month()))}); !strings.Contains(r.Location, "saved=added") {
		t.Fatalf("date: %+v %s", r, logText(r))
	}
	for i := 0; i < 2; i++ {
		res, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Job: "daily"})
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"1 reminders", "0 reminders"}[i]
		if !strings.Contains(res.Body, want) {
			t.Errorf("daily run %d: %s", i, res.Body)
		}
	}
	if d := e.get("/dates", u).Body; !strings.Contains(d, "Mum") {
		t.Error("dates page lacks Mum")
	}

	// The owner cancelling a paid gift refunds it.
	r = e.post("/products/5/order", u, form)
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "orders", ID: 4, Values: map[string]any{"status": "cancelled"}}}); err != nil {
		t.Fatal(err)
	}
	if k := e.row(`SELECT o.paid, p.refunded FROM orders o JOIN order_payments p ON p.order_id = o.id WHERE o.id = 4`); num(k["paid"]) != 0 || num(k["refunded"]) != 1 {
		t.Fatalf("owner cancel: %v", k)
	}
}
