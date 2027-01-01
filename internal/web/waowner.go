package web

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// The owner's WhatsApp pages: the conversations of the account's connected
// numbers, taking one over from the agent and answering it, and the agent's
// profile, knowledge and on/off switch. Every query passes the signed-in
// account as the tenant, so another account's conversation answers 404.

const (
	waWindowClosedText = "The 24-hour window has closed. WhatsApp only allows template messages now, which Renoxium does not send yet."
	waKnowledgeLimit   = "Knowledge is limited to 30,000 characters. Shorten or delete an entry."
	waAgentOffText     = "The agent is off. Messages are saved here and nothing is sent."
	waAgentOffAutoText = "The agent is off. Messages are saved here and customers get the daily automatic answer."
	waKnowledgeWarning = "Customers can see anything you write here. Do not put private notes, passwords or codes in it."
)

func (s *Site) registerOwnerWhatsApp() {
	s.mux.HandleFunc("GET /account/whatsapp", s.ownerWhatsApp)
	s.mux.HandleFunc("GET /account/whatsapp/{id}", s.ownerWhatsApp)
	s.mux.HandleFunc("POST /account/whatsapp/{id}/mode", s.ownerWhatsAppMode)
	s.mux.HandleFunc("POST /account/whatsapp/{id}/reply", s.ownerWhatsAppReply)
	s.mux.HandleFunc("POST /account/whatsapp/{id}/block", s.ownerWhatsAppBlock)
	s.mux.HandleFunc("POST /account/whatsapp/{id}/delete", s.ownerWhatsAppDeleteContact)
	s.mux.HandleFunc("POST /account/whatsapp/{id}/notes", s.ownerWhatsAppNotes)
	s.mux.HandleFunc("GET /account/whatsapp/agent", s.ownerWhatsAppAgent)
	s.mux.HandleFunc("POST /account/whatsapp/agent/profile", s.ownerWhatsAppProfile)
	s.mux.HandleFunc("POST /account/whatsapp/agent/knowledge", s.ownerWhatsAppKnowledge)
	s.mux.HandleFunc("POST /account/whatsapp/agent/knowledge/{id}/delete", s.ownerWhatsAppKnowledgeDelete)
	s.mux.HandleFunc("POST /account/whatsapp/agent/enabled", s.ownerWhatsAppEnabled)
	s.mux.HandleFunc("POST /account/whatsapp/agent/store", s.ownerWhatsAppStore)
	s.mux.HandleFunc("POST /account/whatsapp/agent/actions", s.ownerWhatsAppStoreActions)
	s.mux.HandleFunc("POST /account/whatsapp/agent/datastore", s.ownerWhatsAppDataStore)
	s.mux.HandleFunc("GET /account/whatsapp/connect", s.ownerWhatsAppConnectPage)
	s.mux.HandleFunc("POST /account/whatsapp/connect/start", s.ownerWhatsAppSignupStart)
	s.mux.HandleFunc("POST /account/whatsapp/connect/code", s.ownerWhatsAppSignupCode)
	s.mux.HandleFunc("POST /account/whatsapp/connect/event", s.ownerWhatsAppSignupEvent)
	s.mux.HandleFunc("POST /account/whatsapp/connect/pick", s.ownerWhatsAppSignupPick)
	s.mux.HandleFunc("POST /account/whatsapp/connect/pin", s.ownerWhatsAppSignupPIN)
	s.mux.HandleFunc("POST /account/whatsapp/connect/retry", s.ownerWhatsAppSignupRetry)
	s.mux.HandleFunc("GET /account/whatsapp/connect/status", s.ownerWhatsAppSignupStatus)
	s.mux.HandleFunc("POST /account/whatsapp/pin", s.ownerWhatsAppShowPIN)
	s.mux.HandleFunc("POST /account/whatsapp/sync", s.ownerWhatsAppSync)
	s.mux.HandleFunc("POST /account/whatsapp/disconnect", s.ownerWhatsAppDisconnect)
}

// waSignupOn reports whether merchants can connect their own number.
func (s *Site) waSignupOn() bool {
	return s.platform.WhatsAppSignupOn() && s.WhatsApp.SignupAppID != "" && s.WhatsApp.SignupConfigID != ""
}

// waOwner is the signed-in account of a WhatsApp page. Not signed in: to
// the sign-in page; no connected number, no kept conversations and no way
// to connect one: 404.
func (s *Site) waOwner(w http.ResponseWriter, r *http.Request) (accounts.User, bool) {
	u, ok := s.currentUser(r)
	if !ok {
		if r.Method == http.MethodGet {
			http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.Path), http.StatusSeeOther)
		} else {
			http.Error(w, "sign in again", http.StatusForbidden)
		}
		return u, false
	}
	if !s.waSignupOn() && !s.platform.TenantHasWhatsAppData(u.ID) {
		http.NotFound(w, r)
		return u, false
	}
	if r.Method == http.MethodPost && !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return u, false
	}
	return u, true
}

// waStoreView is the linked store of one number on the agent page.
type waStoreView struct {
	App   string
	Tools []platform.WAStoreTool
}

// waRow is one conversation in the owner's list.
type waRow struct {
	ID            int64
	Name, Number  string
	Mode          string
	NeedsOwner    bool
	Preview, When string
	LastOut       bool
	CanAnswer     bool
	Closes        string
	ModeLabel     string
	ModeAgent     bool
	DisplayName   string
	Blocked       bool
	OptedOut      bool
}

// waLine is one message in the owner's thread view.
type waLine struct {
	Out          bool
	Author, Meta string
	Text         string
	Status       string
	Bad          bool
}

func waRowOf(c platform.WAConversationRow, now time.Time) waRow {
	row := waRow{ID: c.ID, Name: c.Name, Number: c.Number, Mode: c.Mode, NeedsOwner: c.NeedsOwner, Preview: c.LastText,
		LastOut: c.LastAuthor == "agent" || c.LastAuthor == "owner", ModeAgent: c.Mode != "human", DisplayName: c.Name,
		Blocked: c.Blocked, OptedOut: c.OptedOut}
	if row.DisplayName == "" {
		row.DisplayName = c.Number
	}
	row.ModeLabel = map[bool]string{true: "Agent", false: "You"}[row.ModeAgent]
	if !c.LastAt.IsZero() && c.LastAt.Unix() > 0 {
		row.When = whenText(c.LastAt, now)
	}
	if !c.LastInboundAt.IsZero() && now.Sub(c.LastInboundAt) < whatsapp.ReplyWindow {
		row.CanAnswer = true
		row.Closes = c.LastInboundAt.Add(whatsapp.ReplyWindow).In(dubai).Format("2 Jan 15:04") + " (Dubai time)"
	}
	return row
}

