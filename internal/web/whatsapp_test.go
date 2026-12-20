package web_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/web"
)

type fakeReplier struct {
	mu   sync.Mutex
	sent []string // "phone: text"
}

func (f *fakeReplier) SendText(_ context.Context, phone, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, phone+": "+text)
	return nil
}

func (f *fakeReplier) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

func waPayload(id, from, text string, at time.Time) string {
	return fmt.Sprintf(`{"object":"whatsapp_business_account","entry":[{"changes":[{"field":"messages","value":{"metadata":{"phone_number_id":"123"},
"contacts":[{"profile":{"name":"Fatima"},"wa_id":%q}],"messages":[{"from":%q,"id":%q,"timestamp":"%d","type":"text","text":{"body":%q}}]}}]}]}`,
		from, from, id, at.Unix(), text)
}

func TestWhatsAppWebhook(t *testing.T) {
	e := newEnv(t)
	rep := &fakeReplier{}
	e.site.WhatsApp = web.WhatsAppInbox{VerifyToken: "verify-me", AppSecret: "app-secret", PhoneNumberID: "123", Replier: rep}
	e.site.Operators = []string{"ops@renoxium.ae"}

	// Meta checks the callback URL.
	r, _ := http.Get(e.base + "/whatsapp/webhook?hub.mode=subscribe&hub.verify_token=verify-me&hub.challenge=4242")
	if body := read(t, r); r.StatusCode != 200 || body != "4242" {
		t.Fatalf("verify: %d %q", r.StatusCode, body)
	}
	r, _ = http.Get(e.base + "/whatsapp/webhook?hub.mode=subscribe&hub.verify_token=wrong&hub.challenge=4242")
	if read(t, r); r.StatusCode != 403 {
		t.Fatalf("wrong verify token: %d", r.StatusCode)
	}

	post := func(payload, secret string) int {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(payload))
		req, _ := http.NewRequest("POST", e.base+"/whatsapp/webhook", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		read(t, r)
		e.site.WaitBackground()
		return r.StatusCode
	}
	now := time.Now()
	if code := post(waPayload("wamid.1", "971501234567", "Hi, my code did not come", now), "forged"); code != 401 {
		t.Fatalf("forged delivery: %d", code)
	}
	if rep.count() != 0 {
		t.Fatal("forged delivery answered")
	}
	if code := post(waPayload("wamid.1", "971501234567", "Hi, my code did not come", now), "app-secret"); code != 200 {
		t.Fatalf("delivery: %d", code)
	}
	// Meta delivers the same message again, then a second one: one automatic answer a day.
	post(waPayload("wamid.1", "971501234567", "Hi, my code did not come", now), "app-secret")
	post(waPayload("wamid.2", "971501234567", "Hello?", now.Add(time.Second)), "app-secret")
	if rep.count() != 1 || !strings.HasPrefix(rep.sent[0], "+971501234567: Hi, thanks for messaging Renoxium!") {
		t.Fatalf("automatic answers: %q", rep.sent)
	}
	if m := e.mail.last(t, "abuse@renoxium.test", "whatsapp_message"); !strings.Contains(m.Text, "Hello?") || !strings.Contains(m.Subject, "Fatima") {
		t.Fatalf("operator email: %+v", m)
	}

	// The operator reads and answers in the panel.
	ops := e.browser()
	e.signup(ops, "ops@renoxium.ae")
	r, _ = ops.Get(e.base + "/operator/whatsapp")
	page := read(t, r)
	for _, want := range []string{"Fatima · &#43;971501234567", "Hi, my code did not come", "Hello?", "2 new", "automatic answer", "Send on WhatsApp",
		`href="/operator/whatsapp" aria-current="page">WhatsApp <span class="navbadge" aria-label="2 new">2</span>`} {
		if !strings.Contains(page, want) {
			t.Errorf("inbox lacks %q", want)
		}
	}
	if strings.Count(page, "Hi, my code did not come") != 1 {
		t.Error("duplicate delivery stored twice")
	}
	csrf := e.csrf(ops, "/operator/whatsapp")
	r, _ = ops.PostForm(e.base+"/operator/whatsapp/reply", url.Values{"csrf": {csrf}, "phone": {"+971501234567"}, "text": {"Sorry! Try again now."}})
	read(t, r)
	if rep.count() != 2 || rep.sent[1] != "+971501234567: Sorry! Try again now." {
		t.Fatalf("answer: %q", rep.sent)
	}
	r, _ = ops.Get(e.base + "/operator/whatsapp")
	if page := read(t, r); strings.Contains(page, " new</span>") || strings.Contains(page, `class="navbadge"`) || !strings.Contains(page, "Sorry! Try again now.") {
		t.Error("answered thread still open, or answer not shown")
	}
	// No free answer to someone who never wrote (or wrote more than 24 hours ago).
	r, _ = ops.PostForm(e.base+"/operator/whatsapp/reply", url.Values{"csrf": {csrf}, "phone": {"+971509999999"}, "text": {"hi"}})
	read(t, r)
	if rep.count() != 2 {
		t.Fatal("answered outside the 24-hour window")
	}
	// The side menu asks for the count every minute.
	r, _ = ops.Get(e.base + "/operator/whatsapp/count")
	if body := read(t, r); r.StatusCode != 200 || body != `{"unhandled":0}` {
		t.Fatalf("count after answering: %d %s", r.StatusCode, body)
	}
	post(waPayload("wamid.3", "971501234567", "Thanks!", time.Now()), "app-secret")
	r, _ = ops.Get(e.base + "/operator/whatsapp/count")
	if body := read(t, r); body != `{"unhandled":1}` {
		t.Fatalf("count after a new message: %s", body)
	}
	if r, _ := e.browser().Get(e.base + "/operator/whatsapp/count"); r.StatusCode != 404 {
		t.Fatalf("stranger count: %d", r.StatusCode)
	}
	// Strangers do not see the inbox.
	if r, _ := e.browser().Get(e.base + "/operator/whatsapp"); r.StatusCode != 404 {
		t.Fatalf("stranger: %d", r.StatusCode)
	}
}
