package web

import (
	"fmt"
	"math"
	"net/http"
	"strings"
)

// For WhatsAppSignInStop after a sign-in by WhatsApp message, the number
// can reply STOP and sign that browser out. Someone who talked the person
// into sending the message must not use those minutes to keep access a
// STOP cannot take back: another way to sign in, an editor of theirs, an
// app given away, the payouts or the customer data. Those pages wait.

// waHeldAccount are the account pages that wait, by method and path.
var waHeldAccount = map[string]bool{
	"POST /account/link": true, "POST /account/link/check": true, "POST /account/password": true, "POST /account/delete": true,
	"GET /account/export": true, "POST /account/whatsapp/connect": true, "POST /account/whatsapp/disconnect": true,
}

// waHeldApp are the first parts of an app's owner pages (/apps/<app>/<part>)
// whose forms wait. Choosing the app's plan does not: a new owner needs it
// to publish.
var waHeldApp = map[string]bool{"members": true, "staff": true, "transfer": true, "domain": true, "delete": true, "api": true,
	"connections": true, "rename": true, "payments": true, "subscriptions": true, "visitors": true}

// waHeldPath reports whether the request is one that waits.
func waHeldPath(r *http.Request) bool {
	if waHeldAccount[r.Method+" "+r.URL.Path] {
		return true
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/apps/")
	if !ok {
		return false
	}
	parts := strings.Split(rest, "/")
	if len(parts) < 2 {
		return false
	}
	switch {
	case r.Method == http.MethodGet:
		// Exporting reads all the data, and connecting Stripe starts on a link.
		return parts[1] == "export" || (parts[1] == "payments" && len(parts) == 3 && parts[2] == "connect")
	case r.Method == http.MethodPost:
		return waHeldApp[parts[1]] && !(parts[1] == "visitors" && len(parts) < 4)
	}
	return false
}

// waHold answers the request when its session is still in the STOP window
// of a WhatsApp sign-in and the page is one that waits. It returns true
// when it answered.
func (s *Site) waHold(w http.ResponseWriter, r *http.Request) bool {
	if !waHeldPath(r) {
		return false
	}
	c, err := r.Cookie(s.cookieName(sessionCookie))
	if err != nil {
		return false
	}
	left := s.accounts.WhatsAppSignInHold(c.Value)
	if left <= 0 {
		return false
	}
	minutes := int(math.Ceil(left.Minutes()))
	unit := "minutes"
	if minutes == 1 {
		unit = "minute"
	}
	render(w, http.StatusForbidden, "error", map[string]any{"Signed": true, "Message": fmt.Sprintf(
		"For your safety, this waits until 10 minutes after you signed in with WhatsApp. Try again in %d %s.", minutes, unit)})
	return true
}
