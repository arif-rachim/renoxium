package platform

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/llm"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// The owner replies while the agent is still thinking: only the owner's
// text reaches the customer.
func TestWhatsAppAgentOwnerReplyWins(t *testing.T) {
	m := &blockingModel{started: make(chan struct{}), release: make(chan struct{})}
	a := newAgentTest(t, m, nil)
	a.run()
	conv := a.write("Hi")
	<-m.started
	if err := a.p.OwnerReply(context.Background(), "u1", conv, "Hello, this is the owner."); err != nil {
		t.Fatal(err)
	}
	close(m.release)
	a.idle()
	if got := a.texts(); fmt.Sprint(got) != "[Hello, this is the owner.]" {
		t.Fatalf("sent %q", got)
	}
	msgs, _ := a.p.ConversationMessages("u1", conv, 10)
	if last := msgs[len(msgs)-1]; last.Author != "owner" || last.Status != "sent" {
		t.Fatalf("last message %+v", last)
	}
	if mode, _ := a.conv(conv); mode != "human" {
		t.Fatalf("mode %s", mode)
	}
	// In human mode new customer messages get no agent answer.
	a.write("Thanks!")
	a.idle()
	if got := a.texts(); len(got) != 1 {
		t.Fatalf("agent answered in human mode: %q", got)
	}
	// Another tenant cannot reply in this conversation.
	if err := a.p.OwnerReply(context.Background(), "u2", conv, "x"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other tenant: %v", err)
	}
}

// Taking over cancels reply jobs that have not started.
func TestWhatsAppTakeOverCancelsJobs(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "agent answer", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, nil)
	conv := a.write("Hi") // the queue is not running yet
	if err := a.p.SetConversationMode("u1", conv, "human"); err != nil {
		t.Fatal(err)
	}
	var status, lastErr string
	a.p.db.QueryRow(`SELECT status, last_error FROM wa_jobs WHERE conversation_id = ?`, conv).Scan(&status, &lastErr)
	if status != "done" || lastErr != "taken over" {
		t.Fatalf("job %s %q", status, lastErr)
	}
	a.run()
	a.idle()
	if len(a.texts()) != 0 || len(stub.Calls()) != 0 {
		t.Fatalf("sent %q, model calls %d", a.texts(), len(stub.Calls()))
	}
	if err := a.p.SetConversationMode("u1", conv, "robot"); err == nil {
		t.Fatal("unknown mode accepted")
	}
	if err := a.p.SetConversationMode("u2", conv, "agent"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other tenant: %v", err)
	}
}

// After HumanIdle without owner activity the agent answers again.
func TestWhatsAppAgentHumanIdle(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "agent is back", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, func(c *Config) { c.HumanIdle = time.Minute })
	conv := a.write("first")
	a.p.db.Exec(`UPDATE wa_jobs SET status = 'done'`)
	a.p.db.Exec(`UPDATE wa_conversations SET mode = 'human', mode_changed_at = ? WHERE id = ?`, time.Now().Add(-2*time.Minute).Unix(), conv)
	a.run()
	a.write("anyone?")
	a.idle()
	if got := a.texts(); fmt.Sprint(got) != "[agent is back]" {
		t.Fatalf("sent %q", got)
	}
	if mode, _ := a.conv(conv); mode != "agent" {
		t.Fatalf("mode %s", mode)
	}
	// Recent owner activity keeps the conversation with the owner.
	a.p.db.Exec(`UPDATE wa_conversations SET mode = 'human', mode_changed_at = ?, last_owner_at = ? WHERE id = ?`,
		time.Now().Add(-2*time.Minute).Unix(), time.Now().Unix(), conv)
	a.write("still there?")
	a.idle()
	if got := a.texts(); len(got) != 1 {
		t.Fatalf("agent answered while the owner was active: %q", got)
	}
}

type notices struct {
	mu   sync.Mutex
	list []string
}

func (n *notices) add(_ context.Context, tenantID, subject, text string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.list = append(n.list, tenantID+"|"+subject+"|"+text)
}

func (n *notices) all() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.list...)
}

// A handover emails the owner once; again within the hour, no email.
func TestWhatsAppAgentNotify(t *testing.T) {
	rec := &notices{}
	answer := llm.Response{Text: "A person will answer.", StopReason: "end_turn"}
	stub := &llm.Stub{Replies: []llm.Response{handoverCall(), answer, handoverCall(), answer}}
	a := newAgentTest(t, stub, func(c *Config) { c.OwnerNotify = rec.add; c.SiteURL = "https://renoxium.test" })
	a.run()
	conv := a.write("I want to talk to a person")
	a.idle()
	got := rec.all()
	if len(got) != 1 {
		t.Fatalf("notices %q", got)
	}
	for _, want := range []string{"u1|WhatsApp: +971500000001 needs you|", "asked for a person", "I want to talk to a person",
		fmt.Sprintf("https://renoxium.test/account/whatsapp/%d", conv)} {
		if !strings.Contains(got[0], want) {
			t.Fatalf("notice %q lacks %q", got[0], want)
		}
	}
	// The owner opens it, gives it back to the agent; a second handover within the hour sends no email.
	a.p.MarkConversationSeen("u1", conv)
	a.p.SetConversationMode("u1", conv, "agent")
	a.write("person please")
	a.idle()
	if _, flag := a.conv(conv); flag != 1 {
		t.Fatalf("needs_owner %d", flag)
	}
	if got := rec.all(); len(got) != 1 {
		t.Fatalf("second notice within the hour: %q", got)
	}
}

