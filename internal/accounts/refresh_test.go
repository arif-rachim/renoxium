package accounts

import (
	"crypto/sha256"
	"encoding/base64"
	"path/filepath"
	"testing"
	"time"
)

// Long chats lost the agent's connection ("the tool session expired"). An
// access token lasts a working session, and an agent that sends the same
// refresh twice right away (a retry, two calls refreshing together) keeps
// its connection; a refresh token presented again later still revokes the
// grant, because it was copied.
func TestTokensLastALongChat(t *testing.T) {
	if AccessTokenTTL < 8*time.Hour {
		t.Fatalf("access tokens last %v", AccessTokenTTL)
	}
	s, err := Open(filepath.Join(t.TempDir(), "accounts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	u, _ := s.CreateUser("owner@example.com", "correct horse battery")
	c, _ := s.RegisterClient("ChatGPT", []string{"https://chatgpt.com/cb"})
	verifier := "0123456789012345678901234567890123456789abcdef"
	sum := sha256.Sum256([]byte(verifier))
	start := time.Now()
	s.now = func() time.Time { return start }
	code, _ := s.CreateCode(c.ID, u.ID, "https://chatgpt.com/cb", base64.RawURLEncoding.EncodeToString(sum[:]), "apps")
	first, err := s.ExchangeCode(code, c.ID, "https://chatgpt.com/cb", verifier)
	if err != nil {
		t.Fatal(err)
	}
	if first.ExpiresIn < int((8 * time.Hour).Seconds()) {
		t.Fatalf("expires_in %d", first.ExpiresIn)
	}
	// Three hours into the chat the first access token still works.
	s.now = func() time.Time { return start.Add(3 * time.Hour) }
	if _, _, err := s.AccessToken(first.AccessToken); err != nil {
		t.Fatal("access token expired after 3 hours")
	}

	second, err := s.Refresh(first.RefreshToken, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The same refresh sent again 30 seconds later: a new pair, and the
	// pair from the first answer keeps working.
	s.now = func() time.Time { return start.Add(3*time.Hour + 30*time.Second) }
	again, err := s.Refresh(first.RefreshToken, c.ID)
	if err != nil || again.AccessToken == "" || again.AccessToken == second.AccessToken {
		t.Fatalf("retried refresh: %v %+v", err, again)
	}
	for _, tok := range []string{second.AccessToken, again.AccessToken} {
		if _, _, err := s.AccessToken(tok); err != nil {
			t.Fatal("a retried refresh revoked the grant")
		}
	}
	// Rotated, then presented again an hour later: copied. Every token of
	// the grant ends.
	s.now = func() time.Time { return start.Add(4 * time.Hour) }
	third, err := s.Refresh(again.RefreshToken, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return start.Add(5 * time.Hour) }
	if _, err := s.Refresh(again.RefreshToken, c.ID); err != ErrInvalidGrant {
		t.Fatalf("late replay: %v", err)
	}
	for _, tok := range []string{second.AccessToken, third.AccessToken} {
		if _, _, err := s.AccessToken(tok); err == nil {
			t.Fatal("a late replay left the grant working")
		}
	}
}
