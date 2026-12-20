package web

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/arif-rachim/renoxium/internal/email"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// Transferring an app to one of its editors: the owner offers it here,
// typing the app's name to confirm; the editor accepts through an emailed link.
func (s *Site) registerTransfer() {
	s.mux.HandleFunc("GET /apps/{app}/transfer", s.transferPage)
	s.mux.HandleFunc("POST /apps/{app}/transfer", s.transferAction)
	s.mux.HandleFunc("GET /transfer/{token}", s.transferOfferPage)
	s.mux.HandleFunc("POST /transfer/{token}", s.acceptTransfer)
}

func (s *Site) renderTransfer(w http.ResponseWriter, r *http.Request, app string, status int, errText, notice string) {
	u, _ := s.currentUser(r)
	members, _ := s.platform.Members(app)
	var editors []string
	for _, m := range members {
		if m.Role == platform.RoleEditor && m.Status == platform.MemberActive {
			editors = append(editors, m.Email)
		}
	}
	data := map[string]any{"Shell": s.shell(r, u, app, "Transfer app", "/apps/"+app+"/transfer", false), "App": app, "Editors": editors,
		"CSRF": s.csrfToken(w, r), "Error": errText, "Notice": notice}
	if t, err := s.platform.PendingTransfer(app); err == nil {
		data["Pending"] = t
	}
	render(w, status, "admin_transfer", data)
}

func (s *Site) transferPage(w http.ResponseWriter, r *http.Request) {
	if _, app, ok := s.owner(w, r); ok {
		s.renderTransfer(w, r, app, http.StatusOK, "", "")
	}
}

func (s *Site) transferAction(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	if r.PostFormValue("action") == "cancel" {
		s.platform.CancelTransfer(app)
		s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "transfer.cancelled", "")
		http.Redirect(w, r, "/apps/"+app+"/transfer", http.StatusSeeOther)
		return
	}
	if strings.TrimSpace(r.PostFormValue("confirm")) != app {
		s.renderTransfer(w, r, app, http.StatusBadRequest, "Type the app's name exactly to confirm.", "")
		return
	}
	to := strings.ToLower(strings.TrimSpace(r.PostFormValue("to")))
	token, err := s.platform.StartTransfer(app, u.ID, to)
	if err != nil {
		s.renderTransfer(w, r, app, http.StatusBadRequest, err.Error(), "")
		return
	}
	slog.Info("transfer offered", "app", app, "by", u.ID)
	s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "transfer.started", "to "+to)
	s.send(r.Context(), email.Message{To: to, Tag: "transfer_offer", ReplyTo: u.Email, Subject: u.Label() + " wants to hand " + app + " to you on Renoxium",
		Text: u.Label() + " offers you " + app + " on Renoxium: you would become its owner, with its payments, plan, domain and members, and " +
			u.Label() + " would stay on as an editor.\n\nSee the details and accept within 7 days, signed in to Renoxium:\n\n" + s.base + "/transfer/" + token + "\n"})
	s.renderTransfer(w, r, app, http.StatusOK, "", "Offer sent to "+to+". The app moves when they accept.")
}

func (s *Site) transferOfferPage(w http.ResponseWriter, r *http.Request) {
	u, signedIn := s.currentUser(r)
	if !signedIn {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
		return
	}
	t, err := s.platform.TransferOf(r.PathValue("token"))
	if err != nil {
		render(w, http.StatusNotFound, "error", map[string]any{"Signed": true, "Message": "This offer does not exist or was already used."})
		return
	}
	errText := ""
	switch {
	case t.Expired:
		errText = "This offer expired: ask the app's owner to offer it again."
	case t.ToUser != u.ID:
		errText = "This offer is for " + t.ToEmail + ". Sign in with that account to accept."
	}
	s.renderTransferOffer(w, r, t, http.StatusOK, errText)
}

func (s *Site) renderTransferOffer(w http.ResponseWriter, r *http.Request, t platform.Transfer, status int, errText string) {
	from := t.ByUser
	if fu, err := s.accounts.User(t.ByUser); err == nil {
		from = fu.Label()
	}
	data := map[string]any{"Signed": true, "Transfer": t, "From": from, "Token": r.PathValue("token"), "CSRF": s.csrfToken(w, r), "Error": errText}
	if pa, err := s.platform.PaymentAccount(t.App); err == nil && pa.StripeAccount != "" {
		data["HasPayments"] = true
	}
	if d, err := s.platform.CustomDomain(t.App); err == nil && d != nil {
		data["HasDomain"] = true
	}
	render(w, status, "transfer_offer", data)
}

func (s *Site) acceptTransfer(w http.ResponseWriter, r *http.Request) {
	u, signedIn := s.currentUser(r)
	if !signedIn {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	token := r.PathValue("token")
	t, err := s.platform.TransferOf(token)
	if err != nil {
		render(w, http.StatusNotFound, "error", map[string]any{"Signed": true, "Message": "This offer does not exist or was already used."})
		return
	}
	old, _ := s.ownerAccount(t.App)
	oldEmail := ""
	if old.EmailConfirmed {
		oldEmail = old.Email
	}
	app, err := s.platform.AcceptTransfer(token, callerOf(u), oldEmail)
	if errors.Is(err, platform.ErrNotFound) {
		render(w, http.StatusNotFound, "error", map[string]any{"Signed": true, "Message": "This offer does not exist or was already used."})
		return
	}
	if err != nil {
		s.renderTransferOffer(w, r, t, http.StatusBadRequest, err.Error())
		return
	}
	slog.Info("app transferred", "app", app, "to", u.ID)
	s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "transfer.accepted", "new owner "+u.Label())
	if oldEmail != "" {
		s.send(r.Context(), email.Message{To: oldEmail, Tag: "transfer_done", ReplyTo: u.Email, Subject: u.Label() + " now owns " + app,
			Text: u.Label() + " accepted your offer and now owns " + app + " on Renoxium. You stay on as an editor who may publish:\n\n" + s.base + "/apps/" + app + "\n"})
	}
	http.Redirect(w, r, "/apps/"+app, http.StatusSeeOther)
}
