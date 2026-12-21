package web_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// newOwnerEnv is an agent site whose number 123 belongs to the signed-in
// account owner@shop.test.
func newOwnerEnv(t *testing.T) *agentEnv {
	return newAgentEnvFor(t, 0, func(e *env) (string, *http.Client) {
		c := e.browser()
		e.signup(c, "owner@shop.test")
		u, err := e.acc.UserByEmail("owner@shop.test")
		if err != nil {
			t.Fatal(err)
		}
		return u.ID, c
	})
}

func (a *agentEnv) get(c *http.Client, path string) (int, string) {
	a.t.Helper()
	r, err := c.Get(a.base + path)
	if err != nil {
		a.t.Fatal(err)
	}
	return r.StatusCode, read(a.t, r)
}

func (a *agentEnv) form(c *http.Client, path string, v url.Values) (int, string, string) {
	a.t.Helper()
	r, err := c.PostForm(a.base+path, v)
	if err != nil {
		a.t.Fatal(err)
	}
	body := read(a.t, r)
	a.site.WaitBackground()
	return r.StatusCode, r.Header.Get("Location"), body
}

// conversation is the ID of the owner's conversation with Fatima.
func (a *agentEnv) conversation() int64 {
	a.t.Helper()
	return int64(a.count(`SELECT id FROM wa_conversations WHERE tenant_id = '` + a.tenant + `'`))
}

// otherTenant signs up another account with its own number and customer.
func (a *agentEnv) otherTenant(email string) (*http.Client, int64) {
	a.t.Helper()
	c := a.browser()
	a.signup(c, email)
	u, _ := a.env.acc.UserByEmail(email)
	if err := a.p.UpsertWhatsAppAccount(platform.WAAccount{TenantID: u.ID, PhoneNumberID: "456"}, "tok-b"); err != nil {
		a.t.Fatal(err)
	}
	acc, _, _ := a.p.WhatsAppAccountByNumber("456")
	_, conv, _, err := a.p.RecordInbound(acc, whatsapp.Incoming{ID: "wamid.b1", PhoneNumberID: "456", From: "+971500000002", Name: "Bob",
		Type: "text", Text: "Hi from Bob", Time: time.Now()})
	if err != nil {
		a.t.Fatal(err)
	}
	return c, conv
}

func TestOwnerWhatsAppList(t *testing.T) {
	a := newOwnerEnv(t)
	a.post(waPayload("wamid.a1", "971501234567", "Do you deliver?", time.Now()), "app-secret")
	a.idle()
	b, bConv := a.otherTenant("other@shop.test")
	conv := a.conversation()

	code, body := a.get(a.owner, "/account/whatsapp")
	if code != 200 || !strings.Contains(body, "Fatima") || strings.Contains(body, "Bob") || !strings.Contains(body, `href="/account/whatsapp"`) {
		t.Fatalf("list: %d %s", code, body)
	}
	// Another account's thread is not found.
	if code, _ := a.get(a.owner, fmt.Sprintf("/account/whatsapp/%d", bConv)); code != 404 {
		t.Fatalf("other tenant's thread: %d", code)
	}
	if code, body := a.get(b, fmt.Sprintf("/account/whatsapp/%d", bConv)); code != 200 || !strings.Contains(body, "Hi from Bob") {
		t.Fatalf("own thread: %d", code)
	}
	// An account without a number: 404 and no menu link.
	c := a.browser()
	a.signup(c, "nowa@shop.test")
	if code, _ := a.get(c, "/account/whatsapp"); code != 404 {
		t.Fatalf("no number: %d", code)
	}
	if _, body := a.get(c, "/account"); strings.Contains(body, `href="/account/whatsapp"`) {
		t.Fatal("menu link without a number")
	}
	// Not signed in: to the sign-in page.
	if code, _ := a.get(a.browser(), "/account/whatsapp"); code != http.StatusSeeOther {
		t.Fatalf("signed out: %d", code)
	}

	// The thread shows authors and statuses; opening it clears "needs you".
	a.p.RecordOutbound(a.tenant, conv, "owner", "Late answer", "", "blocked")
	a.db.Exec(`UPDATE wa_conversations SET needs_owner = 1 WHERE id = ?`, conv)
	if _, body := a.get(a.owner, "/account/whatsapp"); !strings.Contains(body, "Needs you") {
		t.Fatal("no Needs you badge")
	}
	code, body = a.get(a.owner, fmt.Sprintf("/account/whatsapp/%d", conv))
	for _, want := range []string{"Customer", "Agent", "You", "Late answer", ">blocked<", ">sent<", "You can answer until", "Take over"} {
		if !strings.Contains(body, want) {
			t.Fatalf("thread lacks %q: %d %s", want, code, body)
		}
	}
	if a.count(`SELECT needs_owner FROM wa_conversations WHERE id = `+fmt.Sprint(conv)) != 0 {
		t.Fatal("needs_owner not cleared")
	}
}

