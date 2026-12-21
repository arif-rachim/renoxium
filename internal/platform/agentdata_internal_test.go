package platform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/llm"
)

// The agent-data example: an app with no pages behind the WhatsApp agent,
// whose tools know the customer of the chat from the platform.
func TestAgentDataExample(t *testing.T) {
	book := llm.ToolCall{ID: "c1", Name: "store_book", Input: map[string]any{"service": "Haircut", "date": "2099-01-05", "time": "11:00", "name": "Sara"}}
	stub := &llm.Stub{Replies: []llm.Response{
		{StopReason: "tool_use", ToolCalls: []llm.ToolCall{book}},
		{Text: "I can book a haircut on 5 January at 11:00.", StopReason: "end_turn"},
		{Text: "Booked.", StopReason: "end_turn"},
	}}
	a := newAgentTest(t, stub, nil)
	ctx := context.Background()
	if _, res, err := a.p.CreateFromExample(ctx, "u1", "noor-data", "agent-data"); err != nil || !res.OK {
		t.Fatalf("create: %v %+v", err, res)
	}
	if _, err := a.p.Publish("noor-data", 0); err != nil {
		t.Fatal(err)
	}
	st, _ := a.p.loadStage("noor-data", Live)
	if out := a.p.dispatch(st, httptestGet("/"), "r1"); out.status != 200 || !strings.Contains(string(out.body), "no web pages") {
		t.Fatalf("home: %d %s", out.status, out.body)
	}
	// Through /mcp nobody is the customer: the tools refuse.
	for _, name := range []string{"my_bookings", "book"} {
		for _, tl := range st.def.Tools {
			if tl.Name == name {
				if _, err := a.p.callTool(ctx, st, tl, map[string]any{"service": "Haircut", "date": "2099-01-05", "time": "11:00"}); err == nil || !strings.Contains(err.Error(), "WhatsApp") {
					t.Errorf("%s without a chat: %v", name, err)
				}
			}
		}
	}
	if err := a.p.SetWhatsAppStore("u1", a.acc.ID, "noor-data"); err != nil {
		t.Fatal(err)
	}
	a.p.SetWhatsAppStoreActions("u1", a.acc.ID, []string{"book", "cancel_booking"})
	a.run()
	a.write("Can I get a haircut on 5 January at 11?")
	a.idle()
	a.write("YES")
	a.idle()
	var waID, contact, service string
	if err := st.admin.QueryRow(`SELECT wa_id, service FROM bookings`).Scan(&waID, &service); err != nil {
		t.Fatalf("no booking: %v (sent %q)", err, a.texts())
	}
	a.p.db.QueryRow(`SELECT wa_id FROM wa_contacts`).Scan(&contact)
	if waID == "" || waID != contact || service != "Haircut" {
		t.Fatalf("booking for %q (contact %q), service %q", waID, contact, service)
	}
}

func httptestGet(path string) *http.Request { return httptest.NewRequest(http.MethodGet, path, nil) }
