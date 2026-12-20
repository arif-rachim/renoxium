package platform_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

func TestSendWhatsAppText(t *testing.T) {
	var mu sync.Mutex
	var auth, to string
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		auth = r.Header.Get("Authorization")
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		to, _ = body["to"].(string)
		if fail {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"(#131047) Re-engagement message","code":131047}}`))
			return
		}
		w.Write([]byte(`{"messages":[{"id":"wamid.X"}]}`))
	}))
	defer srv.Close()
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", WhatsAppBaseURL: srv.URL}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	acc := waAccount(t, p, "u1", "111", "tok-123")
	_, conv, _, err := p.RecordInbound(acc, whatsapp.Incoming{ID: "wamid.in", PhoneNumberID: "111", From: "+971500000001", Type: "text", Text: "hi", Time: time.Now()})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := p.SendWhatsAppText(context.Background(), "u1", conv, "agent", "Hello!"); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer tok-123" || to != "971500000001" {
		t.Fatalf("request: %q to %q", auth, to)
	}
	msgs, _ := p.ConversationMessages("u1", conv, 10)
	if last := msgs[len(msgs)-1]; last.Direction != "out" || last.WAMessageID != "wamid.X" || last.Status != "sent" || last.Author != "agent" || last.Body != "Hello!" {
		t.Fatalf("stored: %+v", last)
	}

	// Another tenant cannot send in this conversation.
	if _, err := p.SendWhatsAppText(context.Background(), "u2", conv, "agent", "Hello!"); err == nil {
		t.Fatal("another tenant sent")
	}

	mu.Lock()
	fail = true
	mu.Unlock()
	_, err = p.SendWhatsAppText(context.Background(), "u1", conv, "agent", "Again")
	if err == nil || strings.Contains(err.Error(), "tok-123") {
		t.Fatalf("failed send: %v", err)
	}
	msgs, _ = p.ConversationMessages("u1", conv, 10)
	if last := msgs[len(msgs)-1]; last.Status != "failed" || last.WAMessageID != "" || last.Error == "" || strings.Contains(last.Error, "tok-123") {
		t.Fatalf("stored failure: %+v", last)
	}
}
