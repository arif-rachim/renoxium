package web

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/email"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// The Members page: the owner adds staff (admin panel data only, added at
// once) and invites editors (change, test and maybe publish the app; they
// accept with their own account through an emailed link).

func (s *Site) registerStaff() {
	s.mux.HandleFunc("GET /apps/{app}/members", s.membersPage)
	s.mux.HandleFunc("GET /apps/{app}/staff", s.staffPage)
	s.mux.HandleFunc("POST /apps/{app}/members", s.addMember)
	s.mux.HandleFunc("POST /apps/{app}/staff", s.addMember)
	s.mux.HandleFunc("POST /apps/{app}/members/remove", s.removeMember)
	s.mux.HandleFunc("POST /apps/{app}/staff/remove", s.removeMember)
	s.mux.HandleFunc("POST /apps/{app}/members/publish", s.memberPublish)
	s.mux.HandleFunc("POST /apps/{app}/members/cancel", s.removeMember)
	s.mux.HandleFunc("GET /invite/{token}", s.invitePage)
	s.mux.HandleFunc("POST /invite/{token}", s.acceptInvite)
}

// callerOf is the platform's view of a signed-in account.
func callerOf(u accounts.User) platform.Caller {
	return platform.Caller{UserID: u.ID, Email: u.Email, EmailConfirmed: u.EmailConfirmed}
}

func (s *Site) renderMembers(w http.ResponseWriter, r *http.Request, app string, status int, errText, notice string) {
	members, _ := s.platform.Members(app)
	u0, _ := s.currentUser(r)
	render(w, status, "admin_members", map[string]any{"Shell": s.shell(r, u0, app, "Members", "/apps/"+app+"/members", false), "App": app, "Members": members,
		"Used": len(members), "Limit": s.platform.StaffLimit(app), "CSRF": s.csrfToken(w, r), "Error": errText, "Notice": notice,
		"SeatNote": s.seatNote(app, len(members))})
}

// seatNote tells the owner of a paid work app what the next member costs.
func (s *Site) seatNote(app string, members int) string {
	pl, err := s.platform.AppPlan(app)
	if err != nil || !pl.WorkPaid || pl.Included || s.Billing.PriceWorkSeat == "" {
		return ""
	}
	if members < platform.WorkAppUsers {
		return fmt.Sprintf("%d staff members are included in the work app's price (editors count as staff members); each one more adds AED %d a month, up to %d.",
			platform.WorkAppUsers, platform.WorkSeatPriceAED, platform.WorkAppMaxUsers)
	}
	return fmt.Sprintf("Adding a staff member or editor adds AED %d a month to this app's subscription, charged for the rest of this month now; removing one lowers it.",
		platform.WorkSeatPriceAED)
}

func (s *Site) membersPage(w http.ResponseWriter, r *http.Request) {
	_, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	s.renderMembers(w, r, app, http.StatusOK, "", "")
}

// staffPage is the page's older address, still linked from emails.
func (s *Site) staffPage(w http.ResponseWriter, r *http.Request) {
	s.membersPage(w, r)
}

func (s *Site) addMember(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	addr := r.PostFormValue("email")
	editor := r.PostFormValue("role") == platform.RoleEditor
	var token string
	var err error
	if strings.EqualFold(strings.TrimSpace(addr), u.Email) {
		err = errors.New("you already own this app")
	} else if editor {
		token, err = s.platform.InviteEditor(app, addr, u.ID, r.PostFormValue("may_publish") != "")
	} else {
		err = s.platform.AddStaff(app, addr, u.ID)
	}
	if err != nil {
		s.renderMembers(w, r, app, http.StatusBadRequest, err.Error(), "")
		return
	}
	// A work app pays for each member beyond the included ones.
	if err := s.syncWorkSeats(r.Context(), app); err != nil {
		slog.Error("work app seats", "app", app, "err", err)
		s.platform.RemoveMember(app, addr)
		s.renderMembers(w, r, app, http.StatusServiceUnavailable, "Stripe could not add this staff member or editor to the app's subscription; try again in a minute.", "")
		return
	}
	if editor {
		slog.Info("editor invited", "app", app, "by", u.ID)
		s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "member.invited", "editor "+addr)
		if s.mailLimiter.allow("staff-invite:" + app) {
			s.send(r.Context(), email.Message{To: addr, Tag: "editor_invite", ReplyTo: u.Email, Subject: "Help build " + app + " on Renoxium",
				Text: u.Label() + " invited you to edit " + app + " on Renoxium. An editor can change the app, test it" +
					publishNote(r.PostFormValue("may_publish") != "") + ", and can see and change all of the app's data.\n\n" +
					"Accept within 7 days, signed in to Renoxium with this email address:\n\n" + s.base + "/invite/" + token + "\n\n" +
					"You can also connect your own Claude or ChatGPT to Renoxium and ask it to work on " + app + ".\n"})
		}
	} else {
		slog.Info("staff added", "app", app, "by", u.ID)
		s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "member.invited", "staff "+addr)
		if s.mailLimiter.allow("staff-invite:" + app) {
			s.send(r.Context(), email.Message{To: addr, Tag: "staff_invite", ReplyTo: u.Email, Subject: "You can now help run " + app + " on Renoxium",
				Text: u.Label() + " added you as staff of " + app + ".\n\nSign in or create a Renoxium account with this email address, confirm the address, " +
					"and open:\n\n" + s.base + "/apps/" + app + "\n"})
		}
	}
	http.Redirect(w, r, "/apps/"+app+"/members", http.StatusSeeOther)
}

