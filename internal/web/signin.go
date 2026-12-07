package web

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/email"
)

// SignIn configures passwordless sign-in to the Renoxium site: a code sent
// on WhatsApp or by email, which creates the account on first use.
type SignIn struct {
	// WhatsApp sends sign-in codes. Nil: WhatsApp sign-in is off and the
	// page asks for an email.
	WhatsApp interface {
		SendCode(ctx context.Context, phone, code string) error
	}
	// Countries are the calling codes (without "+") WhatsApp codes may go
	// to; empty allows every country. Others are asked to use email.
	Countries []string
	// WhatsAppPerDay caps WhatsApp sign-in codes across the site per day;
	// 0 uses DefaultWhatsAppPerDay.
	WhatsAppPerDay int
	// TurnstileSiteKey and TurnstileSecret turn on Cloudflare Turnstile on
	// "Send code". Without them the check is skipped (development).
	TurnstileSiteKey, TurnstileSecret string
	// TurnstileURL is the siteverify endpoint; empty uses Cloudflare's.
	TurnstileURL string
}

// DefaultWhatsAppPerDay is the site-wide daily cap on WhatsApp sign-in codes.
const DefaultWhatsAppPerDay = 200

// GulfCountries are the default countries for WhatsApp sign-in codes.
var GulfCountries = []string{"971", "966", "965", "973", "974", "968"}

func (s *Site) registerSignIn() {
	s.mux.HandleFunc("POST /login/code", s.sendSignInCode)
	s.mux.HandleFunc("GET /login/code", s.signInCodeForm)
	s.mux.HandleFunc("POST /login/code/check", s.checkSignInCode)
	s.mux.HandleFunc("POST /login/pin", s.pinSignIn)
	s.mux.HandleFunc("POST /account/link", s.sendLinkCode)
	s.mux.HandleFunc("POST /account/link/check", s.checkLinkCode)
	s.mux.HandleFunc("POST /account/pin", s.setPIN)
}

// loginData fills the sign-in page.
func (s *Site) loginData(w http.ResponseWriter, r *http.Request, next string) map[string]any {
	return map[string]any{"CSRF": s.csrfToken(w, r), "Next": next, "Turnstile": s.SignIn.TurnstileSiteKey,
		"WhatsApp": s.SignIn.WhatsApp != nil, "Open": "", "Field": s.identField("i", nil, "whatsapp"), "PField": s.identField("p", nil, "whatsapp")}
}

func (s *Site) renderLogin(w http.ResponseWriter, r *http.Request, status int, next string, extra map[string]any) {
	data := s.loginData(w, r, next)
	for k, v := range extra {
		data[k] = v
	}
	name := "login"
	if s.SingleApp != "" {
		name = "login_password" // a self-hosted server signs its admin in with a password
	}
	render(w, status, name, data)
}

