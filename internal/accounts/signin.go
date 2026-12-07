package accounts

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/password"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// Passwordless sign-in: a person types a WhatsApp number or an email
// address, receives a 6-digit code and types it back. The first correct code
// for an unknown number or address creates the account; sending a code
// creates nothing. A signed-in account can link the other kind of
// identifier with a code too, and set a PIN for signing in without a
// message.

// Kinds of sign-in identifier.
const (
	KindEmail    = "email"
	KindWhatsApp = "whatsapp"
)

// Sign-in code settings.
const (
	SignInCodeTTL      = 10 * time.Minute
	SignInCodeAttempts = 5 // wrong guesses before a code stops working
	PINLength          = 6
)

var (
	ErrBadCode       = errors.New("that code is wrong or has expired; ask for a new one")
	ErrTooManyCodes  = errors.New("too many codes were sent; wait a while and try again, or use the other sign-in option")
	ErrIdentTaken    = errors.New("this belongs to another Renoxium account; sign in with it there instead")
	ErrBadIdentifier = errors.New("enter a WhatsApp number with its country code, such as +971 50 123 4567, or an email address")
	ErrNoPIN         = errors.New("wrong PIN")
)

// usersSchema is the users table since passwordless sign-in: email and
// phone are both optional and unique, and a password is optional.
const usersSchema = `CREATE TABLE IF NOT EXISTS users (id TEXT PRIMARY KEY, email TEXT UNIQUE, phone TEXT UNIQUE,
	password_hash TEXT NOT NULL DEFAULT '', pin_hash TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, verified_at TEXT,
	agent_connected_at TEXT, email_confirmed INTEGER NOT NULL DEFAULT 0)`

const signInCodesSchema = `CREATE TABLE IF NOT EXISTS sign_in_codes (id INTEGER PRIMARY KEY, ident TEXT NOT NULL, kind TEXT NOT NULL,
	purpose TEXT NOT NULL, code_hash TEXT NOT NULL, created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL,
	attempts INTEGER NOT NULL DEFAULT 0, used INTEGER NOT NULL DEFAULT 0);
	CREATE INDEX IF NOT EXISTS sign_in_codes_ident ON sign_in_codes (ident, created_at);
	CREATE INDEX IF NOT EXISTS sign_in_codes_kind ON sign_in_codes (kind, created_at)`

