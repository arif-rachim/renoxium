package accounts

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// NameMaxRunes is the longest first or last name kept.
const NameMaxRunes = 50

// ErrBadName is returned for an empty first name or a name with
// characters no name has.
var ErrBadName = errors.New("enter your first name (and last name, if you have one), up to 50 letters each")

// ensureNames adds the name columns to a users table made before them.
func (s *Store) ensureNames() error {
	for _, col := range []string{"first_name", "last_name"} {
		var n int
		if err := s.db.QueryRow(`SELECT count(*) FROM pragma_table_info('users') WHERE name = ?`, col).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := s.db.Exec(`ALTER TABLE users ADD COLUMN ` + col + ` TEXT NOT NULL DEFAULT ''`); err != nil {
				return err
			}
		}
	}
	return nil
}

// CleanName trims a typed name and checks it: letters, marks, spaces and
// the punctuation names use (' - .), at most NameMaxRunes.
func CleanName(raw string) (string, bool) {
	name := strings.Join(strings.Fields(raw), " ")
	if utf8.RuneCountInString(name) > NameMaxRunes {
		return "", false
	}
	for _, r := range name {
		if !(unicode.IsLetter(r) || unicode.IsMark(r) || r == ' ' || r == '\'' || r == '-' || r == '.' || r == '’') {
			return "", false
		}
	}
	return name, true
}

// SetName stores the account's first and last name. The first name is
// required; the last name may be empty.
func (s *Store) SetName(userID, first, last string) (User, error) {
	first, ok1 := CleanName(first)
	last, ok2 := CleanName(last)
	if !ok1 || !ok2 || first == "" {
		return User{}, ErrBadName
	}
	if _, err := s.db.Exec(`UPDATE users SET first_name = ?, last_name = ? WHERE id = ?`, first, last, userID); err != nil {
		return User{}, err
	}
	return s.User(userID)
}
