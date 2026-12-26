package web_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/web"
)

var waCodeOnPageRE = regexp.MustCompile(`RX-[0-9A-Z]{4}-[0-9A-Z]{4}`)

func TestContinueWithWhatsApp(t *testing.T) {
	e := newEnv(t)
	rep := &fakeReplier{}
	e.site.WhatsApp = web.WhatsAppInbox{VerifyToken: "v", AppSecret: "app-secret", PhoneNumberID: "123", Replier: rep}

	post := func(payload string) {
		t.Helper()
		mac := hmac.New(sha256.New, []byte("app-secret"))
		mac.Write([]byte(payload))
		req, _ := http.NewRequest("POST", e.base+"/whatsapp/webhook", strings.NewReader(payload))
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if read(t, r); r.StatusCode != 200 {
			t.Fatalf("webhook: %d", r.StatusCode)
		}
		e.site.WaitBackground()
	}

	// No number: no button.
	c := e.browser()
	r, _ := c.Get(e.base + "/login")
	if strings.Contains(read(t, r), "Continue with WhatsApp") {
		t.Fatal("button shown without a sign-in number")
	}
	e.site.SignIn.WhatsAppNumber = "971507318075"
	r, _ = c.Get(e.base + "/login?next=/account")
	if !strings.Contains(read(t, r), "Continue with WhatsApp") {
		t.Fatal("no button")
	}

	csrf := e.csrf(c, "/login")
	r, _ = c.PostForm(e.base+"/login/whatsapp", url.Values{"csrf": {csrf}, "next": {"/account"}})
	page := read(t, r)
	code := waCodeOnPageRE.FindString(page)
	if r.StatusCode != 200 || code == "" || !strings.Contains(page, "https://wa.me/971507318075?text=Sign%20me%20in%20to%20Renoxium%3A%20"+code) {
		t.Fatalf("waiting page: %d %s", r.StatusCode, page)
	}
	status := func() string {
		r, _ := c.Get(e.base + "/login/whatsapp/status")
		return read(t, r)
	}
	if s := status(); s != `{"state":"pending"}` {
		t.Fatalf("status %s", s)
	}
	// Finishing before the message does nothing.
	r, _ = c.PostForm(e.base+"/login/whatsapp/finish", url.Values{"csrf": {csrf}, "next": {"/account"}})
	if read(t, r); r.StatusCode != 400 {
		t.Fatalf("early finish: %d", r.StatusCode)
	}

	// The person sends the message (twice, as Meta sometimes delivers it).
	msg := waPayload("wamid.s1", "971501234567", "Sign me in to Renoxium: "+code+"\n\n(Send this only...)", time.Now())
	post(msg)
	post(msg)
	if rep.count() != 1 || !strings.Contains(rep.sent[0], "+971501234567: You're signed in to Renoxium") {
		t.Fatalf("answers: %q", rep.sent)
	}
	if n := e.p.WhatsAppUnhandled(); n != 0 {
		t.Fatal("sign-in message stored in the inbox")
	}
	if s := status(); s != `{"state":"ready"}` {
		t.Fatalf("status %s", s)
	}
	// Another browser cannot finish it.
	other := e.browser()
	oc := e.csrf(other, "/login")
	r, _ = other.PostForm(e.base+"/login/whatsapp/finish", url.Values{"csrf": {oc}})
	if read(t, r); r.StatusCode != 400 {
		t.Fatalf("other browser finished: %d", r.StatusCode)
	}

	r, _ = c.PostForm(e.base+"/login/whatsapp/finish", url.Values{"csrf": {csrf}, "next": {"/account"}})
	read(t, r)
	if r.StatusCode != http.StatusSeeOther || !strings.Contains(r.Header.Get("Location"), "account") {
		t.Fatalf("finish: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	u, err := e.acc.UserByIdent("+971501234567", accounts.KindWhatsApp)
	if err != nil {
		t.Fatal("no account made")
	}
	r, _ = c.Get(e.base + "/account")
	if read(t, r); r.StatusCode != 200 {
		t.Fatalf("not signed in: %d", r.StatusCode)
	}
	// For the STOP window, nothing a STOP could not take back: no other way
	// to sign in, no export of the data.
	ac := e.csrf(c, "/account")
	r, _ = c.PostForm(e.base+"/account/link", url.Values{"csrf": {ac}, "ident": {"thief@example.com"}})
	if body := read(t, r); r.StatusCode != http.StatusForbidden || !strings.Contains(body, "For your safety") {
		t.Fatalf("link during the STOP window: %d %s", r.StatusCode, body)
	}
	r, _ = c.Get(e.base + "/account/export")
	if read(t, r); r.StatusCode != http.StatusForbidden {
		t.Fatalf("export during the STOP window: %d", r.StatusCode)
	}

	// An old or unknown code gets told so.
	post(waPayload("wamid.s2", "971501234567", "Sign me in to Renoxium: RX-2222-2222", time.Now()))
	if rep.count() != 2 || !strings.Contains(rep.sent[1], "expired") {
		t.Fatalf("answers: %q", rep.sent)
	}

	// STOP signs that browser out.
	post(waPayload("wamid.s3", "971501234567", "stop", time.Now()))
	if rep.count() != 3 || !strings.Contains(rep.sent[2], "stopped") {
		t.Fatalf("answers: %q", rep.sent)
	}
	r, _ = c.Get(e.base + "/account")
	if read(t, r); r.StatusCode == 200 {
		t.Fatal("still signed in after STOP")
	}
	if again, _ := e.acc.UserByIdent("+971501234567", accounts.KindWhatsApp); again.ID != u.ID {
		t.Fatal("account changed")
	}

	// An ordinary message still reaches the inbox.
	post(waPayload("wamid.s4", "971501234567", "Hello, a question", time.Now()))
	if n := e.p.WhatsAppUnhandled(); n == 0 {
		t.Fatal("ordinary message lost")
	}
}
