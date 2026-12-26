package platform_test

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// restaurantEnv is the restaurant-uae example open around the clock, so the
// tests do not depend on the time they run at.
func restaurantEnv(t *testing.T, change func(def *appdef.App)) *exampleEnv {
	return newExampleEnv(t, "restaurant-uae", func(def *appdef.App) {
		r := def.Seed["restaurant"][0]
		r["opens_at"], r["closes_at"] = "00:00", "00:00"
		if change != nil {
			change(def)
		}
	})
}

// The whole ordering flow: the menu and a table's QR code, a dish with
// add-ons priced on the server, pickup paid later, the kitchen screen moving
// the order on, delivery paid by card with its minimum and fee, promo codes,
// loyalty stamps and the receipt.
func TestRestaurantOrderingFlow(t *testing.T) {
	e := restaurantEnv(t, nil)
	home := e.get("/", "").Body
	for _, want := range []string{"Sumac House", "Charcoal, spice and slow-cooked rice", "welcome to Sumac House", "Signature dishes", "Charcoal mixed grill",
		"Chicken machboos", `href="#c1"`, "Starters", "Open now", `data-add="1"`, `href="/d/4"`, "Scan the code on your table", "To 4 areas, free delivery nearby.",
		`class="wave wave-down"`, `"@type":"Restaurant"`} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	if ar := e.get("/?lang=ar", "").Body; !strings.Contains(ar, `dir="rtl"`) || !strings.Contains(ar, "بيت السماق") || !strings.Contains(ar, "مچبوس دجاج") {
		t.Error("Arabic home")
	}

	// A table's QR code lands on the menu for that table.
	if r := e.get("/t/T3", ""); r.Status != 303 || r.Location != "/?t=T3" {
		t.Fatalf("table link: %d %s", r.Status, r.Location)
	}
	if s := e.get("/?t=T3", "").Body; !strings.Contains(s, "You are ordering to") || !strings.Contains(s, "Table 3") {
		t.Error("table banner")
	}

	// The dish page offers its add-ons; the cart prices them on the server.
	if s := e.get("/d/4", "").Body; !strings.Contains(s, "Saj bread") || !strings.Contains(s, "pick one") || !strings.Contains(s, "AED 12.00") || !strings.Contains(s, `"@type":"MenuItem"`) {
		t.Errorf("dish page: %s", visibleText(s))
	}
	if r := e.get("/d/999", ""); r.Status != 404 {
		t.Errorf("unknown dish: %d", r.Status)
	}
	var lines struct {
		Lines []struct {
			Key   string
			Price float64
		}
	}
	json.Unmarshal([]byte(e.get("/api/lines?keys=4~2-3,9~9,4~1-2,4,1", "").Body), &lines)
	if len(lines.Lines) != 3 || lines.Lines[0].Key != "4~2-3" || lines.Lines[0].Price != 85 || lines.Lines[1].Price != 24 || lines.Lines[2].Key != "1" {
		// 4~1-2 picks two breads and 4 picks none: both refused.
		t.Fatalf("priced lines: %+v", lines)
	}

	// Pickup, paid later: 2 x mixed grill with saj bread and garlic sauce (85) + a large mint lemonade (24) = 194.
	guest := "fatima@mail.ae"
	e.signup(guest)
	cart := `[{"id":4,"qty":2,"a":[2,3]},{"id":9,"qty":1,"a":[9]}]`
	order := func(kind, payment, c string, more map[string]string) platform.TestResponse {
		f := map[string]string{"cart": c, "kind": kind, "when": "asap", "name": "Fatima", "phone": "+971501234567", "payment": payment, "lang": "en"}
		for k, v := range more {
			f[k] = v
		}
		return e.post("/checkout", guest, f)
	}
	if s := e.get("/cart", guest).Body; !strings.Contains(s, `action="/checkout"`) || !strings.Contains(s, `value="Fatima Al Marri"`) || !strings.Contains(s, "Card now") {
		t.Error("cart form")
	}
	if r := order("dine_in", "cash", cart, nil); r.Location != "/cart?error=error_table" {
		t.Fatalf("dine-in without a table: %s", r.Location)
	}
	if r := order("pickup", "cash", `[{"id":4,"qty":1,"a":[]}]`, nil); r.Location != "/cart?error=error_cart" {
		t.Fatalf("missing bread choice: %s", r.Location)
	}
	r := order("pickup", "cash", cart, nil)
	if r.Status != 303 || r.Location != "/orders/1?placed=1" {
		t.Fatalf("pickup order: %d %s", r.Status, r.Location)
	}
	if o := e.row(`SELECT status, kind, subtotal, total, vat, payment_method FROM orders WHERE id = 1`); o["status"] != "new" || num(o["total"]) != 194 || num(o["vat"]) != 9.24 {
		t.Fatalf("order 1: %v", o)
	}
	page := e.get("/orders/1?placed=1", guest).Body
	for _, want := range []string{"Order #1", "Order received", "AED 194.00", "Saj bread, Extra garlic sauce", "Pay at the counter", `data-token="`, "thank you"} {
		if !strings.Contains(page, want) {
			t.Errorf("order page lacks %q", want)
		}
	}
	e.signup("other@mail.ae")
	if r := e.get("/orders/1", "other@mail.ae"); r.Status != 404 {
		t.Errorf("someone else's order: %d", r.Status)
	}

	// The kitchen screen (the seed lets anyone signed in, for trying it out) moves it on.
	k := e.get("/kitchen", guest).Body
	if !strings.Contains(k, "#1") || !strings.Contains(k, "2×") || !strings.Contains(k, "Charcoal mixed grill") || !strings.Contains(k, `data-token="`) {
		t.Fatal("kitchen screen")
	}
	if r := e.post("/kitchen/act", guest, map[string]string{"id": "1", "to": "ready"}); r.Status != 409 {
		t.Errorf("skipping a step: %d", r.Status)
	}
	for _, to := range []string{"preparing", "ready", "completed"} {
		if r := e.post("/kitchen/act", guest, map[string]string{"id": "1", "to": to}); r.Status != 200 {
			t.Fatalf("kitchen %s: %d %s", to, r.Status, r.Body)
		}
	}
	if o := e.row(`SELECT status, ready_at, completed_at FROM orders WHERE id = 1`); o["status"] != "completed" || o["ready_at"] == nil || o["completed_at"] == nil {
		t.Fatalf("after the kitchen: %v", o)
	}
	if s := e.get("/orders", guest).Body; !strings.Contains(s, "5 more orders and you get 20% off.") || !strings.Contains(s, "Enjoy your meal") {
		t.Error("orders and stamps")
	}
	if s := e.get("/orders/1/receipt", guest).Body; !strings.Contains(s, "Receipt #1") || !strings.Contains(s, "AED 184.76") {
		t.Error("receipt")
	}

	// Delivery to Dubai Marina (minimum 60, fee 10) by card, with a promo code.
	area := e.row(`SELECT id FROM delivery_areas WHERE name = 'Dubai Marina'`)["id"]
	marina := map[string]string{"area": rowID(area), "address": "Marina Gate 1, flat 1204"}
	if r := order("delivery", "card", `[{"id":6,"qty":1,"a":[5]}]`, marina); r.Location != "/cart?error=error_minimum" {
		t.Fatalf("below the minimum: %s", r.Location)
	}
	marina["coupon"] = "WELCOME10"
	r = order("delivery", "card", `[{"id":6,"qty":2,"a":[5]}]`, marina)
	if r.Status != 303 || !strings.HasPrefix(r.Location, "/_rx/pay/") {
		t.Fatalf("card checkout: %d %s", r.Status, r.Location)
	}
	// 2 x 48 = 96, less 10% = 86.40, plus 10 delivery.
	if got := e.payAmount(r.Location, ""); got != 96.4 {
		t.Fatalf("charged %v", got)
	}
	paid := e.post(r.Location, "", map[string]string{"decision": "pay"})
	if paid.Location != "/orders/2?placed=1" {
		t.Fatalf("after paying: %+v", paid)
	}
	if o := e.row(`SELECT status, delivery, discount, coupon FROM orders WHERE id = 2`); o["status"] != "new" || num(o["delivery"]) != 10 || num(o["discount"]) != 9.6 || o["coupon"] != "WELCOME10" {
		t.Fatalf("order 2: %v", o)
	}
	if s := e.get("/orders/2", guest).Body; !strings.Contains(s, "Paid by card.") || !strings.Contains(s, "Delivery · Dubai Marina") {
		t.Error("delivery order page")
	}

	// The owner cancels it in the admin panel: refunded, and the guest's page says so.
	if _, err := e.p.TestRequest(context.Background(), e.app, platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "orders", ID: 2, Values: map[string]any{"status": "cancelled"}}}); err != nil {
		t.Fatal(err)
	}
	if o := e.row(`SELECT status FROM orders WHERE id = 2`); o["status"] != "refunded" {
		t.Fatalf("cancelled card order: %v", o)
	}
}

