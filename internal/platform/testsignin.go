package platform

import (
	"context"
	"net/http"
	"strconv"
	"strings"
)

// On a preview no sign-in code is sent, so trying an app as several
// visitors meant asking the assistant for a code each time. The preview's
// sign-in page therefore lists the test visitors (create_test_visitor's
// accounts, in rx_test_visitors) with one button each, and can make a new
// one. The button still ends in finishAuth, so the state cookie and the
// one-time hand-over code stay the only way to a session.
//
// Only test visitors are listed or accepted: a preview can hold a copy of
// live data, so other rows of rx_users may be real customers. The action
// exists only on a private preview, which guardPreview already limits to
// the owner's browser; a public demo skips that guard, so it has neither.

// testVisitorItem is one button of the sign-in page's test accounts.
type testVisitorItem struct {
	ID          int64
	Name, Login string
}

// testSignInOn reports whether a stage's sign-in page offers test accounts.
func (p *Platform) testSignInOn(st *stage) bool {
	return st.name == Preview && !p.IsDemo(st.app)
}

// testVisitors lists the preview's test visitors, newest first.
func (p *Platform) testVisitors(ctx context.Context, st *stage) []testVisitorItem {
	rows, err := st.admin.QueryContext(ctx, `SELECT u.id, coalesce(u.name, ''), coalesce(u.email, ''), coalesce(u.phone, '')
		FROM rx_test_visitors t JOIN rx_users u ON u.id = t.user_id ORDER BY u.id DESC LIMIT ?`, MaxTestVisitors)
	if err != nil {
		return nil // no test visitor made yet: the table does not exist
	}
	defer rows.Close()
	var out []testVisitorItem
	for rows.Next() {
		var v testVisitorItem
		var email, phone string
		if rows.Scan(&v.ID, &v.Name, &email, &phone) != nil {
			continue
		}
		v.Login = email
		if v.Login == "" {
			v.Login = phone
		}
		out = append(out, v)
	}
	return out
}

// isTestVisitor reports whether id is one of the preview's test visitors.
func (p *Platform) isTestVisitor(ctx context.Context, st *stage, id int64) bool {
	var found int64
	err := st.admin.QueryRowContext(ctx, `SELECT u.id FROM rx_test_visitors t JOIN rx_users u ON u.id = t.user_id WHERE t.user_id = ?`, id).Scan(&found)
	return err == nil && found == id
}

// testVisitorSignIn handles POST /_rx/auth/test-visitor on the preview's
// sign-in host (serveAuth has checked the form's token): sign in as a test
// visitor (id), or make one (new, with an optional name) and sign in as it.
func (p *Platform) testVisitorSignIn(w http.ResponseWriter, r *http.Request, st *stage) {
	if !p.testSignInOn(st) {
		p.authPage(w, r, st, http.StatusForbidden, "message", authData{Title: "Not available", Message: "Test accounts exist only on the owner's private preview."})
		return
	}
	next := localPath(r.PostFormValue("next"))
	var id int64
	if r.PostFormValue("new") != "" {
		v, err := p.CreateTestVisitor(r.Context(), st.app, TestVisitorInput{Name: r.PostFormValue("name")})
		if err != nil {
			p.authPage(w, r, st, http.StatusBadRequest, "login", authData{Next: next, Error: err.Error()})
			return
		}
		id = v.ID
	} else {
		n, err := strconv.ParseInt(strings.TrimSpace(r.PostFormValue("id")), 10, 64)
		if err != nil || n <= 0 || !p.isTestVisitor(r.Context(), st, n) {
			p.authPage(w, r, st, http.StatusForbidden, "login", authData{Next: next, Error: "That test account is gone. Pick another one or make a new one."})
			return
		}
		id = n
	}
	p.finishAuth(w, r, st, id, next)
}
