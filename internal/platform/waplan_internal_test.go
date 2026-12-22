package platform

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/llm"
)

func TestAgentAllowanceKinds(t *testing.T) {
	stub := &llm.Stub{}
	off := newAgentTest(t, stub, nil)
	if a, _ := off.p.AgentAllowance("u1"); !a.Unlimited() {
		t.Fatalf("without agent billing: %+v", a)
	}

	a := newAgentTest(t, stub, func(c *Config) {
		c.AgentBilling, c.WhatsAppAgentTenant = true, "zero"
		c.OwnerPlan = func(owner string) string {
			if owner == "granted" {
				return planGranted
			}
			return planFree
		}
	})
	if al, _ := a.p.AgentAllowance("zero"); !al.Unlimited() {
		t.Fatalf("tenant zero: %+v", al)
	}
	if al, _ := a.p.AgentAllowance("granted"); al.Kind != AgentIncluded || al.Quota != AgentPlans[0].Replies {
		t.Fatalf("granted: %+v", al)
	}
	al, _ := a.p.AgentAllowance("u1")
	if al.Kind != AgentNoPlan || !al.CanTrial || !al.Exhausted {
		t.Fatalf("no plan: %+v", al)
	}
	if started, err := a.p.StartAgentTrial("u1"); err != nil || !started {
		t.Fatalf("trial: %v %v", started, err)
	}
	if started, _ := a.p.StartAgentTrial("u1"); started {
		t.Fatal("trial started twice")
	}
	al, _ = a.p.AgentAllowance("u1")
	if al.Kind != AgentTrial || al.Quota != AgentTrialReplies || al.Exhausted || al.CanTrial {
		t.Fatalf("trial: %+v", al)
	}
	// Only runs that sent a message count.
	for _, o := range []string{"reply", "handover", "capped", "quota"} {
		a.p.RecordAgentRun(AgentRun{TenantID: "u1", ConversationID: 1, Model: "stub", Outcome: o})
	}
	if al, _ = a.p.AgentAllowance("u1"); al.Used != 2 {
		t.Fatalf("used %d", al.Used)
	}
	if al, _ = a.p.agentAllowanceAt("u1", time.Now().AddDate(0, 0, AgentTrialDays+1)); al.Kind != AgentEnded || !al.Exhausted {
		t.Fatalf("after the trial: %+v", al)
	}
	end := time.Now().AddDate(0, 0, 20)
	if err := a.p.SetAgentSubscription("u1", "growth", "sub_1", "active", end); err != nil {
		t.Fatal(err)
	}
	al, _ = a.p.agentAllowanceAt("u1", time.Now().AddDate(0, 0, AgentTrialDays+1))
	if al.Kind != AgentPaid || al.Plan.ID != "growth" || al.Quota != 5000 || al.Resets.Unix() != end.Unix() {
		t.Fatalf("paid: %+v", al)
	}
	if a.p.AgentSubscription("u1") != "sub_1" {
		t.Fatal("subscription not recorded")
	}
	a.p.SetAgentSubscription("u1", "growth", "sub_1", "canceled", end)
	if al, _ = a.p.agentAllowanceAt("u1", time.Now().AddDate(0, 0, AgentTrialDays+1)); al.Kind != AgentEnded {
		t.Fatalf("cancelled after a used trial: %+v", al)
	}
}

func TestWhatsAppAgentQuota(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "ok", StopReason: "end_turn"}}}
	var mails []string
	a := newAgentTest(t, stub, func(c *Config) {
		c.AgentBilling = true
		c.OwnerPlan = func(string) string { return planFree }
		c.OwnerNotify = func(_ context.Context, tenant, subject, text string) { mails = append(mails, subject) }
	})
	a.p.StartAgentTrial("u1")
	record := func(n int) {
		for i := 0; i < n; i++ {
			a.p.RecordAgentRun(AgentRun{TenantID: "u1", ConversationID: 99, Model: "stub", Outcome: "reply"})
		}
	}
	record(AgentTrialReplies*8/10 - 1)
	a.run()
	a.write("Hi") // reaches 80%
	a.idle()
	if len(mails) != 1 || mails[0] != "WhatsApp agent: 80% of replies used" {
		t.Fatalf("notices at 80%%: %q", mails)
	}
	record(AgentTrialReplies - AgentTrialReplies*8/10 - 1)
	a.write("Hello?") // the trial's last reply
	a.idle()
	conv := a.write("Anyone?")
	a.idle()
	if len(stub.Calls()) != 2 {
		t.Fatalf("model calls %d, want 2", len(stub.Calls()))
	}
	if got := a.texts(); len(got) != 2 {
		t.Fatalf("sent %q", got)
	}
	if !strings.HasSuffix(a.outcomes(), "reply,quota") {
		t.Fatalf("runs %q", a.outcomes())
	}
	if _, needs := a.conv(conv); needs != 1 {
		t.Fatal("conversation not flagged for the owner")
	}
	all := strings.Join(mails, "|")
	if strings.Count(all, "replies used up") != 1 {
		t.Fatalf("notices %q", all)
	}
}
