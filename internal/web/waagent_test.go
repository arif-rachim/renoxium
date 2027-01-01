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

	"github.com/arif-rachim/renoxium/internal/llm"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/web"
)

// fakeMeta records the texts sent through the Cloud API.
type fakeMeta struct {
	mu   sync.Mutex
	sent []string
}

func (f *fakeMeta) texts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

// agentEnv is a site whose number 123 is connected to the agent of
// tenant-zero, with a scripted model and a fake Meta.
type agentEnv struct {
	*env
	t     *testing.T
	meta  *fakeMeta
	agent *llm.Stub
	acc   platform.WAAccount
	db    *sql.DB
	rep   *fakeReplier
	// tenant owns number 123; owner is their signed-in browser, when the
	// tenant is a real account (newOwnerEnv).
	tenant string
	owner  *http.Client
}

func newAgentEnv(t *testing.T, debounce time.Duration) *agentEnv {
	return newAgentEnvFor(t, debounce, nil)
}

// newAgentEnvFor is newAgentEnv where setup, when given, signs up the
// account that owns number 123 and returns its ID and browser.
func newAgentEnvFor(t *testing.T, debounce time.Duration, setup func(e *env) (string, *http.Client)) *agentEnv {
	t.Helper()
	old := platform.WhatsAppReplyDebounce
	platform.WhatsAppReplyDebounce = debounce
	t.Cleanup(func() { platform.WhatsAppReplyDebounce = old })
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
	t.Cleanup(srv.Close)
	agent := &llm.Stub{Replies: []llm.Response{{Text: "Yes, we deliver in Dubai.", StopReason: "end_turn"}}}
	e := newEnvPlans(t, false, func(c *platform.Config) {
		c.WhatsAppBaseURL, c.Agent, c.WhatsAppAgentTenant = srv.URL, agent, "tenant-zero"
		c.WhatsAppSignInNumberID = "123"
	})
	rep := &fakeReplier{}
	e.site.WhatsApp = web.WhatsAppInbox{VerifyToken: "verify-me", AppSecret: "app-secret", PhoneNumberID: "123", Replier: rep}
	tenant, owner := "tenant-zero", (*http.Client)(nil)
	if setup != nil {
		tenant, owner = setup(e)
	}
	if err := e.p.UpsertWhatsAppAccount(platform.WAAccount{TenantID: tenant, WABAID: "waba", PhoneNumberID: "123", DisplayNumber: "+971 50 000 0123"}, "tok-agent"); err != nil {
		t.Fatal(err)
	}
	acc, _, _ := e.p.WhatsAppAccountByNumber("123")
	if err := e.p.SetWhatsAppAgentEnabled(tenant, acc.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := e.p.SaveAgentProfile(platform.AgentProfile{TenantID: tenant, BusinessName: "Renoxium FZC", Fallback: "A person will reply."}); err != nil {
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
	t.Cleanup(func() { db.Close() })
	return &agentEnv{env: e, t: t, meta: meta, agent: agent, acc: acc, db: db, rep: rep, tenant: tenant, owner: owner}
}

func (a *agentEnv) count(query string) int {
	a.t.Helper()
	var n int
	if err := a.db.QueryRow(query).Scan(&n); err != nil {
		a.t.Fatal(err)
	}
	return n
}

func (a *agentEnv) post(payload, secret string) int {
	a.t.Helper()
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	req, _ := http.NewRequest("POST", a.base+"/whatsapp/webhook", strings.NewReader(payload))
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	read(a.t, r)
	a.site.WaitBackground()
	return r.StatusCode
}

// idle waits until the queue has no pending or running job.
func (a *agentEnv) idle() {
	a.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for a.count(`SELECT count(*) FROM wa_jobs WHERE status IN ('pending', 'running')`) > 0 {
		if time.Now().After(deadline) {
			a.t.Fatal("queue not idle")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waMsg is a webhook delivery of one message of any type to number 123.
func waMsg(id, typ, inner string) string {
	return fmt.Sprintf(`{"object":"whatsapp_business_account","entry":[{"changes":[{"field":"messages","value":{"metadata":{"phone_number_id":"123"},
"contacts":[{"profile":{"name":"Fatima"},"wa_id":"971501234567"}],"messages":[{"from":"971501234567","id":%q,"timestamp":"%d","type":%q,%s}]}}]}]}`,
		id, time.Now().Unix(), typ, inner)
}

func TestWhatsAppAgentWebhook(t *testing.T) {
	a := newAgentEnv(t, 0)

	// A forged delivery stores nothing.
	msg := waPayload("wamid.a1", "971501234567", "Hi, do you deliver?", time.Now())
	if code := a.post(msg, "forged"); code != 401 {
		t.Fatalf("forged: %d", code)
	}
	if a.count(`SELECT count(*) FROM wa_messages`)+a.count(`SELECT count(*) FROM wa_jobs`) != 0 {
		t.Fatal("forged delivery stored")
	}

	// A signed delivery is stored with its job, and the agent answers.
	if code := a.post(msg, "app-secret"); code != 200 {
		t.Fatalf("delivery: %d", code)
	}
	a.idle()
	if got := a.meta.texts(); len(got) != 1 || got[0] != "Yes, we deliver in Dubai." {
		t.Fatalf("reply %q", got)
	}
	if in, out, jobs := a.count(`SELECT count(*) FROM wa_messages WHERE direction = 'in'`), a.count(`SELECT count(*) FROM wa_messages WHERE direction = 'out'`),
		a.count(`SELECT count(*) FROM wa_jobs`); in != 1 || out != 1 || jobs != 1 {
		t.Fatalf("rows: in %d, out %d, jobs %d", in, out, jobs)
	}
	if a.rep.count() != 0 || a.count(`SELECT count(*) FROM whatsapp_inbox`) != 0 {
		t.Fatal("agent number also went to the daily automatic answer")
	}
	if a.count(`SELECT count(*) FROM wa_agent_runs WHERE outcome = 'reply'`) != 1 {
		t.Fatal("no audit row")
	}

	// Meta delivers it again: nothing new.
	a.post(msg, "app-secret")
	a.idle()
	if len(a.meta.texts()) != 1 || a.count(`SELECT count(*) FROM wa_messages`) != 2 || a.count(`SELECT count(*) FROM wa_jobs`) != 1 {
		t.Fatalf("replay: sent %q", a.meta.texts())
	}

	// Delivery updates reach the reply's row; a failure flags the conversation.
	status := `{"object":"whatsapp_business_account","entry":[{"changes":[{"field":"messages","value":{"metadata":{"phone_number_id":"123"},
"statuses":[{"id":"wamid.out1","recipient_id":"971501234567","status":%q,"timestamp":"%d"}]}}]}]}`
	if code := a.post(fmt.Sprintf(status, "read", time.Now().Unix()), "app-secret"); code != 200 {
		t.Fatalf("status: %d", code)
	}
	if a.count(`SELECT count(*) FROM wa_messages WHERE wa_message_id = 'wamid.out1' AND status = 'read'`) != 1 {
		t.Fatal("status not stored")
	}
	if a.count(`SELECT needs_owner FROM wa_conversations`) != 0 {
		t.Fatal("flagged before any failure")
	}
	a.post(fmt.Sprintf(status, "failed", time.Now().Unix()), "app-secret")
	if a.count(`SELECT needs_owner FROM wa_conversations`) != 1 {
		t.Fatal("failed delivery did not flag the conversation")
	}

	// Message kinds: a reaction gets nothing; a button reply and a captioned
	// photo go to the agent; audio gets the text-only answer once a day.
	calls := len(a.agent.Calls())
	a.post(waMsg("wamid.r1", "reaction", `"reaction":{"emoji":"👍","message_id":"wamid.out1"}`), "app-secret")
	a.idle()
	if len(a.meta.texts()) != 1 || len(a.agent.Calls()) != calls {
		t.Fatalf("reaction answered: %q", a.meta.texts())
	}
	a.post(waMsg("wamid.b1", "button", `"button":{"text":"Yes please"}`), "app-secret")
	a.idle()
	a.post(waMsg("wamid.p1", "image", `"image":{"caption":"Do you have this cake?"}`), "app-secret")
	a.idle()
	if len(a.agent.Calls()) != calls+2 || len(a.meta.texts()) != 3 {
		t.Fatalf("button and captioned photo: %d model calls, sent %q", len(a.agent.Calls())-calls, a.meta.texts())
	}
	a.post(waMsg("wamid.v1", "audio", `"audio":{"id":"m1"}`), "app-secret")
	a.idle()
	a.post(waMsg("wamid.v2", "audio", `"audio":{"id":"m2"}`), "app-secret")
	a.idle()
	if got := a.meta.texts(); len(got) != 4 || got[3] != "Sorry, I can only read text messages for now." || len(a.agent.Calls()) != calls+2 {
		t.Fatalf("audio: %q", got)
	}

	// A number nobody connected, other than the legacy one, is dropped.
	other := strings.Replace(waPayload("wamid.x", "971501234567", "Hi", time.Now()), `"phone_number_id":"123"`, `"phone_number_id":"999"`, 1)
	if code := a.post(other, "app-secret"); code != 200 || a.count(`SELECT count(*) FROM whatsapp_inbox`) != 0 {
		t.Fatalf("unknown number: %d", code)
	}
}

// Three quick messages get one answer, written with all three in view.
func TestWhatsAppAgentDebounce(t *testing.T) {
	a := newAgentEnv(t, time.Second)
	for i, text := range []string{"Hi", "do you deliver", "to Sharjah?"} {
		a.post(waPayload(fmt.Sprintf("wamid.d%d", i), "971501234567", text, time.Now()), "app-secret")
	}
	a.idle()
	time.Sleep(1100 * time.Millisecond) // let the debounce pass, then the jobs run
	a.idle()
	calls := a.agent.Calls()
	if got := a.meta.texts(); len(got) != 1 || len(calls) != 1 {
		t.Fatalf("burst: sent %q, %d model calls", got, len(calls))
	}
	if m := calls[0].Messages; len(m) != 1 || m[0].Text != "Hi\ndo you deliver\nto Sharjah?" {
		t.Fatalf("model saw %+v", calls[0].Messages)
	}
}

// With the agent off the customer still gets the automatic answer once a
// day, and the operator one email.
func TestWhatsAppAgentOff(t *testing.T) {
	a := newAgentEnv(t, 0)
	a.p.SetWhatsAppAgentEnabled("tenant-zero", a.acc.ID, false)
	a.post(waPayload("wamid.o1", "971501234567", "Hello?", time.Now()), "app-secret")
	a.idle()
	a.post(waPayload("wamid.o2", "971501234567", "Anyone there?", time.Now()), "app-secret")
	a.idle()
	got := a.meta.texts()
	if len(got) != 1 || !strings.HasPrefix(got[0], "Hi, thanks for messaging Renoxium!") || len(a.agent.Calls()) != 0 {
		t.Fatalf("agent off: sent %q, %d model calls", got, len(a.agent.Calls()))
	}
	if m := a.mail.last(t, "abuse@renoxium.test", "whatsapp_message"); !strings.Contains(m.Text, "Anyone there?") || !strings.Contains(m.Text, "agent is off") {
		t.Fatalf("operator email: %+v", m)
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
	if r.StatusCode != 200 || rep.count() != 1 || !strings.Contains(rep.sent[0], "Hi, thanks for messaging Renoxium!") {
		t.Fatalf("legacy answer: %d %q", r.StatusCode, rep.sent)
	}
}

// Meta flags the agent number: health flagged, agent paused, no model call.
func TestWhatsAppQualityWebhook(t *testing.T) {
	a := newAgentEnv(t, 0)
	q := `{"object":"whatsapp_business_account","entry":[{"id":"waba","time":1766000000,"changes":[{"field":"phone_number_quality_update",
"value":{"display_phone_number":"971500000123","event":"FLAGGED","current_limit":"TIER_250"}}]}]}`
	if code := a.post(q, "app-secret"); code != 200 {
		t.Fatalf("quality: %d", code)
	}
	if a.count(`SELECT count(*) FROM wa_accounts WHERE health = 'flagged' AND agent_enabled = 0`) != 1 {
		t.Fatal("number not flagged and paused")
	}
	a.post(waPayload("wamid.q1", "971501234567", "Hi", time.Now()), "app-secret")
	a.idle()
	if len(a.agent.Calls()) != 0 {
		t.Fatal("model called on a flagged number")
	}
	// Unknown fields are still acknowledged.
	other := `{"object":"whatsapp_business_account","entry":[{"id":"waba","changes":[{"field":"message_template_status_update","value":{"event":"APPROVED"}}]}]}`
	if code := a.post(other, "app-secret"); code != 200 {
		t.Fatalf("other field: %d", code)
	}
}

// Coexistence webhooks: an echo of the owner's reply from the WhatsApp
// Business app is stored as outgoing and never answered, history is
// stored without waking the agent, and a message named under another
// WhatsApp Business account reaches no tenant.
func TestWhatsAppCoexistenceWebhooks(t *testing.T) {
	a := newAgentEnv(t, 0)
	now := time.Now().Unix()
	echo := fmt.Sprintf(`{"object":"whatsapp_business_account","entry":[{"id":"waba","changes":[{"field":"smb_message_echoes","value":{"messaging_product":"whatsapp",
"metadata":{"display_phone_number":"971500000123","phone_number_id":"123"},"message_echoes":[{"from":"971500000123","to":"971501234567","id":"wamid.e1","timestamp":"%d","type":"text","text":{"body":"I will call you"}}]}}]}]}`, now)
	if code := a.post(echo, "app-secret"); code != 200 {
		t.Fatalf("echo: %d", code)
	}
	a.post(echo, "app-secret") // Meta delivers it twice
	a.idle()
	if a.count(`SELECT count(*) FROM wa_messages WHERE wa_message_id = 'wamid.e1' AND direction = 'out' AND author = 'owner'`) != 1 ||
		a.count(`SELECT count(*) FROM wa_jobs`) != 0 || len(a.meta.texts()) != 0 {
		t.Fatalf("echo: jobs %d sent %q", a.count(`SELECT count(*) FROM wa_jobs`), a.meta.texts())
	}
	// The customer answers: the owner has the conversation, the agent stays quiet.
	a.post(waMsg("wamid.c1", "text", `"text":{"body":"ok thanks"}`), "app-secret")
	a.idle()
	if len(a.meta.texts()) != 0 || len(a.agent.Calls()) != 0 {
		t.Fatalf("agent answered after the owner's echo: %q", a.meta.texts())
	}

	// Another WhatsApp Business account naming number 123: dropped.
	other := strings.Replace(waMsg("wamid.x1", "text", `"text":{"body":"hi"}`), `"entry":[{`, `"entry":[{"id":"other-waba",`, 1)
	if code := a.post(other, "app-secret"); code != 200 {
		t.Fatalf("other waba: %d", code)
	}
	if a.count(`SELECT count(*) FROM wa_messages WHERE wa_message_id = 'wamid.x1'`) != 0 {
		t.Fatal("message of another WhatsApp Business account stored")
	}

	history := fmt.Sprintf(`{"object":"whatsapp_business_account","entry":[{"id":"waba","changes":[{"field":"history","value":{"messaging_product":"whatsapp",
"metadata":{"display_phone_number":"971500000123","phone_number_id":"123"},"history":[{"metadata":{"phase":0,"chunk_order":1,"progress":100},
"threads":[{"id":"971509999999","messages":[{"from":"971509999999","id":"wamid.h1","timestamp":"%d","type":"text","text":{"body":"old question"},"history_context":{"status":"read"}}]}]}]}}]}]}`, now-3600)
	if code := a.post(history, "app-secret"); code != 200 {
		t.Fatalf("history: %d", code)
	}
	a.idle()
	if a.count(`SELECT count(*) FROM wa_messages WHERE wa_message_id = 'wamid.h1' AND direction = 'in'`) != 1 || len(a.meta.texts()) != 0 || len(a.agent.Calls()) != 0 {
		t.Fatalf("history: sent %q", a.meta.texts())
	}
}
