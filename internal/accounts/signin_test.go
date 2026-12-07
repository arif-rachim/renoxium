package accounts

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "accounts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestIdentify(t *testing.T) {
	for raw, want := range map[string][2]string{
		"Fatima@Shop.AE":    {"fatima@shop.ae", KindEmail},
		"050 123 4567":      {"+971501234567", KindWhatsApp},
		"+62 812-3456-7890": {"+6281234567890", KindWhatsApp},
		"00971 50 123 4567": {"+971501234567", KindWhatsApp},
	} {
		ident, kind, err := Identify(raw)
		if err != nil || ident != want[0] || kind != want[1] {
			t.Errorf("%q: %q %q %v", raw, ident, kind, err)
		}
	}
	for _, raw := range []string{"", "hello", "1234", "a@", "+0123"} {
		if _, _, err := Identify(raw); err == nil {
			t.Errorf("%q accepted", raw)
		}
	}
}

func TestSignInWithCodeCreatesAccountOnce(t *testing.T) {
	s := openTest(t)
	code, err := s.IssueCode("+971501234567", KindWhatsApp, PurposeSignIn, DefaultCodeLimits)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UserByIdent("+971501234567", KindWhatsApp); err == nil {
		t.Fatal("sending a code created an account")
	}
	u, created, err := s.SignInWithCode("+971501234567", KindWhatsApp, code)
	if err != nil || !created || u.Phone != "+971501234567" || u.Email != "" || !u.Verified || u.EmailConfirmed || u.HasPassword {
		t.Fatalf("first sign-in: %+v %v %v", u, created, err)
	}
	if u.Label() != "+971501234567" {
		t.Fatalf("label %q", u.Label())
	}
	if _, _, err := s.SignInWithCode("+971501234567", KindWhatsApp, code); !errors.Is(err, ErrBadCode) {
		t.Fatalf("code used twice: %v", err)
	}
	code, _ = s.IssueCode("+971501234567", KindWhatsApp, PurposeSignIn, DefaultCodeLimits)
	u2, created, err := s.SignInWithCode("+971501234567", KindWhatsApp, code[:3]+" "+code[3:])
	if err != nil || created || u2.ID != u.ID {
		t.Fatalf("second sign-in: %+v %v %v", u2, created, err)
	}

	// Email works the same way and confirms the address.
	code, _ = s.IssueCode("new@shop.ae", KindEmail, PurposeSignIn, DefaultCodeLimits)
	e, created, err := s.SignInWithCode("new@shop.ae", KindEmail, code)
	if err != nil || !created || e.Email != "new@shop.ae" || !e.EmailConfirmed {
		t.Fatalf("email sign-in: %+v %v", e, err)
	}
}

func TestCodeAttemptsAndLimits(t *testing.T) {
	s := openTest(t)
	code, _ := s.IssueCode("a@b.ae", KindEmail, PurposeSignIn, DefaultCodeLimits)
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for i := 0; i < SignInCodeAttempts; i++ {
		if _, _, err := s.SignInWithCode("a@b.ae", KindEmail, wrong); !errors.Is(err, ErrBadCode) {
			t.Fatal(err)
		}
	}
	if _, _, err := s.SignInWithCode("a@b.ae", KindEmail, code); !errors.Is(err, ErrBadCode) {
		t.Fatal("code still works after too many wrong guesses")
	}
	// A new code replaces the old one.
	old, _ := s.IssueCode("a@b.ae", KindEmail, PurposeSignIn, DefaultCodeLimits)
	if _, err := s.IssueCode("a@b.ae", KindEmail, PurposeSignIn, DefaultCodeLimits); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SignInWithCode("a@b.ae", KindEmail, old); !errors.Is(err, ErrBadCode) && old != "" {
		t.Fatal("replaced code still works")
	}
	if _, err := s.IssueCode("a@b.ae", KindEmail, PurposeSignIn, DefaultCodeLimits); !errors.Is(err, ErrTooManyCodes) {
		t.Fatalf("fourth code in an hour: %v", err)
	}
	if n := s.CodesSentSince(KindEmail, time.Now().Add(-time.Hour)); n != 3 {
		t.Fatalf("codes sent: %d", n)
	}
	// Expired codes do not work.
	s2 := openTest(t)
	c, _ := s2.IssueCode("x@y.ae", KindEmail, PurposeSignIn, DefaultCodeLimits)
	s2.now = func() time.Time { return time.Now().Add(SignInCodeTTL + time.Minute) }
	if _, _, err := s2.SignInWithCode("x@y.ae", KindEmail, c); !errors.Is(err, ErrBadCode) {
		t.Fatal("expired code works")
	}
}