func TestOwnerWhatsAppReply(t *testing.T) {
	a := newOwnerEnv(t)
	a.post(waPayload("wamid.a1", "971501234567", "Do you deliver?", time.Now()), "app-secret")
	a.idle()
	conv := a.conversation()
	thread := fmt.Sprintf("/account/whatsapp/%d", conv)
	token := a.csrf(a.owner, thread)

	// Take over: the agent sends nothing on the next message.
	if code, loc, _ := a.form(a.owner, thread+"/mode", url.Values{"csrf": {token}, "mode": {"human"}}); code != 303 || !strings.HasPrefix(loc, thread) {
		t.Fatalf("mode: %d %s", code, loc)
	}
	a.post(waPayload("wamid.a2", "971501234567", "Hello?", time.Now()), "app-secret")
	a.idle()
	if got := a.meta.texts(); len(got) != 1 {
		t.Fatalf("agent answered in human mode: %q", got)
	}
	// The owner's answer reaches Meta with author owner.
	if code, _, _ := a.form(a.owner, thread+"/reply", url.Values{"csrf": {token}, "text": {"Yes, tomorrow at 10."}}); code != 303 {
		t.Fatalf("reply: %d", code)
	}
	if got := a.meta.texts(); len(got) != 2 || got[1] != "Yes, tomorrow at 10." {
		t.Fatalf("sent %q", got)
	}
	if a.count(`SELECT count(*) FROM wa_messages WHERE author = 'owner' AND status = 'sent'`) != 1 {
		t.Fatal("owner message not stored")
	}
	// No CSRF token: refused.
	if code, _, _ := a.form(a.owner, thread+"/reply", url.Values{"text": {"x"}}); code != 403 {
		t.Fatalf("without csrf: %d", code)
	}
	// Another account cannot post to this conversation.
	b, _ := a.otherTenant("other@shop.test")
	bToken := a.csrf(b, "/account/whatsapp")
	for _, path := range []string{"/reply", "/mode"} {
		if code, _, _ := a.form(b, thread+path, url.Values{"csrf": {bToken}, "text": {"x"}, "mode": {"agent"}}); code != 404 {
			t.Fatalf("other tenant %s: %d", path, code)
		}
	}
	// 25 hours after the customer's last message: blocked, no Meta call.
	a.db.Exec(`UPDATE wa_conversations SET last_inbound_at = ? WHERE id = ?`, time.Now().Add(-25*time.Hour).Unix(), conv)
	if code, loc, _ := a.form(a.owner, thread+"/reply", url.Values{"csrf": {token}, "text": {"Still there?"}}); code != 303 || !strings.Contains(loc, "blocked=1") {
		t.Fatalf("late reply: %d %s", code, loc)
	}
	if len(a.meta.texts()) != 2 || a.count(`SELECT count(*) FROM wa_messages WHERE status = 'blocked' AND body = 'Still there?'`) != 1 {
		t.Fatalf("late reply sent: %q", a.meta.texts())
	}
	if _, body := a.get(a.owner, thread+"?blocked=1"); !strings.Contains(body, "The 24-hour window has closed") || strings.Contains(body, `action="`+thread+`/reply"`) {
		t.Fatal("window closed not shown, or the reply box still open")
	}
}