// migratePasswordless rebuilds a users table from before passwordless
// sign-in (email required, no phone), keeping every row. Accounts that
// had confirmed their email keep it confirmed.
func (s *Store) migratePasswordless() error {
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var hasPhone int
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('users') WHERE name = 'phone'`).Scan(&hasPhone); err != nil {
		return err
	}
	if hasPhone == 0 {
		// The table is replaced, so other tables' references to it must not
		// be checked while it is briefly missing (SQLite's documented way).
		if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
			return err
		}
		defer conn.ExecContext(ctx, `PRAGMA foreign_keys = ON`)
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, stmt := range []string{
			strings.Replace(usersSchema, "users (", "users_new (", 1),
			`INSERT INTO users_new (id, email, password_hash, created_at, verified_at, agent_connected_at, email_confirmed)
				SELECT id, email, password_hash, created_at, verified_at, agent_connected_at, verified_at IS NOT NULL FROM users`,
			`DROP TABLE users`,
			`ALTER TABLE users_new RENAME TO users`,
		} {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("migrate users: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	_, err = conn.ExecContext(ctx, signInCodesSchema)
	return err
}

// Identify turns what a person typed into an identifier: a lower-cased
// email address, or a phone number in E.164 form.
func Identify(raw string) (ident, kind string, err error) {
	raw = strings.TrimSpace(raw)
	if strings.Contains(raw, "@") {
		e, err := NormalizeEmail(raw)
		if err != nil {
			return "", "", ErrBadIdentifier
		}
		return e, KindEmail, nil
	}
	p, ok := whatsapp.Normalize(raw)
	if !ok {
		return "", "", ErrBadIdentifier
	}
	return p, KindWhatsApp, nil
}

// CodeLimits caps the codes sent to one identifier.
type CodeLimits struct {
	PerHour, PerDay int
}

// DefaultCodeLimits are the limits for sign-in codes.
var DefaultCodeLimits = CodeLimits{PerHour: 3, PerDay: 10}

func sixDigits() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%06d", n.Int64())
}

func codeHash(ident, purpose, code string) string { return hash(purpose + "|" + ident + "|" + code) }

// IssueCode makes a new code for ident, within the limits. Earlier codes for
// the same identifier and purpose stop working. purpose is PurposeSignIn
// or LinkPurpose(userID).
func (s *Store) IssueCode(ident, kind, purpose string, lim CodeLimits) (string, error) {
	now := s.now()
	var hour, day int
	s.db.QueryRow(`SELECT count(*) FILTER (WHERE created_at > ?), count(*) FROM sign_in_codes WHERE ident = ? AND created_at > ?`,
		now.Add(-time.Hour).Unix(), ident, now.Add(-24*time.Hour).Unix()).Scan(&hour, &day)
	if hour >= lim.PerHour || day >= lim.PerDay {
		return "", ErrTooManyCodes
	}
	code := sixDigits()
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE sign_in_codes SET used = 1 WHERE ident = ? AND purpose = ? AND used = 0`, ident, purpose); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`INSERT INTO sign_in_codes (ident, kind, purpose, code_hash, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
		ident, kind, purpose, codeHash(ident, purpose, code), now.Unix(), now.Add(SignInCodeTTL).Unix()); err != nil {
		return "", err
	}
	return code, tx.Commit()
}

// CodesSentSince counts codes of a kind sent since t, for a site-wide cap.
func (s *Store) CodesSentSince(kind string, t time.Time) int {
	var n int
	s.db.QueryRow(`SELECT count(*) FROM sign_in_codes WHERE kind = ? AND created_at > ?`, kind, t.Unix()).Scan(&n)
	return n
}

// Code purposes.
const PurposeSignIn = "signin"

// LinkPurpose is the purpose of a code that adds an identifier to userID.
func LinkPurpose(userID string) string { return "link:" + userID }

// useCode checks code for ident and uses it up. Every guess counts; after
// SignInCodeAttempts wrong ones the code stops working.
func (s *Store) useCode(tx *sql.Tx, ident, purpose, code string) error {
	var id int64
	var want string
	var attempts int
	err := tx.QueryRow(`SELECT id, code_hash, attempts FROM sign_in_codes WHERE ident = ? AND purpose = ? AND used = 0 AND expires_at > ?
		ORDER BY id DESC LIMIT 1`, ident, purpose, s.now().Unix()).Scan(&id, &want, &attempts)
	if err != nil {
		return ErrBadCode
	}
	code = strings.Join(strings.Fields(code), "")
	ok := subtle.ConstantTimeCompare([]byte(codeHash(ident, purpose, code)), []byte(want)) == 1
	used := ok || attempts+1 >= SignInCodeAttempts
	if _, err := tx.Exec(`UPDATE sign_in_codes SET attempts = attempts + 1, used = ? WHERE id = ?`, used, id); err != nil {
		return err
	}
	if !ok {
		return ErrBadCode
	}
	return nil
}

func identColumn(kind string) string {
	if kind == KindEmail {
		return "email"
	}
	return "phone"
}

// SignInWithCode checks a sign-in code and returns the identifier's
// account, creating it when there is none (created is then true). The code
// proves the identifier, so the account counts as confirmed.
func (s *Store) SignInWithCode(ident, kind, code string) (u User, created bool, err error) {
	col := identColumn(kind)
	tx, err := s.db.Begin()
	if err != nil {
		return User{}, false, err
	}
	defer tx.Rollback()
	if err := s.useCode(tx, ident, PurposeSignIn, code); err != nil {
		// The used-up attempt must be kept even though sign-in failed.
		if errors.Is(err, ErrBadCode) {
			tx.Commit()
		}
		return User{}, false, err
	}
	now := s.now().UTC().Format(time.RFC3339)
	var id string
	err = tx.QueryRow(`SELECT id FROM users WHERE `+col+` = ?`, ident).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		id, created = randomToken("usr_")[:24], true
		if _, err := tx.Exec(`INSERT INTO users (id, `+col+`, created_at, verified_at, email_confirmed) VALUES (?, ?, ?, ?, ?)`,
			id, ident, now, now, kind == KindEmail); err != nil {
			return User{}, false, err
		}
	case err != nil:
		return User{}, false, err
	default:
		q := `UPDATE users SET verified_at = coalesce(verified_at, ?) WHERE id = ?`
		if kind == KindEmail {
			q = `UPDATE users SET verified_at = coalesce(verified_at, ?), email_confirmed = 1 WHERE id = ?`
		}
		if _, err := tx.Exec(q, now, id); err != nil {
			return User{}, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return User{}, false, err
	}
	u, err = s.User(id)
	return u, created, err
}

// IdentTaken reports whether ident belongs to an account other than userID.
func (s *Store) IdentTaken(ident, kind, userID string) bool {
	var n int
	s.db.QueryRow(`SELECT count(*) FROM users WHERE `+identColumn(kind)+` = ? AND id != ?`, ident, userID).Scan(&n)
	return n > 0
}

// LinkWithCode adds ident (replacing the account's earlier email or number
// of that kind) after checking the code sent to it.
func (s *Store) LinkWithCode(userID, ident, kind, code string) (User, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	if err := s.useCode(tx, ident, LinkPurpose(userID), code); err != nil {
		if errors.Is(err, ErrBadCode) {
			tx.Commit()
		}
		return User{}, err
	}
	q := `UPDATE users SET phone = ?, verified_at = coalesce(verified_at, ?) WHERE id = ?`
	if kind == KindEmail {
		q = `UPDATE users SET email = ?, email_confirmed = 1, verified_at = coalesce(verified_at, ?) WHERE id = ?`
	}
	if _, err := tx.Exec(q, ident, s.now().UTC().Format(time.RFC3339), userID); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return User{}, ErrIdentTaken
		}
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return s.User(userID)
}

// UserByIdent looks an account up by email or phone.
func (s *Store) UserByIdent(ident, kind string) (User, error) {
	var id string
	if err := s.db.QueryRow(`SELECT id FROM users WHERE `+identColumn(kind)+` = ?`, ident).Scan(&id); err != nil {
		return User{}, ErrNotFound
	}
	return s.User(id)
}

// ValidPIN reports whether pin is PINLength digits.
func ValidPIN(pin string) bool {
	if len(pin) != PINLength {
		return false
	}
	for _, c := range pin {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// SetPIN sets or, with an empty pin, removes the account's PIN.
func (s *Store) SetPIN(userID, pin string) error {
	encoded := ""
	if pin != "" {
		if !ValidPIN(pin) {
			return fmt.Errorf("a PIN is %d digits", PINLength)
		}
		encoded = password.Hash(pin)
	}
	_, err := s.db.Exec(`UPDATE users SET pin_hash = ? WHERE id = ?`, encoded, userID)
	return err
}

// AuthenticatePIN checks the PIN of the account with ident.
func (s *Store) AuthenticatePIN(ident, kind, pin string) (User, error) {
	var id, encoded string
	err := s.db.QueryRow(`SELECT id, pin_hash FROM users WHERE `+identColumn(kind)+` = ?`, ident).Scan(&id, &encoded)
	if err != nil || encoded == "" {
		password.CheckMissing(pin)
		return User{}, ErrNoPIN
	}
	if !password.Check(encoded, pin) {
		return User{}, ErrNoPIN
	}
	return s.User(id)
}
