package accounts

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFindWhatsAppSignInCode(t *testing.T) {
	for text, want := range map[string]string{
		"Sign me in to Renoxium: RX-K7P2-XQ9M":    "RX-K7P2-XQ9M",
		"rx-k7p2-xq9m":                            "RX-K7P2-XQ9M",
		"hello RX-K7P2-XQ9M. Send this only from": "RX-K7P2-XQ9M",
		"hello":         "",
		"RX-K7P2-XQ9MZ": "",
	} {
		if got := FindWhatsAppSignInCode(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	code := newWhatsAppCode()
	if FindWhatsAppSignInCode("x "+code+" y") != code || strings.ContainsAny(code[3:], "01OIL") {
		t.Fatalf("new code %q", code)
	}
}

func TestWhatsAppSignInFlow(t *testing.T) {
	s := openTest(t)
	now := time.Now()
	s.now = func() time.Time { return now }

	code, browser, err := s.StartWhatsAppSignIn()
	if err != nil {
		t.Fatal(err)
	}
	if st := s.WhatsAppSignInState(browser); st != WASignInPending {
		t.Fatalf("state %q", st)
	}
	if _, err := s.FinishWhatsAppSignIn(browser); !errors.Is(err, ErrBadCode) {
		t.Fatal("finished before the message")
	}
	if err := s.ConfirmWhatsAppSignIn("RX-2222-2222", "+971501234567"); !errors.Is(err, ErrBadCode) {
		t.Fatal("unknown code confirmed")
	}
	if err := s.ConfirmWhatsAppSignIn(code, "+971501234567"); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfirmWhatsAppSignIn(code, "+971509999999"); !errors.Is(err, ErrBadCode) {
		t.Fatal("confirmed twice")
	}
	if err := s.ConfirmWhatsAppSignIn(code, "+971501234567"); !errors.Is(err, ErrAlreadyConfirmed) {
		t.Fatalf("repeated delivery: %v", err)
	}
	if st := s.WhatsAppSignInState("wab_other"); st != WASignInExpired {
		t.Fatalf("another browser sees %q", st)
	}
	if st := s.WhatsAppSignInState(browser); st != WASignInReady {
		t.Fatalf("state %q", st)
	}
	phone, err := s.FinishWhatsAppSignIn(browser)
	if err != nil || phone != "+971501234567" {
		t.Fatalf("finish: %q %v", phone, err)
	}
	if _, err := s.FinishWhatsAppSignIn(browser); !errors.Is(err, ErrBadCode) {
		t.Fatal("finished twice")
	}
	u, created, err := s.SignInVerified(phone, KindWhatsApp)
	if err != nil || !created {
		t.Fatalf("account: %v %v", created, err)
	}
	if again, created, _ := s.SignInVerified(phone, KindWhatsApp); created || again.ID != u.ID {
		t.Fatal("second sign-in made another account")
	}
	session, _ := s.CreateSession(u.ID)
	if err := s.AttachWhatsAppSignInSession(browser, session); err != nil {
		t.Fatal(err)
	}
	// The session waits for the STOP window before changes a STOP cannot undo.
	if h := s.WhatsAppSignInHold(session); h <= WhatsAppSignInStop-time.Second || h > WhatsAppSignInStop {
		t.Fatalf("hold %v", h)
	}
	other, _ := s.CreateSession(u.ID)
	if h := s.WhatsAppSignInHold(other); h != 0 {
		t.Fatalf("a session made another way waits %v", h)
	}
	// An assistant connected from that browser.
	c, _ := s.RegisterClient("Helper", []string{"https://helper.example/cb"})
	verifier := "0123456789012345678901234567890123456789abcdef"
	sum := sha256.Sum256([]byte(verifier))
	authCode, _ := s.CreateCode(c.ID, u.ID, "https://helper.example/cb", base64.RawURLEncoding.EncodeToString(sum[:]), "apps")
	tok, err := s.ExchangeCode(authCode, c.ID, "https://helper.example/cb", verifier)
	if err != nil {
		t.Fatal(err)
	}

	// STOP from another number does nothing; from the sender it ends the session.
	if n, _ := s.StopWhatsAppSignIn("+971509999999"); n != 0 {
		t.Fatal("stopped by another number")
	}
	if n, err := s.StopWhatsAppSignIn(phone); n != 1 || err != nil {
		t.Fatalf("stop: %d %v", n, err)
	}
	if _, err := s.SessionUser(session); err == nil {
		t.Fatal("session survived STOP")
	}
	if _, _, err := s.AccessToken(tok.AccessToken); err == nil {
		t.Fatal("assistant still connected after STOP")
	}
	if list, _ := s.Connections(u.ID); len(list) != 0 {
		t.Fatalf("connections after STOP: %+v", list)
	}
	now = now.Add(WhatsAppSignInStop)
	if h := s.WhatsAppSignInHold(session); h != 0 {
		t.Fatalf("hold after the window %v", h)
	}
}

func TestWhatsAppSignInExpires(t *testing.T) {
	s := openTest(t)
	now := time.Now()
	s.now = func() time.Time { return now }
	code, browser, _ := s.StartWhatsAppSignIn()
	now = now.Add(WhatsAppSignInTTL + time.Second)
	if st := s.WhatsAppSignInState(browser); st != WASignInExpired {
		t.Fatalf("state %q", st)
	}
	if err := s.ConfirmWhatsAppSignIn(code, "+971501234567"); !errors.Is(err, ErrBadCode) {
		t.Fatal("expired code confirmed")
	}

	// Confirmed in time but finished too late.
	code, browser, _ = s.StartWhatsAppSignIn()
	s.ConfirmWhatsAppSignIn(code, "+971501234567")
	now = now.Add(WhatsAppSignInFinish + time.Second)
	if _, err := s.FinishWhatsAppSignIn(browser); !errors.Is(err, ErrBadCode) {
		t.Fatal("finished too late")
	}
	// STOP long after does nothing.
	if n, _ := s.StopWhatsAppSignIn("+971501234567"); n != 0 {
		t.Fatal("late STOP")
	}
}