// A blocked contact gets nothing: no model call, no send.
func TestWhatsAppAgentBlockedContact(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "hello", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, nil)
	conv := a.write("first") // not answered yet: the queue is not running
	if err := a.p.SetContactBlocked("u2", conv, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other tenant blocked: %v", err)
	}
	if err := a.p.SetContactBlocked("u1", conv, true); err != nil {
		t.Fatal(err)
	}
	a.run()
	a.write("spam")
	a.idle()
	if len(stub.Calls()) != 0 || len(a.texts()) != 0 {
		t.Fatalf("blocked contact: %d model calls, sent %q", len(stub.Calls()), a.texts())
	}
	if msgs, _ := a.p.ConversationMessages("u1", conv, 10); len(msgs) != 2 {
		t.Fatalf("messages stored: %d", len(msgs))
	}
	a.p.SetContactBlocked("u1", conv, false)
	a.write("sorry")
	a.idle()
	if got := a.texts(); fmt.Sprint(got) != "[hello]" {
		t.Fatalf("unblocked: %q", got)
	}
}

// "STOP" gets one confirmation and silences the agent until "start".
func TestWhatsAppAgentOptOut(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "agent answer", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, nil)
	a.run()
	conv := a.write(" STOP! ")
	a.idle()
	a.write("stop")
	a.idle()
	a.write("what are your prices?")
	a.idle()
	if got := a.texts(); fmt.Sprint(got) != "["+whatsAppOptedOut+"]" || len(stub.Calls()) != 0 {
		t.Fatalf("opted out: sent %q, %d model calls", got, len(stub.Calls()))
	}
	c, _ := a.p.Conversation("u1", conv)
	if !c.OptedOut {
		t.Fatal("opted_out not set")
	}
	// The owner can still answer by hand.
	if err := a.p.OwnerReply(context.Background(), "u1", conv, "From the owner"); err != nil {
		t.Fatal(err)
	}
	a.p.SetConversationMode("u1", conv, "agent")
	a.write("Start")
	a.idle()
	if got := a.texts(); len(got) != 3 || got[2] != "agent answer" {
		t.Fatalf("after start: %q", got)
	}
	for _, w := range []string{"Stop please.", "توقف", "BERHENTI", "unsubscribe"} {
		if !optOutWords[keyword(w)] {
			t.Errorf("%q is not an opt-out word", w)
		}
	}
	if optOutWords[keyword("please stop sending me prices")] {
		t.Error("a sentence counted as opt-out")
	}
}

// Deleting an account removes all its WhatsApp rows; deleting a contact
// removes only that contact; the retention pass removes old messages.
func TestWhatsAppDeleteData(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "hi", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, func(c *Config) { c.WhatsAppRetention = 48 * time.Hour })
	a.run()
	conv := a.write("hello")
	a.idle()
	// A second contact of the same tenant, and another tenant.
	_, other, _, err := a.p.RecordInbound(a.acc, whatsappIncoming("wamid.o1", "+971500000009", "other contact"))
	if err != nil {
		t.Fatal(err)
	}
	a.p.UpsertWhatsAppAccount(WAAccount{TenantID: "u2", PhoneNumberID: "222"}, "tok2")
	acc2, _, _ := a.p.WhatsAppAccountByNumber("222")
	a.p.RecordInbound(acc2, whatsappIncoming("wamid.u2", "+971500000001", "tenant two"))
	count := func(q string, args ...any) int {
		var n int
		a.p.db.QueryRow(q, args...).Scan(&n)
		return n
	}

	if err := a.p.DeleteWhatsAppContact("u2", conv); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other tenant deleted a contact: %v", err)
	}
	if err := a.p.DeleteWhatsAppContact("u1", conv); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM wa_messages WHERE conversation_id = ?`, conv) + count(`SELECT count(*) FROM wa_jobs WHERE conversation_id = ?`, conv) +
		count(`SELECT count(*) FROM wa_agent_runs WHERE conversation_id = ?`, conv) + count(`SELECT count(*) FROM wa_conversations WHERE id = ?`, conv); n != 0 {
		t.Fatalf("%d rows of the deleted contact left", n)
	}
	if count(`SELECT count(*) FROM wa_messages WHERE conversation_id = ?`, other) != 1 || count(`SELECT count(*) FROM wa_contacts WHERE tenant_id = 'u1'`) != 1 {
		t.Fatal("the other contact was touched")
	}

	// Retention: a message older than 48 hours goes.
	a.p.db.Exec(`UPDATE wa_messages SET at = ? WHERE conversation_id = ?`, time.Now().Add(-72*time.Hour).Unix(), other)
	if n, err := a.p.pruneWhatsAppMessages(time.Now()); err != nil || n != 1 {
		t.Fatalf("pruned %d, %v", n, err)
	}

	if err := a.p.DeleteWhatsAppTenant("u1"); err != nil {
		t.Fatal(err)
	}
	for _, table := range waTenantTables {
		if n := count(`SELECT count(*) FROM ` + table + ` WHERE tenant_id = 'u1'`); n != 0 {
			t.Fatalf("%s: %d rows of the deleted tenant left", table, n)
		}
	}
	if count(`SELECT count(*) FROM wa_messages WHERE tenant_id = 'u2'`) != 1 {
		t.Fatal("another tenant's messages were deleted")
	}
}

func whatsappIncoming(id, from, text string) whatsapp.Incoming {
	return whatsapp.Incoming{ID: id, PhoneNumberID: "111", From: from, Type: "text", Text: text, Time: time.Now()}
}
