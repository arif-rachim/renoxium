package platform_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// The spa example: the home page and a service, then a package bought by card,
// a session booked with it (nothing to pay), the session given back when the
// booking is cancelled by the client or in the admin panel, and a package that
// has run out.
func TestSalonPackagesFlow(t *testing.T) {
	e := newExampleEnv(t, "salon-uae", nil)
	tomorrow := time.Now().UTC().Add(4*time.Hour).AddDate(0, 0, 1).Format("2006-01-02")
	home := e.get("/", "").Body
	for _, want := range []string{"Reyan Spa", "Slow hands, warm stones and quiet hours", "Welcome to Reyan", "Our rituals", `href="/s/8"`, "Hot stone massage",
		"Blow-dry five", "You save AED\u00a0100", `class="ghost"`, `id="palm"`, "Meet your therapists", "Hala"} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	if ar := e.get("/?lang=ar", "").Body; !strings.Contains(ar, `dir="rtl"`) || !strings.Contains(ar, "ريان سبا") || !strings.Contains(ar, "طقوسنا") {
		t.Error("Arabic home")
	}
	if s := e.get("/s/1", "").Body; !strings.Contains(s, "Blow-dry five") || !strings.Contains(s, `action="/book"`) {
		t.Error("service page offers its package")
	}

	guest := "sara@mail.ae"
	e.signup(guest)
	book := func(payment, clock string) platform.TestResponse {
		return e.post("/book", guest, map[string]string{"service": "1", "staff": "", "date": tomorrow, "time": clock, "name": "Sara", "phone": "+971501234567", "payment": payment, "lang": "en"})
	}
	// Without a package, Use my package is refused.
	if r := book("package", "11:00"); !strings.Contains(r.Location, "error=error_package") {
		t.Fatalf("package without one: %s", r.Location)
	}
	if s := e.get("/packages", guest).Body; !strings.Contains(s, `action="/packages/1/buy"`) || !strings.Contains(s, "AED 100.00 per session") {
		t.Fatalf("packages page: %s", visibleText(s))
	}
	r := e.post("/packages/1/buy", guest, map[string]string{"name": "Sara", "phone": "+971501234567", "lang": "en"})
	if r.Status != 303 || !strings.HasPrefix(r.Location, "/_rx/pay/") {
		t.Fatalf("buy: %d %s", r.Status, r.Location)
	}
	if got := e.payAmount(r.Location, ""); got != 500 {
		t.Fatalf("charged %v", got)
	}
	if paid := e.post(r.Location, "", map[string]string{"decision": "pay"}); paid.Location != "/packages/mine?bought=1" {
		t.Fatalf("after paying: %+v", paid)
	}
	if c := e.row(`SELECT status, used, expires FROM client_packages WHERE id = 1`); c["status"] != "active" || num(c["used"]) != 0 || c["expires"] == "" {
		t.Fatalf("package after paying: %v", c)
	}
	if s := e.get("/packages/mine?bought=1", guest).Body; !strings.Contains(s, "Your package is ready") || !strings.Contains(s, "5 of 5 sessions left") {
		t.Error("my packages")
	}
	if s := e.get("/s/1", guest).Body; !strings.Contains(s, "Use my package") || !strings.Contains(s, `value="package" checked`) {
		t.Error("service page offers the package as payment")
	}

	// A session from the package: confirmed with nothing to pay.
	r = book("package", "11:00")
	if r.Status != 303 || !strings.Contains(r.Location, "/bookings/1?placed=1") {
		t.Fatalf("book with package: %d %s", r.Status, r.Location)
	}
	if o := e.row(`SELECT status, payment_method, credit_id, deposit_due FROM bookings WHERE id = 1`); o["status"] != "confirmed" || o["payment_method"] != "package" || num(o["credit_id"]) != 1 || num(o["deposit_due"]) != 0 {
		t.Fatalf("booking 1: %v", o)
	}
	if s := e.get("/bookings/1?placed=1", guest).Body; !strings.Contains(s, "Paid with a package") || !strings.Contains(s, "AED 0.00") {
		t.Error("booking page")
	}
	if c := e.row(`SELECT used FROM client_packages WHERE id = 1`); num(c["used"]) != 1 {
		t.Fatalf("used after booking: %v", c)
	}
	// The client cancels: the session comes back.
	if r := e.post("/bookings/1/cancel", guest, map[string]string{"lang": "en"}); r.Status != 303 {
		t.Fatalf("cancel: %d", r.Status)
	}
	if c := e.row(`SELECT used FROM client_packages WHERE id = 1`); num(c["used"]) != 0 {
		t.Fatalf("used after cancelling: %v", c)
	}
	// The owner cancels in the admin panel: the session comes back too.
	book("package", "12:00")
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "bookings", ID: 2, Values: map[string]any{"status": "cancelled"}}}); err != nil {
		t.Fatal(err)
	}
	if c := e.row(`SELECT used FROM client_packages WHERE id = 1`); num(c["used"]) != 0 {
		t.Fatalf("used after the owner cancelled: %v", c)
	}
	// Five sessions, then the package is used up.
	for i, clock := range []string{"13:00", "14:00", "15:00", "16:00", "17:00"} {
		if r := book("package", clock); !strings.Contains(r.Location, "placed=1") {
			t.Fatalf("session %d: %s", i+1, r.Location)
		}
	}
	if r := book("package", "18:00"); !strings.Contains(r.Location, "error=error_package") {
		t.Fatalf("sixth session: %s", r.Location)
	}
	if s := e.get("/packages/mine", guest).Body; !strings.Contains(s, "All sessions used") {
		t.Error("used-up package")
	}
	// Paying at the venue still works.
	if r := book("venue", "18:00"); !strings.Contains(r.Location, "placed=1") {
		t.Fatalf("venue booking: %s", r.Location)
	}
	if s := e.get("/bookings/8/receipt", guest).Body; !strings.Contains(s, "Blow-dry") {
		t.Error("receipt")
	}
}