// turnstileOK checks the Turnstile token of a form, when Turnstile is on.
func (s *Site) turnstileOK(r *http.Request) bool {
	if s.SignIn.TurnstileSecret == "" {
		return true
	}
	token := r.PostFormValue("cf-turnstile-response")
	if token == "" {
		return false
	}
	endpoint := s.SignIn.TurnstileURL
	if endpoint == "" {
		endpoint = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	form := url.Values{"secret": {s.SignIn.TurnstileSecret}, "response": {token}, "remoteip": {s.clientIP(r)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Error("turnstile", "err", err)
		return false
	}
	defer resp.Body.Close()
	var out struct {
		Success bool     `json:"success"`
		Errors  []string `json:"error-codes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return false
	}
	if !out.Success {
		slog.Info("turnstile refused", "errors", out.Errors)
	}
	return out.Success
}

// whatsappAllowed says why a WhatsApp code cannot go to phone, or "".
func (s *Site) whatsappRefusal(phone string) string {
	if s.SignIn.WhatsApp == nil {
		return "Sign-in with WhatsApp is not available right now. Use your email address instead."
	}
	if len(s.SignIn.Countries) > 0 {
		ok := false
		for _, c := range s.SignIn.Countries {
			if strings.HasPrefix(phone, "+"+strings.TrimPrefix(c, "+")) {
				ok = true
			}
		}
		if !ok {
			return "WhatsApp codes are not sent to numbers in this country yet. Use your email address instead."
		}
	}
	limit := s.SignIn.WhatsAppPerDay
	if limit <= 0 {
		limit = DefaultWhatsAppPerDay
	}
	if s.accounts.CodesSentSince(accounts.KindWhatsApp, time.Now().Add(-24*time.Hour)) >= limit {
		slog.Error("whatsapp sign-in codes: daily cap reached", "cap", limit)
		return "WhatsApp sign-in is busy right now. Use your email address instead."
	}
	return ""
}

// deliverCode sends a code for purpose to ident. The email carries a link
// that opens the code page with the code filled in.
func (s *Site) deliverCode(ctx context.Context, ident, kind, code, next string, link bool) error {
	if kind == accounts.KindWhatsApp {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return s.SignIn.WhatsApp.SendCode(ctx, ident, code)
	}
	text := "Your Renoxium code is " + code + ".\n\nIt works for 10 minutes. If you did not ask for it, ignore this email.\n"
	html := "<p>Your Renoxium code is <strong style=\"font-size:20px;letter-spacing:2px\">" + code + "</strong>.</p>" +
		"<p>It works for 10 minutes. If you did not ask for it, ignore this email.</p>"
	if link {
		l := s.base + "/login/code?" + url.Values{"ident": {ident}, "code": {code}, "next": {next}}.Encode()
		text = "Your Renoxium code is " + code + ".\n\nOr open this link to sign in:\n\n" + l +
			"\n\nThe code works for 10 minutes. If you did not ask for it, ignore this email.\n"
		html = "<p>Your Renoxium code is <strong style=\"font-size:20px;letter-spacing:2px\">" + code + "</strong>.</p>" +
			"<p><a href=\"" + l + "\">Or sign in with this link</a></p><p>The code works for 10 minutes. If you did not ask for it, ignore this email.</p>"
	}
	return s.Mailer.Send(ctx, email.Message{To: ident, Tag: "sign_in_code", Subject: "Your Renoxium code: " + code, Text: text, HTML: html})
}

// issueAndSend checks the limits for ident, then makes and sends a code.
// The returned text, when not empty, is shown to the person.
func (s *Site) issueAndSend(r *http.Request, ident, kind, purpose, next string) string {
	if kind == accounts.KindWhatsApp {
		if why := s.whatsappRefusal(ident); why != "" {
			return why
		}
	}
	code, err := s.accounts.IssueCode(ident, kind, purpose, accounts.DefaultCodeLimits)
	if errors.Is(err, accounts.ErrTooManyCodes) {
		return "Too many codes were sent to " + ident + ". Wait an hour, or use the other sign-in option."
	}
	if err != nil {
		slog.Error("issue sign-in code", "err", err)
		return "Something went wrong. Try again in a minute."
	}
	if err := s.deliverCode(r.Context(), ident, kind, code, next, purpose == accounts.PurposeSignIn); err != nil {
		slog.Error("send sign-in code", "kind", kind, "err", err)
		if kind == accounts.KindWhatsApp {
			return "The WhatsApp message could not be sent. Check the number, or use your email address instead."
		}
		return "The email could not be sent. Check the address and try again."
	}
	return ""
}

// sendSignInCode is step one: a number or address in, a code out.
func (s *Site) sendSignInCode(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.PostFormValue("next"))
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	raw := s.formIdent(r)
	fail := func(status int, msg string) {
		s.renderLogin(w, r, status, next, map[string]any{"Error": msg, "Field": s.identField("i", r, "whatsapp")})
	}
	if !s.limiter.allow("code:" + s.clientIP(r)) {
		fail(http.StatusTooManyRequests, "Too many codes were asked for from your network. Try again in 15 minutes.")
		return
	}
	if !s.turnstileOK(r) {
		fail(http.StatusBadRequest, "Please complete the check that you are not a robot, then send again.")
		return
	}
	ident, kind, err := accounts.Identify(raw)
	if err != nil {
		if raw == "" {
			fail(http.StatusBadRequest, "Enter your WhatsApp number or your email address.")
			return
		}
		fail(http.StatusBadRequest, "That is not a WhatsApp number or an email address. For WhatsApp, choose your country and type the number, such as 50 123 4567.")
		return
	}
	if why := s.issueAndSend(r, ident, kind, accounts.PurposeSignIn, next); why != "" {
		fail(http.StatusBadRequest, why)
		return
	}
	slog.Info("sign-in code sent", "kind", kind)
	render(w, http.StatusOK, "login_code", map[string]any{"CSRF": s.csrfToken(w, r), "Next": next, "Ident": ident, "Kind": kind})
}

// signInCodeForm is the code page, opened from the link in the email.
// It never signs in by itself, so a mail scanner opening the link does not
// use the code up.
func (s *Site) signInCodeForm(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ident, kind, err := accounts.Identify(q.Get("ident"))
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	code := q.Get("code")
	if !codeRE.MatchString(code) {
		code = ""
	}
	render(w, http.StatusOK, "login_code", map[string]any{"CSRF": s.csrfToken(w, r), "Next": safeNext(q.Get("next")), "Ident": ident, "Kind": kind, "Code": code})
}

var codeRE = regexp.MustCompile(`^[0-9]{6}$`)

// checkSignInCode is step two: the code in, signed in (and the account
// created on first use).
func (s *Site) checkSignInCode(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.PostFormValue("next"))
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	ident, kind, err := accounts.Identify(r.PostFormValue("ident"))
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	again := func(status int, msg string) {
		render(w, status, "login_code", map[string]any{"CSRF": s.csrfToken(w, r), "Next": next, "Ident": ident, "Kind": kind, "Error": msg})
	}
	if !s.limiter.allow("codecheck:"+s.clientIP(r)) || !s.accountLimiter.allow("codecheck:"+ident) {
		again(http.StatusTooManyRequests, "Too many tries. Wait 15 minutes, then ask for a new code.")
		return
	}
	u, created, err := s.accounts.SignInWithCode(ident, kind, r.PostFormValue("code"))
	if errors.Is(err, accounts.ErrBadCode) {
		again(http.StatusUnauthorized, "That code is wrong or has expired. Check it, or ask for a new one.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if created {
		slog.Info("account created", "user", u.ID, "with", kind)
		s.forgetGrowth()
	}
	s.startSession(w, r, u, next)
}

// pinSignIn signs in with a number or address and the account's PIN.
func (s *Site) pinSignIn(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.PostFormValue("next"))
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	ident, kind, err := accounts.Identify(s.formIdent(r))
	fail := func(status int, msg string) {
		s.renderLogin(w, r, status, next, map[string]any{"PINError": msg, "PField": s.identField("p", r, "whatsapp"), "Open": "pin"})
	}
	if err != nil {
		fail(http.StatusBadRequest, "Enter your WhatsApp number or email address.")
		return
	}
	// A PIN has a million values: few tries per account from anywhere.
	if !s.limiter.allow("pin:"+s.clientIP(r)) || !s.pinLimiter.allow(ident) {
		fail(http.StatusTooManyRequests, "Too many tries. Sign in with a code instead, or wait an hour.")
		return
	}
	u, err := s.accounts.AuthenticatePIN(ident, kind, r.PostFormValue("pin"))
	if err != nil {
		fail(http.StatusUnauthorized, "Wrong number, address or PIN. You can always sign in with a code instead.")
		return
	}
	s.startSession(w, r, u, next)
}

// sendLinkCode sends a code to a number or address the signed-in account
// wants to add.
func (s *Site) sendLinkCode(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(r)
	if !ok || !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	ident, kind, err := accounts.Identify(s.formIdent(r))
	field := s.identField("l", r, linkMethod(u))
	if err != nil {
		s.renderAccount(w, r, u, http.StatusBadRequest, map[string]any{"LinkError": "Choose your country and type the WhatsApp number, or type an email address.", "LinkField": field})
		return
	}
	if (kind == accounts.KindEmail && ident == u.Email && u.EmailConfirmed) || (kind == accounts.KindWhatsApp && ident == u.Phone) {
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	}
	if s.accounts.IdentTaken(ident, kind, u.ID) {
		s.renderAccount(w, r, u, http.StatusConflict, map[string]any{"LinkError": ident + " belongs to another Renoxium account. Sign in with it to use that account.", "LinkField": field})
		return
	}
	if !s.limiter.allow("link:" + u.ID) {
		s.renderAccount(w, r, u, http.StatusTooManyRequests, map[string]any{"LinkError": "Too many codes. Try again in 15 minutes.", "LinkField": field})
		return
	}
	if why := s.issueAndSend(r, ident, kind, accounts.LinkPurpose(u.ID), ""); why != "" {
		s.renderAccount(w, r, u, http.StatusBadRequest, map[string]any{"LinkError": why, "LinkField": field})
		return
	}
	s.renderAccount(w, r, u, http.StatusOK, map[string]any{"LinkPending": ident, "LinkKind": kind})
}

func (s *Site) checkLinkCode(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(r)
	if !ok || !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	ident, kind, err := accounts.Identify(r.PostFormValue("ident"))
	if err != nil {
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	}
	if !s.accountLimiter.allow("codecheck:" + ident) {
		s.renderAccount(w, r, u, http.StatusTooManyRequests, map[string]any{"LinkError": "Too many tries. Ask for a new code later."})
		return
	}
	nu, err := s.accounts.LinkWithCode(u.ID, ident, kind, r.PostFormValue("code"))
	switch {
	case errors.Is(err, accounts.ErrBadCode):
		s.renderAccount(w, r, u, http.StatusUnauthorized, map[string]any{"LinkPending": ident, "LinkKind": kind, "LinkError": "That code is wrong or has expired."})
	case errors.Is(err, accounts.ErrIdentTaken):
		s.renderAccount(w, r, u, http.StatusConflict, map[string]any{"LinkError": ident + " belongs to another Renoxium account."})
	case err != nil:
		serverError(w, err)
	default:
		slog.Info("sign-in identifier linked", "user", u.ID, "kind", kind)
		s.renderAccount(w, r, nu, http.StatusOK, map[string]any{"Linked": ident})
	}
}

func (s *Site) setPIN(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(r)
	if !ok || !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	pin := ""
	if r.PostFormValue("action") != "remove" {
		pin = strings.TrimSpace(r.PostFormValue("pin"))
		if !accounts.ValidPIN(pin) {
			s.renderAccount(w, r, u, http.StatusBadRequest, map[string]any{"PINError": "A PIN is 6 digits."})
			return
		}
		if pin != strings.TrimSpace(r.PostFormValue("pin2")) {
			s.renderAccount(w, r, u, http.StatusBadRequest, map[string]any{"PINError": "The two PINs are not the same."})
			return
		}
	}
	if err := s.accounts.SetPIN(u.ID, pin); err != nil {
		serverError(w, err)
		return
	}
	nu, _ := s.accounts.User(u.ID)
	msg := "PIN saved. You can now sign in with it."
	if pin == "" {
		msg = "PIN removed."
	}
	s.renderAccount(w, r, nu, http.StatusOK, map[string]any{"PINSaved": msg})
}