// Only the staff list opens the kitchen screen; pausing orders closes the cart.
func TestRestaurantStaffAndPause(t *testing.T) {
	e := restaurantEnv(t, func(def *appdef.App) {
		def.Seed["staff"][0]["email"] = "chef@sumac.ae"
		def.Seed["restaurant"][0]["accepting_orders"] = false
	})
	e.signup("guest@mail.ae")
	e.signup("chef@sumac.ae")
	if s := e.get("/kitchen", "guest@mail.ae").Body; !strings.Contains(s, "This page is for the restaurant team") {
		t.Error("guest on the kitchen screen")
	}
	if r := e.post("/kitchen/act", "guest@mail.ae", map[string]string{"id": "1", "to": "preparing"}); r.Status != 403 {
		t.Errorf("guest acting: %d", r.Status)
	}
	if s := e.get("/kitchen", "chef@sumac.ae").Body; !strings.Contains(s, "Nothing here") {
		t.Error("chef's empty kitchen screen")
	}
	if s := e.get("/kitchen/tables", "chef@sumac.ae").Body; !strings.Contains(s, "/t/T1") || !strings.Contains(s, "Table 6") {
		t.Error("table cards")
	}
	if s := e.get("/", "").Body; !strings.Contains(s, "We are not taking orders right now.") {
		t.Error("paused home")
	}
	if s := e.get("/cart", "guest@mail.ae").Body; strings.Contains(s, `action="/checkout"`) || !strings.Contains(s, "We are not taking orders right now.") {
		t.Error("paused cart")
	}
	r := e.post("/checkout", "guest@mail.ae", map[string]string{"cart": `[{"id":1,"qty":1,"a":[]}]`, "kind": "pickup", "when": "asap", "name": "G", "phone": "0501234567", "payment": "cash"})
	if r.Location != "/cart?error=error_closed" {
		t.Errorf("paused checkout: %s", r.Location)
	}
}

func rowID(v any) string { return strconv.Itoa(int(num(v))) }
