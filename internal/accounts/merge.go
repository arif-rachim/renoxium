package accounts

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Merging: an account adds an email or number that already belongs to
// another account. When the two do not clash (only one of them has the
// other kind of identifier) and one is empty, the empty one is folded into
// the other: the kept account gets the added identifier, the other kind of
// identifier from whichever had it, and a name if it had none. The empty
// account is deleted. Which account is empty is the caller's judgement
// (apps live outside this package).

// MergePurpose is the purpose of a code that merges into or from userID's
// account.
func MergePurpose(userID string) string { return "merge:" + userID }

// ErrMergeClash is returned when both accounts have the other kind of
// identifier, so one of them would be lost.
var ErrMergeClash = errors.New("both accounts have their own email or WhatsApp number")

// MergeWithCode checks code (sent to ident, of kind, for userID) and merges
// userID's account and otherID's, which owns ident. keepCurrent keeps
// userID's account and deletes otherID's; otherwise the reverse. It returns
// the kept account.
func (s *Store) MergeWithCode(userID, otherID, ident, kind, code string, keepCurrent bool) (User, error) {
	if userID == otherID {
		return User{}, errors.New("an account cannot merge with itself")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	if err := s.useCode(tx, ident, MergePurpose(userID), code); err != nil {
		if errors.Is(err, ErrBadCode) {
			tx.Commit() // the guess counts
		}
		return User{}, err
	}
	type acct struct {
		email, phone, first, last string
		confirmed                 bool
	}
	read := func(id string) (acct, error) {
		var a acct
		var email, phone sql.NullString
		err := tx.QueryRow(`SELECT email, phone, email_confirmed, first_name, last_name FROM users WHERE id = ?`, id).
			Scan(&email, &phone, &a.confirmed, &a.first, &a.last)
		a.email, a.phone = email.String, phone.String
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return a, err
	}
	cur, err := read(userID)
	if err != nil {
		return User{}, err
	}
	other, err := read(otherID)
	if err != nil {
		return User{}, err
	}
	if (kind == KindEmail && other.email != ident) || (kind == KindWhatsApp && other.phone != ident) {
		return User{}, ErrNotFound // the identifier moved since the code was sent
	}
	keepID, dropID, keep, drop := userID, otherID, cur, other
	if !keepCurrent {
		keepID, dropID, keep, drop = otherID, userID, other, cur
	}
	// The result: ident for its kind; the other kind from whichever has it.
	email, phone, confirmed := keep.email, keep.phone, keep.confirmed
	if kind == KindEmail {
		email, confirmed = ident, true // the code just proved it
		if cur.phone != "" && other.phone != "" {
			return User{}, ErrMergeClash
		}
		if phone == "" {
			phone = drop.phone
		}
	} else {
		phone = ident
		if cur.email != "" && other.email != "" {
			return User{}, ErrMergeClash
		}
		if email == "" {
			email, confirmed = drop.email, drop.confirmed
		}
	}
	first, last := keep.first, keep.last
	if first == "" {
		first, last = drop.first, drop.last
	}
	null := func(v string) any {
		if v == "" {
			return nil
		}
		return v
	}
	// Free the identifiers first: they are unique.
	if _, err := tx.Exec(`UPDATE users SET email = NULL, phone = NULL WHERE id = ?`, dropID); err != nil {
		return User{}, err
	}
	if _, err := tx.Exec(`UPDATE users SET email = ?, phone = ?, email_confirmed = ?, first_name = ?, last_name = ?,
		verified_at = coalesce(verified_at, ?) WHERE id = ?`,
		null(email), null(phone), confirmed && email != "", first, last, s.now().UTC().Format(time.RFC3339), keepID); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return User{}, ErrIdentTaken
		}
		return User{}, err
	}
	if err := s.deleteUser(tx, dropID); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return s.User(keepID)
}
