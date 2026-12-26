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

	"github.com/arif-rachim/renoxium/internal/platform"
)

// A merchant connects their own WhatsApp number with Meta's Embedded
// Signup popup (docs/whatsapp-embedded-signup.md): the page sends the
// popup's code and the number's IDs to /account/whatsapp/connect, and the
// server finishes onboarding.

// waPaymentLink is where a merchant adds a payment method for their
// WhatsApp messages; Meta bills them, not Renoxium.
const waPaymentLink = "https://business.facebook.com/wa/manage/home/"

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
	s.renderOwnerWA(w, r, u, "ownerwaconnect", "Connect WhatsApp", map[string]any{
		"AppID": s.WhatsApp.SignupAppID, "ConfigID": s.WhatsApp.SignupConfigID,
		"BusinessName": profile.BusinessName, "Accounts": accs,
	})
}

// ownerWhatsAppConnect finishes a signup. It answers JSON to the page's
// script: {"redirect": url} or {"error": text}.
func (s *Site) ownerWhatsAppConnect(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	if !s.waSignupOn() {
		http.NotFound(w, r)
		return
	}
	in := platform.WhatsAppConnect{Code: strings.TrimSpace(r.PostFormValue("code")), WABAID: strings.TrimSpace(r.PostFormValue("waba_id")),
		PhoneNumberID: strings.TrimSpace(r.PostFormValue("phone_number_id")),
		Coexistence:   r.PostFormValue("event") == "FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING",
		BusinessName:  strings.TrimSpace(r.PostFormValue("business_name"))}
	if !s.limiter.allow("wa-connect:" + u.ID) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Too many tries. Wait a few minutes, or write to developer@renoxium.com."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	acc, err := s.platform.ConnectWhatsApp(ctx, u.ID, in)
	if err != nil {
		slog.Warn("whatsapp connect failed", "tenant", u.ID, "err", err)
		msg := "Connecting failed: " + err.Error()
		switch {
		case errors.Is(err, platform.ErrNumberTaken):
			msg = "This WhatsApp number is already connected to another Renoxium account."
		case errors.Is(err, platform.ErrOwnNumber):
			msg = "This is Renoxium's own number; it cannot be connected here."
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
		return
	}
	number := acc.DisplayNumber
	if number == "" {
		number = "Your number"
	}
	flash := number + " is connected. Add what your agent should know below, then switch the agent on. " +
		"Meta bills your WhatsApp messages: add a payment method in WhatsApp Manager if you have not yet (" + waPaymentLink + ")."
	writeJSON(w, http.StatusOK, map[string]string{"redirect": "/account/whatsapp/agent?flash=" + url.QueryEscape(flash)})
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
{{define "ownerwaconnect"}}{{template "owntop" .}}{{template "owncss"}}<style>
.steps{margin:0 0 12px;padding-inline-start:20px}.steps li{margin:6px 0}#es-status{min-height:1.5em}
</style>
<div class="pagehead"><div><p data-scrollpage><a href="/account/whatsapp">&larr; WhatsApp</a></p><h1>Connect WhatsApp</h1>
<p class="sub">Connect your business's WhatsApp number, and the agent answers your customers with what you teach it.</p></div></div>
{{range .Accounts}}<p class="flash ok">{{with .DisplayNumber}}{{.}}{{else}}A number{{end}} is already connected. You can connect another one.</p>{{end}}
<section class="panel"><div class="ph"><h2>How it works</h2></div>
<ol class="steps"><li>Meta opens a window where you sign in with Facebook and choose or create your WhatsApp Business account and number.</li>
<li>A number you already use in the WhatsApp Business app keeps working there: your replies from the app show up here, and the agent steps back.</li>
<li>Meta bills your WhatsApp messages directly. Add a payment method in <a href="` + waPaymentLink + `" target="_blank" rel="noopener">WhatsApp Manager</a> after connecting.</li>
<li>The agent starts switched off. You switch it on once it knows your business.</li></ol>
<label for="bizname">Business name</label><input id="bizname" maxlength="200" value="{{.BusinessName}}" placeholder="The name your customers know">
<input type="hidden" id="es-csrf" name="csrf" value="{{.CSRF}}"><p><button id="es-start" type="button">Connect WhatsApp</button></p><p id="es-status" class="muted" role="status"></p></section>
<script async defer crossorigin="anonymous" src="https://connect.facebook.net/en_US/sdk.js"></script>
<script>(function(){
var csrf=document.getElementById("es-csrf").value,appID={{.AppID}},configID={{.ConfigID}};
var code="",info=null,sent=false,status=document.getElementById("es-status"),btn=document.getElementById("es-start");
function say(t,bad){status.textContent=t;status.className=bad?"flash bad":"muted"}
window.fbAsyncInit=function(){FB.init({appId:appID,autoLogAppEvents:true,xfbml:true,version:"v27.0"})};
window.addEventListener("message",function(e){
 if(!/(^|\.)facebook\.com$/.test(new URL(e.origin).hostname))return;
 var d;try{d=JSON.parse(e.data)}catch(_){return}
 if(!d||d.type!=="WA_EMBEDDED_SIGNUP")return;
 if(d.event==="FINISH"||d.event==="FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING"){info={event:d.event,waba_id:(d.data||{}).waba_id||"",phone_number_id:(d.data||{}).phone_number_id||""};send()}
 else if(d.event==="CANCEL"){say("You closed the window before the end. Try again when you are ready.",true);btn.disabled=false}
 else if(d.event==="ERROR"){var x=d.data||{};say("Meta reported a problem: "+(x.error_message||"unknown error")+" (code "+(x.error_code||"?")+", session "+(x.session_id||"?")+"). Write to developer@renoxium.com with these details if it continues.",true);btn.disabled=false}
});
function send(){
 if(sent||!code||!info)return;sent=true;say("Connecting your number. This takes up to a minute…");
 var f=new URLSearchParams({csrf:csrf,code:code,waba_id:info.waba_id,phone_number_id:info.phone_number_id,event:info.event,business_name:document.getElementById("bizname").value});
 fetch("/account/whatsapp/connect",{method:"POST",body:f,credentials:"same-origin"}).then(function(r){return r.json()}).then(function(j){
  if(j.redirect){location.href=j.redirect;return}say(j.error||"Connecting failed.",true);sent=false;code="";info=null;btn.disabled=false
 }).catch(function(){say("Connecting failed: the server did not answer. Try again.",true);sent=false;code="";info=null;btn.disabled=false})
}
btn.addEventListener("click",function(){
 if(!window.FB){say("Meta's window has not loaded yet. Check that nothing blocks facebook.com, then try again.",true);return}
 btn.disabled=true;code="";info=null;sent=false;say("Finish the steps in Meta's window.");
 FB.login(function(resp){
  if(resp&&resp.authResponse&&resp.authResponse.code){code=resp.authResponse.code;send()}
  else if(!info){say("The window closed without connecting a number.",true);btn.disabled=false}
  else{say("Meta did not hand over the connection. Click Finish at the end of Meta's window, then try again.",true);btn.disabled=false}
 },{config_id:configID,response_type:"code",override_default_response_type:true,
   extras:{setup:{},featureType:"whatsapp_business_app_onboarding",sessionInfoVersion:"3"}});
});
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
