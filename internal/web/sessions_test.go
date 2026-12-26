package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Signing out of other browsers keeps this one; with the box ticked it
// also disconnects the account's AI assistants.
func TestSignOutOtherBrowsers(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signupPassword(c, "lina@shop.ae")
	other := e.browser()
	token := e.csrf(other, "/login")
	other.PostForm(e.base+"/login", url.Values{"csrf": {token}, "email": {"lina@shop.ae"}, "password": {"correct horse battery"}})
	agent := e.connect(c, e.registerClient()).AccessToken

	r, _ := c.Get(e.base + "/account")
	if page := read(t, r); !strings.Contains(page, "signed in on 2 browsers") {
		t.Fatalf("count missing: %s", page)
	}
	agentWorks := func() bool {
		req, _ := http.NewRequest("POST", e.base+"/mcp", strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+agent)
		r, _ := http.DefaultClient.Do(req)
		read(t, r)
		return r.StatusCode != 401
	}

	r, _ = c.PostForm(e.base+"/account/sessions/end", url.Values{"csrf": {e.csrf(c, "/account")}})
	if page := read(t, r); r.StatusCode != 200 || !strings.Contains(page, "Signed out of 1 other browser.") {
		t.Fatalf("end: %d %s", r.StatusCode, page)
	}
	if r, _ := other.Get(e.base + "/account"); read(t, r) != "" && r.StatusCode == 200 {
		t.Fatal("other browser still signed in")
	}
	if r, _ := c.Get(e.base + "/account"); read(t, r) == "" || r.StatusCode != 200 {
		t.Fatal("this browser was signed out")
	}
	if !agentWorks() {
		t.Fatal("assistant disconnected without the box")
	}

	r, _ = c.PostForm(e.base+"/account/sessions/end", url.Values{"csrf": {e.csrf(c, "/account")}, "assistants": {"1"}})
	if page := read(t, r); !strings.Contains(page, "every AI assistant was disconnected") {
		t.Fatalf("end with assistants: %s", page)
	}
	if agentWorks() {
		t.Fatal("assistant still connected")
	}
}
