package email

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResendRequest(t *testing.T) {
	var got map[string]any
	var auth, idem string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, idem = r.Header.Get("Authorization"), r.Header.Get("Idempotency-Key")
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"id":"abc"}`))
	}))
	defer srv.Close()
	s := &Resend{Key: "re_test", From: "Renoxium <no-reply@renoxium.com>", Endpoint: srv.URL}
	err := s.Send(context.Background(), Message{To: "a@b.ae", Subject: "Hi", Text: "hello", HTML: "<p>hello</p>", ReplyTo: "shop@b.ae", Tag: "password_reset"})
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer re_test" || len(idem) != 32 || got["from"] != "Renoxium <no-reply@renoxium.com>" ||
		got["to"].([]any)[0] != "a@b.ae" || got["subject"] != "Hi" || got["reply_to"] != "shop@b.ae" ||
		got["tags"].([]any)[0].(map[string]any)["value"] != "password_reset" {
		t.Fatalf("request: %v %s %s", got, auth, idem)
	}
}

func TestResendError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(422)
		w.Write([]byte(`{"name":"validation_error","message":"The renoxium.com domain is not verified."}`))
	}))
	defer srv.Close()
	err := (&Resend{Key: "k", From: "x@renoxium.com", Endpoint: srv.URL}).Send(context.Background(), Message{To: "a@b.ae", Subject: "s", Text: "t"})
	if err == nil || !strings.Contains(err.Error(), "422") || !strings.Contains(err.Error(), "not verified") {
		t.Fatalf("err = %v", err)
	}
}

// Demo apps' scheduled emails went to salesmen at example.com, which Resend
// refuses with 422, so every run of their jobs failed (27 Dec 2026).
func TestResendSkipsExampleAddresses(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer srv.Close()
	err := (&Resend{Key: "k", From: "x@renoxium.com", Endpoint: srv.URL}).Send(context.Background(), Message{To: "salesman@example.com", Subject: "s", Text: "t"})
	if !errors.Is(err, ErrExampleAddress) || called {
		t.Fatalf("err = %v, Resend called: %v", err, called)
	}
	for addr, want := range map[string]bool{
		"ali@example.com": true, "Ali@EXAMPLE.COM": true, "sara@shop.example.org": true, "a@example.net": true,
		"a@demo.test": true, "a@x.invalid": true, "a@localhost": true, "a@example.com.": true,
		"a@gmail.com": false, "a@myexample.com": false, "a@example.com.ae": false, "a@testing.ae": false,
		"not an address": false, "developer@renoxium.com": false,
	} {
		if got := ExampleAddress(addr); got != want {
			t.Errorf("ExampleAddress(%q) = %v, want %v", addr, got, want)
		}
	}
}

// The browser tests sign in with accounts at e2e.test through a fake Resend;
// skipping example addresses there broke every sign-in (27 Dec 2026).
func TestResendSendsExampleAddressesToStandIn(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer srv.Close()
	err := (&Resend{Key: "k", From: "x@renoxium.com", Endpoint: srv.URL, SendExampleAddresses: true}).Send(context.Background(), Message{To: "owner@e2e.test", Subject: "s", Text: "t"})
	if err != nil || !called {
		t.Fatalf("err = %v, Resend called: %v", err, called)
	}
}
