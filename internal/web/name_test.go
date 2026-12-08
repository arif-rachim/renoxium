package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// A new account gives its name once, right after the first code; then
// signing in goes straight to the page asked for.
func TestNameStep(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	token := e.csrf(c, "/login")
	c.PostForm(e.base+"/login/code", url.Values{"csrf": {token}, "ident": {"0501234567"}, "next": {"/billing"}})
	r, _ := c.PostForm(e.base+"/login/code/check", url.Values{"csrf": {token}, "ident": {"0501234567"}, "code": {e.wa.last(t)}, "next": {"/billing"}})
	if loc := r.Header.Get("Location"); r.StatusCode != 303 || loc != "/account/name?next=%2Fbilling" {
		t.Fatalf("after the code: %d %s", r.StatusCode, loc)
	}
	// Until it has a name, the dashboard leads back to the step.
	if r, _ := c.Get(e.base + "/"); r.StatusCode != 303 || r.Header.Get("Location") != "/account/name?next=%2F" {
		t.Fatalf("dashboard without a name: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	r, _ = c.Get(e.base + "/account/name?next=%2Fbilling")
	page := read(t, r)
	if !strings.Contains(page, "What is your name?") || !strings.Contains(page, "&#43;971501234567") || !strings.Contains(page, `autocomplete="given-name"`) {
		t.Fatal("name page")
	}
	save := func(first, last, next string) *http.Response {
		r, _ := c.PostForm(e.base+"/account/name", url.Values{"csrf": {e.csrf(c, "/account/name")}, "first_name": {first}, "last_name": {last}, "next": {next}})
		return r
	}
	if r := save("", "Al Noor", "/billing"); r.StatusCode != 400 || !strings.Contains(read(t, r), `value="Al Noor"`) {
		t.Fatalf("no first name: %d", r.StatusCode)
	}
	if r := save("Fatima<script>", "", "/billing"); r.StatusCode != 400 {
		t.Fatalf("markup in a name: %d", r.StatusCode)
	}
	if r := save("Fatima", "Al Noor", "https://evil.example/"); r.StatusCode != 303 || r.Header.Get("Location") != "/" {
		t.Fatalf("outside next: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	if r := save(" Fatima ", "Al  Noor", "/billing"); r.StatusCode != 303 || r.Header.Get("Location") != "/billing" {
		t.Fatalf("save: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	// The dashboard opens now and shows the name, with the F in the avatar.
	r, _ = c.Get(e.base + "/")
	page = read(t, r)
	if r.StatusCode != 200 || !strings.Contains(page, "<strong>Fatima Al Noor</strong>") || !strings.Contains(page, `<span class="avatar" aria-hidden="true">F</span>`) {
		t.Fatalf("dashboard: %d", r.StatusCode)
	}
	// The account page shows it and changes it.
	r, _ = c.Get(e.base + "/account")
	if page := read(t, r); !strings.Contains(page, "Fatima Al Noor · <a href=\"/account/name?next=%2Faccount\">Change</a>") {
		t.Error("account page lacks the name")
	}
	if r, _ := c.Get(e.base + "/account/name?next=%2Faccount"); !strings.Contains(read(t, r), `value="Fatima"`) {
		t.Error("the name page does not show the current name")
	}
	// Signing in again goes straight on.
	if r := e.signIn(e.browser(), "+971501234567", "/account"); r.Header.Get("Location") != "/account" {
		t.Fatalf("second sign-in: %s", r.Header.Get("Location"))
	}
	// Signed out, the name page asks to sign in first.
	if r, _ := e.browser().Get(e.base + "/account/name?next=%2Fbilling"); r.StatusCode != 303 || !strings.HasPrefix(r.Header.Get("Location"), "/login?next=") {
		t.Fatalf("signed out: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
}

// Changing the email or number replaces it; the account's confirmed email
// hears about it.
func TestChangeEmailAndNumber(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "old@shop.ae")
	r, _ := c.Get(e.base + "/account")
	page := read(t, r)
	for _, want := range []string{`<a href="/account?change=email#link">Change</a>`, `id="link"`} {
		if !strings.Contains(page, want) {
			t.Errorf("account page lacks %s", want)
		}
	}
	r, _ = c.Get(e.base + "/account?change=email")
	if page := read(t, r); !strings.Contains(page, "Change your email") || !strings.Contains(page, `value="email" id="l-em" checked`) {
		t.Error("change=email does not open the email tab")
	}
	post := func(path string, form url.Values) (int, string) {
		form.Set("csrf", e.csrf(c, "/account"))
		r, _ := c.PostForm(e.base+path, form)
		return r.StatusCode, read(t, r)
	}
	if code, _ := post("/account/link", url.Values{"method": {"email"}, "email": {"new@shop.ae"}}); code != 200 {
		t.Fatalf("send: %d", code)
	}
	sent := codeMailRE.FindStringSubmatch(e.mail.last(t, "new@shop.ae", "sign_in_code").Text)[1]
	code, page := post("/account/link/check", url.Values{"ident": {"new@shop.ae"}, "code": {sent}})
	if code != 200 || !strings.Contains(page, "new@shop.ae is now yours instead of old@shop.ae") {
		t.Fatalf("change: %d", code)
	}
	if m := e.mail.last(t, "old@shop.ae", "sign_in_changed"); !strings.Contains(m.Text, "changed from old@shop.ae to new@shop.ae") {
		t.Fatalf("notice: %q", m.Text)
	}
	if _, err := e.acc.UserByIdent("old@shop.ae", "email"); err == nil {
		t.Fatal("the old address still signs in")
	}
	// Adding a first WhatsApp number replaces nothing, and tells nobody.
	post("/account/link", url.Values{"method": {"whatsapp"}, "country": {"AE"}, "phone": {"501112222"}})
	if code, page := post("/account/link/check", url.Values{"ident": {"+971501112222"}, "code": {e.wa.last(t)}}); code != 200 || !strings.Contains(page, "is added") {
		t.Fatalf("add number: %d", code)
	}
	// Changing it tells the (new) email.
	post("/account/link", url.Values{"method": {"whatsapp"}, "country": {"AE"}, "phone": {"503334444"}})
	post("/account/link/check", url.Values{"ident": {"+971503334444"}, "code": {e.wa.last(t)}})
	if m := e.mail.last(t, "new@shop.ae", "sign_in_changed"); !strings.Contains(m.Subject, "WhatsApp number") || !strings.Contains(m.Text, "+971501112222 to +971503334444") {
		t.Fatalf("number notice: %q %q", m.Subject, m.Text)
	}
}
