package platform

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arif-rachim/renoxium/internal/llm"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// Meta answers 190 (token no longer valid): the number turns broken and the
// next customer message makes no model call and sends nothing.
func TestWhatsAppAgentBrokenToken(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "hello", StopReason: "end_turn"}}}
	rec := &notices{}
	a := newAgentTest(t, stub, func(c *Config) { c.OwnerNotify = rec.add })
	meta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		fmt.Fprint(w, `{"error":{"message":"Error validating access token","code":190}}`)
	}))
	defer meta.Close()
	a.p.cfg.WhatsAppBaseURL = meta.URL
	a.run()
	a.write("hi")
	a.idle()
	acc, _, _ := a.p.WhatsAppAccountByNumber("111")
	if acc.Health != HealthBroken {
		t.Fatalf("health %q", acc.Health)
	}
	calls := len(stub.Calls())
	a.write("anyone?")
	a.idle()
	if len(stub.Calls()) != calls {
		t.Fatal("model called on a broken number")
	}
	if n := len(rec.all()); n != 2 { // the health change, and the undelivered reply
		t.Fatalf("notices %q", rec.all())
	}
}

// A FLAGGED quality update on the number that sends sign-in codes flags it
// and pauses its agent; the next message makes no model call.
func TestWhatsAppQualityFlagged(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "hello", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, func(c *Config) { c.WhatsAppSignInNumberID = "111" })
	a.p.UpsertWhatsAppAccount(WAAccount{TenantID: "u1", WABAID: "waba1", PhoneNumberID: "111", DisplayNumber: "+971 50 731 8075"}, "tok")
	if ok, err := a.p.ApplyWhatsAppQuality(whatsapp.QualityUpdate{WABAID: "waba1", DisplayPhone: "971507318075", Event: "THROUGHPUT_UPGRADE"}); ok || err != nil {
		t.Fatalf("an upgrade matched: %v %v", ok, err)
	}
	if ok, err := a.p.ApplyWhatsAppQuality(whatsapp.QualityUpdate{WABAID: "waba1", DisplayPhone: "971507318075", Event: "FLAGGED", Limit: "TIER_250"}); !ok || err != nil {
		t.Fatalf("flagged: %v %v", ok, err)
	}
	acc, _, _ := a.p.WhatsAppAccountByNumber("111")
	if acc.Health != HealthFlagged || acc.AgentEnabled {
		t.Fatalf("account %+v", acc)
	}
	a.run()
	a.write("hi")
	a.idle()
	if len(stub.Calls()) != 0 {
		t.Fatal("model called on a flagged number")
	}
	// Marked OK again: still paused until switched on.
	a.p.SetWhatsAppAccountHealth("111", HealthOK, "")
	acc, _, _ = a.p.WhatsAppAccountByNumber("111")
	if acc.Health != HealthOK || acc.AgentEnabled {
		t.Fatalf("after ok: %+v", acc)
	}
	// An account ban restricts every number of that WABA.
	a.p.ApplyWhatsAppAccountUpdate(whatsapp.AccountUpdate{WABAID: "waba1", Event: "DISABLED_UPDATE", Reason: "DISABLE"})
	if acc, _, _ = a.p.WhatsAppAccountByNumber("111"); acc.Health != HealthRestricted {
		t.Fatalf("after ban: %q", acc.Health)
	}
}
