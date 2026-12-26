package platform_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// The garage example: booking by car size with card or pay at the garage, a full slot, the workshop board moving a job
// on and proposing extra work, the customer approving it and paying the balance, cancelling with refunds, the wash
// club paying a booking, the owner cancelling and unpaid bookings expiring.
func TestGarageBookingFlow(t *testing.T) {
	e := newExampleEnv(t, "garage-uae", nil)
	home := e.get("/", "").Body
	for _, want := range []string{"Redline Garage", "Foam wash", "Polish &amp; ceramic coat", "From AED\u00a089", "/services/1", "Weekly Shine"} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	if ar := e.get("/?lang=ar", "").Body; !strings.Contains(ar, `dir="rtl"`) || !strings.Contains(ar, "ريدلاين جراج") {
		t.Error("Arabic home")
	}
	if p := e.get("/services/1", "").Body; !strings.Contains(p, "Sign in to book") || !strings.Contains(p, "AED\u00a0129") {
		t.Fatalf("service page: %s", visibleText(p))
	}

	u := "faisal@mail.ae"
	e.signup(u)
	// A day at least two days ahead, so it can still be cancelled.
	soon := time.Now().UTC().Add(4*time.Hour).AddDate(0, 0, 2).Format("2006-01-02")
	var day, slot string
	for _, m := range regexp.MustCompile(`name="date" value="([0-9-]+)"`).FindAllStringSubmatch(e.get("/services/5", u).Body, -1) {
		if m[1] >= soon {
			day = m[1]
			break
		}
	}
	if s := regexp.MustCompile(`name="time" value="([0-9:]+)"`).FindStringSubmatch(e.get("/services/5?date="+day, u).Body); s != nil {
		slot = s[1]
	}
	if day == "" || slot == "" {
		t.Fatal("no free day or time")
	}
	form := func(size, pay, car string) map[string]string {
		return map[string]string{"size": size, "date": day, "time": slot, "car": car, "plate": "dubai k 12345", "name": "Faisal", "phone": "+971500000001", "pay": pay, "lang": "en"}
	}
	if r := e.post("/services/1", u, form("suv", "card", "")); !strings.Contains(r.Location, "error_details") {
		t.Errorf("no car: %s", r.Location)
	}
	bad := form("suv", "card", "Nissan Patrol")
	bad["time"] = "03:00"
	if r := e.post("/services/1", u, bad); !strings.Contains(r.Location, "error_slot") {
		t.Errorf("closed time: %s", r.Location)
	}
	// A foam wash for an SUV paid by card.
	r := e.post("/services/1", u, form("suv", "card", "Nissan Patrol"))
	if !strings.HasPrefix(r.Location, "/_rx/pay/") || e.payAmount(r.Location, "") != 109 {
		t.Fatalf("card booking: %+v %s", r, logText(r))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if j := e.row(`SELECT status, paid, code, plate FROM jobs WHERE id = 1`); j["status"] != "booked" || num(j["paid"]) != 109 || j["code"] != "RG-1001" || j["plate"] != "DUBAI K 12345" {
		t.Fatalf("paid booking: %v", j)
	}
	// Brakes for a sedan, paid at the garage.
	r = e.post("/services/5", u, form("sedan", "garage", "Nissan Patrol"))
	if r.Location != "/jobs/2?new=1" {
		t.Fatalf("garage booking: %+v %s", r, logText(r))
	}
	if j := e.row(`SELECT status, total, paid FROM jobs WHERE id = 2`); j["status"] != "booked" || num(j["total"]) != 420 || num(j["paid"]) != 0 {
		t.Fatalf("pay at garage: %v", j)
	}
	// With one bay, the brake job (two hours) fills the time.
	e.exec(`UPDATE business SET bays = 1`)
	if r := e.post("/services/4", u, form("sedan", "garage", "Nissan Patrol")); !strings.Contains(r.Location, "error_slot") {
		t.Errorf("full time: %s", r.Location)
	}
	e.exec(`UPDATE business SET bays = 3`)

	// The workshop checks the car in and finds worn discs.
	if g := e.get("/garage?date="+day, u).Body; !strings.Contains(g, "RG-1002") || !strings.Contains(g, "Brake check") {
		t.Fatalf("board: %s", visibleText(g))
	}
	e.post("/garage/2/next", u, map[string]string{"to": "checked_in"})
	e.post("/garage/2/next", u, map[string]string{"to": "ready"}) // not the next step: ignored
	if j := e.row(`SELECT status FROM jobs WHERE id = 2`); j["status"] != "checked_in" {
		t.Fatalf("moved on: %v", j)
	}
	e.post("/garage/2/item", u, map[string]string{"name": "Front brake discs", "price": "650"})
	if c := e.get("/jobs/2", u).Body; !strings.Contains(c, "Front brake discs") || !strings.Contains(c, "Approve") {
		t.Fatalf("job card: %s", visibleText(c))
	}
	if r := e.post("/jobs/2/pay", u, nil); !strings.Contains(r.Location, "error_decide") {
		t.Errorf("paid before deciding: %s", r.Location)
	}
	e.post("/jobs/2/items/1", u, map[string]string{"decision": "approve"})
	if j := e.row(`SELECT total, extras_total FROM jobs WHERE id = 2`); num(j["total"]) != 1070 || num(j["extras_total"]) != 650 {
		t.Fatalf("approved: %v", j)
	}
	r = e.post("/jobs/2/pay", u, nil)
	if e.payAmount(r.Location, "") != 1070 {
		t.Fatalf("balance %v", e.payAmount(r.Location, ""))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if j := e.row(`SELECT paid FROM jobs WHERE id = 2`); num(j["paid"]) != 1070 {
		t.Fatalf("balance paid: %v", j)
	}

	// Cancelling the card booking two days ahead refunds it.
	e.post("/jobs/1/cancel", u, nil)
	if j := e.row(`SELECT j.status, j.paid, p.refunded FROM jobs j JOIN job_payments p ON p.job_id = j.id WHERE j.id = 1`); j["status"] != "cancelled" || num(j["paid"]) != 0 || num(j["refunded"]) != 1 {
		t.Fatalf("cancelled: %v", j)
	}

	// The wash club pays a foam wash; cancelling gives the wash back.
	sub := e.post("/club/1", u, map[string]string{"lang": "en"})
	if !strings.HasPrefix(sub.Location, "/_rx/pay/rxs_") {
		t.Fatalf("club: %+v %s", sub, logText(sub))
	}
	e.post(sub.Location, "", map[string]string{"decision": "pay"})
	if m := e.row(`SELECT status, washes_left FROM memberships WHERE id = 1`); m["status"] != "active" || num(m["washes_left"]) != 4 {
		t.Fatalf("club paid: %v", m)
	}
	if p := e.get("/services/1?date="+day, u).Body; !strings.Contains(p, `value="club"`) {
		t.Error("club wash not offered")
	}
	r = e.post("/services/1", u, form("sedan", "club", "Nissan Patrol"))
	if j := e.row(`SELECT pay_method, total, status FROM jobs WHERE id = 3`); j["pay_method"] != "club" || num(j["total"]) != 0 || j["status"] != "booked" {
		t.Fatalf("club booking: %v %+v", j, r)
	}
	if m := e.row(`SELECT washes_left FROM memberships WHERE id = 1`); num(m["washes_left"]) != 3 {
		t.Fatalf("wash used: %v", m)
	}
	e.post("/jobs/3/cancel", u, nil)
	if m := e.row(`SELECT washes_left FROM memberships WHERE id = 1`); num(m["washes_left"]) != 4 {
		t.Fatalf("wash back: %v", m)
	}
	if r := e.post("/services/4", u, form("sedan", "club", "Nissan Patrol")); !strings.Contains(r.Location, "error_club") {
		t.Errorf("club on a service it does not cover: %s", r.Location)
	}

	// Only the customer and the team see a job card.
	e.exec(`UPDATE staff SET email = 'boss@redline.ae'`)
	o := "other@mail.ae"
	e.signup(o)
	if r := e.get("/jobs/2", o); r.Status != 404 {
		t.Errorf("someone else's job card: %d", r.Status)
	}
	if r := e.get("/garage", o); r.Status != 403 {
		t.Errorf("board for a customer: %d", r.Status)
	}

	// The owner cancels the brake job in the admin panel: the card payment comes back.
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "jobs", ID: 2, Values: map[string]any{"status": "cancelled"}}}); err != nil {
		t.Fatal(err)
	}
	if p := e.row(`SELECT refunded FROM job_payments WHERE job_id = 2`); num(p["refunded"]) != 1 {
		t.Fatalf("owner cancel: %v", p)
	}

	// A card booking never paid gives its time back.
	e.post("/services/2", o, map[string]string{"size": "sedan", "date": day, "time": slot, "car": "Kia Sportage", "name": "Lina", "phone": "+971500000003", "pay": "card"})
	e.exec(`UPDATE jobs SET created_at = datetime('now', '-2 hours') WHERE id = 4`)
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Job: "expire_unpaid"}); err != nil {
		t.Fatal(err)
	}
	if j := e.row(`SELECT status FROM jobs WHERE id = 4`); j["status"] != "expired" {
		t.Fatalf("expired: %v", j)
	}
}
