package accounts

import (
	"errors"
	"testing"
)

func TestMergeWithCode(t *testing.T) {
	s := openTest(t)
	signUp := func(ident, kind string) User {
		c, _ := s.IssueCode(ident, kind, PurposeSignIn, DefaultCodeLimits)
		u, _, err := s.SignInWithCode(ident, kind, c)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	// A new WhatsApp account adds the email of an older account: the older
	// one is kept and gets the number; the new one is deleted.
	wa := signUp("+971501234567", KindWhatsApp)
	s.SetName(wa.ID, "Fatima", "")
	old, _ := s.CreateUser("fatima@shop.ae", "correct horse battery")
	sess, _ := s.CreateSession(wa.ID)

	code, _ := s.IssueCode("fatima@shop.ae", KindEmail, LinkPurpose(wa.ID), DefaultCodeLimits)
	if _, err := s.MergeWithCode(wa.ID, old.ID, "fatima@shop.ae", KindEmail, code, false); !errors.Is(err, ErrBadCode) {
		t.Fatal("a link code merged accounts")
	}
	code, _ = s.IssueCode("fatima@shop.ae", KindEmail, MergePurpose(wa.ID), DefaultCodeLimits)
	if _, err := s.MergeWithCode(wa.ID, old.ID, "fatima@shop.ae", KindEmail, "000000", false); !errors.Is(err, ErrBadCode) && code != "000000" {
		t.Fatal("a wrong code merged accounts")
	}
	kept, err := s.MergeWithCode(wa.ID, old.ID, "fatima@shop.ae", KindEmail, code, false)
	if err != nil || kept.ID != old.ID || kept.Phone != "+971501234567" || kept.Email != "fatima@shop.ae" || !kept.EmailConfirmed ||
		!kept.HasPassword || kept.FirstName != "Fatima" {
		t.Fatalf("kept: %+v %v", kept, err)
	}
	if _, err := s.User(wa.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("the empty account is still there")
	}
	if _, err := s.SessionUser(sess); err == nil {
		t.Fatal("the deleted account's session still works")
	}
	if u, _ := s.UserByIdent("+971501234567", KindWhatsApp); u.ID != old.ID {
		t.Fatal("the number does not reach the kept account")
	}
	// The other way: an account keeps itself and takes over an empty one's number.
	mail := signUp("sara@shop.ae", KindEmail)
	s.SetName(mail.ID, "Sara", "Haddad")
	empty := signUp("+971509990000", KindWhatsApp)
	code, _ = s.IssueCode("+971509990000", KindWhatsApp, MergePurpose(mail.ID), DefaultCodeLimits)
	kept, err = s.MergeWithCode(mail.ID, empty.ID, "+971509990000", KindWhatsApp, code, true)
	if err != nil || kept.ID != mail.ID || kept.Phone != "+971509990000" || kept.Email != "sara@shop.ae" || kept.Name() != "Sara Haddad" {
		t.Fatalf("kept current: %+v %v", kept, err)
	}
	if _, err := s.User(empty.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("the empty account is still there")
	}
	// Both with a number: nothing changes.
	a := signUp("+971501110000", KindWhatsApp)
	b := signUp("+971502220000", KindWhatsApp)
	s.LinkWithCode(b.ID, "b@shop.ae", KindEmail, func() string {
		c, _ := s.IssueCode("b@shop.ae", KindEmail, LinkPurpose(b.ID), DefaultCodeLimits)
		return c
	}())
	code, _ = s.IssueCode("b@shop.ae", KindEmail, MergePurpose(a.ID), DefaultCodeLimits)
	if _, err := s.MergeWithCode(a.ID, b.ID, "b@shop.ae", KindEmail, code, false); !errors.Is(err, ErrMergeClash) {
		t.Fatalf("clash: %v", err)
	}
	if u, _ := s.User(a.ID); u.Phone != "+971501110000" {
		t.Fatal("a clash changed the account")
	}
}
