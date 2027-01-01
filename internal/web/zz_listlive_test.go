//go:build listlive

package web_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"context"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// TestListLive serves an owner's app with lists in every state (many pages,
// one page, empty, long text, Arabic) for a browser check of ListView, until
// $LIST_STOP exists. It writes the address and the owner's cookies to
// $LIST_OUT (default /tmp/listlive.json).
// go test -tags listlive -run TestListLive -timeout 0 ./internal/web/
func TestListLive(t *testing.T) {
	out := os.Getenv("LIST_OUT")
	if out == "" {
		out = "/tmp/listlive.json"
	}
	stop := os.Getenv("LIST_STOP")
	if stop == "" {
		stop = "/tmp/listlive.stop"
	}
	os.Remove(stop)
	e := newEnv(t)
	e.site.Operators = []string{"ops@renoxium.ae"}
	owner := e.browser()
	e.signup(owner, "owner@shop.test")
	var texts, orders []map[string]any
	for i := 1; i <= 150; i++ {
		en := fmt.Sprintf("Text number %d", i)
		if i%7 == 0 {
			en = strings.Repeat("A long sentence that keeps going to see how the list cuts it off. ", 4)
		}
		texts = append(texts, map[string]any{"key": fmt.Sprintf("key_%03d", i), "en": en, "ar": "اطلب قبل يوم واحد على الأقل " + fmt.Sprint(i)})
	}
	statuses := []string{"new", "paid", "shipped", "cancelled"}
	for i := 1; i <= 60; i++ {
		orders = append(orders, map[string]any{"customer_name": fmt.Sprintf("Customer %d with a rather long family name", i), "phone": "+97150123456", "status": statuses[i%4],
			"total": float64(i*37) + 0.5, "note": "Leave it at the door"})
	}
	e.publishDef(owner, "shop", &appdef.App{
		Tables: []appdef.Table{
			{Name: "texts", Label: "Shop texts", Columns: []appdef.Column{{Name: "key", Type: "text"}, {Name: "en", Type: "text"}, {Name: "ar", Type: "text"}}},
			{Name: "orders", Label: "Orders", Columns: []appdef.Column{{Name: "customer_name", Type: "text"}, {Name: "phone", Type: "text"},
				{Name: "status", Type: "text", Options: statuses}, {Name: "total", Type: "real"}, {Name: "note", Type: "text"}}},
			{Name: "products", Label: "Products", Columns: []appdef.Column{{Name: "name", Type: "text"}, {Name: "price", Type: "real"}, {Name: "active", Type: "boolean"}}},
			{Name: "notes", Label: "Notes", Columns: []appdef.Column{{Name: "title", Type: "text"}}},
		},
		Seed: map[string][]map[string]any{"texts": texts, "orders": orders,
			"products": {{"name": "Royal Oud", "price": 250.0, "active": 1}, {"name": "White Musk", "price": 95.0, "active": 0}}},
		Templates: map[string]string{"t": "shop"},
		Routes:    []appdef.Route{{Method: "GET", Path: "/", Template: "t"}},
	})
	// A second app on preview data: payments, customers and activity.
	ctx := context.Background()
	e.applyDef(owner, "lina-cakes", &appdef.App{
		Tables: []appdef.Table{{Name: "orders", Columns: []appdef.Column{{Name: "item", Type: "text"}}}},
		Scripts: map[string]string{"buy": `function handle(req) {
			const id = db.exec("INSERT INTO orders (item) VALUES ('Cake')").lastInsertId;
			return {redirect: payments.checkout({items: [{name: "Cake", price: 40, quantity: 2}], reference: "order-" + id}).url} }`},
		Templates: map[string]string{"t": "x"},
		Routes:    []appdef.Route{{Method: "GET", Path: "/", Template: "t"}, {Method: "POST", Path: "/buy", Script: "buy"}},
	})
	for i := 0; i < 40; i++ {
		res, err := e.p.TestRequest(ctx, "lina-cakes", platform.TestRequestInput{Method: "POST", Path: "/buy"})
		if err != nil {
			t.Fatal(err)
		}
		e.p.TestRequest(ctx, "lina-cakes", platform.TestRequestInput{Method: "POST", Path: res.Location, Form: map[string]string{"decision": "lina-cakes"}})
	}
	for i := 1; i <= 10; i++ { // the sign-up limit allows 10 in a row
		name := fmt.Sprintf("Visitor %d", i)
		switch {
		case i%9 == 0:
			name = "فاطمة الزهراء عبد الله"
		case i%7 == 0:
			name = "Someone with a really very long name that will not fit in the list"
		}
		e.signUpVisitor("shop.renoxium.test", fmt.Sprintf("v%d@example.com", i), name)
	}
	for i := 1; i <= 70; i++ {
		e.p.RecordActivity("lina-cakes", platform.Caller{Email: "owner@shop.test"}, "", "panel", "edit", fmt.Sprintf("orders #%d: status changed to paid", i))
	}
	owner.Get(e.base + "/apps/lina-cakes/data-stage?stage=preview&back=/apps/lina-cakes/payments")
	// The operator, with 40 accounts to list.
	for i := 1; i <= 38; i++ {
		u, _, err := e.acc.SignInVerified(fmt.Sprintf("merchant%d@shop.ae", i), "email")
		if err == nil && i%5 == 0 {
			e.acc.SetName(u.ID, "خالد", "المنصوري")
		}
	}
	ops := e.browser()
	e.signupPassword(ops, "ops@renoxium.ae")
	e.signIn(ops, "ops@renoxium.ae", "/")
	u, _ := url.Parse(e.base)
	var opsCookies []map[string]any
	for _, c := range ops.Jar.Cookies(u) {
		opsCookies = append(opsCookies, map[string]any{"name": c.Name, "value": c.Value, "url": e.base})
	}
	var cookies []map[string]any
	for _, c := range owner.Jar.Cookies(u) {
		cookies = append(cookies, map[string]any{"name": c.Name, "value": c.Value, "url": e.base})
	}
	pu, _ := url.Parse(e.base + "/apps/lina-cakes/")
	for _, c := range owner.Jar.Cookies(pu) {
		if c.Name == "rx_data" {
			cookies = append(cookies, map[string]any{"name": c.Name, "value": c.Value, "domain": u.Hostname(), "path": "/apps/lina-cakes"})
		}
	}
	raw, _ := json.Marshal(map[string]any{"base": e.base, "cookies": cookies, "ops": opsCookies})
	os.WriteFile(out, raw, 0o644)
	t.Logf("serving %s", e.base)
	for {
		if _, err := os.Stat(stop); err == nil {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}
