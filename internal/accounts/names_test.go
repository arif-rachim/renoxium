package accounts

import (
	"errors"
	"testing"
)

func TestSetName(t *testing.T) {
	s := openTest(t)
	code, _ := s.IssueCode("+971501234567", KindWhatsApp, PurposeSignIn, DefaultCodeLimits)
	u, _, _ := s.SignInWithCode("+971501234567", KindWhatsApp, code)
	if u.FirstName != "" || u.Name() != "" {
		t.Fatalf("new account has a name: %+v", u)
	}
	u, err := s.SetName(u.ID, "  Fatima ", " Al  Noor")
	if err != nil || u.FirstName != "Fatima" || u.LastName != "Al Noor" || u.Name() != "Fatima Al Noor" {
		t.Fatalf("set: %+v %v", u, err)
	}
	if u, err := s.SetName(u.ID, "فاطمة", ""); err != nil || u.Name() != "فاطمة" {
		t.Fatalf("Arabic name, no last name: %+v %v", u, err)
	}
	if u, err := s.SetName(u.ID, "Anne-Marie", "O'Neil"); err != nil || u.Name() != "Anne-Marie O'Neil" {
		t.Fatalf("punctuation: %+v %v", u, err)
	}
	for _, bad := range [][2]string{{"", "Noor"}, {"  ", ""}, {"<b>x</b>", ""}, {"Fatima", "http://spam.example"}, {"Fatima1", ""},
		{"Aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ""}} {
		if _, err := s.SetName(u.ID, bad[0], bad[1]); !errors.Is(err, ErrBadName) {
			t.Errorf("SetName(%q, %q) accepted", bad[0], bad[1])
		}
	}
}