func publishNote(may bool) string {
	if may {
		return " and publish it"
	}
	return " (the owner publishes it)"
}

func (s *Site) removeMember(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	addr := r.PostFormValue("email")
	m, err := s.platform.Member(app, addr)
	if err == nil {
		if err := s.platform.RemoveMember(app, addr); err != nil {
			serverError(w, err)
			return
		}
		action := "member.removed"
		if m.Status == platform.MemberPending {
			action = "invite.cancelled"
		}
		s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", action, m.Role+" "+m.Email)
	}
	if err := s.syncWorkSeats(r.Context(), app); err != nil {
		slog.Error("work app seats", "app", app, "err", err) // the next change of members tries again
	}
	http.Redirect(w, r, "/apps/"+app+"/members", http.StatusSeeOther)
}

func (s *Site) memberPublish(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	addr, may := r.PostFormValue("email"), r.PostFormValue("may_publish") == "1"
	if err := s.platform.SetMayPublish(app, addr, may); err != nil {
		notFound(w, err)
		return
	}
	s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "member.may_publish", fmt.Sprintf("%s %t", addr, may))
	http.Redirect(w, r, "/apps/"+app+"/members", http.StatusSeeOther)
}

func (s *Site) invitePage(w http.ResponseWriter, r *http.Request) {
	u, signedIn := s.currentUser(r)
	if !signedIn {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
		return
	}
	inv, err := s.platform.InviteOf(r.PathValue("token"))
	if err != nil {
		render(w, http.StatusNotFound, "error", map[string]any{"Signed": true, "Message": "This invitation does not exist or was already used."})
		return
	}
	s.renderInvite(w, r, u, inv, http.StatusOK, "")
}

func (s *Site) renderInvite(w http.ResponseWriter, r *http.Request, u accounts.User, inv platform.Invite, status int, errText string) {
	inviter := inv.InvitedBy
	if iu, err := s.accounts.User(inv.InvitedBy); err == nil {
		inviter = iu.Label()
	}
	if errText == "" {
		switch {
		case inv.Expired:
			errText = platform.ErrInviteExpired.Error()
		case !u.EmailConfirmed || !strings.EqualFold(u.Email, inv.Email):
			errText = "This invitation is for " + inv.Email + ". Sign in with that email address (and confirm it) to accept."
		}
	}
	render(w, status, "invite", map[string]any{"Signed": true, "Invite": inv, "Inviter": inviter, "Token": r.PathValue("token"),
		"CSRF": s.csrfToken(w, r), "Error": errText})
}

func (s *Site) acceptInvite(w http.ResponseWriter, r *http.Request) {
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
	inv, err := s.platform.InviteOf(token)
	if err != nil {
		render(w, http.StatusNotFound, "error", map[string]any{"Signed": true, "Message": "This invitation does not exist or was already used."})
		return
	}
	app, err := s.platform.AcceptInvite(token, callerOf(u))
	if errors.Is(err, platform.ErrNotFound) {
		render(w, http.StatusNotFound, "error", map[string]any{"Signed": true, "Message": "This invitation does not exist or was already used."})
		return
	}
	if err != nil {
		s.renderInvite(w, r, u, inv, http.StatusBadRequest, err.Error())
		return
	}
	slog.Info("editor joined", "app", app, "user", u.ID)
	s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "member.joined", "editor "+inv.Email)
	s.editorJoined(r, app, u)
	http.Redirect(w, r, "/apps/"+app, http.StatusSeeOther)
}
