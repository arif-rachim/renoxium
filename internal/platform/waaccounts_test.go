package platform_test

import (
	"bytes"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

func TestWhatsAppAccount(t *testing.T) {
	dir := t.TempDir()
	p, err := platform.New(platform.Config{DataDir: dir, AppsDomain: "renoxium.test", PublicScheme: "https"}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)

	if err := p.UpsertWhatsAppAccount(platform.WAAccount{TenantID: "u1", WABAID: "waba", PhoneNumberID: "111", DisplayNumber: "+971500000000"}, "secret-token"); err != nil {
		t.Fatal(err)
	}
	acc, ok, err := p.WhatsAppAccountByNumber("111")
	if err != nil || !ok || acc.TenantID != "u1" || acc.AgentEnabled || acc.WABAID != "waba" {
		t.Fatalf("by number: %+v %v %v", acc, ok, err)
	}
	if _, ok, err := p.WhatsAppAccountByNumber("999"); ok || err != nil {
		t.Fatalf("unknown number: %v %v", ok, err)
	}
	if tok, err := p.WhatsAppAccountToken("u1", "111"); err != nil || tok != "secret-token" {
		t.Fatalf("token: %q %v", tok, err)
	}
	if _, err := p.WhatsAppAccountToken("u2", "111"); err == nil {
		t.Fatal("another tenant read the token")
	}

	// Upserting again replaces the token and keeps one row.
	if err := p.UpsertWhatsAppAccount(platform.WAAccount{TenantID: "u1", WABAID: "waba", PhoneNumberID: "111"}, "new-token"); err != nil {
		t.Fatal(err)
	}
	if tok, _ := p.WhatsAppAccountToken("u1", "111"); tok != "new-token" {
		t.Fatalf("token after upsert: %q", tok)
	}

	if err := p.SetWhatsAppAgentEnabled("u2", acc.ID, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("another tenant switched the agent: %v", err)
	}
	if err := p.SetWhatsAppAgentEnabled("u1", acc.ID, true); err != nil {
		t.Fatal(err)
	}
	if acc, _, _ := p.WhatsAppAccountByNumber("111"); !acc.AgentEnabled {
		t.Fatal("agent not enabled")
	}

	// A second start keeps the table and its row.
	p2, err := platform.New(platform.Config{DataDir: dir, AppsDomain: "renoxium.test", PublicScheme: "https"}, sandbox.NewGoja())
	if err != nil {
		t.Fatalf("second start: %v", err)
	}
	p2.Close()

	db, err := sql.Open("sqlite", filepath.Join(dir, "platform.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	var token []byte
	if err := db.QueryRow(`SELECT count(*), max(token) FROM wa_accounts`).Scan(&n, &token); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("%d rows", n)
	}
	if bytes.Contains(token, []byte("new-token")) || bytes.Contains(token, []byte("secret-token")) {
		t.Fatal("token stored in plain text")
	}
}
