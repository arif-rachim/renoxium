package platform_test

import (
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

func waAccount(t *testing.T, p *platform.Platform, tenant, number, token string) platform.WAAccount {
	t.Helper()
	if err := p.UpsertWhatsAppAccount(platform.WAAccount{TenantID: tenant, WABAID: "waba-" + tenant, PhoneNumberID: number}, token); err != nil {
		t.Fatal(err)
	}
	acc, ok, err := p.WhatsAppAccountByNumber(number)
	if err != nil || !ok {
		t.Fatalf("account %s: %v %v", number, ok, err)
	}
	return acc
}

func TestWhatsAppConversation(t *testing.T) {
	p := newPlatform(t)
	u1 := waAccount(t, p, "u1", "111", "tok-1")
	u2 := waAccount(t, p, "u2", "222", "tok-2")
	t0 := time.Now().Add(-time.Hour).Truncate(time.Second)
	in := func(acc platform.WAAccount, id string, at time.Time) (int64, int64, bool) {
		t.Helper()
		msgID, conv, isNew, err := p.RecordInbound(acc, whatsapp.Incoming{ID: id, PhoneNumberID: acc.PhoneNumberID, From: "+971500000001",
			Name: "Fatima", Type: "text", Text: "hello " + id, Time: at})
		if err != nil {
			t.Fatal(err)
		}
		return msgID, conv, isNew
	}
	_, c1, isNew := in(u1, "wamid.1", t0)
	_, c1b, isNew2 := in(u1, "wamid.2", t0.Add(time.Minute))
	if !isNew || !isNew2 || c1 != c1b {
		t.Fatalf("two messages, one conversation: %d %d %v %v", c1, c1b, isNew, isNew2)
	}
	if _, _, again := in(u1, "wamid.2", t0.Add(time.Minute)); again {
		t.Fatal("same wamid stored twice")
	}
	msgs, err := p.ConversationMessages("u1", c1, 50)
	if err != nil || len(msgs) != 2 || msgs[0].WAMessageID != "wamid.1" || msgs[1].Body != "hello wamid.2" ||
		msgs[0].Direction != "in" || msgs[0].Author != "customer" {
		t.Fatalf("messages: %+v %v", msgs, err)
	}
	if got := p.WhatsAppLastInboundForTest("u1", c1); got != t0.Add(time.Minute).Unix() {
		t.Fatalf("last_inbound_at %d", got)
	}

	// The same customer writing to another tenant is another contact and conversation.
	_, c2, _ := in(u2, "wamid.3", t0)
	if c2 == c1 {
		t.Fatal("tenants share a conversation")
	}
	if got := p.WhatsAppContactsForTest(); got != 2 {
		t.Fatalf("%d contacts", got)
	}
	if msgs, _ := p.ConversationMessages("u2", c1, 50); len(msgs) != 0 {
		t.Fatalf("u2 read u1's messages: %+v", msgs)
	}

	// Delivery updates only move forward; failed wins.
	if _, err := p.RecordOutbound("u1", c1, "agent", "hi", "wamid.out", "sent"); err != nil {
		t.Fatal(err)
	}
	status := func() string {
		msgs, _ := p.ConversationMessages("u1", c1, 50)
		return msgs[len(msgs)-1].Status
	}
	for _, s := range []string{"sent", "read", "delivered"} {
		if err := p.UpdateMessageStatus("wamid.out", s, ""); err != nil {
			t.Fatal(err)
		}
	}
	if s := status(); s != "read" {
		t.Fatalf("status %q, want read", s)
	}
	p.UpdateMessageStatus("wamid.out", "failed", "Message undeliverable")
	if s := status(); s != "failed" {
		t.Fatalf("status %q, want failed", s)
	}
	p.UpdateMessageStatus("wamid.out", "delivered", "")
	if s := status(); s != "failed" {
		t.Fatalf("status %q after failed", s)
	}
}
