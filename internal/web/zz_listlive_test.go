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

	"github.com/arif-rachim/renoxium/internal/appdef"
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
	u, _ := url.Parse(e.base)
	var cookies []map[string]any
	for _, c := range owner.Jar.Cookies(u) {
		cookies = append(cookies, map[string]any{"name": c.Name, "value": c.Value, "url": e.base})
	}
	raw, _ := json.Marshal(map[string]any{"base": e.base, "cookies": cookies})
	os.WriteFile(out, raw, 0o644)
	t.Logf("serving %s", e.base)
	for {
		if _, err := os.Stat(stop); err == nil {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}
