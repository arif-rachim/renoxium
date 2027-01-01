package web_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// The admin form's richer fields post their own parts; the save turns them into the column's value.
func TestAdminWidgets(t *testing.T) {
	e := newEnv(t)
	owner := e.browser()
	e.signupPassword(owner, "widgets@shop.ae")
	five := 5.0
	def := &appdef.App{Tables: []appdef.Table{{Name: "items", Columns: []appdef.Column{
		{Name: "name", Type: "text"},
		{Name: "features", Type: "text", Input: "tags", Options: []string{"Lock", "LED", "Wheels"}},
		{Name: "service_minutes", Type: "integer", Input: "duration"},
		{Name: "website", Type: "text"}, {Name: "instagram", Type: "text"}, {Name: "contact_email", Type: "text"},
		{Name: "door_color", Type: "text"}, {Name: "rating", Type: "integer", Max: &five},
		{Name: "notes", Type: "text", MaxLength: 5},
	}}}, Templates: map[string]string{"t": "x"}, Routes: []appdef.Route{{Method: "GET", Path: "/", Template: "t"}}}
	e.publishDef(owner, "widget-shop", def)
	csrf := e.csrf(owner, "/apps/widget-shop/t/items/new")
	form := url.Values{"csrf": {csrf}, "name": {"A"}, "features__tags": {"1"}, "features": {"Lock", "Wheels"},
		"service_minutes__h": {"1"}, "service_minutes__m": {"30"}, "website": {"shop.ae"}, "instagram": {"https://instagram.com/al.noor/"},
		"contact_email": {"Maya@Shop.AE"}, "door_color": {"c9a227"}, "rating": {"4"}}
	r, err := owner.PostForm(e.base+"/apps/widget-shop/t/items/new", form)
	if err != nil || !strings.Contains(r.Header.Get("Location"), "saved=1") {
		body := read(t, r)
		i := strings.Index(body, `<p class="field-error">`)
		t.Fatalf("save: %v %d %s", err, r.StatusCode, body[max(0, i):])
	}
	row, err := e.p.AdminGet(context.Background(), "widget-shop", "items", 1)
	if err != nil || row["features"] != "Lock, Wheels" || row["service_minutes"] != int64(90) || row["website"] != "https://shop.ae" ||
		row["instagram"] != "al.noor" || row["contact_email"] != "maya@shop.ae" || row["door_color"] != "#C9A227" || row["rating"] != int64(4) {
		t.Fatalf("row: %v %v", row, err)
	}
	r, _ = owner.Get(e.base + r.Header.Get("Location"))
	page := read(t, r)
	for _, want := range []string{`value="1"`, `value="30"`, `value="shop.ae"`, `value="Lock" id="f-features" checked`, `class="rxstars"`} {
		if !strings.Contains(page, want) {
			t.Errorf("edit page misses %q", want)
		}
	}
	form.Set("rating", "7")
	form.Set("notes", "too long")
	r, _ = owner.PostForm(e.base+"/apps/widget-shop/t/items/1", form)
	if body := read(t, r); r.StatusCode != 422 || !strings.Contains(body, "Use 5 or less.") || !strings.Contains(body, "Keep it to 5 characters or fewer.") {
		t.Fatalf("limits: %d", r.StatusCode)
	}
}
