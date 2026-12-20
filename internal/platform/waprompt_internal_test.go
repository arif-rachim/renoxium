package platform

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestBuildAgentRequest(t *testing.T) {
	profile := AgentProfile{TenantID: "u1", BusinessName: "Cake Corner", Tone: "warm", Rules: "No delivery on Fridays.", Languages: "English, Arabic", Fallback: "x"}
	knowledge := []KnowledgeEntry{{ID: 1, Title: "Opening hours", Body: "9 to 6"}, {ID: 2, Title: "Delivery", Body: "Dubai only"}}
	at := time.Now()
	var history []WAMessage
	for i := 0; i < 30; i++ {
		author := "customer"
		if i%2 == 1 {
			author = "agent"
		}
		history = append(history, WAMessage{TenantID: "u1", ConversationID: 7, Author: author, Body: fmt.Sprintf("m%d", i), Status: "sent", At: at})
	}
	req := buildAgentRequest(profile, knowledge, history, nil, "")
	rules, prof := strings.Index(req.System, "Answer only from"), strings.Index(req.System, "<business_profile>")
	k1, k2 := strings.Index(req.System, "### Opening hours\n9 to 6"), strings.Index(req.System, "### Delivery")
	if rules < 0 || !(rules < prof && prof < k1 && k1 < k2) {
		t.Fatalf("system order: %d %d %d %d\n%s", rules, prof, k1, k2, req.System)
	}
	if len(req.Messages) != 20 || req.Messages[0].Role != "user" || req.Messages[0].Text != "m10" {
		t.Fatalf("history: %d messages, first %+v", len(req.Messages), req.Messages[0])
	}
	for i := 1; i < len(req.Messages); i++ {
		if req.Messages[i].Role == req.Messages[i-1].Role {
			t.Fatalf("roles do not alternate at %d", i)
		}
	}
	if len(req.Tools) != 1 || req.Tools[0].Name != "handover_to_human" {
		t.Fatalf("tools: %+v", req.Tools)
	}

	// Merging, the owner's prefix, a leading assistant turn and failed sends.
	req = buildAgentRequest(profile, knowledge, []WAMessage{
		{Author: "agent", Body: "Welcome!", Status: "sent"},
		{Author: "customer", Body: "Hi"}, {Author: "customer", Body: "Are you open?"},
		{Author: "agent", Body: "lost", Status: "failed"}, {Author: "agent", Body: "refused", Status: "blocked"},
		{Author: "owner", Body: "Yes, until 6.", Status: "sent"},
	}, nil, "")
	if len(req.Messages) != 2 || req.Messages[0].Text != "Hi\nAre you open?" || req.Messages[1].Text != "[Reply from the business team] Yes, until 6." {
		t.Fatalf("messages: %+v", req.Messages)
	}

	// Nothing identifies the tenant, the number or a token.
	raw, _ := json.Marshal(buildAgentRequest(profile, knowledge, []WAMessage{{TenantID: "u1", Author: "customer", Body: "hello", WAMessageID: "wamid.123"}}, nil, ""))
	for _, secret := range []string{`"u1"`, "u1", "123", "wamid"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("request contains %q: %s", secret, raw)
		}
	}
}
