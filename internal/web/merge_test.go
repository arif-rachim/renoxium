package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestMergeAccounts(t *testing.T) {
	e := newEnv(t)
	post := func(c *http.Client, path string, form url.Values) (int, string, *http.Response) {
		form.Set("csrf", e.csrf(c, "/account"))
		r, _ := c.PostForm(e.base+path, form)
		return r.StatusCode, read(t, r), r
	}
	noRedirect := func(c *http.Client) *http.Client {
		cc := *c
		cc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		return &cc
	}

	// An older email account with an app; a new WhatsApp account adds that email.
	oldC := e.browser()
	e.signup(oldC, "fatima@shop.ae")
	old, _ := e.acc.UserByIdent("fatima@shop.ae", "email")
	if _, err := e.p.CreateApp(old.ID, "al-noor"); err != nil {
		t.Fatal(err)
	}
	c := e.browser()
	e.signIn(c, "+971501234567", "/")
	newU, _ := e.acc.UserByIdent("+971501234567", "whatsapp")

	mails := e.mail.count()
	code, page, _ := post(c, "/account/link", url.Values{"method": {"email"}, "email": {"fatima@shop.ae"}})
	if code != 200 || !strings.Contains(page, "fatima@shop.ae already has a Renoxium account") || !strings.Contains(page, "has 1 app") ||
		!strings.Contains(page, "Send code to merge") {
		t.Fatalf("offer: %d", code)
	}
	if e.mail.count() != mails {
		t.Fatal("a code was sent before choosing to merge")
	}
	code, page, _ = post(c, "/account/link", url.Values{"ident": {"fatima@shop.ae"}, "merge": {"1"}})
	if code != 200 || !strings.Contains(page, "Code to merge, sent by email to fatima@shop.ae") || !strings.Contains(page, `name="merge" value="1"`) {
		t.Fatalf("send merge code: %d", code)
	}
	sent := codeMailRE.FindStringSubmatch(e.mail.last(t, "fatima@shop.ae", "sign_in_code").Text)[1]
	// A link code (no merge) for the same address does nothing.
	if code, _, _ := post(c, "/account/link/check", url.Values{"ident": {"fatima@shop.ae"}, "code": {sent}}); code != 401 {
		t.Fatalf("the merge code worked as a link code: %d", code)
	}
	code, _, r := post(noRedirect(c), "/account/link/check", url.Values{"ident": {"fatima@shop.ae"}, "code": {sent}, "merge": {"1"}})
	if code != 303 || r.Header.Get("Location") != "/account?merged=1" {
		t.Fatalf("merge: %d %s", code, r.Header.Get("Location"))
	}
	// Signed in to the older account now; it has the number and the app.
	r, _ = c.Get(e.base + "/account?merged=1")
	if page := read(t, r); !strings.Contains(page, "Your accounts are merged") || !strings.Contains(page, "&#43;971501234567") || !strings.Contains(page, "fatima@shop.ae") {
		t.Fatal("account page after the merge")
	}
	if u, _ := e.acc.UserByIdent("+971501234567", "whatsapp"); u.ID != old.ID {
		t.Fatalf("the number reaches %s, want %s", u.ID, old.ID)
	}
	if _, err := e.acc.User(newU.ID); err == nil {
		t.Fatal("the new, empty account is still there")
	}
	if apps, _ := e.p.Apps(old.ID); len(apps) != 1 {
		t.Fatal("the app is gone")
	}
	if m := e.mail.last(t, "fatima@shop.ae", "accounts_merged"); !strings.Contains(m.Text, "+971501234567") {
		t.Fatalf("notice: %q", m.Text)
	}

	// The account with apps adds the number of an empty account: it stays.
	e.signIn(e.browser(), "+971509990000", "/")
	empty, _ := e.acc.UserByIdent("+971509990000", "whatsapp")
	sara := e.browser()
	e.signup(sara, "sara@shop.ae")
	saraU, _ := e.acc.UserByIdent("sara@shop.ae", "email")
	e.p.CreateApp(saraU.ID, "sara-cakes")
	if code, page, _ := post(sara, "/account/link", url.Values{"method": {"whatsapp"}, "country": {"AE"}, "phone": {"509990000"}}); code != 200 ||
		!strings.Contains(page, "That account is empty") {
		t.Fatalf("offer to keep this account: %d", code)
	}
	post(sara, "/account/link", url.Values{"ident": {"+971509990000"}, "merge": {"1"}})
	if code, page, _ := post(sara, "/account/link/check", url.Values{"ident": {"+971509990000"}, "code": {e.wa.last(t)}, "merge": {"1"}}); code != 200 ||
		!strings.Contains(page, "is merged into this one") {
		t.Fatalf("merge into this account: %d", code)
	}
	if u, _ := e.acc.UserByIdent("+971509990000", "whatsapp"); u.ID != saraU.ID {
		t.Fatal("the number does not reach this account")
	}
	if _, err := e.acc.User(empty.ID); err == nil {
		t.Fatal("the empty account is still there")
	}

	// Both with apps: no merge, a pointer to support.
	omar := e.browser()
	e.signIn(omar, "+971508880000", "/")
	omarU, _ := e.acc.UserByIdent("+971508880000", "whatsapp")
	e.p.CreateApp(omarU.ID, "omar-garage")
	lina := e.browser()
	e.signup(lina, "lina@shop.ae")
	linaU, _ := e.acc.UserByIdent("lina@shop.ae", "email")
	e.p.CreateApp(linaU.ID, "lina-flowers")
	if code, page, _ := post(omar, "/account/link", url.Values{"method": {"email"}, "email": {"lina@shop.ae"}}); code != 409 || !strings.Contains(page, "both accounts have apps") {
		t.Fatalf("both with apps: %d", code)
	}
	// Both with a number: the other's number would be lost.
	if code, page, _ := post(omar, "/account/link", url.Values{"method": {"email"}, "email": {"fatima@shop.ae"}}); code != 409 || !strings.Contains(page, "has its own WhatsApp number") {
		t.Fatalf("clash: %d", code)
	}
}
