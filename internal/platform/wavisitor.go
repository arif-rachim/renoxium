package platform

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// "Continue with WhatsApp" for an app's visitors, the same way people sign
// in to Renoxium itself (web/wasignin.go): the sign-in page shows a short
// code, the visitor sends it from WhatsApp to Renoxium's number in a
// prefilled message, Renoxium's webhook confirms it with the sender's
// number (TakeVisitorWhatsAppSignIn), and the waiting page finishes the
// sign-in. A message the visitor sends costs nothing, unlike a code we
// send, and the answer to it is a free service message.

const (
	// visitorWATTL is how long a request waits for its message.
	visitorWATTL = 5 * time.Minute
	// visitorWAFinish is how long after it started a confirmed request can
	// still sign the browser in.
	visitorWAFinish = 10 * time.Minute
	// visitorWAStop is how long after the message a STOP reply still signs
	// the visitor out.
	visitorWAStop   = 10 * time.Minute
	visitorWACookie = "rx_wa_signin"
)

const visitorWASchema = `CREATE TABLE IF NOT EXISTS visitor_wa_signins (
	code_hash TEXT PRIMARY KEY,
	browser_hash TEXT NOT NULL UNIQUE,
	app TEXT NOT NULL,
	stage TEXT NOT NULL,
	brand TEXT NOT NULL DEFAULT '',
	host TEXT NOT NULL DEFAULT '',
	phone TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT 'pending',
	user_id INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	confirmed_at INTEGER NOT NULL DEFAULT 0)`

func (p *Platform) ensureVisitorWASignIn() error {
	if _, err := p.db.Exec(visitorWASchema); err != nil {
		return err
	}
	_, err := p.db.Exec(`CREATE INDEX IF NOT EXISTS visitor_wa_signins_phone ON visitor_wa_signins (phone, confirmed_at)`)
	return err
}

// SetVisitorWhatsAppNumber turns on "Continue with WhatsApp" on every app's
// sign-in page: number (digits with the country code) is Renoxium's number
// whose webhook calls TakeVisitorWhatsAppSignIn. Empty turns it off.
func (p *Platform) SetVisitorWhatsAppNumber(number string) { p.waVisitorNumber.Store(number) }

func (p *Platform) visitorWANumber() string {
	n, _ := p.waVisitorNumber.Load().(string)
	return n
}

// visitorWAOn says whether the sign-in page offers "Continue with WhatsApp".
// Template demos offer it too: the visitor's own message signs them in to
// the demo's sandbox, and nothing is sent that a demo's inbox should catch.
func (p *Platform) visitorWAOn(st *stage) bool {
	return p.visitorWANumber() != ""
}

// visitorWAAlphabet leaves out 0, O, 1, I and L, which people mix up.
const visitorWAAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// Codes start with "SI-" so they never look like Renoxium's own "RX-" ones.
var visitorWACodeRE = regexp.MustCompile(`(?i)\bSI-([A-Z0-9]{4})-([A-Z0-9]{4})\b`)

func findVisitorWACode(text string) string {
	m := visitorWACodeRE.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return "SI-" + strings.ToUpper(m[1]) + "-" + strings.ToUpper(m[2])
}

func newVisitorWACode() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	out := []byte("SI-0000-0000")
	for i, pos := range []int{3, 4, 5, 6, 8, 9, 10, 11} {
		out[pos] = visitorWAAlphabet[int(b[i])%len(visitorWAAlphabet)]
	}
	return string(out)
}

// visitorWAMessage is the prefilled message: the business's name, so the
// visitor sees what they sign in to, and a warning against sending it for
// someone else.
func visitorWAMessage(brand, code, lang string) string {
	if lang == "ar" {
		return "سجّل دخولي إلى " + brand + ": " + code + "\n\n(أرسل هذا لتسجيل دخولك أنت فقط. لا ترسله لأي شخص آخر.)"
	}
	return "Sign me in to " + brand + ": " + code + "\n\n(Send this only to sign in yourself. Never send it for someone else.)"
}

