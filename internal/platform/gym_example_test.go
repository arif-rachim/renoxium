package platform_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// The gym example: the timetable, a drop-in paid by card, a membership by subscription with a class limit, a full class
// with a waitlist that moves up when someone cancels, the front desk check-in, and a renewal that gives the classes back.
func TestGymMembershipFlow(t *testing.T) {
	cap2 := func(e *exampleEnv) { e.exec(`UPDATE classes SET capacity = 2 WHERE program_id = 1`) }
	e := newExampleEnv(t, "gym-uae", nil)
	cap2(e)
	day := time.Now().UTC().Add(4*time.Hour).AddDate(0, 0, 2).Format("2006-01-02")
	home := e.get("/", "").Body
	for _, want := range []string{"Grit House", `class="gw gw0"`, `data-w="Do"`, `data-w="work"`, "Results will come", "Pick your fight", "Strength", "No contracts. Just work.", "AED\u00a0549", "Unlimited classes"} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	if ar := e.get("/?lang=ar", "").Body; !strings.Contains(ar, `dir="rtl"`) || !strings.Contains(ar, "غريت هاوس") {
		t.Error("Arabic home")
	}
	tt := e.get("/timetable?day="+day, "").Body
	if !strings.Contains(tt, "Strength Club") || !strings.Contains(tt, "06:30") || !strings.Contains(tt, "2 spots left") || !strings.Contains(tt, "Sign in to book") {
		t.Fatalf("timetable: %s", visibleText(tt))
	}
	strength := func() string {
		t.Helper()
		return idText(e.row(`SELECT id FROM classes WHERE program_id = 1 AND weekday = ?`, int(mustDate(t, day).Weekday()))["id"])
	}
	cid := strength()

	// A visitor without a membership pays a drop-in.
	a := "amal@mail.ae"
	e.signup(a)
	r := e.post("/classes/"+cid+"/book", a, map[string]string{"date": day, "lang": "en"})
	if !strings.HasPrefix(r.Location, "/_rx/pay/") {
		t.Fatalf("drop-in: %+v", r)
	}
	if got := e.payAmount(r.Location, ""); got != 75 {
		t.Fatalf("drop-in charged %v", got)
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if b := e.row(`SELECT status, via, paid FROM bookings WHERE id = 1`); b["status"] != "booked" || b["via"] != "dropin" || num(b["paid"]) != 1 {
		t.Fatalf("drop-in booking: %v", b)
	}

	// A member on the Starter plan (8 classes a month).
	m := "omar@mail.ae"
	e.signup(m)
	sub := e.post("/membership/1/join", m, map[string]string{"name": "Omar", "phone": "+971500000001", "lang": "en"})
	if !strings.HasPrefix(sub.Location, "/_rx/pay/rxs_") {
		t.Fatalf("join: %+v", sub)
	}
	if x := e.post(sub.Location, "", map[string]string{"decision": "pay"}); x.Location != "/me?joined=1" {
		t.Fatalf("membership paid: %+v", x)
	}
	if me := e.get("/me", m).Body; !strings.Contains(me, "GH-2001") || !strings.Contains(me, "Active") || !strings.Contains(me, "8 classes left this period") {
		t.Fatalf("member pass: %s", visibleText(me))
	}
	if r := e.post("/classes/"+cid+"/book", m, map[string]string{"date": day, "lang": "en"}); !strings.Contains(r.Location, "booked=1") {
		t.Fatalf("member booking: %s", r.Location)
	}
	if x := e.row(`SELECT classes_used FROM members WHERE id = 1`); num(x["classes_used"]) != 1 {
		t.Fatalf("class not counted: %v", x)
	}
	if r := e.post("/classes/"+cid+"/book", m, map[string]string{"date": day, "lang": "en"}); !strings.Contains(r.Location, "error_already") {
		t.Fatalf("double booking: %s", r.Location)
	}
	// The class (2 places) is now full: a second member goes on the waitlist, a non-member is refused.
	w := "lina@mail.ae"
	e.signup(w)
	sub2 := e.post("/membership/2/join", w, map[string]string{"name": "Lina", "lang": "en"})
	e.post(sub2.Location, "", map[string]string{"decision": "pay"})
	if r := e.post("/classes/"+cid+"/book", w, map[string]string{"date": day, "lang": "en"}); !strings.Contains(r.Location, "error_waitlisted") {
		t.Fatalf("waitlist: %s", r.Location)
	}
	x := "x@mail.ae"
	e.signup(x)
	if r := e.post("/classes/"+cid+"/book", x, map[string]string{"date": day, "lang": "en"}); !strings.Contains(r.Location, "error_full") {
		t.Fatalf("drop-in into a full class: %s", r.Location)
	}
	// The drop-in cancels: refunded, and Lina moves up from the waitlist.
	e.post("/bookings/1/cancel", a, nil)
	if b := e.row(`SELECT status, refunded FROM bookings WHERE id = 1`); b["status"] != "cancelled" || num(b["refunded"]) != 75 {
		t.Fatalf("drop-in cancelled: %v", b)
	}
	if b := e.row(`SELECT status FROM bookings WHERE user_id = (SELECT user_id FROM members WHERE id = 2)`); b["status"] != "booked" {
		t.Fatalf("waitlist moved up: %v", b)
	}
	// Omar cancels: his class comes back.
	e.post("/bookings/2/cancel", m, nil)
	if x := e.row(`SELECT classes_used FROM members WHERE id = 1`); num(x["classes_used"]) != 0 {
		t.Fatalf("class given back: %v", x)
	}
	// The front desk checks Lina in.
	if d := e.get("/desk", m).Body; !strings.Contains(d, `action="/desk/checkin"`) {
		t.Fatal("desk")
	}
	if r := e.post("/desk/checkin", m, map[string]string{"code": "gh-2002"}); !strings.Contains(r.Location, "r=ok") {
		t.Fatalf("check-in: %s", r.Location)
	}
	if r := e.post("/desk/checkin", m, map[string]string{"code": "GH-9999"}); !strings.Contains(r.Location, "r=unknown") {
		t.Fatalf("unknown code: %s", r.Location)
	}
	if c := e.row(`SELECT COUNT(*) AS n FROM checkins`); num(c["n"]) != 1 {
		t.Fatalf("check-ins: %v", c)
	}
	// Used up, then renewed.
	e.exec(`UPDATE members SET classes_used = 8 WHERE id = 1`)
	other := idText(e.row(`SELECT id FROM classes WHERE program_id = 2 AND weekday = ? ORDER BY start LIMIT 1`, int(mustDate(t, day).Weekday()))["id"])
	if r := e.post("/classes/"+other+"/book", m, map[string]string{"date": day, "lang": "en"}); !strings.Contains(r.Location, "error_no_classes") {
		t.Fatalf("no classes left: %s", r.Location)
	}
	e.post(sub.Location, "", map[string]string{"decision": "renew"})
	if r := e.post("/classes/"+other+"/book", m, map[string]string{"date": day, "lang": "en"}); !strings.Contains(r.Location, "booked=1") {
		t.Fatalf("after renewal: %s", r.Location)
	}
	// A failed renewal: the pass is past due and does not check in.
	e.post(sub.Location, "", map[string]string{"decision": "renewal_failed"})
	if r := e.post("/desk/checkin", m, map[string]string{"code": "GH-2001"}); !strings.Contains(r.Location, "r=past_due") {
		t.Fatalf("past due check-in: %s", r.Location)
	}
	// The owner cancelling a booking in the admin panel gives the class back.
	bid := idText(e.row(`SELECT id FROM bookings WHERE user_id = (SELECT user_id FROM members WHERE id = 2) AND status = 'booked'`)["id"])
	var n int64
	for _, c := range bid {
		n = n*10 + int64(c-'0')
	}
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "bookings", ID: n, Values: map[string]any{"status": "cancelled"}}}); err != nil {
		t.Fatal(err)
	}
	if b := e.get("/bookings", w).Body; !strings.Contains(b, "st-cancelled") || strings.Contains(b, "st-booked") {
		t.Errorf("Lina's classes after the owner cancelled: %s", visibleText(b))
	}
	e.post("/me/stop", m, map[string]string{"lang": "en"})
	if s := e.row(`SELECT ending FROM members WHERE id = 1`); num(s["ending"]) != 1 {
		t.Fatalf("stopping: %v", s)
	}
}

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
