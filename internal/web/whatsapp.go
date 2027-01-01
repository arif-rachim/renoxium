package web

import (
	"context"
	"crypto/subtle"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/email"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// WhatsAppInbox receives what people send to Renoxium's own WhatsApp number
// (the sender of sign-in codes and owner notices) through Meta's webhook.
// Each person gets one automatic answer a day, the operator gets an email,
// and answers are written in the operator panel (/operator/whatsapp).
type WhatsAppInbox struct {
	// VerifyToken is the token typed into Meta's webhook settings; Meta
	// sends it back once to check the callback URL.
	VerifyToken string
	// AppSecret is the Meta app's secret, which signs every delivery.
	AppSecret string
	// PhoneNumberID, when set, ignores messages to other numbers of the
	// same WhatsApp account.
	PhoneNumberID string
	// Replier sends answers. Nil: nothing is answered on WhatsApp.
	Replier interface {
		SendText(ctx context.Context, phone, text string) error
	}
	// AutoReply is the automatic answer; empty uses defaultAutoReply.
	AutoReply string
	// Account lists and changes the WhatsApp Business Account's numbers,
	// templates and webhook subscription. Nil: the page says it is off.
	Account WhatsAppAccount
	// AppID is the Meta app's ID, to tell whether it is subscribed.
	AppID string
	// SignupAppID and SignupConfigID launch Embedded Signup, with which a
	// merchant connects their own number (WHATSAPP_APP_ID and
	// WHATSAPP_ES_CONFIG_ID). Empty: merchants cannot connect numbers.
	SignupAppID, SignupConfigID string
	// SignupVersion is the Graph API version of FB.init (default v27.0).
	SignupVersion string
}

func (s *Site) registerWhatsApp() {
	s.mux.HandleFunc("GET /whatsapp/webhook", s.whatsappVerify)
	s.mux.HandleFunc("POST /whatsapp/webhook", s.whatsappWebhook)
	s.mux.HandleFunc("GET /operator/whatsapp", s.operatorWhatsApp)
	s.mux.HandleFunc("POST /operator/whatsapp/reply", s.operatorWhatsAppReply)
	s.mux.HandleFunc("POST /operator/whatsapp/handled", s.operatorWhatsAppHandled)
	s.mux.HandleFunc("GET /operator/whatsapp/count", s.operatorWhatsAppCount)
	s.registerWhatsAppAccount()
	// A number connected to the agent with the agent off (or no model, or no
	// profile) still gets the automatic answer, and the operator is told.
	s.platform.SetWhatsAppAgentOff(platform.WhatsAppAgentOff{AutoReply: s.autoReply,
		Notify: func(ctx context.Context, phone, name, text string) {
			s.forwardWhatsApp(ctx, whatsapp.Incoming{From: phone, Name: name, Text: text},
				"The WhatsApp agent is off (or has no model or profile), so only the daily automatic answer went out. "+
					"The message is stored with the agent's conversations; switch the agent on to answer it.")
		}})
}

// operatorWhatsAppCount answers the side menu, which asks every minute how
// many incoming messages wait for an answer.
func (s *Site) operatorWhatsAppCount(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.operator(w, r); !ok {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintf(w, `{"unhandled":%d}`, s.platform.WhatsAppUnhandled())
}

// whatsappForwardsPerHour caps the operator emails one number can cause.
const whatsappForwardsPerHour = 5

func (s *Site) autoReply() string {
	if t := strings.TrimSpace(s.WhatsApp.AutoReply); t != "" {
		return t
	}
	// Sent once a day per number while the agent is off, so it covers
	// every message that follows it that day too.
	return "Hi, thanks for messaging Renoxium! Renoxium builds websites and online stores for small businesses, " +
		"just by chatting with AI.\n\n" +
		"Ask us anything here: our team reads every message and replies in this chat, usually within one working day.\n\n" +
		"More about Renoxium: " + s.base
}

// whatsappVerify answers Meta's check of the callback URL.
func (s *Site) whatsappVerify(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	token := s.WhatsApp.VerifyToken
	if token == "" || q.Get("hub.mode") != "subscribe" ||
		subtle.ConstantTimeCompare([]byte(q.Get("hub.verify_token")), []byte(token)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, q.Get("hub.challenge"))
}

// whatsappWebhook receives messages and delivery updates. Only signed
// deliveries are read. It answers at once; replies and emails go out after.
func (s *Site) whatsappWebhook(w http.ResponseWriter, r *http.Request) {
	if s.WhatsApp.AppSecret == "" {
		http.Error(w, "whatsapp webhooks are not configured", http.StatusServiceUnavailable)
		return
	}
	// History chunks from the WhatsApp Business app can be larger than a
	// message webhook.
	payload, err := readLimited(w, r, 8<<20)
	if err != nil {
		return
	}
	if !whatsapp.VerifySignature(payload, r.Header.Get("X-Hub-Signature-256"), s.WhatsApp.AppSecret) {
		s.platform.CountWebhookSignatureFailure()
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}
	ev, err := whatsapp.ParseWebhook(payload)
	if err != nil {
		// Signed but not understood: acknowledge, or Meta retries it for days.
		slog.Warn("whatsapp webhook not understood", "err", err)
		s.platform.CountWebhookUnreadable()
		w.WriteHeader(http.StatusOK)
		return
	}
	for _, st := range ev.Statuses {
		var errText string
		if st.Status == "failed" {
			for _, e := range st.Errors {
				slog.Warn("whatsapp message not delivered", "to", st.To, "id", st.ID, "code", e.Code, "title", e.Title, "details", e.Details)
			}
			if len(st.Errors) > 0 {
				var parts []string
				for _, t := range []string{st.Errors[0].Title, st.Errors[0].Details} {
					if t = strings.TrimSpace(t); t != "" {
						parts = append(parts, t)
					}
				}
				errText = strings.Join(parts, ": ")
			}
		}
		if err := s.platform.UpdateMessageStatus(st.ID, st.Status, errText); err != nil {
			slog.Error("store whatsapp status", "id", st.ID, "err", err)
			s.platform.CountWebhookError()
			http.Error(w, "try again", http.StatusInternalServerError)
			return
		}
	}
	// Messages the merchant sent from the WhatsApp Business app on a
	// coexistence number: stored as theirs, the agent steps back.
	for _, e := range ev.Echoes {
		if _, err := s.platform.ApplyWhatsAppEcho(e); err != nil {
			slog.Error("store whatsapp echo", "id", e.ID, "err", err)
			s.platform.CountWebhookError()
			http.Error(w, "try again", http.StatusInternalServerError)
			return
		}
	}
	// Chat history and contacts of a coexistence number, sent once after
	// connecting: stored for the owner, never answered.
	for _, h := range ev.History {
		n, err := s.platform.ApplyWhatsAppHistory(h)
		if err != nil {
			slog.Error("store whatsapp history", "phone_number_id", h.PhoneNumberID, "err", err)
			s.platform.CountWebhookError()
			http.Error(w, "try again", http.StatusInternalServerError)
			return
		}
		slog.Info("whatsapp history received", "phone_number_id", h.PhoneNumberID, "phase", h.Phase, "chunk", h.Chunk, "progress", h.Progress, "new", n, "error_code", h.ErrorCode)
	}
	for _, c := range ev.Contacts {
		n, err := s.platform.ApplyWhatsAppContacts(c)
		if err != nil {
			slog.Error("store whatsapp contacts", "phone_number_id", c.PhoneNumberID, "err", err)
			s.platform.CountWebhookError()
			http.Error(w, "try again", http.StatusInternalServerError)
			return
		}
		slog.Info("whatsapp contacts received", "phone_number_id", c.PhoneNumberID, "stored", n)
	}
	// Meta's warnings about a number or the account: health, for the agent
	// and the monitor. A failure here is logged, never retried by Meta.
	for _, q := range ev.Quality {
		slog.Warn("whatsapp number quality update", "display_phone", q.DisplayPhone, "event", q.Event, "limit", q.Limit)
		s.platform.CountWhatsAppHealthEvent()
		if _, err := s.platform.ApplyWhatsAppQuality(q); err != nil {
			slog.Error("whatsapp quality update", "err", err)
		}
	}
	for _, u := range ev.AccountUpdates {
		slog.Warn("whatsapp account update", "waba", u.WABAID, "event", u.Event, "reason", u.Reason)
		s.platform.CountWhatsAppHealthEvent()
		if err := s.platform.ApplyWhatsAppAccountUpdate(u); err != nil {
			slog.Error("whatsapp account update", "err", err)
		}
	}
	var fresh []whatsapp.Incoming
	for _, m := range ev.Messages {
		// Sign-in messages ("Continue with WhatsApp") are answered here and
		// never stored as a conversation or shown to the agent.
		if s.takeWhatsAppSignIn(r.Context(), m) {
			continue
		}
		// Numbers connected to the agent go to their tenant's queue.
		acc, agent, err := s.platform.WhatsAppAccountByNumber(m.PhoneNumberID)
		if err != nil {
			slog.Error("find whatsapp account", "err", err)
			s.platform.CountWebhookError()
			http.Error(w, "try again", http.StatusInternalServerError)
			return
		}
		if agent && !acc.FromWABA(m.WABAID) {
			// A connected number named under another WhatsApp Business
			// account: not this tenant's, so no tenant gets it.
			slog.Warn("whatsapp message for a number of another WhatsApp Business account, dropped", "phone_number_id", m.PhoneNumberID)
			continue
		}
		if agent {
			_, conversationID, isNew, err := s.platform.RecordInboundAndEnqueue(acc, m, "reply")
			if err != nil {
				slog.Error("store whatsapp agent message", "err", err)
				s.platform.CountWebhookError()
				http.Error(w, "try again", http.StatusInternalServerError)
				return
			}
			if isNew {
				slog.Info("whatsapp agent message received", "tenant", acc.TenantID, "conversation", conversationID, "type", m.Type)
			}
			continue
		}
		if s.WhatsApp.PhoneNumberID != "" && m.PhoneNumberID != s.WhatsApp.PhoneNumberID {
			slog.Warn("whatsapp message for unknown number", "phone_number_id", m.PhoneNumberID)
			continue
		}
		isNew, err := s.platform.RecordWhatsAppMessage(m)
		if err != nil {
			slog.Error("store whatsapp message", "err", err)
			s.platform.CountWebhookError()
			http.Error(w, "try again", http.StatusInternalServerError)
			return
		}
		if isNew {
			slog.Info("whatsapp message received", "from", m.From, "type", m.Type)
			fresh = append(fresh, m)
		}
	}
	w.WriteHeader(http.StatusOK)
	if len(fresh) == 0 {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		for _, m := range fresh {
			s.answerWhatsApp(ctx, m)
		}
	}()
}

// answerWhatsApp sends the day's automatic answer and tells the operator.
func (s *Site) answerWhatsApp(ctx context.Context, m whatsapp.Incoming) {
	if s.WhatsApp.Replier != nil && !s.platform.WhatsAppAutoReplied(m.From, 24*time.Hour) {
		text := s.autoReply()
		sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := s.WhatsApp.Replier.SendText(sctx, m.From, text)
		cancel()
		if err != nil {
			slog.Error("whatsapp automatic answer", "to", m.From, "err", err)
		} else if err := s.platform.RecordWhatsAppReply(m.From, text, true); err != nil {
			slog.Error("store whatsapp answer", "err", err)
		}
	}
	s.forwardWhatsApp(ctx, m, "Answer within 24 hours in the operator panel: "+s.base+"/operator/whatsapp")
}

// forwardWhatsApp emails the operator a message nobody answered, at most
// whatsappForwardsPerHour an hour per number.
func (s *Site) forwardWhatsApp(ctx context.Context, m whatsapp.Incoming, next string) {
	if s.AbuseEmail == "" || !s.waForwardLimiter.allow(m.From) {
		return
	}
	who := m.From
	if m.Name != "" {
		who = m.Name + " (" + m.From + ")"
	}
	s.send(ctx, email.Message{To: s.AbuseEmail, Tag: "whatsapp_message", Subject: "WhatsApp from " + who,
		Text: who + " wrote to Renoxium's WhatsApp number:\n\n" + m.Text + "\n\n" + next + "\n"})
}

// waThread is one person's messages, oldest first.
type waThread struct {
	Phone     string
	Anchor    string // the number without "+", for links to the thread
	Name      string
	Messages  []platform.WhatsAppMessage
	Last      time.Time
	Open      int  // messages not yet handled
	CanAnswer bool // within the 24-hour window
	Closes    string
	Preview   string // the last message, shortened, for the list
	LastOut   bool   // the last message is ours
	When      string // when the last message came, for the list
}

func (s *Site) operatorWhatsApp(w http.ResponseWriter, r *http.Request) {
	op, ok := s.operator(w, r)
	if !ok {
		return
	}
	msgs, err := s.platform.WhatsAppInbox(500)
	if err != nil {
		serverError(w, err)
		return
	}
	byPhone := map[string]*waThread{}
	var threads []*waThread
	now := time.Now()
	for _, m := range msgs { // newest first
		t := byPhone[m.Phone]
		if t == nil {
			t = &waThread{Phone: m.Phone, Anchor: strings.TrimPrefix(m.Phone, "+"), Last: m.At, LastOut: m.Outgoing,
				Preview: shorten(strings.Join(strings.Fields(m.Text), " "), 90), When: whenText(m.At, now)}
			byPhone[m.Phone] = t
			threads = append(threads, t)
		}
		t.Messages = append([]platform.WhatsAppMessage{m}, t.Messages...)
		if !m.Outgoing {
			if t.Name == "" {
				t.Name = m.Name
			}
			if !m.Handled {
				t.Open++
			}
			if !t.CanAnswer && now.Sub(m.At) < whatsapp.ReplyWindow {
				t.CanAnswer = true
				t.Closes = m.At.Add(whatsapp.ReplyWindow).Format("2 Jan 15:04 UTC")
			}
		}
	}
	// Threads waiting for an answer first, then the latest.
	sort.SliceStable(threads, func(i, j int) bool { return threads[i].Open > 0 && threads[j].Open == 0 })
	// The conversation shown: the one asked for, else the first in the list.
	pick := r.URL.Query().Get("t")
	var selected *waThread
	for _, t := range threads {
		if t.Anchor == pick {
			selected = t
		}
	}
	if selected == nil && len(threads) > 0 {
		selected = threads[0]
	}
	csrf := s.csrfToken(w, r)
	render(w, http.StatusOK, "operator", map[string]any{"Tab": "whatsapp", "CSRF": csrf,
		"Threads": threads, "Selected": selected, "Picked": pick != "" && selected != nil && selected.Anchor == pick, "CanSend": s.WhatsApp.Replier != nil, "Webhook": s.WhatsApp.AppSecret != "",
		"WebhookURL": s.base + "/whatsapp/webhook", "Flash": r.URL.Query().Get("flash"),
		"Shell": s.ownerShell(op, "WhatsApp", "/operator/whatsapp", csrf)})
}

func (s *Site) operatorWhatsAppReply(w http.ResponseWriter, r *http.Request) {
	op, ok := s.operator(w, r)
	if !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	phone, text := r.PostFormValue("phone"), strings.TrimSpace(r.PostFormValue("text"))
	back := func(flash string) {
		http.Redirect(w, r, "/operator/whatsapp?t="+url.QueryEscape(strings.TrimPrefix(phone, "+"))+"&flash="+url.QueryEscape(flash), http.StatusSeeOther)
	}
	switch {
	case s.WhatsApp.Replier == nil:
		back("WhatsApp is not configured on this server.")
		return
	case text == "":
		back("Write an answer first.")
		return
	case len(text) > 4000:
		back("The answer is too long (4,000 characters at most).")
		return
	case time.Since(s.platform.WhatsAppLastIncoming(phone)) >= whatsapp.ReplyWindow:
		back("More than 24 hours have passed since their last message, so WhatsApp does not allow a free answer. Contact them another way.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := s.WhatsApp.Replier.SendText(ctx, phone, text); err != nil {
		slog.Error("whatsapp answer", "to", phone, "err", err)
		back("WhatsApp did not accept the answer: " + err.Error())
		return
	}
	if err := s.platform.RecordWhatsAppReply(phone, text, false); err != nil {
		slog.Error("store whatsapp answer", "err", err)
	}
	slog.Info("operator answered on whatsapp", "operator", op.Email, "to", phone)
	back("Sent.")
}

func (s *Site) operatorWhatsAppHandled(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.operator(w, r); !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	phone := r.PostFormValue("phone")
	if err := s.platform.HandleWhatsAppThread(phone); err != nil {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/operator/whatsapp?t="+url.QueryEscape(strings.TrimPrefix(phone, "+")), http.StatusSeeOther)
}

// shorten cuts text to n characters, with an ellipsis.
func shorten(text string, n int) string {
	if r := []rune(text); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return text
}

// whenText is a message time for the list: the clock today, else the date.
func whenText(at, now time.Time) string {
	at, now = at.UTC(), now.UTC()
	if at.YearDay() == now.YearDay() && at.Year() == now.Year() {
		return at.Format("15:04")
	}
	return at.Format("2 Jan")
}