// startVisitorWA handles POST /_rx/auth/whatsapp: it makes a request and
// shows the page that opens WhatsApp and waits.
func (p *Platform) startVisitorWA(w http.ResponseWriter, r *http.Request, st *stage) {
	next := localPath(r.PostFormValue("next"))
	if !p.allow("wa-visitor:"+st.app+":"+p.clientIP(r), 15, 15*time.Minute) {
		p.authPage(w, r, st, http.StatusTooManyRequests, "login", authData{Next: next, Error: "Too many attempts. Try again in 15 minutes."})
		return
	}
	lang := authLang(r, next)
	brand, _ := p.brandOf(r.Context(), st, lang)
	if brand == "" {
		brand = nameInWords(st.app)
	}
	home := p.URL(st.app, st.name)
	host := strings.TrimPrefix(strings.TrimPrefix(home, "https://"), "http://")
	code, browser := newVisitorWACode(), secretToken()
	if _, err := p.db.ExecContext(r.Context(), `INSERT INTO visitor_wa_signins (code_hash, browser_hash, app, stage, brand, host, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		sha(code), sha(browser), st.app, st.name, brand, host, time.Now().Unix()); err != nil {
		http.Error(w, "could not start the sign-in", http.StatusInternalServerError)
		return
	}
	p.cookie(w, p.cookieName(visitorWACookie), browser, visitorWAFinish)
	link := "https://wa.me/" + p.visitorWANumber() + "?text=" + url.QueryEscape(visitorWAMessage(brand, code, lang))
	link = strings.ReplaceAll(link, "+", "%20") // wa.me shows a "+" for QueryEscape's spaces
	// The sign-in host allows no scripts (serveID); this page needs its one
	// script, which asks every two seconds whether the message came.
	nonce := secretToken()
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-"+nonce+"'; connect-src 'self'; img-src "+p.URL(st.app, st.name)+"; "+
		"frame-ancestors 'none'; base-uri 'none'; form-action 'self' "+p.URL(st.app, st.name))
	p.authPage(w, r, st, http.StatusOK, "wa_wait", authData{Next: next, Code: code, WALink: template.URL(link), Number: "+" + p.visitorWANumber(), Nonce: nonce})
}

// visitorWAState says where the browser's request is: pending, ready or expired.
func (p *Platform) visitorWAState(r *http.Request, st *stage) string {
	c, err := r.Cookie(p.cookieName(visitorWACookie))
	if err != nil || c.Value == "" {
		return "expired"
	}
	var state string
	var created int64
	if p.db.QueryRowContext(r.Context(), `SELECT state, created_at FROM visitor_wa_signins WHERE browser_hash = ? AND app = ? AND stage = ?`,
		sha(c.Value), st.app, st.name).Scan(&state, &created) != nil {
		return "expired"
	}
	age := time.Since(time.Unix(created, 0))
	switch {
	case state == "pending" && age < visitorWATTL:
		return "pending"
	case state == "confirmed" && age < visitorWAFinish:
		return "ready"
	}
	return "expired"
}

func (p *Platform) visitorWAStatus(w http.ResponseWriter, r *http.Request, st *stage) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"state":%q}`, p.visitorWAState(r, st))
}

// finishVisitorWA handles POST /_rx/auth/whatsapp/finish: the message came,
// so the visitor with that number is signed in, and their account is made
// on first use.
func (p *Platform) finishVisitorWA(w http.ResponseWriter, r *http.Request, st *stage) {
	next := localPath(r.PostFormValue("next"))
	fail := func() {
		p.authPage(w, r, st, http.StatusBadRequest, "login", authData{Next: next,
			Error: "That sign-in took too long or was stopped. Tap Continue with WhatsApp again."})
	}
	c, err := r.Cookie(p.cookieName(visitorWACookie))
	if err != nil || c.Value == "" {
		fail()
		return
	}
	ctx := r.Context()
	var phone string
	err = p.db.QueryRowContext(ctx, `UPDATE visitor_wa_signins SET state = 'used'
		WHERE browser_hash = ? AND app = ? AND stage = ? AND state = 'confirmed' AND created_at > ? RETURNING phone`,
		sha(c.Value), st.app, st.name, time.Now().Add(-visitorWAFinish).Unix()).Scan(&phone)
	if err != nil {
		fail()
		return
	}
	p.cookie(w, p.cookieName(visitorWACookie), "", -time.Second)
	id, err := p.visitorByPhone(ctx, st, phone, "")
	if err != nil {
		http.Error(w, "could not create the account", http.StatusInternalServerError)
		return
	}
	p.db.ExecContext(ctx, `UPDATE visitor_wa_signins SET user_id = ? WHERE browser_hash = ?`, id, sha(c.Value))
	p.finishAuth(w, r, st, id, next)
}

