package platform

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/arif-rachim/renoxium/internal/email"
)

// Sign-in with a 6-digit code sent by email, like Renoxium's own sign-in:
// no password, and the first code makes the account. Codes live in
// rx_phone_codes too, keyed by the address: an address holds "@", a phone
// number never does, so the two cannot meet.

func trimName(name string) string {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > 80 {
		name = string([]rune(name)[:80])
	}
	return name
}

// sendEmailCode handles POST /_rx/auth/email.
func (p *Platform) sendEmailCode(w http.ResponseWriter, r *http.Request, st *stage) {
	next := localPath(r.PostFormValue("next"))
	addr, ok := normalizeEmail(r.PostFormValue("email"))
	data := authData{Next: next, Email: r.PostFormValue("email"), Tab: "email"}
	if !ok {
		data.Error = "Enter a valid email address."
		p.authPage(w, r, st, http.StatusBadRequest, "login", data)
		return
	}
	limit := !p.allow("email-code-ip:"+st.app+":"+p.clientIP(r), 10, time.Hour) || !p.allowDurable("email-code:"+st.app+":"+addr, 3, 15*time.Minute)
	if st.name == Preview && !p.IsDemo(st.app) {
		limit = !p.allow("email-code-preview:"+st.app+":"+p.clientIP(r), previewCodesPerHour, time.Hour)
	}
	if limit {
		data.Error = "Too many codes requested. Try again in 15 minutes."
		p.authPage(w, r, st, http.StatusTooManyRequests, "login", data)
		return
	}
	code := sixDigits()
	if _, err := st.admin.ExecContext(r.Context(), `INSERT INTO rx_phone_codes (phone, code_hash, expires_at, attempts) VALUES (?, ?, ?, 0)
		ON CONFLICT (phone) DO UPDATE SET code_hash = excluded.code_hash, expires_at = excluded.expires_at, attempts = 0`,
		addr, sha(addr+":"+code), time.Now().Add(phoneCodeTTL).Unix()); err != nil {
		http.Error(w, "could not create a code", http.StatusInternalServerError)
		return
	}
	lang := authLang(r, next)
	brand, _ := p.brandOf(r.Context(), st, lang)
	if brand == "" {
		brand = nameInWords(st.app)
	}
	if err := p.sendEmail(r.Context(), st, emailCodeMessage(addr, brand, code, lang)); err != nil {
		data.Error = "We could not send the email just now. Check the address and try again."
		p.authPage(w, r, st, http.StatusServiceUnavailable, "login", data)
		return
	}
	data.Email = addr
	p.authPage(w, r, st, http.StatusOK, "email_code", data)
}

func emailCodeMessage(to, brand, code, lang string) email.Message {
	if lang == "ar" {
		return email.Message{To: to, Tag: "sign_in_code", Subject: "رمز الدخول إلى " + brand + ": " + code,
			Text: "رمز الدخول إلى " + brand + " هو " + code + ".\n\nصالح لمدة 10 دقائق. إذا لم تطلبه، تجاهل هذه الرسالة.\n",
			HTML: `<div dir="rtl"><p>رمز الدخول إلى ` + html.EscapeString(brand) + ` هو <strong style="font-size:22px;letter-spacing:3px">` + code + `</strong>.</p><p>صالح لمدة 10 دقائق. إذا لم تطلبه، تجاهل هذه الرسالة.</p></div>`}
	}
	return email.Message{To: to, Tag: "sign_in_code", Subject: "Your " + brand + " code: " + code,
		Text: "Your code to sign in to " + brand + " is " + code + ".\n\nIt works for 10 minutes. If you did not ask for it, ignore this email.\n",
		HTML: `<p>Your code to sign in to ` + html.EscapeString(brand) + ` is <strong style="font-size:22px;letter-spacing:3px">` + code + `</strong>.</p><p>It works for 10 minutes. If you did not ask for it, ignore this email.</p>`}
}

