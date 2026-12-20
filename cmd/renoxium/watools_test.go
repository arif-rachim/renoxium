package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/llm"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

func TestWaReplay(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mac := hmac.New(sha256.New, []byte("app-secret"))
		mac.Write(body)
		if r.Header.Get("X-Hub-Signature-256") != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		ev, err := whatsapp.ParseWebhook(body)
		if err != nil || len(ev.Messages) != 1 {
			t.Errorf("payload: %v %+v", err, ev)
		}
		got = append(got, ev.Messages[0].ID+" "+ev.Messages[0].PhoneNumberID)
	}))
	defer srv.Close()
	t.Setenv("TEST_SECRET", "app-secret")
	var out bytes.Buffer
	args := []string{"-url", srv.URL, "-secret-env", "TEST_SECRET", "-phone-number-id", "123", "../../internal/whatsapp/testdata/text.json"}
	if code := waReplayCommand(args, &out); code != 0 || !strings.HasPrefix(out.String(), "200 OK") {
		t.Fatalf("replay: %d %s", code, out.String())
	}
	waReplayCommand(args, &out)
	if len(got) != 2 || got[0] == got[1] || !strings.HasSuffix(got[0], " 123") {
		t.Fatalf("message IDs %q: want two different ones", got)
	}
	if strings.Contains(out.String(), "app-secret") {
		t.Fatal("the secret was printed")
	}
	// A wrong secret: 401 and a failing exit code.
	t.Setenv("TEST_SECRET", "wrong")
	out.Reset()
	if code := waReplayCommand(args, &out); code != 1 || !strings.HasPrefix(out.String(), "401") {
		t.Fatalf("wrong secret: %d %s", code, out.String())
	}
}

func TestWaEval(t *testing.T) {
	dir := t.TempDir()
	p, err := platform.New(platform.Config{DataDir: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SeedRenoxiumAgent("tenant-zero"); err != nil {
		t.Fatal(err)
	}
	p.Close()
	stub := &llm.Stub{Replies: []llm.Response{{Text: "A shop costs AED 0 a month; Renoxium takes 2% of card payments.", StopReason: "end_turn"}}}
	var out bytes.Buffer
	code := waEvalCommand(dir, []string{"-tenant", "tenant-zero"}, &out, func(string) (llm.Model, error) { return stub, nil })
	if code != 1 || !strings.Contains(out.String(), "PASS  price of a shop") || !strings.Contains(out.String(), "FAIL  asks for a person") {
		t.Fatalf("eval: %d\n%s", code, out.String())
	}
	calls := stub.Calls()
	if len(calls) < 30 || !strings.Contains(calls[0].System, "Pricing") {
		t.Fatalf("%d model calls; first system prompt lacks the knowledge", len(calls))
	}
}

func TestWaReseed(t *testing.T) {
	dir := t.TempDir()
	p, err := platform.New(platform.Config{DataDir: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SaveAgentProfile(platform.AgentProfile{TenantID: "tenant-zero", BusinessName: "Old", Fallback: "A person will call you back."}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SaveKnowledge("tenant-zero", platform.KnowledgeEntry{Title: "Old", Body: "We call you back."}); err != nil {
		t.Fatal(err)
	}
	p.Close()
	var out bytes.Buffer
	if code := waReseedCommand(dir, nil, &out); code != 2 {
		t.Fatalf("no tenant: %d %s", code, out.String())
	}
	out.Reset()
	if code := waReseedCommand(dir, []string{"-tenant", "tenant-zero"}, &out); code != 0 || !strings.Contains(out.String(), "knowledge entries") {
		t.Fatalf("reseed: %d %s", code, out.String())
	}
	p, err = platform.New(platform.Config{DataDir: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	prof, err := p.AgentProfile("tenant-zero")
	if err != nil || prof.BusinessName != "Renoxium FZC" || strings.Contains(prof.Fallback, "call") {
		t.Fatalf("profile: %+v %v", prof, err)
	}
	k, _ := p.Knowledge("tenant-zero")
	for _, e := range k {
		if e.Title == "Old" {
			t.Fatal("old knowledge kept")
		}
	}
}