// visitorByPhone returns the visitor with phone, creating the account (with
// name) on first use. A WhatsApp message or code proves the number.
func (p *Platform) visitorByPhone(ctx context.Context, st *stage, phone, name string) (int64, error) {
	var id int64
	err := st.admin.QueryRowContext(ctx, `SELECT id FROM rx_users WHERE phone = ?`, phone).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	res, err := st.admin.ExecContext(ctx, `INSERT INTO rx_users (phone, name, verified_at) VALUES (?, ?, datetime('now'))`, phone, trimName(name))
	if err != nil {
		return 0, err
	}
	id, _ = res.LastInsertId()
	p.event(st, "auth", "info", "", fmt.Sprintf("visitor #%d signed up with WhatsApp", id))
	return id, nil
}

// TakeVisitorWhatsAppSignIn handles a message to Renoxium's number that
// holds an app's sign-in code ("SI-...") or answers STOP to one. handled
// is false for any other message; reply is what to answer the sender.
func (p *Platform) TakeVisitorWhatsAppSignIn(ctx context.Context, from, text string) (handled bool, reply string) {
	if strings.EqualFold(strings.TrimSpace(text), "STOP") {
		return p.stopVisitorWA(ctx, from)
	}
	code := findVisitorWACode(text)
	if code == "" {
		return false, ""
	}
	now := time.Now()
	var brand, host string
	err := p.db.QueryRowContext(ctx, `UPDATE visitor_wa_signins SET state = 'confirmed', phone = ?, confirmed_at = ?
		WHERE code_hash = ? AND state = 'pending' AND created_at > ? RETURNING brand, host`,
		from, now.Unix(), sha(code), now.Add(-visitorWATTL).Unix()).Scan(&brand, &host)
	if err != nil {
		var x int
		if p.db.QueryRowContext(ctx, `SELECT 1 FROM visitor_wa_signins WHERE code_hash = ? AND phone = ?`, sha(code), from).Scan(&x) == nil {
			return true, "" // Meta delivered the same message again
		}
		return true, "That sign-in request has expired. Go back to the sign-in page and tap Continue with WhatsApp again."
	}
	return true, "You're signed in to " + brand + " (" + host + "). Go back to your browser.\n\nNot you? Reply STOP within 10 minutes and that sign-in is cancelled."
}

// stopVisitorWA cancels the sender's recent sign-ins: one not finished yet
// cannot finish, and a finished one has the account's sessions ended.
func (p *Platform) stopVisitorWA(ctx context.Context, from string) (bool, string) {
	rows, err := p.db.QueryContext(ctx, `UPDATE visitor_wa_signins SET state = 'stopped'
		WHERE phone = ? AND confirmed_at > ? AND state IN ('confirmed', 'used') RETURNING app, stage, user_id`,
		from, time.Now().Add(-visitorWAStop).Unix())
	if err != nil {
		return false, ""
	}
	type hit struct {
		app, stage string
		user       int64
	}
	var hits []hit
	for rows.Next() {
		var h hit
		if rows.Scan(&h.app, &h.stage, &h.user) == nil {
			hits = append(hits, h)
		}
	}
	rows.Close()
	if len(hits) == 0 {
		return false, "" // an ordinary STOP: the agent's opt-out handles it
	}
	for _, h := range hits {
		if h.user == 0 {
			continue
		}
		if st, err := p.loadStage(h.app, h.stage); err == nil {
			st.admin.ExecContext(ctx, `DELETE FROM rx_sessions WHERE user_id = ?`, h.user)
			p.event(st, "auth", "warn", "", fmt.Sprintf("visitor #%d stopped a WhatsApp sign-in: signed out", h.user))
		}
	}
	return true, "Done. That sign-in was cancelled and the browser is signed out. If you did not send the sign-in message yourself, someone may have asked you to: never send it for anyone else."
}

// cleanVisitorWA deletes requests nobody can use any more.
func (p *Platform) cleanVisitorWA() {
	p.db.Exec(`DELETE FROM visitor_wa_signins WHERE created_at < ?`, time.Now().Add(-24*time.Hour).Unix())
}
