package platform_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
	"github.com/arif-rachim/renoxium/internal/whatsapp/watest"
)

// fakeCloud answers like Meta's messages endpoint; mode picks the answer.
type fakeCloud struct {
	mu    sync.Mutex
	mode  string // "", "131047", "500"
	auth  string
	to    []string
	texts []string
}

func (f *fakeCloud) set(mode string) { f.mu.Lock(); f.mode = mode; f.mu.Unlock() }

func (f *fakeCloud) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.texts...)
}

func (f *fakeCloud) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.auth = r.Header.Get("Authorization")
		var body struct {
			To   string                `json:"to"`
			Text struct{ Body string } `json:"text"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		switch f.mode {
		case "131047":
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"(#131047) Re-engagement message","code":131047}}`))
			return
		case "500":
			w.WriteHeader(500)
			w.Write([]byte(`{"error":{"message":"An unknown error has occurred.","code":1}}`))
			return
		}
		f.to = append(f.to, body.To)
		f.texts = append(f.texts, body.Text.Body)
		json.NewEncoder(w).Encode(map[string]any{"messages": []any{map[string]string{"id": "wamid.X" + string(rune('0'+len(f.texts)))}}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSendWhatsAppText(t *testing.T) {
	meta := &fakeCloud{}
	srv := meta.server(t)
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
	ctx := context.Background()
	last := func() platform.WAMessage {
		msgs, _ := p.ConversationMessages("u1", conv, 50)
		return msgs[len(msgs)-1]
	}

	if _, err := p.SendWhatsAppText(ctx, "u1", conv, "agent", "Hello!", "k1"); err != nil {
		t.Fatal(err)
	}
	if meta.auth != "Bearer tok-123" || meta.to[0] != "971500000001" {
		t.Fatalf("request: %q to %q", meta.auth, meta.to)
	}
	if m := last(); m.Direction != "out" || m.WAMessageID != "wamid.X1" || m.Status != "sent" || m.Author != "agent" || m.Body != "Hello!" {
		t.Fatalf("stored: %+v", m)
	}
	// The same key again: nothing is sent.
	if _, err := p.SendWhatsAppText(ctx, "u1", conv, "agent", "Hello!", "k1"); err != nil || len(meta.sent()) != 1 {
		t.Fatalf("repeat with a sent key: %v, %d sends", err, len(meta.sent()))
	}
	// Another tenant cannot send in this conversation.
	if _, err := p.SendWhatsAppText(ctx, "u2", conv, "agent", "Hello!", "k2"); err == nil {
		t.Fatal("another tenant sent")
	}

	// Meta fails once (retryable): the row stays pending; the retry resends the stored text.
	meta.set("500")
	if _, err := p.SendWhatsAppText(ctx, "u1", conv, "agent", "Second", "k3"); err == nil || errors.Is(err, platform.ErrPermanent) || strings.Contains(err.Error(), "tok-123") {
		t.Fatalf("retryable failure: %v", err)
	}
	if m := last(); m.Status != "pending" || m.Body != "Second" {
		t.Fatalf("after a retryable failure: %+v", m)
	}
	meta.set("")
	if _, err := p.SendWhatsAppText(ctx, "u1", conv, "agent", "a different text", "k3"); err != nil {
		t.Fatal(err)
	}
	if got := meta.sent(); len(got) != 2 || got[1] != "Second" {
		t.Fatalf("resend: %q", got)
	}
	if msgs, _ := p.ConversationMessages("u1", conv, 50); len(msgs) != 3 || last().Status != "sent" {
		t.Fatalf("rows after resend: %d, %+v", len(msgs), last())
	}

	// Meta says the 24-hour window closed (131047): blocked, not retried.
	meta.set("131047")
	_, err = p.SendWhatsAppText(ctx, "u1", conv, "agent", "Again", "k4")
	if !errors.Is(err, platform.ErrWindowClosed) || !errors.Is(err, platform.ErrPermanent) || strings.Contains(err.Error(), "tok-123") {
		t.Fatalf("permanent failure: %v", err)
	}
	if m := last(); m.Status != "blocked" || m.WAMessageID != "" || m.Error == "" {
		t.Fatalf("stored failure: %+v", m)
	}
	meta.set("")
	if _, err := p.SendWhatsAppText(ctx, "u1", conv, "agent", "Again", "k4"); !errors.Is(err, platform.ErrPermanent) || len(meta.sent()) != 2 {
		t.Fatalf("failed key sent again: %v", err)
	}
}

// TestSendWhatsAppTextWindowClosed: 25 hours after the customer's last
// message nothing reaches Meta; the message is stored as blocked.
func TestSendWhatsAppTextWindowClosed(t *testing.T) {
	meta := &fakeCloud{}
	srv := meta.server(t)
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", WhatsAppBaseURL: srv.URL}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	acc := waAccount(t, p, "u1", "111", "tok-123")
	_, conv, _, err := p.RecordInbound(acc, whatsapp.Incoming{ID: "wamid.old", PhoneNumberID: "111", From: "+971500000001", Type: "text", Text: "hi",
		Time: time.Now().Add(-25 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.SendWhatsAppText(context.Background(), "u1", conv, "owner", "Late answer", "k1")
	if !errors.Is(err, platform.ErrWindowClosed) {
		t.Fatalf("err %v, want ErrWindowClosed", err)
	}
	if n := len(meta.sent()); n != 0 {
		t.Fatalf("Meta got %d requests", n)
	}
	msgs, _ := p.ConversationMessages("u1", conv, 10)
	if m := msgs[len(msgs)-1]; m.Status != "blocked" || m.Author != "owner" || m.Body != "Late answer" {
		t.Fatalf("stored: %+v", m)
	}
	// The same key again stays blocked and unsent.
	if _, err := p.SendWhatsAppText(context.Background(), "u1", conv, "owner", "Late answer", "k1"); !errors.Is(err, platform.ErrWindowClosed) || len(meta.sent()) != 0 {
		t.Fatalf("retry: %v", err)
	}
}

// With the shared fake Meta: a slow answer past the deadline leaves the row
// pending, and the retry resends the stored text once.
func TestSendWhatsAppTextSlowMeta(t *testing.T) {
	meta := watest.NewFakeMeta(t)
	meta.Then(watest.Answer{Sleep: 300 * time.Millisecond})
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", WhatsAppBaseURL: meta.URL}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	acc := waAccount(t, p, "u1", "111", "tok-123")
	_, conv, _, _ := p.RecordInbound(acc, whatsapp.Incoming{ID: "wamid.in", PhoneNumberID: "111", From: "+971500000001", Type: "text", Text: "hi", Time: time.Now()})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := p.SendWhatsAppText(ctx, "u1", conv, "agent", "Hello", "k1"); err == nil {
		t.Fatal("no error after the deadline")
	}
	if _, err := p.SendWhatsAppText(context.Background(), "u1", conv, "agent", "other text", "k1"); err != nil {
		t.Fatal(err)
	}
	if got := meta.Texts(); len(got) != 2 || got[1] != "Hello" {
		t.Fatalf("sent %q", got)
	}
}