// verifyEmailCode handles POST /_rx/auth/email/verify.
func (p *Platform) verifyEmailCode(w http.ResponseWriter, r *http.Request, st *stage) {
	next := localPath(r.PostFormValue("next"))
	addr, _ := normalizeEmail(r.PostFormValue("email"))
	code := strings.TrimSpace(r.PostFormValue("code"))
	data := authData{Next: next, Email: addr, Tab: "email"}
	if addr == "" {
		data.Error = "Enter a valid email address."
		p.authPage(w, r, st, http.StatusBadRequest, "login", data)
		return
	}
	switch p.checkCode(r.Context(), st, addr, code, r) {
	case codeLimited:
		data.Error = "Too many attempts. Try again in an hour."
		p.authPage(w, r, st, http.StatusTooManyRequests, "login", data)
		return
	case codeExpired:
		data.Error = "This code has expired. Ask for a new one."
		p.authPage(w, r, st, http.StatusBadRequest, "login", data)
		return
	case codeWrong:
		data.Error = "That code is not right. Check the email and try again."
		p.authPage(w, r, st, http.StatusUnauthorized, "email_code", data)
		return
	}
	ctx := r.Context()
	var id int64
	err := st.admin.QueryRowContext(ctx, `SELECT id FROM rx_users WHERE email = ?`, addr).Scan(&id)
	switch {
	case err == nil:
		st.admin.ExecContext(ctx, `UPDATE rx_users SET verified_at = coalesce(verified_at, datetime('now')) WHERE id = ?`, id)
	case errors.Is(err, sql.ErrNoRows):
		res, err := st.admin.ExecContext(ctx, `INSERT INTO rx_users (email, name, verified_at) VALUES (?, ?, datetime('now'))`, addr, trimName(r.PostFormValue("name")))
		if err != nil {
			http.Error(w, "could not create the account", http.StatusInternalServerError)
			return
		}
		id, _ = res.LastInsertId()
		p.event(st, "auth", "info", "", fmt.Sprintf("visitor #%d signed up with an email code", id))
	default:
		http.Error(w, "could not sign you in", http.StatusInternalServerError)
		return
	}
	p.finishAuth(w, r, st, id, next)
}

type codeResult int

const (
	codeOK codeResult = iota
	codeLimited
	codeExpired
	codeWrong
)

// checkCode checks a code sent to key (a phone number or an email address)
// and uses it up when it is right. Guesses are limited per key across every
// code sent to it, and per visitor address, so asking for new codes does
// not buy more guesses.
func (p *Platform) checkCode(ctx context.Context, st *stage, key, code string, r *http.Request) codeResult {
	if !p.allowDurable("phone-verify:"+st.app+":"+key, phoneGuessesPerHour, time.Hour) || !p.allow("phone-verify-ip:"+st.app+":"+p.clientIP(r), 30, time.Hour) {
		return codeLimited
	}
	// Count the attempt before comparing, in one statement, so parallel
	// requests cannot test more codes than the limit allows.
	res, err := st.admin.ExecContext(ctx, `UPDATE rx_phone_codes SET attempts = attempts + 1 WHERE phone = ? AND attempts < ? AND expires_at >= ?`,
		key, phoneCodeAttempts, time.Now().Unix())
	var want string
	if n, _ := rowsAffected(res, err); n == 1 {
		err = st.admin.QueryRowContext(ctx, `SELECT code_hash FROM rx_phone_codes WHERE phone = ?`, key).Scan(&want)
	} else {
		err = errors.New("no live code")
	}
	if err != nil {
		return codeExpired
	}
	if subtle.ConstantTimeCompare([]byte(sha(key+":"+code)), []byte(want)) != 1 {
		return codeWrong
	}
	// A code works once.
	res, err = st.admin.ExecContext(ctx, `DELETE FROM rx_phone_codes WHERE phone = ? AND code_hash = ?`, key, want)
	if n, err := rowsAffected(res, err); err != nil || n != 1 {
		return codeExpired
	}
	return codeOK
}
