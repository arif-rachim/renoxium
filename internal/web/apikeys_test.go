package web_test

import (
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

func TestAPIKeysPage(t *testing.T) {
	e := newEnv(t)
	owner := e.browser()
	e.signup(owner, "huda@shop.ae")
	e.publishDef(owner, "huda-shop", &appdef.App{Templates: map[string]string{"t": "shop"},
		Scripts: map[string]string{"s": `function handle(req) { return {json: {ok: true}} }`},
		Routes:  []appdef.Route{{Method: "GET", Path: "/", Template: "t"}, {Method: "GET", Path: "/api/ping", Script: "s", Auth: "api_key"}}})
	r, _ := owner.Get(e.base + "/apps/huda-shop/api")
	if page := read(t, r); r.StatusCode != 200 || !strings.Contains(page, "GET /api/ping") || !strings.Contains(page, "No keys yet") {
		t.Fatalf("api page: %d %s", r.StatusCode, page)
	}
	r, _ = owner.PostForm(e.base+"/apps/huda-shop/api", url.Values{"csrf": {e.csrf(owner, "/apps/huda-shop/api")}, "action": {"create"}, "name": {"POS"}, "kind": {"live"}})
	page := read(t, r)
	key := regexp.MustCompile(`rx_live_[A-Za-z0-9_]+`).FindString(page)
	if r.StatusCode != 200 || key == "" || !strings.Contains(page, "Copy it now") {
		t.Fatalf("create: %d %s", r.StatusCode, page)
	}
	r, _ = owner.Get(e.base + "/apps/huda-shop/api")
	if page := read(t, r); strings.Contains(page, key) || !strings.Contains(page, "POS") {
		t.Fatal("the key is shown again or not listed")
	}
	other := e.browser()
	e.signup(other, "x@other.ae")
	if r, _ := other.Get(e.base + "/apps/huda-shop/api"); r.StatusCode != 404 {
		t.Fatalf("stranger: %d", r.StatusCode)
	}
}
