package platform_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// The dental and aesthetic clinic example: whitening needs the consent box and a card deposit, a taken time is refused, a treatment plan paid in
// monthly parts books sessions without paying, cancelling refunds the deposit and gives the session back, the front desk marks
// a visit done, the check-up recall goes out, and the owner cancelling a plan refunds it.
func TestDentalBookingFlow(t *testing.T) {
	e := newExampleEnv(t, "dental-uae", nil)
	home := e.get("/", "").Body
	for _, want := range []string{"Lumen Clinic", "Calm care for a confident smile", "Dental care", "Book a visit"} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	if ar := e.get("/?lang=ar", "").Body; !strings.Contains(ar, `dir="rtl"`) || !strings.Contains(ar, "عيادة لومن") {
		t.Error("Arabic home")
	}
	if p := e.get("/treatments/2", "").Body; !strings.Contains(p, "Sign in to book") || !strings.Contains(p, "AED\u00a01200") {
		t.Fatalf("treatment page: %s", visibleText(p))
	}
	u := "mariam@mail.ae"
	e.signup(u)
	// A day at least three days ahead, so it can still be cancelled online.
	pickDay := func(id string) (string, string) {
		soon := time.Now().UTC().Add(4*time.Hour).AddDate(0, 0, 3).Format("2006-01-02")
		for _, m := range regexp.MustCompile(`name="date" value="([0-9-]+)"`).FindAllStringSubmatch(e.get("/treatments/"+id, u).Body, -1) {
			if m[1] >= soon {
				if s := regexp.MustCompile(`name="time" value="([0-9:]+)"`).FindStringSubmatch(e.get("/treatments/"+id+"?date="+m[1], u).Body); s != nil {
					return m[1], s[1]
				}
			}
		}
		t.Fatal("no free day")
		return "", ""
	}
	day, slot := pickDay("2")
	form := map[string]string{"date": day, "time": slot, "name": "Mariam", "phone": "+971500000001", "lang": "en"}
	if r := e.post("/treatments/2/book", u, form); !strings.Contains(r.Location, "error_consent") {
		t.Errorf("no consent: %s", r.Location)
	}
	form["consent"] = "yes"
	r := e.post("/treatments/2/book", u, form)
	if !strings.HasPrefix(r.Location, "/_rx/pay/") || e.payAmount(r.Location, "") != 300 {
		t.Fatalf("deposit: %+v %s", r, logText(r))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if k := e.row(`SELECT status, code, paid, consent_at FROM appointments WHERE id = 1`); k["status"] != "booked" || k["code"] != "LC-1001" || num(k["paid"]) != 300 || k["consent_at"] == "" {
		t.Fatalf("booked: %v", k)
	}
	e.exec(`UPDATE business SET chairs = 1`)
	if r := e.post("/treatments/2/book", u, form); !strings.Contains(r.Location, "error_slot") {
		t.Errorf("taken time: %s", r.Location)
	}
	e.exec(`UPDATE business SET chairs = 3`)

	// The glow plan in three monthly parts, then a facial booked with a plan session.
	r = e.post("/plans/2/buy", u, map[string]string{"plan": "split", "lang": "en"})
	if !strings.HasPrefix(r.Location, "/_rx/pay/") || e.payAmount(r.Location, "") != 1100 {
		t.Fatalf("plan part 1: %+v %s", r, logText(r))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if k := e.row(`SELECT status, sessions_left, paid_parts, started_on FROM patient_plans WHERE id = 1`); k["status"] != "active" || num(k["sessions_left"]) != 6 || num(k["paid_parts"]) != 1 || k["started_on"] == "" {
		t.Fatalf("plan: %v", k)
	}
	fd, fs := pickDay("4")
	if r := e.post("/treatments/4/book", u, map[string]string{"date": fd, "time": fs, "pay": "plan", "name": "Mariam", "phone": "+971500000001"}); !strings.HasPrefix(r.Location, "/me?saved=booked") {
		t.Fatalf("plan session: %+v %s", r, logText(r))
	}
	if k := e.row(`SELECT a.pay_method, a.price, a.status, p.sessions_left FROM appointments a JOIN patient_plans p ON p.id = a.plan_id WHERE a.id = 2`); k["pay_method"] != "plan" || num(k["price"]) != 0 || k["status"] != "booked" || num(k["sessions_left"]) != 5 {
		t.Fatalf("plan booking: %v", k)
	}
	me := e.get("/me", u).Body
	for _, want := range []string{"Teeth whitening", "Signature hydrating facial", "5 of 6 sessions left", "1 of 3 paid", "Pay AED\u00a01100"} {
		if !strings.Contains(me, want) {
			t.Errorf("my visits lack %q: %s", want, visibleText(me))
		}
	}
	r = e.post("/my-plans/1/pay", u, map[string]string{"lang": "en"})
	if !strings.HasPrefix(r.Location, "/_rx/pay/") || e.payAmount(r.Location, "") != 1100 {
		t.Fatalf("plan part 2: %+v %s", r, logText(r))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})

	// Cancelling: the deposit comes back, and the plan session too.
	e.post("/appointments/1/cancel", u, map[string]string{"lang": "en"})
	e.post("/appointments/2/cancel", u, map[string]string{"lang": "en"})
	if k := e.row(`SELECT a.status, a.paid, d.refunded FROM appointments a JOIN appt_payments d ON d.appointment_id = a.id WHERE a.id = 1`); k["status"] != "cancelled" || num(k["paid"]) != 0 || num(k["refunded"]) != 1 {
		t.Fatalf("deposit refund: %v", k)
	}
	if k := e.row(`SELECT sessions_left, paid_parts FROM patient_plans WHERE id = 1`); num(k["sessions_left"]) != 6 || num(k["paid_parts"]) != 2 {
		t.Fatalf("session back: %v", k)
	}

	// A check-up: the desk marks it arrived and done; six months later the recall email goes out.
	cd, cs := pickDay("1")
	r = e.post("/treatments/1/book", u, map[string]string{"date": cd, "time": cs, "name": "Mariam", "phone": "+971500000001"})
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if p := e.get("/desk?date="+cd, u).Body; !strings.Contains(p, "Check-up &amp; hygiene clean") || !strings.Contains(p, "Mariam") {
		t.Fatalf("desk: %s", visibleText(p))
	}
	e.post("/desk/3/status", u, map[string]string{"status": "arrived"})
	e.post("/desk/3/status", u, map[string]string{"status": "done"})
	if k := e.row(`SELECT status FROM appointments WHERE id = 3`); k["status"] != "done" {
		t.Fatalf("desk status: %v", k)
	}
	e.exec(`UPDATE appointments SET date = ? WHERE id = 3`, time.Now().UTC().AddDate(0, -7, 0).Format("2006-01-02"))
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Job: "daily"}); err != nil {
		t.Fatal(err)
	}
	if k := e.row(`SELECT recalled FROM appointments WHERE id = 3`); num(k["recalled"]) != 1 {
		t.Fatalf("recall: %v", k)
	}

	// The owner cancels the plan: both parts go back.
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "patient_plans", ID: 1, Values: map[string]any{"status": "cancelled"}}}); err != nil {
		t.Fatal(err)
	}
	if k := e.row(`SELECT COUNT(*) AS n FROM plan_payments WHERE patient_plan_id = 1 AND refunded = 1`); num(k["n"]) != 2 {
		t.Fatalf("plan refund: %v", k)
	}
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Job: "hourly"}); err != nil {
		t.Fatal(err)
	}
}