func TestOwnerWhatsAppAgent(t *testing.T) {
	a := newOwnerEnv(t)
	token := a.csrf(a.owner, "/account/whatsapp/agent")
	if _, body := a.get(a.owner, "/account/whatsapp/agent"); !strings.Contains(body, "Customers can see anything you write here") || !strings.Contains(body, "50 000 0123") {
		t.Fatalf("agent page lacks the warning or the number: %s", body)
	}

	// Knowledge reaches the next model request.
	if code, _, _ := a.form(a.owner, "/account/whatsapp/agent/knowledge", url.Values{"csrf": {token}, "title": {"Delivery"}, "body": {"Delivery: free over AED 100"}}); code != 303 {
		t.Fatalf("save knowledge: %d", code)
	}
	a.post(waPayload("wamid.k1", "971501234567", "Is delivery free?", time.Now()), "app-secret")
	a.idle()
	calls := a.agent.Calls()
	if len(calls) != 1 || !strings.Contains(calls[0].System, "Delivery: free over AED 100") {
		t.Fatalf("model request lacks the knowledge: %d calls", len(calls))
	}
	// Over the limit: refused, the typed text kept, nothing saved.
	big := strings.Repeat("a", 31000)
	code, _, body := a.form(a.owner, "/account/whatsapp/agent/knowledge", url.Values{"csrf": {token}, "title": {"Big"}, "body": {big}})
	if code != 200 || !strings.Contains(body, "Knowledge is limited to 30,000 characters") || !strings.Contains(body, big) {
		t.Fatalf("over the limit: %d", code)
	}
	if a.count(`SELECT count(*) FROM wa_knowledge`) != 1 {
		t.Fatal("big entry saved")
	}
	// Profile: the fallback is required.
	if code, _, body := a.form(a.owner, "/account/whatsapp/agent/profile", url.Values{"csrf": {token}, "business_name": {"Cake Corner"}}); code != 200 || !strings.Contains(body, "Write the fallback message") {
		t.Fatalf("profile without fallback: %d", code)
	}

	// Another account cannot switch this number.
	b, _ := a.otherTenant("other@shop.test")
	bToken := a.csrf(b, "/account/whatsapp/agent")
	if code, _, _ := a.form(b, "/account/whatsapp/agent/enabled", url.Values{"csrf": {bToken}, "account_id": {fmt.Sprint(a.acc.ID)}, "on": {"0"}}); code != 404 {
		t.Fatalf("other tenant switch: %d", code)
	}
	if acc, _, _ := a.p.WhatsAppAccountByNumber("123"); !acc.AgentEnabled {
		t.Fatal("other tenant switched the agent off")
	}
	// Off: the message is stored, nothing is sent. On: the agent answers.
	if code, _, _ := a.form(a.owner, "/account/whatsapp/agent/enabled", url.Values{"csrf": {token}, "account_id": {fmt.Sprint(a.acc.ID)}, "on": {"0"}}); code != 303 {
		t.Fatalf("switch off: %d", code)
	}
	sent := len(a.meta.texts())
	a.post(waPayload("wamid.k2", "971501234567", "Hello?", time.Now()), "app-secret")
	a.idle()
	if len(a.meta.texts()) != sent || a.count(`SELECT count(*) FROM wa_messages WHERE wa_message_id = 'wamid.k2'`) != 1 {
		t.Fatalf("agent off: sent %q", a.meta.texts())
	}
	a.form(a.owner, "/account/whatsapp/agent/enabled", url.Values{"csrf": {token}, "account_id": {fmt.Sprint(a.acc.ID)}, "on": {"1"}})
	a.post(waPayload("wamid.k3", "971501234567", "Anyone?", time.Now()), "app-secret")
	a.idle()
	if got := a.meta.texts(); len(got) != sent+1 {
		t.Fatalf("agent on: sent %q", got)
	}
}

