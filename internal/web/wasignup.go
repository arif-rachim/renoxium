package web

import (
	"context"
	"database/sql"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// A merchant connects their own WhatsApp number with Meta's Embedded
// Signup popup (docs/whatsapp-embedded-signup.md). The page opens a try
// (start) in the same click that opens Meta's window, sends the code the
// moment FB.login hands it over, and the IDs when Meta's window reports
// them; the server checks and finishes each step (platform/wasignups.go).
// Every answer is the try as JSON; the token, code and PIN never are.

// waPaymentLink is where a merchant adds a payment method for their
// WhatsApp messages; Meta bills them, not Renoxium.
const waPaymentLink = "https://business.facebook.com/wa/manage/home/"

// signupJSON is a try as the page's script reads it.
type signupJSON struct {
	ID            string         `json:"id"`
	Status        string         `json:"status"`
	Step          string         `json:"step"`
	Error         string         `json:"error,omitempty"`
	Retryable     bool           `json:"retryable,omitempty"`
	SessionID     string         `json:"session_id,omitempty"`
	ErrorCode     string         `json:"error_code,omitempty"`
	DisplayNumber string         `json:"display_number,omitempty"`
	Choices       []signupChoice `json:"choices,omitempty"`
	Redirect      string         `json:"redirect,omitempty"`
}

type signupChoice struct {
	ID      string `json:"id"`
	Display string `json:"display"`
	Name    string `json:"name"`
}

func signupView(sg platform.WASignup) signupJSON {
	out := signupJSON{ID: sg.ID, Status: sg.Status, Step: sg.Step, Error: sg.Error, Retryable: sg.Retryable,
		SessionID: sg.SessionID, ErrorCode: sg.ErrorCode, DisplayNumber: sg.DisplayNumber}
	for _, c := range sg.Choices {
		out.Choices = append(out.Choices, signupChoice{ID: c.ID, Display: c.DisplayPhoneNumber, Name: c.VerifiedName})
	}
	if sg.Status == platform.SignupConnected {
		number := sg.DisplayNumber
		if number == "" {
			number = "Your number"
		}
		flash := number + " is connected. Add what your agent should know below, then switch the agent on. " +
			"Meta bills your WhatsApp messages: add a payment method in WhatsApp Manager if you have not yet (" + waPaymentLink + ")."
		out.Redirect = "/account/whatsapp/agent?flash=" + url.QueryEscape(flash)
	}
	return out
}

// waDisconnectReason words why a number was disconnected.
func waDisconnectReason(reason string) string {
	switch reason {
	case "disconnected":
		return "you disconnected it here"
	case "partner removed":
		return "Renoxium's access was removed in the WhatsApp Business app or in Meta"
	}
	return reason
}

func (s *Site) ownerWhatsAppConnectPage(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	if !s.waSignupOn() {
		http.NotFound(w, r)
		return
	}
	profile, _ := s.platform.AgentProfile(u.ID)
	accs, err := s.platform.WhatsAppAccounts(u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	latest, hasLatest, err := s.platform.LatestWhatsAppSignup(u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	gone, err := s.platform.WhatsAppDisconnects(u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	type goneRow struct{ Number, Reason, At string }
	var goneRows []goneRow
	for _, d := range gone {
		n := d.DisplayNumber
		if n == "" {
			n = "Number " + d.PhoneNumberID
		}
		goneRows = append(goneRows, goneRow{n, waDisconnectReason(d.Reason), d.At.Format("2 Jan 2006")})
	}
	version := s.WhatsApp.SignupVersion
	if version == "" {
		version = whatsapp.DefaultVersion
	}
	data := map[string]any{"AppID": s.WhatsApp.SignupAppID, "ConfigID": s.WhatsApp.SignupConfigID, "Version": version,
		"BusinessName": profile.BusinessName, "Accounts": accs, "Disconnected": goneRows, "PaymentLink": waPaymentLink}
	if hasLatest {
		data["Latest"] = latest
	}
	s.renderOwnerWA(w, r, u, "ownerwaconnect", "Connect WhatsApp", data)
}

// signupOwner is the signed-in owner of a signup call; it answers JSON
// errors itself.
func (s *Site) signupOwner(w http.ResponseWriter, r *http.Request) (accounts.User, bool) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return u, false
	}
	if !s.waSignupOn() {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Connecting WhatsApp numbers is not switched on."})
		return u, false
	}
	return u, true
}

// answerSignup writes a try, or the error of a call about it.
func answerSignup(w http.ResponseWriter, u accounts.User, sg platform.WASignup, err error) {
	switch {
	case errors.Is(err, platform.ErrSignupNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case err != nil && sg.ID == "":
		slog.Warn("whatsapp signup call failed", "tenant", u.ID, "err", err)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case err != nil:
		v := signupView(sg)
		v.Error = err.Error()
		writeJSON(w, http.StatusBadRequest, v)
	default:
		writeJSON(w, http.StatusOK, signupView(sg))
	}
}

func signupContext(r *http.Request) (context.Context, context.CancelFunc) {
	// Meta's answers finish the step even if the browser goes away.
	return context.WithTimeout(context.WithoutCancel(r.Context()), 90*time.Second)
}

func (s *Site) ownerWhatsAppSignupStart(w http.ResponseWriter, r *http.Request) {
	u, ok := s.signupOwner(w, r)
	if !ok {
		return
	}
	if !s.limiter.allow("wa-connect:" + u.ID) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Too many tries. Wait a few minutes, or write to developer@renoxium.com."})
		return
	}
	sg, err := s.platform.StartWhatsAppSignup(u.ID, u.ID, r.PostFormValue("mode"), r.PostFormValue("business_name"))
	answerSignup(w, u, sg, err)
}

func (s *Site) ownerWhatsAppSignupCode(w http.ResponseWriter, r *http.Request) {
	u, ok := s.signupOwner(w, r)
	if !ok {
		return
	}
	ctx, cancel := signupContext(r)
	defer cancel()
	sg, err := s.platform.SignupCode(ctx, u.ID, u.ID, r.PostFormValue("id"), r.PostFormValue("code"))
	answerSignup(w, u, sg, err)
}

func (s *Site) ownerWhatsAppSignupEvent(w http.ResponseWriter, r *http.Request) {
	u, ok := s.signupOwner(w, r)
	if !ok {
		return
	}
	f := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	ctx, cancel := signupContext(r)
	defer cancel()
	sg, err := s.platform.SignupSession(ctx, u.ID, u.ID, f("id"), platform.SignupEvent{Event: f("event"), WABAID: f("waba_id"),
		PhoneNumberID: f("phone_number_id"), BusinessID: f("business_id"), SessionID: f("session_id"), ErrorCode: f("error_code"),
		Message: f("error_message"), CurrentStep: f("current_step")})
	answerSignup(w, u, sg, err)
}

func (s *Site) ownerWhatsAppSignupPick(w http.ResponseWriter, r *http.Request) {
	u, ok := s.signupOwner(w, r)
	if !ok {
		return
	}
	ctx, cancel := signupContext(r)
	defer cancel()
	sg, err := s.platform.SignupPickNumber(ctx, u.ID, u.ID, r.PostFormValue("id"), strings.TrimSpace(r.PostFormValue("phone_number_id")))
	answerSignup(w, u, sg, err)
}

func (s *Site) ownerWhatsAppSignupPIN(w http.ResponseWriter, r *http.Request) {
	u, ok := s.signupOwner(w, r)
	if !ok {
		return
	}
	if !s.limiter.allow("wa-pin:" + u.ID) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Too many tries. Wait a few minutes."})
		return
	}
	ctx, cancel := signupContext(r)
	defer cancel()
	sg, err := s.platform.SignupPIN(ctx, u.ID, u.ID, r.PostFormValue("id"), r.PostFormValue("pin"))
	answerSignup(w, u, sg, err)
}

func (s *Site) ownerWhatsAppSignupRetry(w http.ResponseWriter, r *http.Request) {
	u, ok := s.signupOwner(w, r)
	if !ok {
		return
	}
	ctx, cancel := signupContext(r)
	defer cancel()
	sg, err := s.platform.SignupRetry(ctx, u.ID, u.ID, r.PostFormValue("id"))
	answerSignup(w, u, sg, err)
}

func (s *Site) ownerWhatsAppSignupStatus(w http.ResponseWriter, r *http.Request) {
	u, ok := s.signupOwner(w, r)
	if !ok {
		return
	}
	sg, err := s.platform.WhatsAppSignup(u.ID, u.ID, r.URL.Query().Get("id"))
	answerSignup(w, u, sg, err)
}

// ownerWhatsAppShowPIN shows a number's two-step verification PIN on a page
// of its own (never in a URL or a log).
func (s *Site) ownerWhatsAppShowPIN(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PostFormValue("account_id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	pin, err := s.platform.WhatsAppPIN(u.ID, id)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		serverError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.renderOwnerWA(w, r, u, "ownerwapin", "Two-step verification PIN", map[string]any{"PIN": pin})
}

// ownerWhatsAppSync asks Meta again for a coexistence number's contacts and
// history, when the first request failed.
func (s *Site) ownerWhatsAppSync(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PostFormValue("account_id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := signupContext(r)
	defer cancel()
	flash := "Meta is sending your contacts and chat history. They show up in Conversations over the next minutes."
	switch err := s.platform.SyncWhatsAppApp(ctx, u.ID, id); {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
		return
	case err != nil:
		flash = "Meta did not start the sync. Try again in a few minutes."
	}
	http.Redirect(w, r, "/account/whatsapp/agent?flash="+url.QueryEscape(flash), http.StatusSeeOther)
}

func (s *Site) ownerWhatsAppDisconnect(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PostFormValue("account_id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if r.PostFormValue("confirm") != "1" {
		http.Redirect(w, r, "/account/whatsapp/agent?flash="+url.QueryEscape("Tick the box to confirm disconnecting the number."), http.StatusSeeOther)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	switch err := s.platform.DisconnectWhatsApp(ctx, u.ID, id); {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
		return
	case errors.Is(err, platform.ErrOwnNumber):
		http.Redirect(w, r, "/account/whatsapp/agent?flash="+url.QueryEscape(err.Error()+"."), http.StatusSeeOther)
		return
	case err != nil:
		serverError(w, err)
		return
	}
	http.Redirect(w, r, "/account/whatsapp?flash="+url.QueryEscape("The number is disconnected. The agent no longer answers on it; your conversations stay here to read."), http.StatusSeeOther)
}

const waSignupTemplates = `
{{define "ownerwapin"}}{{template "owntop" .}}{{template "owncss"}}
<div class="pagehead"><div><p data-scrollpage><a href="/account/whatsapp/agent">&larr; WhatsApp agent</a></p><h1>Two-step verification PIN</h1></div></div>
<section class="panel">{{if .PIN}}<p>Your number's PIN is</p><p style="font-size:32px;font-weight:700;letter-spacing:.2em;margin:6px 0" dir="ltr">{{.PIN}}</p>
<p class="muted">Meta asks for it when the number moves to another provider or is registered again. Keep it private; you can change it in WhatsApp Manager.</p>
{{else}}<p class="muted">Renoxium has no PIN for this number. Numbers that stay in the WhatsApp Business app keep the PIN set in the app.</p>{{end}}</section>
{{template "appbottom"}}{{end}}

{{define "ownerwaconnect"}}{{template "owntop" .}}{{template "owncss"}}<style>
.steps{margin:0 0 12px;padding-inline-start:20px}.steps li{margin:6px 0}#es-status{min-height:1.5em}
.es-modes{display:grid;gap:12px;grid-template-columns:repeat(auto-fit,minmax(min(100%,16em),1fr));margin:12px 0}
.es-mode{border:1px solid var(--line);border-radius:14px;padding:16px;display:flex;flex-direction:column;gap:8px}.es-mode h3{margin:0;font-size:17px}.es-mode p{margin:0}.es-mode button{margin-top:auto;width:100%}
.es-state{display:inline-block;border-radius:99px;padding:2px 10px;font-size:13px;font-weight:600;background:var(--bg);border:1px solid var(--line)}
.es-state.ok{background:var(--accent-soft);color:#1e6e43;border-color:transparent}.es-state.bad{color:var(--bad)}
#es-extra label{display:block;margin:6px 0}#es-extra input[type=text]{max-width:12em}
</style>
<div class="pagehead"><div><p data-scrollpage><a href="/account/whatsapp">&larr; WhatsApp</a></p><h1>Connect WhatsApp</h1>
<p class="sub">Connect your business's WhatsApp number, and the agent answers your customers with what you teach it.</p></div></div>
<section class="panel"><div class="ph"><h2>Status</h2></div>
{{range .Accounts}}<p><span class="es-state ok">Connected</span> {{with .DisplayNumber}}{{.}}{{else}}Number {{.PhoneNumberID}}{{end}}{{if .Coexistence}} · also in the WhatsApp Business app{{end}}</p>{{end}}
{{range .Disconnected}}<p><span class="es-state bad">Disconnected</span> {{.Number}} on {{.At}}: {{.Reason}}. Connect it again below.</p>{{end}}
{{with .Latest}}{{if eq .Status "failed" "cancelled"}}<p><span class="es-state bad">{{if eq .Status "cancelled"}}Cancelled{{else}}Failed{{end}}</span> {{.Error}}{{with .SessionID}} (Meta session {{.}}){{end}}{{with .ErrorCode}} (code {{.}}){{end}}</p>
{{else}}<p><span class="es-state">In progress</span> A connection started {{.CreatedAt.Format "2 Jan 15:04"}} UTC is not finished.</p>{{end}}{{end}}
{{if not (or .Accounts .Disconnected .Latest)}}<p><span class="es-state">Not connected</span> No WhatsApp number is connected yet.</p>{{end}}
</section>
<section class="panel"><div class="ph"><h2>Connect a number</h2></div>
<ol class="steps"><li>Meta opens a window where you sign in with Facebook and choose or create your WhatsApp Business account and number.</li>
<li>Meta bills your WhatsApp messages directly. Add a payment method in <a href="{{.PaymentLink}}" target="_blank" rel="noopener">WhatsApp Manager</a> after connecting.</li>
<li>The agent starts switched off. You switch it on once it knows your business.</li></ol>
<label for="bizname">Business name</label><input id="bizname" maxlength="200" value="{{.BusinessName}}" placeholder="The name your customers know">
<input type="hidden" id="es-csrf" value="{{.CSRF}}">
<div class="es-modes">
<div class="es-mode"><h3>A new number</h3><p class="muted">A number that is not on WhatsApp yet. It works only through Renoxium and WhatsApp Manager.</p><button type="button" data-mode="cloud_api">Connect a new number</button></div>
<div class="es-mode"><h3>My WhatsApp Business app number</h3><p class="muted">Keep using the WhatsApp Business app on your phone. Your replies from the app show up here and the agent steps back. You confirm with a code in the app.</p><button type="button" class="secondary" data-mode="coexistence">Connect my app number</button></div>
</div>
<p id="es-status" class="muted" role="status" aria-live="polite"></p><div id="es-extra"></div></section>
<script async defer crossorigin="anonymous" src="https://connect.facebook.net/en_US/sdk.js"></script>
<script>(function(){
var csrf=document.getElementById("es-csrf").value,appID={{.AppID}},configID={{.ConfigID}},version={{.Version}};
var statusEl=document.getElementById("es-status"),extra=document.getElementById("es-extra"),buttons=document.querySelectorAll("[data-mode]");
var started=null,gotCode=false,gotEvent=false,poll=0;
function say(t,bad){statusEl.textContent=t;statusEl.className=bad?"flash bad":"muted"}
function busy(on){buttons.forEach(function(b){b.disabled=on})}
window.fbAsyncInit=function(){FB.init({appId:appID,autoLogAppEvents:true,xfbml:true,version:version})};
function post(path,data){
 var f=new URLSearchParams(data);f.set("csrf",csrf);
 return fetch("/account/whatsapp/connect/"+path,{method:"POST",body:f,credentials:"same-origin"}).then(function(r){return r.json()})
}
function withTry(path,data){
 if(!started)return;
 started.then(function(t){if(!t||!t.id)return;data.id=t.id;return post(path,data).then(show)}).catch(function(){say("The server did not answer. Check your connection and try again.",true);busy(false)})
}
function show(t){
 extra.textContent="";clearTimeout(poll);
 if(!t)return;
 if(t.redirect){say("Connected. Opening your agent…");location.href=t.redirect;return}
 if(!t.id){say(t.error||"Connecting failed.",true);busy(false);return}
 switch(t.status){
 case "pick":
  say("Your WhatsApp account has several numbers. Choose the one to connect.");
  (t.choices||[]).forEach(function(c,i){var l=document.createElement("label"),r=document.createElement("input");r.type="radio";r.name="es-num";r.value=c.id;if(!i)r.checked=true;l.appendChild(r);l.appendChild(document.createTextNode(" "+(c.display||c.id)+(c.name?" · "+c.name:"")));extra.appendChild(l)});
  var b=document.createElement("button");b.type="button";b.textContent="Connect this number";b.onclick=function(){var p=extra.querySelector("input:checked");b.disabled=true;say("Connecting…");post("pick",{id:t.id,phone_number_id:p?p.value:""}).then(show)};extra.appendChild(b);break;
 case "need_pin":
  say(t.error||"Type the number's two-step verification PIN.",!!t.error);
  var l=document.createElement("label");l.textContent="6-digit PIN";var i=document.createElement("input");i.type="text";i.inputMode="numeric";i.autocomplete="off";i.maxLength=6;i.pattern="[0-9]{6}";l.appendChild(document.createElement("br"));l.appendChild(i);extra.appendChild(l);
  var pb=document.createElement("button");pb.type="button";pb.textContent="Register the number";pb.onclick=function(){pb.disabled=true;say("Registering…");post("pin",{id:t.id,pin:i.value}).then(show)};extra.appendChild(pb);break;
 case "failed":case "cancelled":
  var txt=(t.status==="cancelled"?"":"Connecting failed: ")+(t.error||"unknown error")+(t.session_id?" (Meta session "+t.session_id+(t.error_code?", code "+t.error_code:"")+")":"");
  say(txt,true);
  if(t.retryable){var rb=document.createElement("button");rb.type="button";rb.textContent="Try again";rb.onclick=function(){rb.disabled=true;say("Trying again…");post("retry",{id:t.id}).then(show)};extra.appendChild(rb)}
  else busy(false);
  break;
 default:
  say(gotCode?"Connecting your number. This takes up to a minute…":"Finish the steps in Meta's window.");
  if(gotCode||gotEvent)poll=setTimeout(function(){fetch("/account/whatsapp/connect/status?id="+encodeURIComponent(t.id),{credentials:"same-origin"}).then(function(r){return r.json()}).then(show)},2500);
 }
}
window.addEventListener("message",function(e){
 var u;try{u=new URL(e.origin)}catch(_){return}
 if(u.protocol!=="https:"||(u.hostname!=="facebook.com"&&!/\.facebook\.com$/.test(u.hostname)))return;
 var d=e.data;if(typeof d==="string"){try{d=JSON.parse(d)}catch(_){return}}
 if(!d||d.type!=="WA_EMBEDDED_SIGNUP")return;
 var x=d.data||{};gotEvent=true;
 withTry("event",{event:d.event||"",waba_id:x.waba_id||"",phone_number_id:x.phone_number_id||"",business_id:x.business_id||"",
  session_id:x.session_id||"",error_code:x.error_code||"",error_message:x.error_message||"",current_step:x.current_step||""});
});
buttons.forEach(function(btn){btn.addEventListener("click",function(){
 if(!window.FB){say("Meta's window has not loaded yet. Check that nothing blocks facebook.com, then try again.",true);return}
 var mode=btn.getAttribute("data-mode");busy(true);gotCode=false;gotEvent=false;extra.textContent="";say("Finish the steps in Meta's window.");
 started=post("start",{mode:mode,business_name:document.getElementById("bizname").value}).then(function(t){if(!t.id){say(t.error||"Connecting failed.",true);busy(false)}return t});
 var extras=mode==="coexistence"?{setup:{},featureType:"whatsapp_business_app_onboarding",sessionInfoVersion:"3"}:{setup:{}};
 // FB.login runs in the click itself, or the browser blocks Meta's window.
 FB.login(function(resp){
  if(resp&&resp.authResponse&&resp.authResponse.code){gotCode=true;say("Connecting your number. This takes up to a minute…");withTry("code",{code:resp.authResponse.code});return}
  setTimeout(function(){if(!gotEvent){say("Meta's window closed without connecting a number.",true);busy(false)}},1500);
 },{config_id:configID,response_type:"code",override_default_response_type:true,extras:extras});
})});
})()</script>
{{template "appbottom"}}{{end}}`

func init() {
	template.Must(pages.Parse(waSignupTemplates))
}

// ownerWhatsAppStore links a number to one of the account's live apps.
func (s *Site) ownerWhatsAppStore(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PostFormValue("account_id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	app := strings.TrimSpace(r.PostFormValue("app"))
	flash := "The agent now answers from the knowledge only."
	if app != "" {
		flash = "The agent now uses " + app + "'s live store data. Check below which actions it may take."
	}
	switch err := s.platform.SetWhatsAppStore(u.ID, id, app); {
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, platform.ErrNotFound):
		http.NotFound(w, r)
		return
	case errors.Is(err, platform.ErrNoLiveApp):
		flash = "That app is not published yet. Publish it first."
	case err != nil:
		serverError(w, err)
		return
	}
	http.Redirect(w, r, "/account/whatsapp/agent?flash="+url.QueryEscape(flash), http.StatusSeeOther)
}

// ownerWhatsAppStoreActions sets which store actions the agent may take.
func (s *Site) ownerWhatsAppStoreActions(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PostFormValue("account_id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	r.ParseForm()
	if err := s.platform.SetWhatsAppStoreActions(u.ID, id, r.PostForm["action"]); errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		serverError(w, err)
		return
	}
	http.Redirect(w, r, "/account/whatsapp/agent?flash="+url.QueryEscape("Allowed actions saved."), http.StatusSeeOther)
}

// ownerWhatsAppDataStore makes a data app from the agent-data example for a
// business that only wants the agent: tables for services, customers and
// bookings, and tools the agent uses once the app is live and linked.
func (s *Site) ownerWhatsAppDataStore(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	business := ""
	if prof, err := s.platform.AgentProfile(u.ID); err == nil {
		business = prof.BusinessName
	}
	base := appAddress(business)
	if len(base) < 3 || platform.LookalikeName(base) {
		base = "my-agent"
	}
	base = strings.TrimRight(base[:min(len(base), 34)], "-") + "-data"
	var name string
	var err error
	for i := 1; i <= 20; i++ {
		name = base
		if i > 1 {
			name = base + "-" + strconv.Itoa(i)
		}
		if _, _, err = s.platform.CreateCustomized(r.Context(), u.ID, name, "agent-data", platform.Customize{Business: business, ForBusiness: business != ""}); err == nil ||
			!(strings.Contains(err.Error(), "already taken") || strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "reserved")) {
			break
		}
	}
	if err != nil {
		http.Redirect(w, r, "/account/whatsapp/agent?flash="+url.QueryEscape("The data store was not made: "+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/apps/"+name+"?new=agent-data", http.StatusSeeOther)
}
