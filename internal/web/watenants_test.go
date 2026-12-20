package web_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// Two accounts with their own numbers never see each other's knowledge,
// conversations or tokens.
func TestWhatsAppTenants(t *testing.T) {
	a := newOwnerEnv(t) // tenant A: number 123, agent on
	aKnow, err := a.p.SaveKnowledge(a.tenant, platform.KnowledgeEntry{Title: "Secret recipe", Body: "A-ONLY-KNOWLEDGE cardamom"})
	if err != nil {
		t.Fatal(err)
	}
	a.post(waPayload("wamid.a1", "971501234567", "A-ONLY-MESSAGE do you deliver?", time.Now()), "app-secret")
	a.idle()
	aConv := a.conversation()

	b, _ := a.otherTenant("other@shop.test") // tenant B: number 456
	bUser, _ := a.env.acc.UserByEmail("other@shop.test")
	bAcc, _, _ := a.p.WhatsAppAccountByNumber("456")
	if err := a.p.SetWhatsAppAgentEnabled(bUser.ID, bAcc.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := a.p.SaveAgentProfile(platform.AgentProfile{TenantID: bUser.ID, BusinessName: "Bob's Bikes", Fallback: "We will reply."}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.p.SaveKnowledge(bUser.ID, platform.KnowledgeEntry{Title: "Bikes", Body: "B-ONLY-KNOWLEDGE"}); err != nil {
		t.Fatal(err)
	}

	// A signed webhook to B's number creates rows only under B.
	before := a.count(`SELECT count(*) FROM wa_messages WHERE tenant_id = '` + a.tenant + `'`)
	calls := len(a.agent.Calls())
	payload := strings.Replace(waPayload("wamid.b2", "971509999999", "Hello bikes", time.Now()), `"phone_number_id":"123"`, `"phone_number_id":"456"`, 1)
	if code := a.post(payload, "app-secret"); code != 200 {
		t.Fatalf("webhook %d", code)
	}
	a.idle()
	if n := a.count(`SELECT count(*) FROM wa_messages WHERE tenant_id = '` + a.tenant + `'`); n != before {
		t.Fatalf("A's messages changed: %d -> %d", before, n)
	}
	if n := a.count(`SELECT count(*) FROM wa_messages WHERE tenant_id = '` + bUser.ID + `' AND wa_message_id = 'wamid.b2'`); n != 1 {
		t.Fatalf("B's message stored %d times", n)
	}
	if n := a.count(`SELECT count(*) FROM wa_contacts WHERE wa_id = '+971509999999' AND tenant_id != '` + bUser.ID + `'`); n != 0 {
		t.Fatal("B's customer stored under another tenant")
	}

	// The model request for B holds none of A's knowledge or messages.
	reqs := a.agent.Calls()
	if len(reqs) <= calls {
		t.Fatal("B's agent not called")
	}
	req := fmt.Sprintf("%+v", reqs[len(reqs)-1])
	if strings.Contains(req, "A-ONLY") || strings.Contains(req, "Fatima") || !strings.Contains(req, "B-ONLY-KNOWLEDGE") {
		t.Fatalf("B's request: %s", req)
	}

	// B signed in gets 404 for every URL with A's IDs.
	tok := a.csrf(b, "/account/whatsapp")
	if code, _ := a.get(b, fmt.Sprintf("/account/whatsapp/%d", aConv)); code != 404 {
		t.Fatalf("A's thread: %d", code)
	}
	accA := fmt.Sprint(a.acc.ID)
	for _, c := range []struct {
		path string
		v    url.Values
	}{
		{fmt.Sprintf("/account/whatsapp/%d/mode", aConv), url.Values{"mode": {"human"}}},
		{fmt.Sprintf("/account/whatsapp/%d/reply", aConv), url.Values{"text": {"hijack"}}},
		{fmt.Sprintf("/account/whatsapp/%d/block", aConv), url.Values{"blocked": {"1"}}},
		{fmt.Sprintf("/account/whatsapp/%d/delete", aConv), url.Values{"confirm": {"1"}}},
		{fmt.Sprintf("/account/whatsapp/agent/knowledge/%d/delete", aKnow), nil},
		{"/account/whatsapp/agent/enabled", url.Values{"account_id": {accA}, "on": {"0"}}},
		{"/account/whatsapp/disconnect", url.Values{"account_id": {accA}, "confirm": {"1"}}},
	} {
		v := c.v
		if v == nil {
			v = url.Values{}
		}
		v.Set("csrf", tok)
		if code, _, body := a.form(b, c.path, v); code != 404 {
			t.Fatalf("%s: %d %s", c.path, code, body)
		}
	}
	// Nothing of A's changed.
	if k, _ := a.p.Knowledge(a.tenant); len(k) != 1 {
		t.Fatal("A's knowledge deleted")
	}
	if acc, _, _ := a.p.WhatsAppAccountByNumber("123"); !acc.AgentEnabled {
		t.Fatal("A's agent switched off")
	}
	if n := a.count(fmt.Sprintf(`SELECT count(*) FROM wa_conversations WHERE id = %d AND mode = 'agent'`, aConv)); n != 1 {
		t.Fatal("A's conversation changed")
	}
	for _, s := range a.meta.texts() {
		if s == "hijack" {
			t.Fatal("B sent in A's conversation")
		}
	}
	// B's agent page shows only B's knowledge.
	if _, body := a.get(b, "/account/whatsapp/agent"); strings.Contains(body, "A-ONLY") || !strings.Contains(body, "B-ONLY") {
		t.Fatal("agent page mixes tenants")
	}
	// Tokens: B cannot read A's.
	if _, err := a.p.WhatsAppAccountToken(bUser.ID, "123"); err == nil {
		t.Fatal("B read A's token")
	}
}