func TestOwnerWhatsAppBlock(t *testing.T) {
	a := newOwnerEnv(t)
	a.post(waPayload("wamid.a1", "971501234567", "Hi", time.Now()), "app-secret")
	a.idle()
	conv := a.conversation()
	thread := fmt.Sprintf("/account/whatsapp/%d", conv)
	token := a.csrf(a.owner, thread)
	b, _ := a.otherTenant("other@shop.test")
	if code, _, _ := a.form(b, thread+"/block", url.Values{"csrf": {a.csrf(b, "/account/whatsapp")}, "blocked": {"1"}}); code != 404 {
		t.Fatalf("other tenant block: %d", code)
	}
	if code, _, _ := a.form(a.owner, thread+"/block", url.Values{"csrf": {token}, "blocked": {"1"}}); code != 303 {
		t.Fatalf("block: %d", code)
	}
	if _, body := a.get(a.owner, thread); !strings.Contains(body, "Blocked") || !strings.Contains(body, "Unblock") {
		t.Fatal("thread does not show the block")
	}
	sent, calls := len(a.meta.texts()), len(a.agent.Calls())
	a.post(waPayload("wamid.a2", "971501234567", "Hello again", time.Now()), "app-secret")
	a.idle()
	if len(a.meta.texts()) != sent || len(a.agent.Calls()) != calls {
		t.Fatalf("blocked contact answered: %q", a.meta.texts())
	}
}

func TestOwnerWhatsAppDeleteContact(t *testing.T) {
	a := newOwnerEnv(t)
	a.post(waPayload("wamid.a1", "971501234567", "Please delete my messages", time.Now()), "app-secret")
	a.idle()
	thread := fmt.Sprintf("/account/whatsapp/%d", a.conversation())
	token := a.csrf(a.owner, thread)
	b, _ := a.otherTenant("other@shop.test")
	if code, _, _ := a.form(b, thread+"/delete", url.Values{"csrf": {a.csrf(b, "/account/whatsapp")}, "confirm": {"1"}}); code != 404 {
		t.Fatalf("other tenant delete: %d", code)
	}
	if code, _, _ := a.form(a.owner, thread+"/delete", url.Values{"csrf": {token}}); code != 303 || a.count(`SELECT count(*) FROM wa_contacts WHERE wa_id = '+971501234567'`) != 1 {
		t.Fatal("deleted without the confirmation box")
	}
	if code, _, _ := a.form(a.owner, thread+"/delete", url.Values{"csrf": {token}, "confirm": {"1"}}); code != 303 {
		t.Fatalf("delete: %d", code)
	}
	if n := a.count(`SELECT count(*) FROM wa_messages WHERE tenant_id = '` + a.tenant + `'`); n != 0 {
		t.Fatalf("%d messages left", n)
	}
	if code, _ := a.get(a.owner, thread); code != 404 {
		t.Fatalf("deleted thread: %d", code)
	}
}

// The owner sees, adds and deletes what the agent remembers about a customer.
func TestOwnerWhatsAppNotes(t *testing.T) {
	a := newOwnerEnv(t)
	a.post(waPayload("wamid.n1", "971501234567", "Hello", time.Now()), "app-secret")
	a.idle()
	thread := fmt.Sprintf("/account/whatsapp/%d", a.conversation())
	token := a.csrf(a.owner, thread)
	if code, _, _ := a.form(a.owner, thread+"/notes", url.Values{"csrf": {token}, "text": {"Prefers delivery after 6 pm"}}); code != 303 {
		t.Fatalf("add: %d", code)
	}
	if code, loc, _ := a.form(a.owner, thread+"/notes", url.Values{"csrf": {token}, "text": {"passport N1234567"}}); code != 303 || !strings.Contains(loc, "Not+kept") {
		t.Fatalf("passport kept: %d %s", code, loc)
	}
	_, body := a.get(a.owner, thread)
	if !strings.Contains(body, "Prefers delivery after 6 pm") || strings.Contains(body, "N1234567") {
		t.Fatalf("notes on the page: %s", body)
	}
	b, _ := a.otherTenant("other@shop.test")
	if code, _, _ := a.form(b, thread+"/notes", url.Values{"csrf": {a.csrf(b, "/account/whatsapp")}, "text": {"x"}}); code != 404 {
		t.Fatalf("other tenant: %d", code)
	}
	var id string
	a.db.QueryRow(`SELECT id FROM wa_contact_notes`).Scan(&id)
	if code, _, _ := a.form(a.owner, thread+"/notes", url.Values{"csrf": {token}, "delete": {id}}); code != 303 || a.count(`SELECT count(*) FROM wa_contact_notes`) != 0 {
		t.Fatalf("delete: %d", code)
	}
}
