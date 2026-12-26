package platform_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// The catering example: a menu built per guest, a tasting credited against the deposit, the deposit that holds the
// date, the balance, a full day, the kitchen list, cancelling with refunds (by the customer and by the owner) and
// unpaid quotes expiring.
func TestCateringEventFlow(t *testing.T) {
	e := newExampleEnv(t, "catering-uae", nil)
	day := func(n int) string { return time.Now().UTC().Add(4*time.Hour).AddDate(0, 0, n).Format("2006-01-02") }
	home := e.get("/", "").Body
	for _, want := range []string{"Majlis Table", "Food that gathers people", "Office Lunch", "Majlis Gathering", "Grand Feast", "AED\u00a095 a guest", "Taste it first", "/menus/2"} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	if ar := e.get("/?lang=ar", "").Body; !strings.Contains(ar, `dir="rtl"`) || !strings.Contains(ar, "مائدة المجلس") {
		t.Error("Arabic home")
	}
	if m := e.get("/menus/2", "").Body; !strings.Contains(m, "Lamb mandi") || !strings.Contains(m, "Choose 3") || !strings.Contains(m, "Sign in to get your quote") {
		t.Fatalf("menu page: %s", visibleText(m))
	}

	// A tasting for two, paid by card: its price comes off the next deposit.
	a := "mariam@mail.ae"
	e.signup(a)
	slot := regexp.MustCompile(`name="slot" value="([0-9-]+ [0-9:]+)" required>`).FindStringSubmatch(e.get("/tasting", a).Body)
	if slot == nil {
		t.Fatal("no tasting slot")
	}
	r := e.post("/tasting", a, map[string]string{"slot": slot[1], "name": "Mariam", "phone": "+971500000001", "lang": "en"})
	if !strings.HasPrefix(r.Location, "/_rx/pay/") || e.payAmount(r.Location, "") != 150 {
		t.Fatalf("tasting checkout: %+v", r)
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if x := e.row(`SELECT status, paid FROM tastings WHERE id = 1`); x["status"] != "booked" || num(x["paid"]) != 1 {
		t.Fatalf("tasting: %v", x)
	}

	// Building the menu: the server checks every rule.
	form := func(date, guests, dishes string) map[string]string {
		return map[string]string{"date": date, "time": "19:00", "guests": guests, "dishes": dishes, "extras": "2", "zone": "2", "address": "Villa 12, Al Khan", "name": "Mariam", "phone": "+971500000001", "lang": "en"}
	}
	for _, c := range []struct {
		f    map[string]string
		want string
	}{
		{form(day(10), "30", "1,2,8,10,15,16"), "error_dishes"},
		{form(day(10), "12", "1,2,6,8,10,15,16"), "error_guests"},
		{form(day(1), "30", "1,2,6,8,10,15,16"), "error_notice"},
	} {
		if r := e.post("/menus/2", a, c.f); !strings.Contains(r.Location, c.want) {
			t.Errorf("want %s, got %s", c.want, r.Location)
		}
	}
	r = e.post("/menus/2", a, form(day(10), "30", "1,2,6,8,10,15,16"))
	if r.Location != "/quotes/1?new=1" {
		t.Fatalf("quote: %+v %s", r, logText(r))
	}
	// 95 + 4 (kibbeh) + 12 (mandi) + 5 (kunafa) = 116 a guest × 30 = 3480, coffee 8 × 30 = 240, Sharjah 150: 3870; 30% = 1161 less the tasting.
	if q := e.row(`SELECT total, deposit, tasting_credit, per_guest, status FROM quotes WHERE id = 1`); num(q["total"]) != 3870 || num(q["deposit"]) != 1011 || num(q["tasting_credit"]) != 150 || num(q["per_guest"]) != 116 || q["status"] != "pending" {
		t.Fatalf("priced: %v", q)
	}
	page := e.get("/quotes/1", a).Body
	for _, want := range []string{"MT-1001", "Waiting for deposit", "Pay deposit AED 1011.00", "Lamb mandi", "AED 3870.00", "Tasting credit"} {
		if !strings.Contains(page, want) {
			t.Errorf("quote page lacks %q", want)
		}
	}
	r = e.post("/quotes/1/pay", a, map[string]string{"lang": "en"})
	if e.payAmount(r.Location, "") != 1011 {
		t.Fatalf("deposit charged %v", e.payAmount(r.Location, ""))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if q := e.row(`SELECT status, deposit_paid FROM quotes WHERE id = 1`); q["status"] != "confirmed" || num(q["deposit_paid"]) != 1 {
		t.Fatalf("deposit: %v", q)
	}
	// The day is now full for a second customer.
	e.exec(`UPDATE business SET events_per_day = 1`)
	b := "omar@mail.ae"
	e.signup(b)
	if r := e.post("/menus/1", b, map[string]string{"date": day(10), "time": "12:00", "guests": "15", "dishes": "1,8,9,17", "zone": "1", "address": "DIFC", "name": "Omar", "phone": "+971500000002"}); !strings.Contains(r.Location, "error_full") {
		t.Fatalf("full day: %s", r.Location)
	}
	// The balance.
	r = e.post("/quotes/1/pay", a, nil)
	if e.payAmount(r.Location, "") != 2709 {
		t.Fatalf("balance charged %v", e.payAmount(r.Location, ""))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if q := e.row(`SELECT status FROM quotes WHERE id = 1`); q["status"] != "paid" {
		t.Fatalf("balance: %v", q)
	}
	if k := e.get("/kitchen", b).Body; !strings.Contains(k, "MT-1001") || !strings.Contains(k, "Lamb mandi") {
		t.Fatalf("kitchen: %s", visibleText(k))
	}
	if m := e.get("/menus/2?again=1", a).Body; !strings.Contains(m, `value="10" data-extra="12" checked`) || !strings.Contains(m, `value="Villa 12, Al Khan"`) {
		t.Error("order again does not start from the earlier event")
	}
	// Ten days ahead, more than the seven-day window: the customer cancels and both payments come back, with the tasting credit.
	e.post("/quotes/1/cancel", a, nil)
	if q := e.row(`SELECT status, deposit_paid, balance_paid, refunded FROM quotes WHERE id = 1`); q["status"] != "cancelled" || num(q["deposit_paid"]) != 0 || num(q["balance_paid"]) != 0 || num(q["refunded"]) != 1 {
		t.Fatalf("cancelled: %v", q)
	}
	if x := e.row(`SELECT credit_quote_id FROM tastings WHERE id = 1`); x["credit_quote_id"] != nil {
		t.Fatalf("tasting credit not freed: %v", x)
	}
	// The owner cancels a confirmed event in the admin panel: refunded.
	e.exec(`UPDATE business SET events_per_day = 4`)
	r = e.post("/menus/1", b, map[string]string{"date": day(12), "time": "12:00", "guests": "15", "dishes": "1,8,9,17", "zone": "1", "address": "DIFC", "name": "Omar", "phone": "+971500000002"})
	r = e.post(strings.SplitN(r.Location, "?", 2)[0]+"/pay", b, nil)
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "quotes", ID: 2, Values: map[string]any{"status": "cancelled"}}}); err != nil {
		t.Fatal(err)
	}
	if q := e.row(`SELECT deposit_paid, refunded FROM quotes WHERE id = 2`); num(q["deposit_paid"]) != 0 || num(q["refunded"]) != 1 {
		t.Fatalf("owner cancel: %v", q)
	}
	// An unpaid quote stops holding its date after a day.
	e.post("/menus/1", b, map[string]string{"date": day(14), "time": "12:00", "guests": "15", "dishes": "1,8,9,17", "zone": "1", "address": "DIFC", "name": "Omar", "phone": "+971500000002"})
	e.exec(`UPDATE quotes SET created_at = datetime('now', '-2 days') WHERE id = 3`)
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Job: "expire_unpaid"}); err != nil {
		t.Fatal(err)
	}
	if q := e.row(`SELECT status FROM quotes WHERE id = 3`); q["status"] != "expired" {
		t.Fatalf("expired: %v", q)
	}
}
