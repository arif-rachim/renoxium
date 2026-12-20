package platform_test

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
)

func TestAgentProfile(t *testing.T) {
	p := newPlatform(t)
	if err := p.SaveAgentProfile(platform.AgentProfile{TenantID: "u1", BusinessName: "Cake Corner", Tone: "warm", Fallback: "A person will reply."}); err != nil {
		t.Fatal(err)
	}
	if a, err := p.AgentProfile("u1"); err != nil || a.BusinessName != "Cake Corner" || a.Fallback != "A person will reply." {
		t.Fatalf("profile: %+v %v", a, err)
	}
	if _, err := p.AgentProfile("u2"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("u2 profile: %v", err)
	}
}

func TestKnowledge(t *testing.T) {
	p := newPlatform(t)
	a, err := p.SaveKnowledge("u1", platform.KnowledgeEntry{Title: "Menu", Body: strings.Repeat("a", 14496)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SaveKnowledge("u1", platform.KnowledgeEntry{Title: "Hours", Body: strings.Repeat("b", 14495)}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SaveKnowledge("u1", platform.KnowledgeEntry{Title: "More", Body: strings.Repeat("c", 1996)}); !errors.Is(err, platform.ErrKnowledgeTooLarge) {
		t.Fatalf("over the cap: %v", err)
	}
	// Another tenant has its own budget and cannot touch u1's entries.
	if _, err := p.SaveKnowledge("u2", platform.KnowledgeEntry{Title: "More", Body: strings.Repeat("c", 1996)}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SaveKnowledge("u2", platform.KnowledgeEntry{ID: a, Title: "x", Body: "y"}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("u2 edited u1's entry: %v", err)
	}
	if err := p.DeleteKnowledge("u2", a); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("u2 deleted u1's entry: %v", err)
	}
	// Shrinking an entry frees room.
	if _, err := p.SaveKnowledge("u1", platform.KnowledgeEntry{ID: a, Title: "Menu", Body: "cakes"}); err != nil {
		t.Fatal(err)
	}
	if k, _ := p.Knowledge("u1"); len(k) != 2 || k[0].Body != "cakes" {
		t.Fatalf("u1 knowledge: %+v", k)
	}
	if k, _ := p.Knowledge("u2"); len(k) != 1 {
		t.Fatalf("u2 knowledge: %d", len(k))
	}

	// Seeding Renoxium's agent once; owner edits survive a second seed.
	if seeded, err := p.SeedRenoxiumAgent("zero"); err != nil || !seeded {
		t.Fatalf("seed: %v %v", seeded, err)
	}
	prof, _ := p.AgentProfile("zero")
	k, _ := p.Knowledge("zero")
	if prof.BusinessName != "Renoxium FZC" || len(k) < 5 || k[0].Title != "What Renoxium is" {
		t.Fatalf("seeded %+v, %d entries", prof, len(k))
	}
	var pricing string
	for _, e := range k {
		if e.Title == "Pricing" {
			pricing = e.Body
		}
	}
	if !strings.Contains(pricing, "2%") || !strings.Contains(pricing, "AED 99") || !strings.Contains(pricing, "3 apps") {
		t.Fatalf("pricing: %q", pricing)
	}
	if _, err := p.SaveKnowledge("zero", platform.KnowledgeEntry{ID: k[0].ID, Title: k[0].Title, Body: "edited by the owner"}); err != nil {
		t.Fatal(err)
	}
	if seeded, err := p.SeedRenoxiumAgent("zero"); err != nil || seeded {
		t.Fatalf("second seed: %v %v", seeded, err)
	}
	if k2, _ := p.Knowledge("zero"); len(k2) != len(k) || k2[0].Body != "edited by the owner" {
		t.Fatalf("after second seed: %d entries, %q", len(k2), k2[0].Body)
	}

	// A reset brings the built-in seed back over the owner's edits.
	if err := p.ResetRenoxiumAgent("zero"); err != nil {
		t.Fatal(err)
	}
	if k3, _ := p.Knowledge("zero"); len(k3) != len(k) || k3[0].Body == "edited by the owner" {
		t.Fatalf("after reset: %d entries, %q", len(k3), k3[0].Body)
	}
	if prof, _ := p.AgentProfile("zero"); !strings.Contains(prof.Rules, "renoxium.com/templates") {
		t.Fatalf("reset profile rules: %q", prof.Rules)
	}
}

func TestAgentRun(t *testing.T) {
	p := newPlatform(t)
	for _, at := range []time.Time{{}, {}, time.Now().Add(-25 * time.Hour)} {
		if err := p.RecordAgentRun(platform.AgentRun{TenantID: "u1", ConversationID: 1, Model: "stub", Outcome: "reply", At: at}); err != nil {
			t.Fatal(err)
		}
	}
	p.RecordAgentRun(platform.AgentRun{TenantID: "u2", ConversationID: 2, Model: "stub", Outcome: "reply"})
	if n, err := p.AgentRunsToday("u1"); err != nil || n != 2 {
		t.Fatalf("runs today: %d %v", n, err)
	}
}
