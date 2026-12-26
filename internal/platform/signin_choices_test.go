package platform_test

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// The sign-in page offers what Renoxium's own does: one WhatsApp message,
// a code by WhatsApp or email, and the password form folded away.
func TestEmailCodeSignIn(t *testing.T) {
	p, box := newAuthPlatform(t)
	p.CreateApp("usr_test", "club")
	def := membersApp()
	delete(def.Templates, "auth_login")
	p.ApplyChange(context.Background(), "club", def)
	p.Publish("club", 0)
	v := newVisitor(t, p, "club.renoxium.test")

	page := v.do("GET", "/_rx/auth/login", nil).Body.String()
	for _, want := range []string{"Sign in or create an account", `action="/_rx/auth/email"`, "Sign in with email and password", `action="/_rx/auth/login"`} {
		if !strings.Contains(page, want) {
			t.Fatalf("sign-in page lacks %q", want)
		}
	}
	if strings.Contains(page, `action="/_rx/auth/whatsapp"`) {
		t.Fatal("Continue with WhatsApp offered without Renoxium's number")
	}
	if w := v.submit("/_rx/auth/login", "/_rx/auth/email", url.Values{"email": {"nope"}}); w.Code != 400 {
		t.Fatalf("bad address: %d", w.Code)
	}
	w := v.submit("/_rx/auth/login?next=/account", "/_rx/auth/email", url.Values{"email": {"Aisha@Mail.ae"}, "next": {"/account"}})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "aisha@mail.ae") {
		t.Fatalf("send: %d %s", w.Code, w.Body.String())
	}
	code := regexp.MustCompile(`\b\d{6}\b`).FindString(box.last(t, "sign_in_code").Text)
	if code == "" {
		t.Fatal("no code in the email")
	}
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	verify := func(c string) int {
		return v.submit("/_rx/auth/login", "/_rx/auth/email/verify", url.Values{"email": {"aisha@mail.ae"}, "code": {c}, "name": {"Aisha"}, "next": {"/account"}}).Code
	}
	if c := verify(wrong); c != 401 {
		t.Fatalf("wrong code: %d", c)
	}
	if c := verify(code); c != 303 {
		t.Fatalf("right code: %d", c)
	}
	if w := v.do("GET", "/account", nil); !strings.Contains(w.Body.String(), `"email":"aisha@mail.ae"`) || !strings.Contains(w.Body.String(), `"name":"Aisha"`) {
		t.Fatalf("account: %s", w.Body.String())
	}
	if c := verify(code); c != 400 {
		t.Fatalf("a code worked twice: %d", c)
	}
}

