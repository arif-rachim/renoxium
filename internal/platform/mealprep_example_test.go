package platform_test

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// The meal prep example: a weekly plan paid by card from a chosen first day, changing a bowl (not one with an
// allergen the customer avoids, not after the cutoff), skipping a day with that day's share refunded, the kitchen
// list, a renewal, stopping at the end of the paid week, the owner cancelling and unpaid plans expiring.
func TestMealPrepPlanFlow(t *testing.T) {
	e := newExampleEnv(t, "mealprep-uae", nil)
	home := e.get("/", "").Body
	for _, want := range []string{"Basil Box", "Fresh bowls", "Lean", "Balance", "Performance", "AED\u00a0399", "/plans/2", "How much should you eat?"} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	if ar := e.get("/?lang=ar", "").Body; !strings.Contains(ar, `dir="rtl"`) || !strings.Contains(ar, "بازل بوكس") {
		t.Error("Arabic home")
	}
	if m := e.get("/menu", "").Body; !strings.Contains(m, "Breakfast") || !strings.Contains(m, "Dinner") || !strings.Contains(m, "kcal") {
		t.Fatalf("menu: %s", visibleText(m))
	}
	if p := e.get("/plans/2", "").Body; !strings.Contains(p, "Sign in to start") {
		t.Fatal("plan page signed out")
	}

	u := "rania@mail.ae"
	e.signup(u)
	starts := regexp.MustCompile(`name="start" value="([0-9-]+)"`).FindAllStringSubmatch(e.get("/plans/2", u).Body, -1)
	if len(starts) < 2 {
		t.Fatal("no first delivery days")
	}
	start := starts[0][1]
	form := func(start, address string) map[string]string {
		return map[string]string{"name": "Rania", "phone": "+971500000001", "zone": "2", "address": address, "window": "06:00-08:00", "start": start, "avoid": "nuts", "lang": "en"}
	}
	if r := e.post("/plans/2", u, form(start, "")); !strings.Contains(r.Location, "error_details") {
		t.Errorf("no address: %s", r.Location)
	}
	if r := e.post("/plans/2", u, form("2020-01-01", "Flat 1204, Al Khan")); !strings.Contains(r.Location, "error_start") {
		t.Errorf("past start: %s", r.Location)
	}
	sub := e.post("/plans/2", u, form(start, "Flat 1204, Al Khan"))
	if !strings.HasPrefix(sub.Location, "/_rx/pay/rxs_") {
		t.Fatalf("subscribe: %+v %s", sub, logText(sub))
	}
	// Balance 399 + Sharjah 35 a week.
	if s := e.row(`SELECT price, status, exclude, code FROM subscriptions WHERE id = 1`); num(s["price"]) != 434 || s["status"] != "pending" || s["exclude"] != "nuts" || s["code"] != "BB-1001" {
		t.Fatalf("pending plan: %v", s)
	}
	e.post(sub.Location, "", map[string]string{"decision": "pay"})
	week := func(d string, n int) string {
		x, _ := time.Parse("2006-01-02", d)
		return x.AddDate(0, 0, n).Format("2006-01-02")
	}
	if s := e.row(`SELECT status, start_date, period_end FROM subscriptions WHERE id = 1`); s["status"] != "active" || s["start_date"] != start || s["period_end"] != week(start, 7) {
		t.Fatalf("paid plan: %v", s)
	}
	me := e.get("/me", u).Body
	for _, want := range []string{"BB-1001", "Active", "Balance", "chef&#39;s pick", "Skip this day"} {
		if !strings.Contains(me, want) {
			t.Errorf("my plan lacks %q", want)
		}
	}

	// The bowls served on the first day: lunches 6-11 and dinners 12-17 rotate by weekday.
	d0, _ := time.Parse("2006-01-02", start)
	served := func(first int, wd int) []int {
		var out []int
		for j := 0; j < 6; j++ {
			if (wd+j)%3 != 0 {
				out = append(out, first+j)
			}
		}
		return out
	}
	lunch := served(6, int(d0.Weekday()))
	r := e.post("/me/choose", u, map[string]string{"date": start, "course": "lunch", "meal": strconv.Itoa(lunch[len(lunch)-1]), "lang": "en"})
	if !strings.Contains(r.Location, "saved=meal") {
		t.Fatalf("choose: %s %s", r.Location, logText(r))
	}
	if c := e.row(`SELECT meal_id FROM choices WHERE subscription_id = 1 AND date = ? AND course = 'lunch'`, start); num(c["meal_id"]) != float64(lunch[len(lunch)-1]) {
		t.Fatalf("choice: %v", c)
	}
	// The lamb tagine (16) has nuts, which Rania avoids; find a day it is served.
	for i := 0; i < 7; i++ {
		d := d0.AddDate(0, 0, i)
		if (int(d.Weekday())+4)%3 != 0 && d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			if r := e.post("/me/choose", u, map[string]string{"date": d.Format("2006-01-02"), "course": "dinner", "meal": "16"}); !strings.Contains(r.Location, "error_avoid") {
				t.Errorf("bowl with nuts: %s", r.Location)
			}
			break
		}
	}
	today := time.Now().UTC().Add(4 * time.Hour).Format("2006-01-02")
	if r := e.post("/me/choose", u, map[string]string{"date": today, "course": "lunch", "meal": "6"}); !strings.Contains(r.Location, "error_locked") {
		t.Errorf("today is locked: %s", r.Location)
	}

	// The kitchen sees the first day with Rania's lunch.
	k := e.get("/kitchen?date="+start, u).Body
	if !strings.Contains(k, "BB-1001") || !strings.Contains(k, "Flat 1204, Al Khan") || !strings.Contains(k, "Nuts") {
		t.Fatalf("kitchen: %s", visibleText(k))
	}

	// Skipping the second delivery day refunds a fifth of the week.
	second := ""
	for _, m := range regexp.MustCompile(`name="date" value="([0-9-]+)"><button`).FindAllStringSubmatch(me, -1) {
		if m[1] != start {
			second = m[1]
			break
		}
	}
	if second == "" {
		t.Fatal("no second day to skip")
	}
	e.post("/me/skip", u, map[string]string{"date": second, "lang": "en"})
	if s := e.row(`SELECT refunded FROM skips WHERE subscription_id = 1 AND date = ?`, second); num(s["refunded"]) != 86.8 {
		t.Fatalf("skip: %v", s)
	}
	if k := e.get("/kitchen?date="+second, u).Body; strings.Contains(k, "BB-1001") {
		t.Error("a skipped day is still on the kitchen list")
	}
	if m := e.get("/me", u).Body; !strings.Contains(m, "Skipped · AED\u00a086.80 refunded") {
		t.Errorf("skipped day: %s", visibleText(m))
	}

	// A renewal adds a week; stopping keeps the paid week and the next renewal ends it.
	e.post(sub.Location, "", map[string]string{"decision": "renew"})
	if s := e.row(`SELECT period_end FROM subscriptions WHERE id = 1`); s["period_end"] != week(start, 14) {
		t.Fatalf("renewed: %v", s)
	}
	e.post("/me/pause", u, map[string]string{"lang": "en"})
	if s := e.row(`SELECT ending, status FROM subscriptions WHERE id = 1`); num(s["ending"]) != 1 || s["status"] != "active" {
		t.Fatalf("stopping: %v", s)
	}
	e.post(sub.Location, "", map[string]string{"decision": "renew"})
	if s := e.row(`SELECT status FROM subscriptions WHERE id = 1`); s["status"] != "cancelled" {
		t.Fatalf("ended: %v", s)
	}

	// The owner cancels another customer's plan in the admin panel.
	o := "khalid@mail.ae"
	e.signup(o)
	sub2 := e.post("/plans/1", o, map[string]string{"name": "Khalid", "phone": "+971500000002", "zone": "1", "address": "Business Bay", "start": starts[0][1]})
	e.post(sub2.Location, "", map[string]string{"decision": "pay"})
	if s := e.row(`SELECT price, status FROM subscriptions WHERE id = 2`); num(s["price"]) != 289 || s["status"] != "active" {
		t.Fatalf("second plan: %v", s)
	}
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "subscriptions", ID: 2, Values: map[string]any{"status": "cancelled"}}}); err != nil {
		t.Fatal(err)
	}
	if r := e.post(sub2.Location, "", map[string]string{"decision": "renew"}); r.Status >= 500 {
		t.Fatalf("renew after cancel: %+v", r)
	}
	if s := e.row(`SELECT status FROM subscriptions WHERE id = 2`); s["status"] != "cancelled" {
		t.Fatalf("owner cancel: %v", s)
	}

	// A plan whose first payment never came stops waiting.
	e.post("/plans/3", o, map[string]string{"name": "Khalid", "phone": "+971500000002", "zone": "1", "address": "Business Bay", "start": starts[0][1]})
	e.exec(`UPDATE subscriptions SET created_at = datetime('now', '-3 hours') WHERE id = 3`)
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Job: "expire_unpaid"}); err != nil {
		t.Fatal(err)
	}
	if s := e.row(`SELECT status FROM subscriptions WHERE id = 3`); s["status"] != "failed" {
		t.Fatalf("expired: %v", s)
	}
}