func TestLinkAndPIN(t *testing.T) {
	s := openTest(t)
	code, _ := s.IssueCode("+971501234567", KindWhatsApp, PurposeSignIn, DefaultCodeLimits)
	u, _, _ := s.SignInWithCode("+971501234567", KindWhatsApp, code)
	other, _ := s.CreateUser("taken@shop.ae", "correct horse battery")

	// A sign-in code cannot be used to link, nor a link code for another account.
	code, _ = s.IssueCode("fatima@shop.ae", KindEmail, PurposeSignIn, DefaultCodeLimits)
	if _, err := s.LinkWithCode(u.ID, "fatima@shop.ae", KindEmail, code); !errors.Is(err, ErrBadCode) {
		t.Fatal("sign-in code linked an email")
	}
	code, _ = s.IssueCode("fatima@shop.ae", KindEmail, LinkPurpose(other.ID), DefaultCodeLimits)
	if _, err := s.LinkWithCode(u.ID, "fatima@shop.ae", KindEmail, code); !errors.Is(err, ErrBadCode) {
		t.Fatal("another account's link code worked")
	}
	code, _ = s.IssueCode("fatima@shop.ae", KindEmail, LinkPurpose(u.ID), DefaultCodeLimits)
	u, err := s.LinkWithCode(u.ID, "fatima@shop.ae", KindEmail, code)
	if err != nil || u.Email != "fatima@shop.ae" || !u.EmailConfirmed || u.Phone != "+971501234567" {
		t.Fatalf("link: %+v %v", u, err)
	}
	// Both identifiers now reach the same account.
	if e, _ := s.UserByIdent("fatima@shop.ae", KindEmail); e.ID != u.ID {
		t.Fatal("email does not reach the account")
	}
	if !s.IdentTaken("taken@shop.ae", KindEmail, u.ID) || s.IdentTaken("fatima@shop.ae", KindEmail, u.ID) {
		t.Fatal("IdentTaken")
	}
	code, _ = s.IssueCode("taken@shop.ae", KindEmail, LinkPurpose(u.ID), DefaultCodeLimits)
	if _, err := s.LinkWithCode(u.ID, "taken@shop.ae", KindEmail, code); !errors.Is(err, ErrIdentTaken) {
		t.Fatalf("linked another account's email: %v", err)
	}

	if err := s.SetPIN(u.ID, "12ab56"); err == nil {
		t.Fatal("bad PIN accepted")
	}
	if err := s.SetPIN(u.ID, "482913"); err != nil {
		t.Fatal(err)
	}
	if p, err := s.AuthenticatePIN("+971501234567", KindWhatsApp, "482913"); err != nil || p.ID != u.ID || !p.HasPIN {
		t.Fatalf("PIN by phone: %+v %v", p, err)
	}
	if _, err := s.AuthenticatePIN("fatima@shop.ae", KindEmail, "482914"); !errors.Is(err, ErrNoPIN) {
		t.Fatal("wrong PIN accepted")
	}
	if _, err := s.AuthenticatePIN("taken@shop.ae", KindEmail, "482913"); !errors.Is(err, ErrNoPIN) {
		t.Fatal("PIN of an account without one")
	}
	s.SetPIN(u.ID, "")
	if _, err := s.AuthenticatePIN("fatima@shop.ae", KindEmail, "482913"); !errors.Is(err, ErrNoPIN) {
		t.Fatal("removed PIN still works")
	}
}

// A database from before passwordless sign-in keeps its accounts, sessions
// and confirmations.
func TestMigrateOldUsersTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE users (id TEXT PRIMARY KEY, email TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, created_at TEXT NOT NULL, verified_at TEXT, agent_connected_at TEXT)`,
		`CREATE TABLE sessions (hash TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id), expires_at INTEGER NOT NULL)`,
		`INSERT INTO users VALUES ('usr_a', 'a@shop.ae', 'x', '2026-01-01T00:00:00Z', '2026-01-02T00:00:00Z', NULL), ('usr_b', 'b@shop.ae', 'x', '2026-01-01T00:00:00Z', NULL, NULL)`,
		`INSERT INTO sessions VALUES ('h', 'usr_a', 99999999999)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, _ := s.User("usr_a")
	b, _ := s.User("usr_b")
	if a.Email != "a@shop.ae" || !a.Verified || !a.EmailConfirmed || !a.HasPassword || b.Verified || b.EmailConfirmed {
		t.Fatalf("migrated: %+v %+v", a, b)
	}
	// Phone-only accounts can be added now, and references still hold.
	code, _ := s.IssueCode("+971501234567", KindWhatsApp, PurposeSignIn, DefaultCodeLimits)
	if _, _, err := s.SignInWithCode("+971501234567", KindWhatsApp, code); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO sessions VALUES ('h2', 'usr_missing', 1)`); err == nil {
		t.Fatal("foreign keys are off after the migration")
	}
	if rows, _ := s.Users("", 10); len(rows) != 3 {
		t.Fatalf("users: %d", len(rows))
	}
}
