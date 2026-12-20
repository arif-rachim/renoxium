package web

import (
	"context"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// Sign-in by sending a WhatsApp message (docs/plans/2026-12-20-whatsapp-sign-in-button.md):
// the browser gets a code, the person sends it to Renoxium's number from
// WhatsApp, the webhook confirms it with the sender's number, and the
// waiting browser finishes the sign-in. Nothing secret is sent back.

const waSignInCookie = "wa_signin"

func (s *Site) registerWhatsAppSignIn() {
	s.mux.HandleFunc("POST /login/whatsapp", s.startWhatsAppSignIn)
	s.mux.HandleFunc("GET /login/whatsapp", s.waitWhatsAppSignIn)
	s.mux.HandleFunc("GET /login/whatsapp/status", s.whatsAppSignInStatus)
	s.mux.HandleFunc("POST /login/whatsapp/finish", s.finishWhatsAppSignIn)
}

// waSignInOn says whether the "Continue with WhatsApp" button works: it
// needs the number to write to and the webhook that hears the message.
func (s *Site) waSignInOn() bool {
	return s.SignIn.WhatsAppNumber != "" && s.WhatsApp.AppSecret != "" && s.SingleApp == ""
}

// waLink opens a chat with number (digits) with text typed in.
func waLink(number, text string) string {
	return "https://wa.me/" + number + "?text=" + waText(text)
}

// waSignInMessage is the prefilled message for code.
func waSignInMessage(code string) string {
	return "Sign me in to Renoxium: " + code + "\n\n(Send this only to sign in yourself. Never send it for someone else.)"
}

func (s *Site) startWhatsAppSignIn(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.PostFormValue("next"))
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	if !s.waSignInOn() {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if !s.limiter.allow("wasignin:" + s.clientIP(r)) {
		s.renderLogin(w, r, http.StatusTooManyRequests, next, map[string]any{"Error": "Too many sign-in attempts from your network. Try again in 15 minutes."})
		return
	}
	code, browser, err := s.accounts.StartWhatsAppSignIn()
	if err != nil {
		serverError(w, err)
		return
	}
	s.setCookie(w, waSignInCookie, browser, accounts.WhatsAppSignInFinish)
	render(w, http.StatusOK, "login_whatsapp", map[string]any{"CSRF": s.csrfToken(w, r), "Next": next,
		"Code": code, "Link": template.URL(waLink(s.SignIn.WhatsAppNumber, waSignInMessage(code))),
		"Number": "+" + s.SignIn.WhatsAppNumber})
}

// waitWhatsAppSignIn is a reload of the waiting page: the code is no longer
// known, so it starts again unless the message already came.
func (s *Site) waitWhatsAppSignIn(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if s.waSignInState(r) == accounts.WASignInReady {
		render(w, http.StatusOK, "login_whatsapp", map[string]any{"CSRF": s.csrfToken(w, r), "Next": next, "Ready": true})
		return
	}
	s.renderLogin(w, r, http.StatusOK, next, nil)
}

func (s *Site) waSignInState(r *http.Request) string {
	c, err := r.Cookie(s.cookieName(waSignInCookie))
	if err != nil || c.Value == "" {
		return accounts.WASignInExpired
	}
	return s.accounts.WhatsAppSignInState(c.Value)
}

func (s *Site) whatsAppSignInStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte(`{"state":"` + s.waSignInState(r) + `"}`))
}

