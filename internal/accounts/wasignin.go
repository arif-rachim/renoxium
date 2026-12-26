package accounts

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
)

// Sign-in by a WhatsApp message the person sends: the browser gets a short
// code to put in a prefilled message, and the webhook confirms it with the
// sender's number. Only hashes of the code and of the browser's secret are
// stored.

const (
	// WhatsAppSignInTTL is how long a request waits for its message.
	WhatsAppSignInTTL = 5 * time.Minute
	// WhatsAppSignInFinish is how long after it started a confirmed request
	// can still sign the browser in.
	WhatsAppSignInFinish = 10 * time.Minute
	// WhatsAppSignInStop is how long after the message a STOP reply still
	// signs that browser out.
	WhatsAppSignInStop = 10 * time.Minute
)

// States of a WhatsApp sign-in request, as WhatsAppSignInState reports them.
const (
	WASignInPending = "pending" // waiting for the message
	WASignInReady   = "ready"   // the message came; the browser may finish
	WASignInExpired = "expired" // too late, used, stopped or unknown
)

const waSignInSchema = `CREATE TABLE IF NOT EXISTS wa_signins (
	code_hash TEXT PRIMARY KEY,
	browser_hash TEXT NOT NULL UNIQUE,
	phone TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT 'pending',
	session_hash TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	confirmed_at INTEGER NOT NULL DEFAULT 0)`

func (s *Store) ensureWhatsAppSignIn() error {
	if _, err := s.db.Exec(waSignInSchema); err != nil {
		return err
	}
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS wa_signins_phone ON wa_signins (phone, confirmed_at)`); err != nil {
		return err
	}
	_, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS wa_signins_session ON wa_signins (session_hash)`)
	return err
}

// waCodeAlphabet leaves out 0, O, 1, I and L, which people mix up.
const waCodeAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

var waCodeRE = regexp.MustCompile(`(?i)\bRX-([A-Z0-9]{4})-([A-Z0-9]{4})\b`)

// FindWhatsAppSignInCode returns the sign-in code in a message's text, in
// its stored form, or "".
func FindWhatsAppSignInCode(text string) string {
	m := waCodeRE.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return "RX-" + strings.ToUpper(m[1]) + "-" + strings.ToUpper(m[2])
}

func newWhatsAppCode() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	out := []byte("RX-0000-0000")
	pos := []int{3, 4, 5, 6, 8, 9, 10, 11}
	for i, v := range b {
		// 256 % 31 leaves a slight bias; with 31^8 codes alive for five
		// minutes it does not matter.
		out[pos[i]] = waCodeAlphabet[int(v)%len(waCodeAlphabet)]
	}
	return string(out)
}

// StartWhatsAppSignIn makes a request. code goes in the message the person
// sends; browser stays in the browser that asked (a cookie).
func (s *Store) StartWhatsAppSignIn() (code, browser string, err error) {
	code, browser = newWhatsAppCode(), randomToken("wab_")
	_, err = s.db.Exec(`INSERT INTO wa_signins (code_hash, browser_hash, created_at) VALUES (?, ?, ?)`,
		hash(code), hash(browser), s.now().Unix())
	return code, browser, err
}

// ErrAlreadyConfirmed: the same number already confirmed this code (Meta
// delivers a message more than once).
var ErrAlreadyConfirmed = errors.New("whatsapp sign-in already confirmed by this number")

// ConfirmWhatsAppSignIn records that phone sent code. It returns
// ErrAlreadyConfirmed when phone already did, and ErrBadCode when the code
// is unknown, expired or confirmed by another number.
func (s *Store) ConfirmWhatsAppSignIn(code, phone string) error {
	now := s.now()
	res, err := s.db.Exec(`UPDATE wa_signins SET state = 'confirmed', phone = ?, confirmed_at = ?
		WHERE code_hash = ? AND state = 'pending' AND created_at > ?`,
		phone, now.Unix(), hash(code), now.Add(-WhatsAppSignInTTL).Unix())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var x int
		if s.db.QueryRow(`SELECT 1 FROM wa_signins WHERE code_hash = ? AND phone = ? AND state != 'pending'`, hash(code), phone).Scan(&x) == nil {
			return ErrAlreadyConfirmed
		}
		return ErrBadCode
	}
	return nil
}