// dubai is the time zone the owner pages show times in.
var dubai = func() *time.Location {
	if l, err := time.LoadLocation("Asia/Dubai"); err == nil {
		return l
	}
	return time.FixedZone("GST", 4*3600)
}()

var waAuthorLabel = map[string]string{"customer": "Customer", "agent": "Agent", "owner": "You"}

func (s *Site) ownerWhatsApp(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	var selectedID int64
	if v := r.PathValue("id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		selectedID = id
	}
	list, err := s.platform.Conversations(u.ID, 300)
	if err != nil {
		serverError(w, err)
		return
	}
	accs, err := s.platform.WhatsAppAccounts(u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(accs) == 0 && len(list) == 0 {
		http.Redirect(w, r, "/account/whatsapp/connect", http.StatusSeeOther)
		return
	}
	now := time.Now()
	data := map[string]any{"Flash": r.URL.Query().Get("flash")}
	var rows []waRow
	for _, c := range list {
		rows = append(rows, waRowOf(c, now))
	}
	if selectedID != 0 {
		c, err := s.platform.Conversation(u.ID, selectedID)
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			serverError(w, err)
			return
		}
		if c.NeedsOwner {
			if err := s.platform.MarkConversationSeen(u.ID, selectedID); err != nil {
				slog.Error("whatsapp conversation seen", "err", err)
			}
			c.NeedsOwner = false
			for i := range rows {
				if rows[i].ID == selectedID {
					rows[i].NeedsOwner = false
				}
			}
		}
		msgs, err := s.platform.ConversationMessages(u.ID, selectedID, 200)
		if err != nil {
			serverError(w, err)
			return
		}
		var lines []waLine
		for _, m := range msgs {
			l := waLine{Out: m.Direction == "out", Author: waAuthorLabel[m.Author], Text: m.Body}
			if l.Author == "" {
				l.Author = m.Author
			}
			if m.Body == "" && m.Kind != "text" {
				l.Text = "(" + m.Kind + ")"
			}
			l.Meta = m.At.In(dubai).Format("2 Jan 15:04")
			if l.Out {
				l.Status = m.Status
				l.Bad = m.Status == "failed" || m.Status == "blocked"
			}
			lines = append(lines, l)
		}
		notes, err := s.platform.ContactNotes(u.ID, selectedID)
		if err != nil {
			serverError(w, err)
			return
		}
		data["Notes"] = notes
		data["NotesMax"] = platform.MaxContactNotes
		sel := waRowOf(c, now)
		data["Selected"] = sel
		data["Messages"] = lines
		data["Blocked"] = r.URL.Query().Get("blocked") == "1"
	}
	data["Rows"] = rows
	data["Disconnected"] = len(accs) == 0
	data["SignupOn"] = s.waSignupOn()
	agentOn := false
	for _, a := range accs {
		agentOn = agentOn || a.AgentEnabled
	}
	data["AgentOn"] = agentOn
	data["WindowClosedText"] = waWindowClosedText
	s.renderOwnerWA(w, r, u, "ownerwa", "WhatsApp", data)
}

func (s *Site) renderOwnerWA(w http.ResponseWriter, r *http.Request, u accounts.User, name, title string, data map[string]any) {
	csrf := s.csrfToken(w, r)
	data["CSRF"] = csrf
	data["AgentOffText"] = waAgentOffText
	if s.platform.WhatsAppAgentOffAnswers(u.ID) {
		data["AgentOffText"] = waAgentOffAutoText
	}
	data["Shell"] = s.ownerShell(u, title, "/account/whatsapp", csrf)
	render(w, http.StatusOK, name, data)
}

// waConversationID reads the {id} of a conversation POST of this account;
// 404 when it is not theirs.
func (s *Site) waConversationID(w http.ResponseWriter, r *http.Request, u accounts.User) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		_, err = s.platform.Conversation(u.ID, id)
	}
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || id == 0 {
			http.NotFound(w, r)
		} else {
			serverError(w, err)
		}
		return 0, false
	}
	return id, true
}

func (s *Site) ownerWhatsAppMode(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	id, ok := s.waConversationID(w, r, u)
	if !ok {
		return
	}
	mode := r.PostFormValue("mode")
	if err := s.platform.SetConversationMode(u.ID, id, mode); err != nil {
		http.Error(w, "unknown mode", http.StatusBadRequest)
		return
	}
	slog.Info("whatsapp conversation mode", "tenant", u.ID, "conversation", id, "mode", mode)
	flash := "The agent answers this conversation again."
	if mode == "human" {
		flash = "You took over: the agent will not answer this conversation until you give it back."
	}
	http.Redirect(w, r, "/account/whatsapp/"+strconv.FormatInt(id, 10)+"?flash="+url.QueryEscape(flash), http.StatusSeeOther)
}

