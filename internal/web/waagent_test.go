package web_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/web"
)

// fakeMeta records the texts the agent sends through the Cloud API.
type fakeMeta struct {
	mu   sync.Mutex
	sent []string
}

func (f *fakeMeta) texts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

func TestWhatsAppAgentWebhook(t *testing.T) {
	meta := &fakeMeta{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Text struct{ Body string } `json:"text"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		meta.mu.Lock()
		meta.sent = append(meta.sent, body.Text.Body)
		n := len(meta.sent)
		meta.mu.Unlock()
		fmt.Fprintf(w, `{"messages":[{"id":"wamid.out%d"}]}`, n)
	}))
	defer srv.Close()
	e := newEnvPlans(t, false, func(c *platform.Config) { c.WhatsAppBaseURL = srv.URL })
	rep := &fakeReplier{}
	e.site.WhatsApp = web.WhatsAppInbox{VerifyToken: "verify-me", AppSecret: "app-secret", PhoneNumberID: "123", Replier: rep}

	if err := e.p.UpsertWhatsAppAccount(platform.WAAccount{TenantID: "tenant-zero", WABAID: "waba", PhoneNumberID: "123"}, "tok-agent"); err != nil {
		t.Fatal(err)
	}
	acc, _, _ := e.p.WhatsAppAccountByNumber("123")
	if err := e.p.SetWhatsAppAgentEnabled("tenant-zero", acc.ID, true); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); e.p.RunWhatsAppJobs(ctx, 2, 10*time.Millisecond) }()
	t.Cleanup(func() { cancel(); <-done })

	db, err := sql.Open("sqlite", filepath.Join(e.dir, "platform.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	count := func(query string) int {
		var n int
		if err := db.QueryRow(query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	post := func(payload, secret string) int {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(payload))
		req, _ := http.NewRequest("POST", e.base+"/whatsapp/webhook", strings.NewReader(payload))
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		read(t, r)
		e.site.WaitBackground()
		return r.StatusCode
	}
	waitSent := func(n int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for len(meta.texts()) < n {
			if time.Now().After(deadline) {
				t.Fatalf("sent %q, want %d", meta.texts(), n)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	// A forged delivery stores nothing.
	msg := waPayload("wamid.a1", "971501234567", "Hi, do you deliver?", time.Now())
	if code := post(msg, "forged"); code != 401 {
		t.Fatalf("forged: %d", code)
	}
	if count(`SELECT count(*) FROM wa_messages`)+count(`SELECT count(*) FROM wa_jobs`) != 0 {
		t.Fatal("forged delivery stored")
	}

	// A signed delivery is stored, queued and answered by the worker.
	if code := post(msg, "app-secret"); code != 200 {
		t.Fatalf("delivery: %d", code)
	}
	waitSent(1)
	if got := meta.texts(); got[0] != "Thanks, your message was received. (test reply)" {
		t.Fatalf("reply %q", got)
	}
	time.Sleep(50 * time.Millisecond) // the worker stores the reply after Meta answers
	if in, out, jobs := count(`SELECT count(*) FROM wa_messages WHERE direction = 'in'`), count(`SELECT count(*) FROM wa_messages WHERE direction = 'out'`),
		count(`SELECT count(*) FROM wa_jobs`); in != 1 || out != 1 || jobs != 1 {
		t.Fatalf("rows: in %d, out %d, jobs %d", in, out, jobs)
	}
	if rep.count() != 0 || count(`SELECT count(*) FROM whatsapp_inbox`) != 0 {
		t.Fatal("agent number also went to the daily automatic answer")
	}

	// Meta delivers it again: nothing new.
	post(msg, "app-secret")
	time.Sleep(100 * time.Millisecond)
	if len(meta.texts()) != 1 || count(`SELECT count(*) FROM wa_messages`) != 2 || count(`SELECT count(*) FROM wa_jobs`) != 1 {
		t.Fatalf("replay: sent %q", meta.texts())
	}

	// Delivery updates reach the reply's row.
	status := `{"object":"whatsapp_business_account","entry":[{"changes":[{"field":"messages","value":{"metadata":{"phone_number_id":"123"},
"statuses":[{"id":"wamid.out1","recipient_id":"971501234567","status":"read","timestamp":"%d"}]}}]}]}`
	if code := post(fmt.Sprintf(status, time.Now().Unix()), "app-secret"); code != 200 {
		t.Fatalf("status: %d", code)
	}
	var st string
	db.QueryRow(`SELECT status FROM wa_messages WHERE wa_message_id = 'wamid.out1'`).Scan(&st)
	if st != "read" {
		t.Fatalf("status %q", st)
	}

	// A photo gets the text-only answer.
	photo := `{"object":"whatsapp_business_account","entry":[{"changes":[{"field":"messages","value":{"metadata":{"phone_number_id":"123"},
"messages":[{"from":"971501234567","id":"wamid.a2","timestamp":"%d","type":"image","image":{"caption":""}}]}}]}]}`
	post(fmt.Sprintf(photo, time.Now().Unix()), "app-secret")
	waitSent(2)
	if got := meta.texts(); got[1] != "Sorry, I can only read text messages for now." {
		t.Fatalf("photo reply %q", got)
	}

	// With the agent off, nothing is sent.
	e.p.SetWhatsAppAgentEnabled("tenant-zero", acc.ID, false)
	post(waPayload("wamid.a3", "971501234567", "Hello?", time.Now()), "app-secret")
	deadline := time.Now().Add(2 * time.Second)
	for count(`SELECT count(*) FROM wa_jobs WHERE status = 'done'`) < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := meta.texts(); len(got) != 2 {
		t.Fatalf("agent off but sent %q", got)
	}

	// A number nobody connected, other than the legacy one, is dropped.
	other := strings.Replace(waPayload("wamid.x", "971501234567", "Hi", time.Now()), `"phone_number_id":"123"`, `"phone_number_id":"999"`, 1)
	if code := post(other, "app-secret"); code != 200 || count(`SELECT count(*) FROM whatsapp_inbox`) != 0 {
		t.Fatalf("unknown number: %d", code)
	}
}

// Without a wa_accounts row the number keeps the daily automatic answer.
func TestWhatsAppLegacyWithoutAgent(t *testing.T) {
	e := newEnv(t)
	rep := &fakeReplier{}
	e.site.WhatsApp = web.WhatsAppInbox{VerifyToken: "verify-me", AppSecret: "app-secret", PhoneNumberID: "123", Replier: rep}
	payload := waPayload("wamid.l1", "971501234567", "Hi", time.Now())
	mac := hmac.New(sha256.New, []byte("app-secret"))
	mac.Write([]byte(payload))
	req, _ := http.NewRequest("POST", e.base+"/whatsapp/webhook", strings.NewReader(payload))
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	read(t, r)
	e.site.WaitBackground()
	if r.StatusCode != 200 || rep.count() != 1 || !strings.Contains(rep.sent[0], "Hello, this is Renoxium") {
		t.Fatalf("legacy answer: %d %q", r.StatusCode, rep.sent)
	}
}