// WhatsAppSignInState says where the browser's request is.
func (s *Store) WhatsAppSignInState(browser string) string {
	var state string
	var created int64
	err := s.db.QueryRow(`SELECT state, created_at FROM wa_signins WHERE browser_hash = ?`, hash(browser)).Scan(&state, &created)
	if err != nil {
		return WASignInExpired
	}
	age := s.now().Sub(time.Unix(created, 0))
	switch {
	case state == "pending" && age < WhatsAppSignInTTL:
		return WASignInPending
	case state == "confirmed" && age < WhatsAppSignInFinish:
		return WASignInReady
	}
	return WASignInExpired
}

// FinishWhatsAppSignIn uses up the browser's confirmed request and returns
// the number that confirmed it. ErrBadCode: nothing to finish.
func (s *Store) FinishWhatsAppSignIn(browser string) (phone string, err error) {
	err = s.db.QueryRow(`UPDATE wa_signins SET state = 'used' WHERE browser_hash = ? AND state = 'confirmed' AND created_at > ?
		RETURNING phone`, hash(browser), s.now().Add(-WhatsAppSignInFinish).Unix()).Scan(&phone)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrBadCode
	}
	return phone, err
}

// AttachWhatsAppSignInSession remembers the session a request made, so a
// STOP can end it.
func (s *Store) AttachWhatsAppSignInSession(browser, session string) error {
	_, err := s.db.Exec(`UPDATE wa_signins SET session_hash = ? WHERE browser_hash = ?`, hash(session), hash(browser))
	return err
}

// StopWhatsAppSignIn cancels phone's requests confirmed in the last
// WhatsAppSignInStop and ends the sessions they made. It returns how many
// requests it stopped.
func (s *Store) StopWhatsAppSignIn(phone string) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT code_hash, session_hash FROM wa_signins WHERE phone = ? AND state IN ('confirmed', 'used') AND confirmed_at > ?`,
		phone, s.now().Add(-WhatsAppSignInStop).Unix())
	if err != nil {
		return 0, err
	}
	type row struct{ code, session string }
	var found []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.code, &r.session); err != nil {
			rows.Close()
			return 0, err
		}
		found = append(found, r)
	}
	rows.Close()
	for _, r := range found {
		if r.session != "" {
			if _, err := tx.Exec(`DELETE FROM sessions WHERE hash = ?`, r.session); err != nil {
				return 0, err
			}
		}
		if _, err := tx.Exec(`UPDATE wa_signins SET state = 'stopped', session_hash = '' WHERE code_hash = ?`, r.code); err != nil {
			return 0, err
		}
	}
	// The browser may have connected an AI assistant while it was signed
	// in, which would keep working without the session: disconnect every
	// assistant of the account. The person connects their own again.
	if len(found) > 0 {
		var userID string
		if err := tx.QueryRow(`SELECT id FROM users WHERE `+identColumn(KindWhatsApp)+` = ?`, phone).Scan(&userID); err == nil {
			for _, q := range []string{`DELETE FROM tokens WHERE user_id = ?`, `DELETE FROM codes WHERE user_id = ?`, `DELETE FROM grants WHERE user_id = ?`} {
				if _, err := tx.Exec(q, userID); err != nil {
					return 0, err
				}
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	return len(found), tx.Commit()
}

// WhatsAppSignInHold says how long the session made by a WhatsApp sign-in
// still lies in the time a STOP reply can end it (WhatsAppSignInStop), or 0
// for any other session. Changes a STOP could not undo, such as adding a
// way to sign in or giving an app away, wait until it has passed.
func (s *Store) WhatsAppSignInHold(session string) time.Duration {
	if session == "" {
		return 0
	}
	var confirmed int64
	if s.db.QueryRow(`SELECT confirmed_at FROM wa_signins WHERE session_hash = ? AND state = 'used'`, hash(session)).Scan(&confirmed) != nil {
		return 0
	}
	return max(0, time.Unix(confirmed, 0).Add(WhatsAppSignInStop).Sub(s.now()))
}
