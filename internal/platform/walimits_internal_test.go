package platform

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/llm"
)

// The third message within an hour from one contact gets no model call.
func TestWhatsAppAgentContactLimit(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "answer", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, func(c *Config) { c.ContactPerHour = 2 })
	a.run()
	for i := 0; i < 3; i++ {
		a.write(fmt.Sprintf("question %d", i))
		a.idle()
	}
	if n := len(stub.Calls()); n != 2 || len(a.texts()) != 2 {
		t.Fatalf("%d model calls, sent %q", n, a.texts())
	}
	if got := a.outcomes(); got != "reply,reply,capped" {
		t.Fatalf("runs %q", got)
	}
}

// A contact that answers every reply at once with the same text gets at
// most a few replies, then nothing, and the owner is flagged.
func TestWhatsAppAgentLoop(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "How can I help?", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, nil)
	a.run()
	var conv int64
	for i := 0; i < 10; i++ {
		conv = a.write("Thank you for your message. We will get back to you.")
		a.idle()
	}
	if n := len(stub.Calls()); n > 5 || n == 0 {
		t.Fatalf("%d model calls for a loop", n)
	}
	if _, flag := a.conv(conv); flag != 1 {
		t.Fatal("loop not flagged for the owner")
	}
	// Different texts, each right after our reply: the fast-reply rule.
	stub2 := &llm.Stub{Replies: []llm.Response{{Text: "Sure.", StopReason: "end_turn"}}}
	b := newAgentTest(t, stub2, nil)
	b.run()
	for i := 0; i < 10; i++ {
		b.write(fmt.Sprintf("auto message %d", i))
		b.idle()
	}
	if n := len(stub2.Calls()); n > 6 {
		t.Fatalf("%d model calls for a fast loop", n)
	}
}

func TestIsLoop(t *testing.T) {
	t0 := time.Now()
	msg := func(dir, author, body string, at time.Duration) WAMessage {
		return WAMessage{Direction: dir, Author: author, Body: body, At: t0.Add(at)}
	}
	slow := []WAMessage{msg("in", "customer", "hi", 0), msg("out", "agent", "hello", time.Minute), msg("in", "customer", "hi", 2*time.Minute),
		msg("out", "agent", "hello", 3*time.Minute), msg("in", "customer", "prices?", 4*time.Minute)}
	if isLoop(slow) {
		t.Fatal("a normal chat counted as a loop")
	}
	same := append(slow, msg("in", "customer", "ok", 5*time.Minute), msg("in", "customer", "ok", 6*time.Minute), msg("in", "customer", "ok", 7*time.Minute))
	if !isLoop(same) {
		t.Fatal("three identical messages not a loop")
	}
}

func TestWhatsAppHealth(t *testing.T) {
	a := newAgentTest(t, &llm.Stub{}, func(c *Config) { c.AgentGlobalDailyCap = 50 })
	conv := a.write("hi")
	for i := 0; i < 3; i++ {
		a.p.RecordOutbound("u1", conv, "agent", "x", fmt.Sprintf("wamid.f%d", i), "failed")
	}
	a.p.RecordAgentRun(AgentRun{TenantID: "u1", ConversationID: conv, Outcome: "fallback"})
	a.p.RecordAgentRun(AgentRun{TenantID: "u1", ConversationID: conv, Outcome: "reply"})
	a.p.db.Exec(`INSERT INTO wa_jobs (tenant_id, conversation_id, kind, status, run_after, locked_until, created_at) VALUES ('u1', ?, 'reply', 'dead', 0, ?, 0)`,
		conv, time.Now().Unix())
	a.p.db.Exec(`UPDATE wa_jobs SET run_after = ? WHERE status = 'pending'`, time.Now().Add(-10*time.Minute).Unix())
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); a.p.CountWebhookSignatureFailure() }()
	}
	wg.Wait()
	a.p.CountWebhookError()
	h := a.p.WhatsAppHealth(time.Now().Add(-15 * time.Minute))
	if h.FailedSends != 3 || h.AgentRuns != 2 || h.Fallbacks != 1 || h.DeadJobs != 1 || h.SignatureFailures != 4 || h.WebhookErrors != 1 ||
		h.OldestPending < 9*time.Minute || h.RunsToday != 2 || h.GlobalCap != 50 {
		t.Fatalf("health %+v", h)
	}
}
