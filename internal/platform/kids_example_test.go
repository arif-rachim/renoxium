package platform_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// The kids example: enrolling a new child in two monthly instalments, the age and duplicate checks, paying the second
// instalment, a full club with a waitlist that is offered the freed place, a paid trial class, the classroom marking
// arrival and a pick-up only by a listed person, a shared moment, and the owner cancelling with refunds.
func TestKidsEnrolmentFlow(t *testing.T) {
	e := newExampleEnv(t, "kids-uae", nil)
	home := e.get("/", "").Body
	for _, want := range []string{"Little Meadow", "Book a free trial", "Grow kind", "Spring term starts"} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	if ar := e.get("/?lang=ar", "").Body; !strings.Contains(ar, `dir="rtl"`) || !strings.Contains(ar, "ليتل ميدو") {
		t.Error("Arabic home")
	}
	if p := e.get("/programs/3", "").Body; !strings.Contains(p, "Sign in to enrol") || !strings.Contains(p, "12 places left") || !strings.Contains(p, "AED\u00a01450") {
		t.Fatalf("programme page: %s", visibleText(p))
	}
	now := time.Now().UTC()
	start := now.AddDate(0, 0, 20)
	e.exec(`UPDATE business SET term_start = ?, term_end = ?`, start.Format("2006-01-02"), start.AddDate(0, 3, 0).Format("2006-01-02"))
	born := func(years int) string { return start.AddDate(-years, -2, 0).Format("2006-01-02") }

	u := "hana@mail.ae"
	e.signup(u)
	form := func(child, name, birth, plan string) map[string]string {
		return map[string]string{"child": child, "child_name": name, "birth_date": birth, "pickup": "Grandma Noor\nAli Driver", "allergies": "nuts", "name": "Hana", "phone": "+971500000001", "plan": plan, "lang": "en"}
	}
	if r := e.post("/programs/3/enrol", u, form("new", "Baby", born(2), "full")); !strings.Contains(r.Location, "error_age") {
		t.Errorf("too young for art club: %s", r.Location)
	}
	if r := e.post("/programs/3/enrol", u, form("new", "", "", "full")); !strings.Contains(r.Location, "error_child") {
		t.Errorf("no child: %s", r.Location)
	}
	// Lily (6) joins the art club, paying in two parts: AED 725 now.
	r := e.post("/programs/3/enrol", u, form("new", "Lily", born(6), "split"))
	if !strings.HasPrefix(r.Location, "/_rx/pay/") || e.payAmount(r.Location, "") != 725 {
		t.Fatalf("first instalment: %+v %s", r, logText(r))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if k := e.row(`SELECT status, code, parts, paid_parts, paid FROM enrolments WHERE id = 1`); k["status"] != "enrolled" || k["code"] != "LM-1001" || num(k["parts"]) != 2 || num(k["paid_parts"]) != 1 || num(k["paid"]) != 725 {
		t.Fatalf("enrolled: %v", k)
	}
	if r := e.post("/programs/3/enrol", u, form("1", "", "", "full")); !strings.Contains(r.Location, "error_dup") {
		t.Errorf("enrolled twice: %s", r.Location)
	}
	fam := e.get("/family", u).Body
	for _, want := range []string{"Lily", "1 of 2 paid", "Grandma Noor", "Pay AED\u00a0725"} {
		if !strings.Contains(fam, want) {
			t.Errorf("parent app lacks %q: %s", want, visibleText(fam))
		}
	}
	r = e.post("/enrolments/1/pay", u, map[string]string{"lang": "en"})
	if !strings.HasPrefix(r.Location, "/_rx/pay/") || e.payAmount(r.Location, "") != 725 {
		t.Fatalf("second instalment: %+v %s", r, logText(r))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if k := e.row(`SELECT paid_parts, paid FROM enrolments WHERE id = 1`); num(k["paid_parts"]) != 2 || num(k["paid"]) != 1450 {
		t.Fatalf("paid in full: %v", k)
	}

	// The garden club has one place: Lily takes it, Omar's family joins the waitlist and is offered the place when Lily leaves.
	e.exec(`UPDATE programs SET capacity = 1 WHERE id = 4`)
	r = e.post("/programs/4/enrol", u, form("1", "", "", "full"))
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if k := e.row(`SELECT status, paid FROM enrolments WHERE id = 2`); k["status"] != "enrolled" || num(k["paid"]) != 890 {
		t.Fatalf("garden club: %v %s", k, logText(r))
	}
	u2 := "khalid@mail.ae"
	e.signup(u2)
	if r := e.post("/programs/4/enrol", u2, map[string]string{"child": "new", "child_name": "Omar", "birth_date": born(5), "name": "Khalid", "phone": "+971500000002", "lang": "en"}); r.Location != "/family?saved=waitlist" {
		t.Fatalf("waitlist: %+v %s", r, logText(r))
	}
	if r := e.post("/enrolments/2/cancel", u, map[string]string{"lang": "en"}); !strings.Contains(r.Location, "saved=cancelled") {
		t.Fatalf("cancel: %+v %s", r, logText(r))
	}
	if k := e.row(`SELECT e.status, p.refunded FROM enrolments e JOIN enrol_payments p ON p.enrolment_id = e.id WHERE e.id = 2`); k["status"] != "cancelled" || num(k["refunded"]) != 1 {
		t.Fatalf("refund on cancel: %v", k)
	}
	if k := e.row(`SELECT status FROM enrolments WHERE id = 3`); k["status"] != "offered" {
		t.Fatalf("place offered: %v", k)
	}
	if fam := e.get("/family", u2).Body; !strings.Contains(fam, "Take the place") {
		t.Errorf("offer in the parent app: %s", visibleText(fam))
	}
	r = e.post("/enrolments/3/pay", u2, map[string]string{"lang": "en"})
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if k := e.row(`SELECT status FROM enrolments WHERE id = 3`); k["status"] != "enrolled" {
		t.Fatalf("offer taken: %v %s", k, logText(r))
	}

	// A paid trial class of the garden club.
	day := regexp.MustCompile(`name="date" value="([0-9-]+)" checked`).FindStringSubmatch(e.get("/programs/4", u).Body)
	if day == nil {
		t.Fatal("no trial day")
	}
	r = e.post("/programs/4/trial", u, map[string]string{"date": day[1], "child": "1", "name": "Hana", "phone": "+971500000001", "lang": "en"})
	if !strings.HasPrefix(r.Location, "/_rx/pay/") || e.payAmount(r.Location, "") != 50 {
		t.Fatalf("trial: %+v %s", r, logText(r))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if k := e.row(`SELECT status, paid FROM trials WHERE id = 1`); k["status"] != "booked" || num(k["paid"]) != 50 {
		t.Fatalf("trial booked: %v", k)
	}

	// The classroom (every signed-in visitor is staff in the demo): Lily arrives; only a listed person may collect her.
	today := time.Now().UTC().Add(4 * time.Hour).Format("2006-01-02")
	if p := e.get("/classroom?program=3&date="+today, u).Body; !strings.Contains(p, "Lily") || !strings.Contains(p, "nuts") {
		t.Fatalf("classroom: %s", visibleText(p))
	}
	e.post("/classroom/3/mark", u, map[string]string{"child": "1", "action": "in", "date": today})
	if r := e.post("/classroom/3/mark", u, map[string]string{"child": "1", "action": "out", "by": "A Stranger", "date": today}); !strings.Contains(r.Location, "error_pickup") {
		t.Errorf("pick-up by a stranger: %s", r.Location)
	}
	e.post("/classroom/3/mark", u, map[string]string{"child": "1", "action": "out", "by": "Grandma Noor", "date": today})
	if k := e.row(`SELECT in_time, out_time, picked_by FROM attendance WHERE child_id = 1`); k["in_time"] == "" || k["out_time"] == "" || k["picked_by"] != "Grandma Noor" {
		t.Fatalf("attendance: %v", k)
	}
	e.post("/classroom/3/moment", u, map[string]string{"note": "We painted sunflowers!"})
	if fam := e.get("/family", u).Body; !strings.Contains(fam, "We painted sunflowers!") || !strings.Contains(fam, "Grandma Noor") {
		t.Errorf("moment and pick-up in the parent app: %s", visibleText(fam))
	}

	// The owner cancels Lily's art club: both instalments go back.
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "enrolments", ID: 1, Values: map[string]any{"status": "cancelled"}}}); err != nil {
		t.Fatal(err)
	}
	if k := e.row(`SELECT COUNT(*) AS n FROM enrol_payments WHERE enrolment_id = 1 AND refunded = 1`); num(k["n"]) != 2 {
		t.Fatalf("owner cancel refunds: %v", k)
	}
	for _, job := range []string{"hourly", "daily"} {
		if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Job: job}); err != nil {
			t.Fatal(job, err)
		}
	}
	if ar := e.get("/programs/3?lang=ar", "").Body; !strings.Contains(ar, "نادي الفن الممتع") {
		t.Error("Arabic programme page")
	}
}