func (s *Site) ownerWhatsAppReply(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	id, ok := s.waConversationID(w, r, u)
	if !ok {
		return
	}
	back := "/account/whatsapp/" + strconv.FormatInt(id, 10)
	text := strings.TrimSpace(r.PostFormValue("text"))
	switch {
	case text == "":
		http.Redirect(w, r, back+"?flash="+url.QueryEscape("Write an answer first."), http.StatusSeeOther)
		return
	case utf8.RuneCountInString(text) > whatsapp.TextMax:
		http.Redirect(w, r, back+"?flash="+url.QueryEscape("The answer is too long (4,096 characters at most)."), http.StatusSeeOther)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	err := s.platform.OwnerReply(ctx, u.ID, id, text)
	switch {
	case errors.Is(err, platform.ErrWindowClosed):
		http.Redirect(w, r, back+"?blocked=1", http.StatusSeeOther)
	case err != nil:
		slog.Error("whatsapp owner reply", "tenant", u.ID, "conversation", id, "err", err)
		http.Redirect(w, r, back+"?flash="+url.QueryEscape("WhatsApp did not take the answer. It is saved in the conversation; try again in a minute."), http.StatusSeeOther)
	default:
		http.Redirect(w, r, back, http.StatusSeeOther)
	}
}

func (s *Site) ownerWhatsAppBlock(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	id, ok := s.waConversationID(w, r, u)
	if !ok {
		return
	}
	blocked := r.PostFormValue("blocked") == "1"
	if err := s.platform.SetContactBlocked(u.ID, id, blocked); err != nil {
		serverError(w, err)
		return
	}
	slog.Info("whatsapp contact blocked", "tenant", u.ID, "conversation", id, "blocked", blocked)
	flash := "Unblocked: the agent answers this customer again."
	if blocked {
		flash = "Blocked: this customer's messages are saved here and never answered."
	}
	http.Redirect(w, r, "/account/whatsapp/"+strconv.FormatInt(id, 10)+"?flash="+url.QueryEscape(flash), http.StatusSeeOther)
}

// ownerWhatsAppDeleteContact deletes a customer's messages when they ask.
func (s *Site) ownerWhatsAppDeleteContact(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	id, ok := s.waConversationID(w, r, u)
	if !ok {
		return
	}
	if r.PostFormValue("confirm") != "1" {
		http.Redirect(w, r, "/account/whatsapp/"+strconv.FormatInt(id, 10)+"?flash="+url.QueryEscape("Tick the box to confirm the deletion."), http.StatusSeeOther)
		return
	}
	if err := s.platform.DeleteWhatsAppContact(u.ID, id); err != nil {
		serverError(w, err)
		return
	}
	slog.Info("whatsapp contact deleted", "tenant", u.ID, "conversation", id)
	http.Redirect(w, r, "/account/whatsapp?flash="+url.QueryEscape("The customer's messages were deleted."), http.StatusSeeOther)
}

// --- the agent's settings ---

type waKnowledgeRow struct {
	ID           int64
	Title, Body  string
	Chars        int
	EditingError bool
}

func (s *Site) ownerWhatsAppAgent(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Get("plan") == "done" && s.Billing.agentReady() && s.apiLimiter.allow("stripe:"+u.ID) {
		// Back from Stripe: read the plan now rather than wait for the webhook.
		if err := s.syncBilling(r.Context(), u.ID); err != nil {
			slog.Error("billing sync", "user", u.ID, "err", err)
		}
	}
	s.renderAgentPage(w, r, u, map[string]any{"Flash": r.URL.Query().Get("flash")})
}

// renderAgentPage shows the agent's settings; extra carries form errors and
// the text the owner typed.
func (s *Site) renderAgentPage(w http.ResponseWriter, r *http.Request, u accounts.User, extra map[string]any) {
	profile, err := s.platform.AgentProfile(u.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		serverError(w, err)
		return
	}
	if p, ok := extra["Profile"].(platform.AgentProfile); ok {
		profile = p
	}
	entries, err := s.platform.Knowledge(u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	used := 0
	var rows []waKnowledgeRow
	for _, e := range entries {
		n := len(e.Title) + len(e.Body)
		used += n
		rows = append(rows, waKnowledgeRow{ID: e.ID, Title: e.Title, Body: e.Body, Chars: n})
	}
	accs, err := s.platform.WhatsAppAccounts(u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	own := map[int64]bool{}
	stores := map[int64]waStoreView{}
	for _, a := range accs {
		own[a.ID] = s.platform.IsOwnWhatsAppNumber(a.PhoneNumberID)
		tools, err := s.platform.WhatsAppStoreTools(u.ID, a.ID)
		if err != nil {
			slog.Warn("whatsapp store tools", "tenant", u.ID, "err", err)
		}
		stores[a.ID] = waStoreView{App: s.platform.WhatsAppStoreApp(u.ID, a.ID), Tools: tools}
	}
	var liveApps []string
	if apps, err := s.platform.Apps(u.ID); err == nil {
		for _, ap := range apps {
			if ap.LiveVersion > 0 {
				liveApps = append(liveApps, ap.App)
			}
		}
	}
	steps := agentSteps{Number: len(accs) > 0, Profile: profile.BusinessName != "", Knowledge: len(rows) > 0}
	for _, a := range accs {
		steps.On = steps.On || a.AgentEnabled
		steps.Store = steps.Store || stores[a.ID].App != ""
	}
	plan, planOK := s.agentPlan(u.ID)
	data := map[string]any{"Profile": profile, "Knowledge": rows, "Used": thousands(used), "Max": thousands(platform.KnowledgeMaxBytes),
		"Accounts": accs, "Warning": waKnowledgeWarning, "SignupOn": s.waSignupOn(), "Own": own,
		"Stores": stores, "LiveApps": liveApps, "Steps": steps, "DoneSteps": steps.count(), "Open": steps.open(),
		"Plan": plan, "PlanOK": planOK, "TrialDays": platform.AgentTrialDays, "TrialReplies": platform.AgentTrialReplies,
		"SetupPrice": platform.AgentSetupPriceAED}
	switch {
	case extra["ProfileError"] != nil:
		data["Open"] = 2
	case extra["KnowledgeError"] != nil || extra["KnowledgeID"] != nil && extra["KnowledgeID"] != int64(0):
		data["Open"] = 3
	}
	for k, v := range extra {
		if k != "Profile" {
			data[k] = v
		}
	}
	s.renderOwnerWA(w, r, u, "ownerwaagent", "WhatsApp agent", data)
}

func (s *Site) ownerWhatsAppProfile(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	p := platform.AgentProfile{TenantID: u.ID, BusinessName: strings.TrimSpace(r.PostFormValue("business_name")),
		Tone: strings.TrimSpace(r.PostFormValue("tone")), Rules: strings.TrimSpace(r.PostFormValue("rules")),
		Languages: strings.TrimSpace(r.PostFormValue("languages")), Fallback: strings.TrimSpace(r.PostFormValue("fallback"))}
	var problem string
	switch {
	case p.BusinessName == "":
		problem = "Write the business name."
	case p.Fallback == "":
		problem = "Write the fallback message: customers get it when the agent cannot answer."
	case len(p.BusinessName) > 200 || len(p.Tone) > 500 || len(p.Languages) > 200 || len(p.Rules) > 5000 || len(p.Fallback) > 1000:
		problem = "One of the fields is too long."
	}
	if problem == "" {
		if err := s.platform.SaveAgentProfile(p); err != nil {
			problem = "The profile was not saved: " + err.Error()
		}
	}
	if problem != "" {
		s.renderAgentPage(w, r, u, map[string]any{"Profile": p, "ProfileError": problem})
		return
	}
	http.Redirect(w, r, "/account/whatsapp/agent?flash="+url.QueryEscape("Profile saved. The agent uses it from the next message."), http.StatusSeeOther)
}

func (s *Site) ownerWhatsAppKnowledge(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	e := platform.KnowledgeEntry{Title: strings.TrimSpace(r.PostFormValue("title")), Body: strings.TrimSpace(r.PostFormValue("body"))}
	if v := r.PostFormValue("id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		e.ID = id
	}
	keep := map[string]any{"KnowledgeID": e.ID, "KnowledgeTitle": e.Title, "KnowledgeBody": e.Body}
	if e.Title == "" || e.Body == "" {
		keep["KnowledgeError"] = "Write a title and the text of the entry."
		s.renderAgentPage(w, r, u, keep)
		return
	}
	_, err := s.platform.SaveKnowledge(u.ID, e)
	switch {
	case errors.Is(err, platform.ErrKnowledgeTooLarge):
		keep["KnowledgeError"] = waKnowledgeLimit
		s.renderAgentPage(w, r, u, keep)
		return
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
		return
	case err != nil:
		serverError(w, err)
		return
	}
	http.Redirect(w, r, "/account/whatsapp/agent?flash="+url.QueryEscape("Knowledge saved.")+"#knowledge", http.StatusSeeOther)
}

func (s *Site) ownerWhatsAppKnowledgeDelete(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.platform.DeleteKnowledge(u.ID, id); errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r) // another account's entry, or one already deleted
		return
	} else if err != nil {
		serverError(w, err)
		return
	}
	http.Redirect(w, r, "/account/whatsapp/agent?flash="+url.QueryEscape("Entry deleted.")+"#knowledge", http.StatusSeeOther)
}

func (s *Site) ownerWhatsAppEnabled(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PostFormValue("account_id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	on := r.PostFormValue("on") == "1"
	trialStarted := false
	if on {
		// Switching the agent on starts the free trial, once; after it, a plan.
		a, err := s.platform.AgentAllowance(u.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		switch {
		case a.Kind == platform.AgentNoPlan:
			if trialStarted, err = s.platform.StartAgentTrial(u.ID); err != nil {
				serverError(w, err)
				return
			}
		case a.Kind == platform.AgentEnded:
			http.Redirect(w, r, "/account/whatsapp/agent?flash="+url.QueryEscape("The free trial has ended. Choose a plan to switch the agent on.")+"#plan", http.StatusSeeOther)
			return
		}
	}
	if err := s.platform.SetWhatsAppAgentEnabled(u.ID, id, on); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		serverError(w, err)
		return
	}
	slog.Info("whatsapp agent switched", "tenant", u.ID, "account", id, "on", on)
	flash := "The agent is on: it answers new messages."
	if trialStarted {
		flash = fmt.Sprintf("The agent is on, and your free trial started: %d days or %d replies, whichever ends first.", platform.AgentTrialDays, platform.AgentTrialReplies)
	}
	if !on {
		flash = waAgentOffText
		if s.platform.WhatsAppAgentOffAnswers(u.ID) {
			flash = waAgentOffAutoText
		}
	}
	http.Redirect(w, r, "/account/whatsapp/agent?flash="+url.QueryEscape(flash), http.StatusSeeOther)
}

const ownerWhatsAppTemplates = `
{{define "wacss"}}<style>` + waCSS + `</style>{{end}}
{{define "walive"}}<script>(function(){
/* New WhatsApp messages appear while the inbox is open: every 10 s (only while the tab is visible)
   the page is fetched again and only the conversation list, the messages and the chat status are
   swapped. The answer being typed, the focus and a scrolled-up message list are kept. */
var busy=false,t;function q(s,r){return(r||document).querySelector(s)}
function swap(s,d){var a=q(s),b=q(s,d);if(!a||!b||a.innerHTML===b.innerHTML)return;if(a.contains(document.activeElement))return;a.innerHTML=b.innerHTML}
function sync(){if(document.hidden||busy)return;busy=true;
fetch(location.href,{credentials:"same-origin",cache:"no-store"}).then(function(r){return r.ok&&!r.redirected?r.text():null}).then(function(h){busy=false;if(!h)return;
var d=new DOMParser().parseFromString(h,"text/html");swap(".walist ul",d);swap(".wachat>.wahead>div",d);swap(".sidenav a[href='/operator/whatsapp']",d);
var m=q("#wamsgs"),n=q("#wamsgs",d);if(m&&n&&m.innerHTML!==n.innerHTML){var end=m.scrollHeight-m.scrollTop-m.clientHeight<80;m.innerHTML=n.innerHTML;if(end)m.scrollTop=m.scrollHeight}
var c=q(".wacompose"),nc=q(".wacompose",d);if(c&&nc&&c.tagName!==nc.tagName){var ta=q("textarea",c);if(!ta||!ta.value)c.replaceWith(nc)}
}).catch(function(){busy=false})}
t=setInterval(sync,10000);document.addEventListener("visibilitychange",sync)})()</script>{{end}}
{{define "ownerwa"}}{{template "owntop" .}}{{template "owncss"}}{{template "wacss"}}<style>
.wa li.bad{background:color-mix(in srgb,var(--bad) 12%,var(--bg))}.wa .st{font-size:11px;margin-inline-start:6px}
.walist .pill.need{background:var(--sun-soft);border-color:transparent}.wahead .modes{display:flex;gap:8px;align-items:center;margin-inline-start:auto}.wahead .modes+form{margin-inline-start:0}
.flash>a{flex:none;white-space:nowrap}.walist .snip{flex:1;min-width:0}.walist .r2 .pill{flex:none}
.wadelete{padding:6px 16px 12px;font-size:13px;color:var(--muted)}.wadelete summary{cursor:pointer}.wadelete label{display:flex;gap:8px;align-items:flex-start;margin:8px 0}.wadelete input{width:auto;margin:2px 0 0}.wadelete button{margin:0}
</style>
<div class="pagehead"><div><h1>WhatsApp</h1><p class="sub">Conversations on your WhatsApp number{{if .AgentOn}}, answered by your agent until you take over{{end}}.</p></div>
<a class="button secondary" href="/account/whatsapp/agent" style="margin:0">Agent settings</a></div>
{{with .Flash}}<p class="flash">{{.}}</p>{{end}}{{if .Disconnected}}<p class="flash bad">No WhatsApp number is connected: these are the conversations you kept.{{if .SignupOn}} <a href="/account/whatsapp/connect">Connect a number</a>{{end}}</p>{{else if not .AgentOn}}<p class="flash bad">{{.AgentOffText}} <a href="/account/whatsapp/agent">Switch it on</a></p>{{end}}
<section class="panel fill wabox{{if .Selected}} picked{{end}}" data-long><div class="walist"><div class="wahead"><h2>Conversations</h2></div>
<ul>{{range .Rows}}<li><a href="/account/whatsapp/{{.ID}}"{{if and $.Selected (eq .ID $.Selected.ID)}} aria-current="true"{{end}}>
<span class="r1"><strong>{{.DisplayName}}</strong><span class="muted">{{.When}}</span></span>{{if .Name}}<span class="ph1">{{.Number}}</span>{{end}}
<span class="r2"><span class="snip">{{if .LastOut}}Reply: {{end}}{{.Preview}}</span>{{if .NeedsOwner}}<span class="pill need">Needs you</span>{{end}}<span class="pill">{{.ModeLabel}}</span></span></a></li>
{{else}}<li class="muted" style="padding:14px">No WhatsApp messages yet.</li>{{end}}</ul></div>
<div class="wachat">{{with .Selected}}<div class="wahead"><a class="waback" href="/account/whatsapp">&larr;</a><div><strong>{{with .Name}}{{.}} · {{end}}{{.Number}}</strong>
<div class="muted">{{if .CanAnswer}}You can answer until {{.Closes}}{{else}}More than 24 hours since their last message: WhatsApp allows no free answer{{end}}</div>
{{if .Blocked}}<span class="pill error">Blocked</span>{{end}}{{if .OptedOut}}<span class="pill">Asked the assistant to stop: only you can answer</span>{{end}}</div>
<form method="post" action="/account/whatsapp/{{.ID}}/block"><input type="hidden" name="csrf" value="{{$.CSRF}}">{{if .Blocked}}<input type="hidden" name="blocked" value="0"><button class="secondary">Unblock</button>{{else}}<input type="hidden" name="blocked" value="1"><button class="secondary">Block</button>{{end}}</form>
<form class="modes" method="post" action="/account/whatsapp/{{.ID}}/mode"><input type="hidden" name="csrf" value="{{$.CSRF}}">{{if .ModeAgent}}<span class="muted">The agent answers</span><input type="hidden" name="mode" value="human"><button class="secondary">Take over</button>{{else}}<span class="muted">You answer</span><input type="hidden" name="mode" value="agent"><button class="secondary">Let the agent answer</button>{{end}}</form></div>
<ul class="wa" id="wamsgs">{{range $.Messages}}<li class="{{if .Out}}out{{else}}in{{end}}{{if .Bad}} bad{{end}}"><span class="meta">{{.Meta}} · {{.Author}}{{with .Status}}<span class="st">{{.}}</span>{{end}}</span>{{.Text}}</li>{{end}}</ul>
{{if $.Blocked}}<p class="flash bad" style="margin:8px 16px">{{$.WindowClosedText}}</p>{{end}}
{{if $.Disconnected}}<p class="wacompose muted">The number is disconnected: answer from WhatsApp itself.</p>
{{else if .CanAnswer}}<form class="wacompose" method="post" action="/account/whatsapp/{{.ID}}/reply"><input type="hidden" name="csrf" value="{{$.CSRF}}">
<textarea name="text" rows="2" maxlength="4096" aria-label="Answer to {{.Number}}" placeholder="Write an answer…" aria-describedby="wa-compose-help" required></textarea><button>Send on WhatsApp</button><p class="muted help" id="wa-compose-help">Sending takes over from the agent. Ctrl+Enter sends.</p></form>
{{else}}<p class="wacompose muted">{{$.WindowClosedText}}</p>{{end}}
<details class="wadelete"><summary>What the agent remembers about {{.DisplayName}} ({{len $.Notes}})</summary>
<p class="muted">Short facts kept for the next conversations, such as a preference or a usual order. The agent writes them; you can add and delete them. They are deleted when the customer asks the agent to stop, and after a year without change.</p>
{{range $.Notes}}<form method="post" action="/account/whatsapp/{{$.Selected.ID}}/notes" class="row"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="delete" value="{{.ID}}"><span>{{.Body}} <span class="muted">· {{.Source}}</span></span><button class="secondary">Delete</button></form>{{end}}
{{if lt (len $.Notes) $.NotesMax}}<form method="post" action="/account/whatsapp/{{.ID}}/notes"><input type="hidden" name="csrf" value="{{$.CSRF}}"><label for="note">Add a note</label><input id="note" name="text" maxlength="300" required placeholder="e.g. Prefers delivery after 6 pm"><button class="secondary">Add</button></form>{{end}}</details>
<details class="wadelete"><summary>Delete this contact's messages</summary><form method="post" action="/account/whatsapp/{{.ID}}/delete"><input type="hidden" name="csrf" value="{{$.CSRF}}">
<label><input type="checkbox" name="confirm" value="1" required> Delete {{.DisplayName}} and all their messages for good, for example because they asked you to.</label><button class="danger">Delete for good</button></form></details>
{{else}}<p class="muted" style="margin:auto">Choose a conversation.</p>{{end}}</div></section>
<script>(function(){var m=document.getElementById("wamsgs");if(m)m.scrollTop=m.scrollHeight;var f=document.querySelector(".wacompose textarea");
if(f)f.addEventListener("keydown",function(e){if(e.key==="Enter"&&(e.ctrlKey||e.metaKey)){e.preventDefault();f.form.requestSubmit()}})})()</script>{{template "walive"}}
{{template "appbottom"}}{{end}}
{{define "ownerwaagent"}}{{template "owntop" .}}{{template "owncss"}}<style>
.kentry{border-top:1px solid var(--line);padding:12px 0}.kentry:first-of-type{border-top:0}.kentry summary{cursor:pointer}.kentry pre{white-space:pre-wrap;font:inherit;margin:6px 0}
.store{padding:8px 0 10px}.store+.store{border-top:1px dashed var(--line)}.store .row{display:flex;gap:8px;align-items:flex-end;flex-wrap:wrap}.store .row label{width:100%;margin:0}.store select{flex:1;margin:0}.store button{margin:0}
.tools{list-style:none;padding:0;margin:8px 0}.tools li{padding:4px 0}.tools input{width:auto;margin:0 4px 0 0}
.disc{font-size:13px;color:var(--muted);padding:0 0 10px}.disc summary{cursor:pointer}.disc label{display:flex;gap:8px;align-items:flex-start;margin:8px 0}.disc input{width:auto;margin:2px 0 0}.disc button{margin:0}
.switch{display:flex;gap:12px;align-items:center;justify-content:space-between;border-top:1px solid var(--line);padding:10px 0}.switch:first-of-type{border-top:0}.switch form{margin:0}.switch button{margin:0}
.agsteps{display:flex;flex-direction:column;gap:10px;max-width:760px}
.agstep{border:1px solid var(--line);border-radius:14px;background:var(--card)}.agstep[open]{border:2px solid var(--fg)}
.agstep>summary{list-style:none;cursor:pointer;display:flex;gap:14px;align-items:center;padding:14px 16px;min-height:44px}.agstep>summary::-webkit-details-marker{display:none}
.agstep .dot{flex:none;width:32px;height:32px;border-radius:50%;display:inline-flex;align-items:center;justify-content:center;font-weight:700;font-size:14px;background:var(--bg);color:var(--muted);border:1px solid var(--line)}
.agstep.done .dot{background:var(--accent-soft);color:#1e6e43;border-color:transparent}.agstep[open] .dot{background:var(--fg);color:var(--bg);border-color:transparent}
.agstep summary strong{display:block;font-size:16px}.agstep summary .muted{font-size:14px}.agstep .body{padding:0 16px 16px 62px}
@media(max-width:600px){.agstep .body{padding:0 14px 14px}}
.switch form{flex:none}.switch button{white-space:nowrap}
.agplan{max-width:760px;margin-bottom:14px}.agplan .meter{margin:10px 0 4px}.agplan .top{display:flex;justify-content:space-between;gap:10px;align-items:center;flex-wrap:wrap}
.agplan .tr{height:10px;border-radius:99px;background:var(--bg);overflow:hidden}.agplan .tr i{display:block;height:100%;background:var(--fg);border-radius:99px}.agplan .warn .tr i{background:var(--bad)}
.agcards{display:grid;gap:12px;grid-template-columns:repeat(auto-fit,minmax(min(100%,13em),1fr));margin-top:12px}
.agcard{border:1px solid var(--line);border-radius:14px;padding:16px;display:flex;flex-direction:column;gap:8px}.agcard.pop{border:2px solid var(--fg)}
.agcard h3{margin:0;font-size:17px;display:flex;justify-content:space-between;gap:8px;align-items:center}.agcard .amt{font-size:28px;font-weight:700;margin:0}.agcard .amt span{font-size:14px;font-weight:400;color:var(--muted)}
.agcard ul{margin:0;padding-inline-start:18px;font-size:14px}.agcard form{margin-top:auto}.agcard button{width:100%;margin:0}
</style>
<div class="pagehead"><div><p data-scrollpage><a href="/account/whatsapp">&larr; Conversations</a></p><h1>WhatsApp agent</h1><p class="sub">{{.DoneSteps}} of 5 steps done.{{if .PlanOK}} {{if eq .Plan.Kind "trial"}}Free trial until {{.Plan.Resets}}.{{else if eq .Plan.Kind "none"}}Switching the agent on starts a {{.TrialDays}}-day free trial.{{end}}{{end}}</p></div></div>
{{with .Flash}}<p class="flash ok">{{.}}</p>{{end}}
{{if .PlanOK}}<section class="panel agplan" id="plan"><div class="top"><div><p class="muted" style="margin:0">Plan</p><h2 style="margin:2px 0 0;font-size:19px">{{.Plan.Name}}{{if .Plan.Price}} · AED {{.Plan.Price}} a month{{end}}</h2></div>
{{if or (eq .Plan.Kind "paid") (eq .Plan.Kind "included")}}<span class="pill live">{{if eq .Plan.Kind "included"}}included{{else if eq .Plan.Status "past_due"}}payment due{{else}}active{{end}}</span>{{else if eq .Plan.Kind "trial"}}<span class="pill plain">trial</span>{{end}}</div>
{{if .Plan.Quota}}<div class="meter{{if .Plan.Warn}} warn{{end}}"><div class="top" style="font-size:15px"><span>Replies {{if eq .Plan.Kind "trial"}}in the trial{{else}}this month{{end}}</span><span><b>{{.Plan.Used}}</b> of {{.Plan.Quota}}</span></div>
<div class="tr" role="progressbar" aria-label="Replies used" aria-valuenow="{{.Plan.Pct}}" aria-valuemin="0" aria-valuemax="100"><i style="width:{{.Plan.Pct}}%"></i></div></div>
<p class="muted" style="margin:4px 0 0">{{if .Plan.Exhausted}}<strong>The replies are used up.</strong> The agent is paused until {{.Plan.Resets}}; new messages wait for you in Conversations.{{else}}{{if eq .Plan.Kind "trial"}}The trial ends on {{.Plan.Resets}} or after {{.TrialReplies}} replies.{{else}}Resets on {{.Plan.Resets}}.{{end}}{{end}}</p>{{end}}
{{if eq .Plan.Kind "ended"}}<p class="flash bad" style="margin:10px 0 0">The free trial or the plan has ended. The agent does not answer until you choose a plan.</p>{{end}}
{{if .Plan.On}}{{if eq .Plan.Kind "paid"}}<form method="post" action="/account/whatsapp/agent/plan" style="margin-top:12px"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="action" value="manage"><button class="secondary">Change or cancel the plan</button></form>
{{else if ne .Plan.Kind "included"}}<div class="agcards">{{range .Plan.Plans}}<div class="agcard{{if .Popular}} pop{{end}}"><h3>{{.Name}}{{if .Popular}} <span class="pill plain">Most popular</span>{{end}}</h3>
<p class="amt">AED {{.PriceText}} <span>a month</span></p><p class="muted" style="margin:0"><strong>{{.RepliesText}} replies a month</strong></p><ul>{{range .Features}}<li>{{.}}</li>{{end}}</ul>
<form method="post" action="/account/whatsapp/agent/plan"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="action" value="subscribe"><input type="hidden" name="plan" value="{{.ID}}"><button{{if not .Popular}} class="secondary"{{end}}>Choose {{.Name}}</button></form></div>{{end}}</div>
<p class="fine" style="margin-top:10px">Paid by card through Stripe; cancel any time. Meta bills its WhatsApp message fees to you directly; your first 1,000 replies a month are free from Meta. Want us to set it up for you? AED {{.SetupPrice}} once: <a href="/support">write to us</a>.</p>{{end}}{{end}}</section>{{end}}
<div class="agsteps">
<details class="agstep{{if .Steps.Number}} done{{end}}" id="numbers"{{if eq .Open 1}} open{{end}}><summary><span class="dot">{{if .Steps.Number}}&#10003;{{else}}1{{end}}</span><span><strong>Connect your number</strong><span class="muted">{{with .Accounts}}{{range $i, $a := .}}{{if $i}}, {{end}}{{with .DisplayNumber}}{{.}}{{else}}Number {{$a.PhoneNumberID}}{{end}}{{end}}{{else}}Your WhatsApp Business number{{end}}</span></span></summary><div class="body">
{{range .Accounts}}<p style="margin:0 0 6px"><strong>{{with .DisplayNumber}}{{.}}{{else}}Number {{.PhoneNumberID}}{{end}}</strong></p>
{{if and (ne .Health "ok") (ne .Health "")}}<p class="flash warn" style="margin:6px 0">Meta warned about this number: {{.Health}} ({{.HealthReason}}, {{.HealthAt.Format "2 Jan 15:04"}} UTC). The agent does not answer until Renoxium FZC clears it; write to developer@renoxium.com.</p>{{end}}
{{if not (index $.Own .ID)}}{{if .Coexistence}}<p class="muted" style="margin:6px 0">Contacts and chat history from the WhatsApp Business app: {{if and .SyncContactsID .SyncHistoryID (ne .SyncContactsID "pending") (ne .SyncHistoryID "pending")}}asked from Meta (request {{.SyncHistoryID}}).{{else}}not synced yet.{{end}}</p>
{{with .SyncError}}<p class="flash warn" style="margin:6px 0">{{.}}</p>{{end}}{{if and .SyncError (or (eq .SyncContactsID "") (eq .SyncHistoryID ""))}}<form method="post" action="/account/whatsapp/sync" style="margin:6px 0"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="account_id" value="{{.ID}}"><button class="secondary">Try the sync again</button></form>{{end}}
{{else}}<form method="post" action="/account/whatsapp/pin" style="margin:6px 0"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="account_id" value="{{.ID}}"><button class="secondary">Show the two-step verification PIN</button></form>{{end}}
<p class="fine" style="margin:6px 0">Meta bills your WhatsApp messages. <a href="https://business.facebook.com/wa/manage/home/" target="_blank" rel="noopener">Add a payment method in WhatsApp Manager</a> if you have not yet.</p>{{end}}
{{if $.SignupOn}}{{if not (index $.Own .ID)}}<details class="disc"><summary>Disconnect this number</summary><form method="post" action="/account/whatsapp/disconnect"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="account_id" value="{{.ID}}">
<label><input type="checkbox" name="confirm" value="1" required> Disconnect {{with .DisplayNumber}}{{.}}{{else}}this number{{end}} from Renoxium. The agent stops answering on it; your conversations stay here.{{if .Coexistence}} The WhatsApp Business app keeps working.{{end}}</label><button class="danger">Disconnect</button></form></details>{{end}}{{end}}
{{else}}<p class="muted">No number is connected. Meta opens a window where you choose your WhatsApp Business number; Meta bills its message fees to you directly.</p>{{end}}
{{if .SignupOn}}<p style="margin:8px 0 0"><a class="button{{if .Accounts}} secondary{{end}}" href="/account/whatsapp/connect">Connect {{if .Accounts}}another{{else}}a{{end}} number</a></p>{{end}}</div></details>
<details class="agstep{{if .Steps.Profile}} done{{end}}" id="profile"{{if eq .Open 2}} open{{end}}><summary><span class="dot">{{if .Steps.Profile}}&#10003;{{else}}2{{end}}</span><span><strong>Your business</strong><span class="muted">{{if .Steps.Profile}}{{.Profile.BusinessName}}{{with .Profile.Languages}} · {{.}}{{end}}{{else}}Name, tone, languages{{end}}</span></span></summary><div class="body">
<form method="post" action="/account/whatsapp/agent/profile"><input type="hidden" name="csrf" value="{{.CSRF}}">
{{with .ProfileError}}<p class="flash bad">{{.}}</p>{{end}}
<label for="bn">Business name</label><input id="bn" name="business_name" value="{{.Profile.BusinessName}}" maxlength="200" required>
<label for="tone">Tone</label><input id="tone" name="tone" value="{{.Profile.Tone}}" maxlength="500" placeholder="friendly, short, plain">
<label for="langs">Languages</label><input id="langs" name="languages" value="{{.Profile.Languages}}" maxlength="200" placeholder="English, Arabic">
<label for="rules">Rules</label><textarea id="rules" name="rules" rows="4" maxlength="5000" placeholder="For example: never promise a delivery time.">{{.Profile.Rules}}</textarea>
<label for="fb">Fallback message</label><textarea id="fb" name="fallback" rows="2" maxlength="1000" required placeholder="Sent when the agent cannot answer.">{{.Profile.Fallback}}</textarea>
<button>Save profile</button></form></div></details>
<details class="agstep{{if .Steps.Knowledge}} done{{end}}" id="knowledge"{{if eq .Open 3}} open{{end}}><summary><span class="dot">{{if .Steps.Knowledge}}&#10003;{{else}}3{{end}}</span><span><strong>What the agent knows</strong><span class="muted">{{.Used}} of {{.Max}} characters used</span></span></summary><div class="body">
<p class="muted" style="margin-top:0">Products, prices and free times come from your live site (step 4). Add here what is not on it: delivery, returns, opening hours.</p>
<p class="flash warn">{{.Warning}}</p>
{{range .Knowledge}}<details class="kentry"><summary><strong>{{.Title}}</strong> <span class="muted">{{.Chars}} characters</span></summary><pre>{{.Body}}</pre>
<form method="post" action="/account/whatsapp/agent/knowledge"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="id" value="{{.ID}}">
<label>Title</label><input name="title" value="{{.Title}}" maxlength="200" required><label>Text</label><textarea name="body" rows="6" required>{{.Body}}</textarea><button class="secondary">Save entry</button></form>
<form method="post" action="/account/whatsapp/agent/knowledge/{{.ID}}/delete"><input type="hidden" name="csrf" value="{{$.CSRF}}"><button class="danger" style="margin-top:8px">Delete entry</button></form></details>
{{else}}<p class="muted">No knowledge yet.</p>{{end}}
<form method="post" action="/account/whatsapp/agent/knowledge" style="margin-top:16px"><h3>{{if .KnowledgeID}}Edit entry{{else}}Add an entry{{end}}</h3><input type="hidden" name="csrf" value="{{.CSRF}}">{{with .KnowledgeID}}<input type="hidden" name="id" value="{{.}}">{{end}}
{{with .KnowledgeError}}<p class="flash bad">{{.}}</p>{{end}}
<label for="kt">Title</label><input id="kt" name="title" value="{{.KnowledgeTitle}}" maxlength="200" required placeholder="Delivery">
<label for="kb">Text</label><textarea id="kb" name="body" rows="6" required placeholder="Delivery is free over AED 100.">{{.KnowledgeBody}}</textarea>
<button>Save entry</button></form></div></details>
<details class="agstep{{if .Steps.Store}} done{{end}}" id="store"{{if eq .Open 4}} open{{end}}><summary><span class="dot">{{if .Steps.Store}}&#10003;{{else}}4{{end}}</span><span><strong>Your site and orders</strong><span class="muted">Link your live site, choose what the agent may do</span></span></summary><div class="body">
{{range $acc := .Accounts}}{{with index $.Stores $acc.ID}}<div class="store">{{if gt (len $.Accounts) 1}}<p style="margin:0 0 6px"><strong>{{with $acc.DisplayNumber}}{{.}}{{else}}Number {{$acc.PhoneNumberID}}{{end}}</strong></p>{{end}}<form class="row" method="post" action="/account/whatsapp/agent/store"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="account_id" value="{{$acc.ID}}">
<label for="store{{$acc.ID}}">Site for live answers</label><select id="store{{$acc.ID}}" name="app"><option value="">None: answer from the knowledge only</option>{{range $.LiveApps}}<option value="{{.}}"{{if eq . (index $.Stores $acc.ID).App}} selected{{end}}>{{.}}</option>{{end}}</select><button class="secondary">Save</button></form>
{{if .App}}{{if .Tools}}<form method="post" action="/account/whatsapp/agent/actions"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="account_id" value="{{$acc.ID}}"><ul class="tools">
{{range .Tools}}<li>{{if .ReadOnly}}<strong>{{.Name}}</strong> <span class="pill">reads only</span> <span class="muted">the agent uses it to answer.</span>{{else}}<label><input type="checkbox" name="action" value="{{.Name}}"{{if .Allowed}} checked{{end}}> <strong>{{.Name}}</strong> <span class="pill">changes the store</span> <span class="muted">let the agent use it; the customer must reply YES first.</span></label>{{end}}<div class="muted">{{.Description}}</div></li>{{end}}</ul>
<button class="secondary">Save allowed actions</button></form>{{else}}<p class="muted">{{.App}} has no tools for assistants, so the agent answers from the knowledge only.</p>{{end}}{{else}}
<form method="post" action="/account/whatsapp/agent/datastore" class="row"><input type="hidden" name="csrf" value="{{$.CSRF}}"><p class="muted">No website? Make a data store for the agent: your services, customers and bookings, kept in an admin panel. The agent then answers from it and takes bookings. Publish it, then choose it above.</p><button class="secondary">Make a data store</button></form>{{end}}</div>{{end}}
{{else}}<p class="muted">Connect a number first (step 1).</p>{{end}}</div></details>
<details class="agstep{{if .Steps.On}} done{{end}}" id="switch"{{if eq .Open 5}} open{{end}}><summary><span class="dot">{{if .Steps.On}}&#10003;{{else}}5{{end}}</span><span><strong>Switch it on</strong><span class="muted">{{if .Steps.On}}The agent answers new messages{{else}}Try it from your own phone first{{end}}</span></span></summary><div class="body">
{{range $acc := .Accounts}}<div class="switch"><div><strong>{{with .DisplayNumber}}{{.}}{{else}}Number {{.PhoneNumberID}}{{end}}</strong><div class="muted">{{if .AgentEnabled}}The agent answers new messages.{{else}}{{$.AgentOffText}}{{end}}</div></div>
<form method="post" action="/account/whatsapp/agent/enabled"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="account_id" value="{{.ID}}">
{{if .AgentEnabled}}<input type="hidden" name="on" value="0"><button class="secondary">Switch off</button>{{else}}<input type="hidden" name="on" value="1"><button>Switch on</button>{{end}}</form></div>
{{else}}<p class="muted">Connect a number first (step 1).</p>{{end}}
{{if .Accounts}}<p class="muted">Send a message to your number from another phone to see how the agent answers. You can take over any conversation in Conversations.</p>{{end}}</div></details>
</div>
{{template "appbottom"}}{{end}}`

// waCSS styles the WhatsApp conversation pages (owner and operator).
const waCSS = `
.watop{display:flex;gap:12px;align-items:center;flex-wrap:wrap;margin-bottom:12px}
.wabox{display:grid;grid-template-columns:minmax(240px,320px) minmax(0,1fr);grid-template-rows:minmax(0,1fr);padding:0;overflow:hidden;font-size:14px;line-height:1.45}
.wahead{display:flex;gap:12px;align-items:center;padding:12px 16px;border-bottom:1px solid var(--line);min-height:58px}.wahead h2{margin:0;font-size:16px}.wahead form{margin-inline-start:auto}.wahead button{margin:0}
.walist{display:flex;flex-direction:column;min-height:0;border-inline-end:1px solid var(--line)}.walist .wahead{flex-direction:column;align-items:flex-start;gap:0;justify-content:center}
.walist ul{list-style:none;margin:0;padding:0;overflow:auto;flex:1 1 0;scrollbar-width:thin}.walist li a{display:block;padding:10px 16px;border-bottom:1px solid var(--line);color:inherit;text-decoration:none}
.walist li a:hover{background:var(--bg)}.walist li a[aria-current]{background:var(--sun-soft)}
.walist .r1,.walist .r2{display:flex;gap:8px;justify-content:space-between;align-items:center}.walist .r1 .muted{font-size:12px;flex:none}
.walist .snip{color:var(--muted);font-size:13px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}.walist .pill{font-size:11px;padding:1px 8px;flex:none}
.wachat{display:flex;flex-direction:column;min-height:0;min-width:0}.waback{display:none;text-decoration:none;font-size:18px}
.wa{list-style:none;margin:0;padding:12px 16px;overflow:auto;flex:1 1 0;display:flex;flex-direction:column;gap:6px;scrollbar-width:thin}
.wa li{padding:6px 10px;border-radius:10px;max-width:min(680px,75%);white-space:pre-wrap;overflow-wrap:anywhere;align-self:flex-start;background:var(--bg)}
.wa li.out{align-self:flex-end;background:#e7f6ec}.wa .meta{display:block;font-size:11.5px;color:var(--muted)}
.wacompose{display:flex;gap:8px;align-items:flex-end;padding:10px 16px;border-top:1px solid var(--line);margin:0}
.wacompose textarea{flex:1;margin:0;min-height:44px;max-height:30vh;resize:vertical;font-size:14px}.wacompose button{margin:0;white-space:nowrap}.wacompose{flex-wrap:wrap}.wacompose .help{width:100%;margin:0;order:3}
.walist .ph1{display:block;font-size:12px;color:var(--muted)}.wahead button{white-space:nowrap}
/* The box has a real height that follows the screen: the list and the messages scroll inside it, the answer box stays in view. */
.appmain>.wabox.fill,.wabox{flex:none!important;height:clamp(460px,calc(100dvh - 250px),980px);min-height:460px!important}
.wachat{overflow:auto;scrollbar-width:thin}.wa{min-height:180px}
.wachat>*{flex-shrink:0}.wachat>.wa{flex:1 1 0}.wachat>.wahead{flex-wrap:wrap;row-gap:8px}.wachat>.wahead>div{flex:1 1 180px;min-width:0}.wachat>.wahead strong{overflow-wrap:anywhere}
.wahead .modes span{white-space:nowrap}.wachat>.wahead>form:not(.modes){margin-inline-start:auto}
@media (max-width:999px){.appmain>.wabox.fill,.wabox{height:clamp(460px,calc(100dvh - 300px),900px)}}
@media (max-width:800px){.appmain>.wabox.fill,.wabox{grid-template-columns:minmax(0,1fr);height:clamp(440px,calc(100dvh - 170px),900px)}.wacompose{flex-direction:column;align-items:stretch}.wahead{flex-wrap:wrap}.wabox.picked .walist,.wabox:not(.picked) .wachat{display:none}.walist{border:0}.waback{display:inline}}
`

func init() {
	template.Must(pages.Parse(ownerWhatsAppTemplates))
}

// ownerWhatsAppNotes adds or deletes a note about a conversation's customer.
func (s *Site) ownerWhatsAppNotes(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	back := "/account/whatsapp/" + strconv.FormatInt(id, 10)
	if del := r.PostFormValue("delete"); del != "" {
		noteID, _ := strconv.ParseInt(del, 10, 64)
		if err := s.platform.DeleteContactNote(u.ID, id, noteID); err != nil {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	if _, err := s.platform.AddContactNote(u.ID, id, r.PostFormValue("text"), "owner"); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, back+"?flash="+url.QueryEscape("Not kept: "+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}