func (s *Site) finishWhatsAppSignIn(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.PostFormValue("next"))
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	fail := func(msg string) {
		s.renderLogin(w, r, http.StatusBadRequest, next, map[string]any{"Error": msg})
	}
	c, err := r.Cookie(s.cookieName(waSignInCookie))
	if err != nil || c.Value == "" {
		fail("That sign-in took too long. Tap Continue with WhatsApp again.")
		return
	}
	browser := c.Value
	phone, err := s.accounts.FinishWhatsAppSignIn(browser)
	if errors.Is(err, accounts.ErrBadCode) {
		fail("That sign-in took too long or was stopped. Tap Continue with WhatsApp again.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	s.setCookie(w, waSignInCookie, "", -time.Second)
	if u, err := s.accounts.UserByIdent(phone, accounts.KindWhatsApp); err == nil && u.EmailConfirmed && s.isOperator(u.Email) {
		fail("This account signs in with a code. Use the form below.")
		return
	}
	u, created, err := s.accounts.SignInVerified(phone, accounts.KindWhatsApp)
	if err != nil {
		serverError(w, err)
		return
	}
	if created {
		slog.Info("account created", "user", u.ID, "with", "whatsapp message")
		s.forgetGrowth()
	}
	secret, err := s.accounts.CreateSession(u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if err := s.accounts.AttachWhatsAppSignInSession(browser, secret); err != nil {
		slog.Error("remember whatsapp sign-in session", "err", err)
	}
	s.setCookie(w, sessionCookie, secret, accounts.SessionTTL)
	if s.needsName(u) {
		next = nameURL(next)
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// takeWhatsAppSignIn handles a message to the sign-in number that holds a
// sign-in code or answers STOP to one. It returns false for any other
// message, which goes on to the agent or the inbox as before.
func (s *Site) takeWhatsAppSignIn(ctx context.Context, m whatsapp.Incoming) bool {
	if s.SignIn.WhatsAppNumber == "" || m.Type != "text" {
		return false
	}
	if s.WhatsApp.PhoneNumberID != "" && m.PhoneNumberID != s.WhatsApp.PhoneNumberID {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(m.Text), "STOP") {
		n, err := s.accounts.StopWhatsAppSignIn(m.From)
		if err != nil {
			slog.Error("stop whatsapp sign-in", "err", err)
		}
		if n == 0 {
			return false // an ordinary STOP: the agent's opt-out handles it
		}
		slog.Warn("whatsapp sign-in stopped by its number", "requests", n)
		s.waSignInReply(ctx, m.From, "Done. That sign-in to Renoxium was stopped and the browser is signed out. If you did not send the sign-in message yourself, someone may have asked you to: never send it for anyone else.")
		return true
	}
	code := accounts.FindWhatsAppSignInCode(m.Text)
	if code == "" {
		return false
	}
	if err := s.accounts.ConfirmWhatsAppSignIn(code, m.From); err != nil {
		if errors.Is(err, accounts.ErrAlreadyConfirmed) {
			return true // Meta delivered the same message again
		}
		if !errors.Is(err, accounts.ErrBadCode) {
			slog.Error("confirm whatsapp sign-in", "err", err)
		}
		s.waSignInReply(ctx, m.From, "That sign-in request has expired. Open "+s.base+"/login and tap Continue with WhatsApp again.")
		return true
	}
	slog.Info("whatsapp sign-in confirmed")
	s.waSignInReply(ctx, m.From, "You're signed in to Renoxium. Go back to your browser.\n\nNot you? Reply STOP within 10 minutes and that browser is signed out.")
	return true
}

func (s *Site) waSignInReply(ctx context.Context, phone, text string) {
	if s.WhatsApp.Replier == nil {
		return
	}
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if err := s.WhatsApp.Replier.SendText(sctx, phone, text); err != nil {
			slog.Error("whatsapp sign-in answer", "err", err)
		}
	}()
}

var _ = template.Must(pages.Parse(`
{{define "login_whatsapp"}}{{template "auth" "Continue with WhatsApp"}}<div class="card wasign">
{{if .Ready}}<h1>WhatsApp received</h1><p class="muted" style="margin-top:0">Your message arrived. Tap below to finish signing in.</p>
{{else}}<h1>Send the message on WhatsApp</h1>
<p class="muted" style="margin-top:0">Tap the button: WhatsApp opens with a message to Renoxium (<bdi dir="ltr">{{.Number}}</bdi>) already written. Send it, then come back here. This page signs you in by itself.</p>
<p><a class="button wabtn" id="waopen" href="{{.Link}}" rel="noopener">Open WhatsApp</a></p>
<p class="muted">The message holds the code <strong dir="ltr">{{.Code}}</strong>. It works once, for 5 minutes. Never send it for someone else: whoever has this page open would be signed in to your account.</p>
<p class="muted" id="wastate" role="status" aria-live="polite">Waiting for your message…</p>{{end}}
<form method="post" action="/login/whatsapp/finish" id="wafinish"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="next" value="{{.Next}}">
<button{{if not .Ready}} class="secondary"{{end}}>{{if .Ready}}Finish signing in{{else}}I sent it{{end}}</button></form>
<p class="muted" style="margin-top:16px"><a href="/login?next={{.Next}}">Use a code instead</a></p></div>
<style>.wasign .wabtn{background:#25d366;border-color:#25d366;color:#fff}</style>
{{if not .Ready}}<script>(function(){var f=document.getElementById("wafinish"),s=document.getElementById("wastate"),done=false,busy=false;
function tick(){if(done||busy)return;busy=true;fetch("/login/whatsapp/status",{credentials:"same-origin",cache:"no-store"}).then(function(r){return r.json()}).then(function(j){busy=false;
if(j.state==="ready"){done=true;s.textContent="Message received. Signing you in…";f.submit();return}
if(j.state==="expired"){done=true;s.textContent="This sign-in expired. Go back and tap Continue with WhatsApp again.";return}
setTimeout(tick,2000)}).catch(function(){busy=false;setTimeout(tick,4000)})}
setTimeout(tick,2000);document.addEventListener("visibilitychange",function(){if(!document.hidden)tick()})})()</script>{{end}}
{{template "authbottom"}}{{end}}
`))
