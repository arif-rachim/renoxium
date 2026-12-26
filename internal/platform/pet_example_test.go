package platform_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// The pet example: a groom for a new pet paid by card, a groom at the desk priced by the pet's size, a hotel stay
// refused without valid vaccines and when the suite is full, the front desk moving a pet on and posting a report card
// update, paying the balance, cancelling with refunds, the grooming club, the owner cancelling and unpaid bookings expiring.
func TestPetBookingFlow(t *testing.T) {
	e := newExampleEnv(t, "pet-uae", nil)
	home := e.get("/", "").Body
	for _, want := range []string{"Sage &amp; Paw", "Bath &amp; blow-dry", "Deluxe suite", "From AED\u00a095", "/groom/1", "/stay/2", "Fresh Every Week"} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	if ar := e.get("/?lang=ar", "").Body; !strings.Contains(ar, `dir="rtl"`) || !strings.Contains(ar, "ساج آند باو") {
		t.Error("Arabic home")
	}
	if p := e.get("/groom/2", "").Body; !strings.Contains(p, "Sign in to book") || !strings.Contains(p, "AED\u00a0360") {
		t.Fatalf("groom page: %s", visibleText(p))
	}
	if p := e.get("/stay", "").Body; !strings.Contains(p, "Cat lounge") || !strings.Contains(p, "4 free tonight") {
		t.Fatalf("hotel: %s", visibleText(p))
	}

	u := "sara@mail.ae"
	e.signup(u)
	soon := time.Now().UTC().Add(4*time.Hour).AddDate(0, 0, 3).Format("2006-01-02")
	var day, slot string
	for _, m := range regexp.MustCompile(`name="date" value="([0-9-]+)"`).FindAllStringSubmatch(e.get("/groom/2", u).Body, -1) {
		if m[1] >= soon {
			day = m[1]
			break
		}
	}
	if s := regexp.MustCompile(`name="time" value="([0-9:]+)"`).FindStringSubmatch(e.get("/groom/2?date="+day, u).Body); s != nil {
		slot = s[1]
	}
	if day == "" || slot == "" {
		t.Fatal("no free day or time")
	}
	far := time.Now().UTC().AddDate(1, 0, 0).Format("2006-01-02")
	newPet := func(name, size, pay, vaccine string) map[string]string {
		return map[string]string{"pet": "new", "pet_name": name, "species": "dog", "size": size, "vaccine_until": vaccine, "date": day, "time": slot, "name": "Sara", "phone": "+971500000001", "pay": pay, "lang": "en"}
	}
	if r := e.post("/groom/2", u, newPet("", "large", "card", far)); !strings.Contains(r.Location, "error_pet") {
		t.Errorf("no pet name: %s", r.Location)
	}
	if r := e.post("/groom/4", u, newPet("Milo", "large", "card", far)); !strings.Contains(r.Location, "error_species") {
		t.Errorf("a dog in the cat spa: %s", r.Location)
	}
	// Milo is saved on the profile first, then booked for a full groom (priced by his size, not the form's) paid by card.
	e.post("/pets", u, map[string]string{"pet_name": "Milo", "species": "dog", "breed": "Labrador", "size": "large", "vaccine_until": far})
	r := e.post("/groom/2", u, map[string]string{"pet": "1", "date": day, "time": slot, "name": "Sara", "phone": "+971500000001", "pay": "card", "size": "small"})
	if !strings.HasPrefix(r.Location, "/_rx/pay/") || e.payAmount(r.Location, "") != 360 {
		t.Fatalf("card groom: %+v %s", r, logText(r))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if k := e.row(`SELECT status, paid, code, pet_name, size FROM bookings WHERE id = 1`); k["status"] != "booked" || num(k["paid"]) != 360 || k["code"] != "SP-1001" || k["pet_name"] != "Milo" || k["size"] != "large" {
		t.Fatalf("paid groom: %v", k)
	}
	// A small new dog's bath, paid at the desk.
	r = e.post("/groom/1", u, newPet("Coco", "small", "desk", ""))
	if r.Location != "/bookings/2?new=1" {
		t.Fatalf("desk groom: %+v %s", r, logText(r))
	}
	if k := e.row(`SELECT status, total FROM bookings WHERE id = 2`); k["status"] != "booked" || num(k["total"]) != 120 {
		t.Fatalf("pay at desk: %v", k)
	}
	// One table: the two-hour groom fills the time.
	e.exec(`UPDATE business SET tables = 1`)
	if r := e.post("/groom/1", u, map[string]string{"pet": "2", "date": day, "time": slot, "name": "Sara", "phone": "+971500000001", "pay": "desk"}); !strings.Contains(r.Location, "error_slot") {
		t.Errorf("full time: %s", r.Location)
	}
	e.exec(`UPDATE business SET tables = 3`)

	// The hotel: Coco has no vaccine date, Milo's runs out too soon, then a stay is booked and the suite fills.
	stay := func(pet, nights string) map[string]string {
		return map[string]string{"pet": pet, "date": day, "nights": nights, "name": "Sara", "phone": "+971500000001", "pay": "desk"}
	}
	if r := e.post("/stay/2", u, stay("2", "3")); !strings.Contains(r.Location, "error_vaccine") {
		t.Errorf("no vaccines: %s", r.Location)
	}
	e.exec(`UPDATE pets SET vaccine_until = date('now', '+4 days') WHERE id = 1`)
	if r := e.post("/stay/2", u, stay("1", "5")); !strings.Contains(r.Location, "error_vaccine") {
		t.Errorf("vaccines run out during the stay: %s", r.Location)
	}
	e.post("/pets", u, map[string]string{"id": "1", "pet_name": "Milo", "species": "dog", "size": "large", "vaccine_until": far})
	if r := e.post("/stay/3", u, stay("1", "2")); !strings.Contains(r.Location, "error_species") {
		t.Errorf("a dog in the cat lounge: %s", r.Location)
	}
	r = e.post("/stay/2", u, stay("1", "3"))
	if !strings.HasPrefix(r.Location, "/bookings/3") {
		t.Fatalf("stay: %+v %s", r, logText(r))
	}
	if k := e.row(`SELECT kind, total, nights, end_date FROM bookings WHERE id = 3`); k["kind"] != "stay" || num(k["total"]) != 720 || num(k["nights"]) != 3 {
		t.Fatalf("stay row: %v", k)
	}
	e.exec(`UPDATE suites SET capacity = 1 WHERE id = 2`)
	if r := e.post("/stay/2", u, stay("1", "1")); !strings.Contains(r.Location, "error_full") {
		t.Errorf("full suite: %s", r.Location)
	}
	e.exec(`UPDATE suites SET capacity = 4 WHERE id = 2`)

	// The front desk checks Milo in, posts an update, and he shows as ready.
	if g := e.get("/desk?date="+day, u).Body; !strings.Contains(g, "SP-1001") || !strings.Contains(g, "SP-1003") {
		t.Fatalf("desk: %s", visibleText(g))
	}
	e.post("/desk/3/next", u, map[string]string{"to": "checked_in"})
	e.post("/desk/3/next", u, map[string]string{"to": "ready"}) // not the next step: ignored
	if k := e.row(`SELECT status FROM bookings WHERE id = 3`); k["status"] != "checked_in" {
		t.Fatalf("moved on: %v", k)
	}
	e.post("/desk/3/update", u, map[string]string{"note": "Played fetch for twenty minutes", "mood": "playful"})
	if c := e.get("/bookings/3", u).Body; !strings.Contains(c, "Played fetch") || !strings.Contains(c, "Playful") {
		t.Fatalf("report card: %s", visibleText(c))
	}
	// Paying the stay by card.
	r = e.post("/bookings/3/pay", u, nil)
	if e.payAmount(r.Location, "") != 720 {
		t.Fatalf("balance %v", e.payAmount(r.Location, ""))
	}
	e.post(r.Location, "", map[string]string{"decision": "pay"})
	if k := e.row(`SELECT paid FROM bookings WHERE id = 3`); num(k["paid"]) != 720 {
		t.Fatalf("balance paid: %v", k)
	}

	// Cancelling the card groom three days ahead refunds it.
	e.post("/bookings/1/cancel", u, nil)
	if k := e.row(`SELECT k.status, k.paid, p.refunded FROM bookings k JOIN booking_payments p ON p.booking_id = k.id WHERE k.id = 1`); k["status"] != "cancelled" || num(k["paid"]) != 0 || num(k["refunded"]) != 1 {
		t.Fatalf("cancelled: %v", k)
	}

	// The grooming club pays a bath; cancelling gives the groom back.
	sub := e.post("/club/1", u, map[string]string{"lang": "en"})
	if !strings.HasPrefix(sub.Location, "/_rx/pay/rxs_") {
		t.Fatalf("club: %+v %s", sub, logText(sub))
	}
	e.post(sub.Location, "", map[string]string{"decision": "pay"})
	if m := e.row(`SELECT status, visits_left FROM memberships WHERE id = 1`); m["status"] != "active" || num(m["visits_left"]) != 4 {
		t.Fatalf("club paid: %v", m)
	}
	if p := e.get("/groom/1?date="+day, u).Body; !strings.Contains(p, `value="club"`) {
		t.Error("club groom not offered")
	}
	r = e.post("/groom/1", u, map[string]string{"pet": "2", "date": day, "time": slot, "name": "Sara", "phone": "+971500000001", "pay": "club"})
	if k := e.row(`SELECT pay_method, total, status FROM bookings WHERE id = 4`); k["pay_method"] != "club" || num(k["total"]) != 0 || k["status"] != "booked" {
		t.Fatalf("club booking: %v %+v", k, r)
	}
	e.post("/bookings/4/cancel", u, nil)
	if m := e.row(`SELECT visits_left FROM memberships WHERE id = 1`); num(m["visits_left"]) != 4 {
		t.Fatalf("groom back: %v", m)
	}
	if r := e.post("/groom/3", u, map[string]string{"pet": "2", "date": day, "time": slot, "name": "Sara", "phone": "+971500000001", "pay": "club"}); !strings.Contains(r.Location, "error_club") {
		t.Errorf("club on a groom it does not cover: %s", r.Location)
	}

	// Only the owner and the team see a report card.
	e.exec(`UPDATE staff SET email = 'team@sageandpaw.ae'`)
	o := "other@mail.ae"
	e.signup(o)
	if r := e.get("/bookings/3", o); r.Status != 404 {
		t.Errorf("someone else's report card: %d", r.Status)
	}
	if r := e.get("/desk", o); r.Status != 403 {
		t.Errorf("desk for a customer: %d", r.Status)
	}
	if r := e.post("/desk/3/next", o, map[string]string{"to": "in_care"}); r.Status != 403 {
		t.Errorf("customer moving a pet on: %d", r.Status)
	}

	// The owner cancels the stay in the admin panel: the card payment comes back.
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "bookings", ID: 3, Values: map[string]any{"status": "cancelled"}}}); err != nil {
		t.Fatal(err)
	}
	if p := e.row(`SELECT refunded FROM booking_payments WHERE booking_id = 3`); num(p["refunded"]) != 1 {
		t.Fatalf("owner cancel: %v", p)
	}

	// A card booking never paid gives its time back.
	e.post("/groom/1", o, map[string]string{"pet": "new", "pet_name": "Luna", "species": "dog", "size": "small", "date": day, "time": slot, "name": "Lina", "phone": "+971500000003", "pay": "card"})
	e.exec(`UPDATE bookings SET created_at = datetime('now', '-2 hours') WHERE id = 5`)
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Job: "expire_unpaid"}); err != nil {
		t.Fatal(err)
	}
	if k := e.row(`SELECT status FROM bookings WHERE id = 5`); k["status"] != "expired" {
		t.Fatalf("expired: %v", k)
	}
	// The daily job warns about Milo's vaccines when they run out within two weeks.
	e.exec(`UPDATE pets SET vaccine_until = date('now', '+5 days'), vaccine_reminded = 0 WHERE id = 1`)
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Job: "daily"}); err != nil {
		t.Fatal(err)
	}
	if p := e.row(`SELECT vaccine_reminded FROM pets WHERE id = 1`); num(p["vaccine_reminded"]) != 1 {
		t.Fatalf("vaccine reminder: %v", p)
	}
}