func TestContinueWithWhatsAppForVisitors(t *testing.T) {
	p, _ := newAuthPlatform(t)
	p.SetVisitorWhatsAppNumber("971507318075")
	p.CreateApp("usr_test", "club")
	def := membersApp()
	delete(def.Templates, "auth_login")
	p.ApplyChange(context.Background(), "club", def)
	p.Publish("club", 0)
	ctx := context.Background()
	v := newVisitor(t, p, "club.renoxium.test")

	if !strings.Contains(v.do("GET", "/_rx/auth/login", nil).Body.String(), `action="/_rx/auth/whatsapp"`) {
		t.Fatal("no Continue with WhatsApp")
	}
	w := v.submit("/_rx/auth/login?next=/account", "/_rx/auth/whatsapp", url.Values{"next": {"/account"}})
	body := w.Body.String()
	code := regexp.MustCompile(`SI-[0-9A-Z]{4}-[0-9A-Z]{4}`).FindString(body)
	if w.Code != 200 || code == "" || !strings.Contains(body, "https://wa.me/971507318075?text=Sign%20me%20in%20to%20") {
		t.Fatalf("waiting page: %d %s", w.Code, body)
	}
	// The sign-in host allows no scripts; the waiting page's own script
	// carries the nonce its policy names, and may ask for the status.
	csp := w.Header().Get("Content-Security-Policy")
	nonce := regexp.MustCompile(`<script nonce="([^"]+)"`).FindStringSubmatch(body)
	if nonce == nil || !strings.Contains(csp, "script-src 'nonce-"+nonce[1]+"'") || !strings.Contains(csp, "connect-src 'self'") {
		t.Fatalf("waiting page script blocked: %q", csp)
	}
	status := func() string { return v.doAt(v.idHost(), "GET", "/_rx/auth/whatsapp/status", nil).Body.String() }
	if s := status(); !strings.Contains(s, "pending") {
		t.Fatalf("status before the message: %s", s)
	}
	// Finishing before the message does nothing.
	finish := func() int {
		return v.submit("/_rx/auth/login", "/_rx/auth/whatsapp/finish", url.Values{"next": {"/account"}}).Code
	}
	if c := finish(); c != 400 {
		t.Fatalf("finish before the message: %d", c)
	}
	// Messages without a code are not ours.
	if ok, _ := p.TakeVisitorWhatsAppSignIn(ctx, "+971501112222", "hello, do you deliver?"); ok {
		t.Fatal("an ordinary message was taken")
	}
	if ok, _ := p.TakeVisitorWhatsAppSignIn(ctx, "+971501112222", "STOP"); ok {
		t.Fatal("an ordinary STOP was taken")
	}
	ok, reply := p.TakeVisitorWhatsAppSignIn(ctx, "+971501112222", "Sign me in to Club: "+strings.ToLower(code))
	if !ok || !strings.Contains(reply, "signed in") {
		t.Fatalf("confirm: %v %q", ok, reply)
	}
	if ok, reply := p.TakeVisitorWhatsAppSignIn(ctx, "+971501112222", "Sign me in: "+code); !ok || reply != "" {
		t.Fatalf("Meta's repeat: %v %q", ok, reply)
	}
	if ok, reply := p.TakeVisitorWhatsAppSignIn(ctx, "+971509999999", code); !ok || !strings.Contains(reply, "expired") {
		t.Fatalf("someone else's message with the same code: %v %q", ok, reply)
	}
	if s := status(); !strings.Contains(s, "ready") {
		t.Fatalf("status after the message: %s", s)
	}
	// Another browser cannot finish it.
	if c := newVisitor(t, p, "club.renoxium.test").submit("/_rx/auth/login", "/_rx/auth/whatsapp/finish", url.Values{}).Code; c != 400 {
		t.Fatalf("another browser finished: %d", c)
	}
	// A new visitor is asked their name once, like on Renoxium.
	if w := v.submit("/_rx/auth/login", "/_rx/auth/whatsapp/finish", url.Values{"next": {"/account"}}); w.Code != 303 || w.Header().Get("Location") != "/_rx/auth/name?next=%2Faccount" {
		t.Fatalf("finish: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := v.do("GET", "/_rx/auth/name?next=/account", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `action="/_rx/auth/name"`) {
		t.Fatalf("name page: %d", w.Code)
	}
	if w := v.do("POST", "/_rx/auth/name", url.Values{"name": {"  "}, "next": {"/account"}}); w.Code != 400 {
		t.Fatalf("empty name: %d", w.Code)
	}
	if w := v.do("POST", "/_rx/auth/name", url.Values{"name": {"Khalid"}, "next": {"/account"}}); w.Code != 303 || w.Header().Get("Location") != "/account" {
		t.Fatalf("save name: %d", w.Code)
	}
	if w := v.do("GET", "/_rx/auth/name?next=/account", nil); w.Code != 303 {
		t.Fatalf("asked again after giving a name: %d", w.Code)
	}
	if w := v.do("GET", "/account", nil); !strings.Contains(w.Body.String(), `"phone":"+971501112222"`) || !strings.Contains(w.Body.String(), `"name":"Khalid"`) {
		t.Fatalf("account: %s", w.Body.String())
	}
	// STOP within 10 minutes signs that visitor out.
	if ok, reply := p.TakeVisitorWhatsAppSignIn(ctx, "+971501112222", " stop "); !ok || !strings.Contains(reply, "signed out") {
		t.Fatalf("stop: %v %q", ok, reply)
	}
	if w := v.do("GET", "/account", nil); w.Code != 303 {
		t.Fatalf("still signed in after STOP: %d", w.Code)
	}
}
