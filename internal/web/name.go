package web

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/arif-rachim/renoxium/internal/accounts"
)

// After the first sign-in an account is asked for the person's first and
// last name; until it has one, signing in and the dashboard lead here.

func (s *Site) registerName() {
	s.mux.HandleFunc("GET /account/name", s.nameForm)
	s.mux.HandleFunc("POST /account/name", s.saveName)
}

// needsName reports whether u is still to be asked for a name. A
// self-hosted server's admin is not asked.
func (s *Site) needsName(u accounts.User) bool {
	return u.FirstName == "" && s.SingleApp == ""
}

// nameURL is the name page, returning to next afterwards.
func nameURL(next string) string {
	return "/account/name?next=" + url.QueryEscape(next)
}

func (s *Site) nameForm(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	u, ok := s.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(nameURL(next)), http.StatusSeeOther)
		return
	}
	s.renderName(w, r, http.StatusOK, u, next, u.FirstName, u.LastName, "")
}

func (s *Site) renderName(w http.ResponseWriter, r *http.Request, status int, u accounts.User, next, first, last, msg string) {
	render(w, status, "name", map[string]any{"CSRF": s.csrfToken(w, r), "Next": next, "First": first, "Last": last,
		"Error": msg, "New": u.FirstName == "", "Label": u.Label()})
}

func (s *Site) saveName(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(r)
	if !ok || !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	next := safeNext(r.PostFormValue("next"))
	first, last := r.PostFormValue("first_name"), r.PostFormValue("last_name")
	if _, err := s.accounts.SetName(u.ID, first, last); err != nil {
		if errors.Is(err, accounts.ErrBadName) {
			s.renderName(w, r, http.StatusBadRequest, u, next, first, last,
				"Enter your first name, and your last name if you have one: letters only, up to 50 each.")
			return
		}
		serverError(w, err)
		return
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}
