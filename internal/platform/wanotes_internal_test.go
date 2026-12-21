package platform

import (
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/llm"
)

// The agent keeps a preference, sees it in the next reply, refuses an ID
// number, and forgets everything when the customer opts out.
func TestCustomerNotes(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{
		{StopReason: "tool_use", ToolCalls: []llm.ToolCall{
			{ID: "c1", Name: "remember_customer", Input: map[string]any{"action": "add", "text": "Prefers Arabic. Usual order: 2 kg Medjool dates."}},
			{ID: "c2", Name: "remember_customer", Input: map[string]any{"action": "add", "text": "Emirates ID 784-1990-1234567-1"}},
		}},
		{Text: "Noted.", StopReason: "end_turn"},
		{Text: "Your usual 2 kg of Medjool?", StopReason: "end_turn"},
	}}
	a := newAgentTest(t, stub, nil)
	a.run()
	conv := a.write("I always take 2 kg Medjool, and please write to me in Arabic")
	a.idle()
	reqs := stub.Calls()
	last := reqs[1].Messages[len(reqs[1].Messages)-1]
	if len(last.ToolResults) != 2 || last.ToolResults[0].IsError || !last.ToolResults[1].IsError || !strings.Contains(last.ToolResults[1].Content, "never keep ID") {
		t.Fatalf("tool results %+v", last.ToolResults)
	}
	notes, err := a.p.ContactNotes("u1", conv)
	if err != nil || len(notes) != 1 || !strings.Contains(notes[0].Body, "Medjool") || notes[0].Source != "agent" {
		t.Fatalf("notes %+v %v", notes, err)
	}
	a.write("Hi again")
	a.idle()
	reqs = stub.Calls()
	if sys := reqs[2].System; !strings.Contains(sys, "<customer_notes>") || !strings.Contains(sys, "Medjool") {
		t.Fatalf("notes not in the prompt: %s", sys)
	}
	// The owner adds and deletes notes; the same checks hold.
	if _, err := a.p.AddContactNote("u1", conv, "Card number 4111 1111 1111 1111", "owner"); err == nil {
		t.Fatal("the owner stored a card number")
	}
	id, err := a.p.AddContactNote("u1", conv, "VIP customer", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.p.DeleteContactNote("u1", conv, id); err != nil {
		t.Fatal(err)
	}
	if err := a.p.DeleteContactNote("u2", conv, notes[0].ID); err == nil {
		t.Fatal("another tenant deleted a note")
	}
	a.write("STOP")
	a.idle()
	if notes, _ := a.p.ContactNotes("u1", conv); len(notes) != 0 {
		t.Fatalf("notes kept after opt-out: %+v", notes)
	}
}

func TestNoteProblems(t *testing.T) {
	for _, s := range []string{"passport A1234567", "IBAN AE070331234567890123456", "my password is x", "takes insulin medication", "رقم البطاقة ١٢٣", "call 0501234567", strings.Repeat("x", 301), " "} {
		if noteProblem(s) == "" {
			t.Errorf("kept %q", s)
		}
	}
	for _, s := range []string{"Prefers Arabic", "Usual order: 2 kg dates", "Birthday in March, likes oud", "Lives in Al Barsha 1"} {
		if p := noteProblem(s); p != "" {
			t.Errorf("refused %q: %s", s, p)
		}
	}
}
