package web

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/email"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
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
	s.mux.HandleFunc("POST /apps/{app}/members/link", s.memberLink)
	s.mux.HandleFunc("GET /invite/{token}", s.invitePage)
	s.mux.HandleFunc("POST /invite/{token}", s.acceptInvite)
}

// callerOf is the platform's view of a signed-in account.
func callerOf(u accounts.User) platform.Caller {
	return platform.Caller{UserID: u.ID, Email: u.Email, EmailConfirmed: u.EmailConfirmed, Phone: u.Phone}
}

// inviteShare is the invitation link the owner just made, shown once on
// the Members page to copy or send on WhatsApp.
type inviteShare struct {
	Contact, Role, Link string
	IsPhone, Emailed    bool
	WhatsApp            string // wa.me link that opens the owner's WhatsApp with the message
}

// newShare builds the share box for contact's invitation token.
func (s *Site) newShare(app, contact, role, token string, emailed bool) *inviteShare {
	sh := &inviteShare{Contact: contact, Role: role, Link: s.base + "/invite/" + token, IsPhone: strings.HasPrefix(contact, "+"), Emailed: emailed}
	what := "help run " + app + " on Renoxium as staff"
	if role == platform.RoleEditor {
		what = "help build " + app + " on Renoxium as an editor"
	}
	msg := fmt.Sprintf("Hi! I'm inviting you to %s. Open this link to join (it works for 7 days):\n%s", what, sh.Link)
	if sh.IsPhone {
		sh.WhatsApp = "https://wa.me/" + strings.TrimPrefix(contact, "+") + "?text=" + strings.ReplaceAll(url.QueryEscape(msg), "+", "%20")
	} else {
		sh.WhatsApp = "https://wa.me/?text=" + strings.ReplaceAll(url.QueryEscape(msg), "+", "%20")
	}
	return sh
}

// sharedInvite is an inviteShare waiting for its owner's next page view.
type sharedInvite struct {
	owner, app string
	share      *inviteShare
	until      time.Time
}

// showShare keeps share for owner and redirects to the Members page, which
// shows it (Post/Redirect/Get, so a reload does not invite again).
func (s *Site) showShare(w http.ResponseWriter, r *http.Request, owner, app string, share *inviteShare) {
	b := make([]byte, 12)
	rand.Read(b)
	id := hex.EncodeToString(b)
	now := time.Now()
	s.invShares.Range(func(k, v any) bool {
		if now.After(v.(sharedInvite).until) {
			s.invShares.Delete(k)
		}
		return true
	})
	s.invShares.Store(id, sharedInvite{owner: owner, app: app, share: share, until: now.Add(15 * time.Minute)})
	http.Redirect(w, r, "/apps/"+app+"/members?shared="+id+"#invite-share", http.StatusSeeOther)
}

// takeShare returns the share kept under r's "shared" query for owner.
func (s *Site) takeShare(r *http.Request, owner, app string) *inviteShare {
	id := r.URL.Query().Get("shared")
	if id == "" {
		return nil
	}
	v, ok := s.invShares.Load(id)
	if !ok {
		return nil
	}
	si := v.(sharedInvite)
	if si.owner != owner || si.app != app || time.Now().After(si.until) {
		return nil
	}
	return si.share
}

func (s *Site) renderMembers(w http.ResponseWriter, r *http.Request, app string, status int, errText, notice string) {
	s.renderMembersShare(w, r, app, status, errText, notice, nil)
}

func (s *Site) renderMembersShare(w http.ResponseWriter, r *http.Request, app string, status int, errText, notice string, share *inviteShare) {
	members, _ := s.platform.Members(app)
	u0, _ := s.currentUser(r)
	field := s.identField("m", r, "whatsapp")
	field.Group = "Add by"
	field.EmailHelp = "They get the invitation by email."
	field.PhoneHelp = "You send them the invitation on WhatsApp."
	render(w, status, "admin_members", map[string]any{"Shell": s.shell(r, u0, app, "Members", "/apps/"+app+"/members", false), "App": app, "Members": members,
		"Used": len(members), "Limit": s.platform.StaffLimit(app), "Over": max(len(members)-s.platform.StaffLimit(app), 0), "CSRF": s.csrfToken(w, r), "Error": errText, "Notice": notice,
		"SeatNote": s.seatNote(app, len(members)), "Field": field, "Share": share})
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
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	s.renderMembersShare(w, r, app, http.StatusOK, "", "", s.takeShare(r, u.ID, app))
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
	addr := strings.TrimSpace(s.formIdent(r))
	if addr == "" && r.PostFormValue("method") == "" {
		addr = strings.TrimSpace(r.PostFormValue("email"))
	}
	if !strings.Contains(addr, "@") {
		if n, ok := whatsapp.Normalize(addr); ok {
			addr = n
		}
	} else {
		addr = strings.ToLower(addr)
	}
	editor := r.PostFormValue("role") == platform.RoleEditor
	var token string
	var err error
	if (u.Email != "" && strings.EqualFold(addr, u.Email)) || (u.Phone != "" && addr == u.Phone) {
		err = errors.New("you already own this app")
	} else if editor {
		token, err = s.platform.InviteEditor(app, addr, u.ID, r.PostFormValue("may_publish") != "")
	} else if err = s.platform.AddStaff(app, addr, u.ID); err == nil {
		token, err = s.platform.InviteLink(app, addr)
		if errors.Is(err, platform.ErrNotFound) { // already staff and joined: nothing to send
			http.Redirect(w, r, "/apps/"+app+"/members", http.StatusSeeOther)
			return
		}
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
	role := platform.RoleStaff
	if editor {
		role = platform.RoleEditor
	}
	slog.Info("member invited", "app", app, "role", role, "by", u.ID)
	s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "member.invited", role+" "+addr)
	emailed := strings.Contains(addr, "@") && s.mailLimiter.allow("staff-invite:"+app)
	if emailed {
		s.sendInvite(r, u, app, addr, role, token, r.PostFormValue("may_publish") != "")
	}
	s.showShare(w, r, u.ID, app, s.newShare(app, addr, role, token, emailed))
}

// sendInvite emails an invitation link.
func (s *Site) sendInvite(r *http.Request, u accounts.User, app, addr, role, token string, mayPublish bool) {
	link := s.base + "/invite/" + token
	if role == platform.RoleEditor {
		s.send(r.Context(), email.Message{To: addr, Tag: "editor_invite", ReplyTo: u.Email, Subject: "Help build " + app + " on Renoxium",
			Text: u.Label() + " invited you to edit " + app + " on Renoxium. An editor can change the app, test it" +
				publishNote(mayPublish) + ", and can see and change all of the app's data.\n\n" +
				"Accept within 7 days, signed in to Renoxium with this email address:\n\n" + link + "\n\n" +
				"You can also connect your own Claude or ChatGPT to Renoxium and ask it to work on " + app + ".\n"})
		return
	}
	s.send(r.Context(), email.Message{To: addr, Tag: "staff_invite", ReplyTo: u.Email, Subject: "You can now help run " + app + " on Renoxium",
		Text: u.Label() + " added you as staff of " + app + ": you can manage its products, orders and customers.\n\n" +
			"Open this link within 7 days and sign in (or create a free Renoxium account) with this email address:\n\n" + link + "\n"})
}

// memberLink makes a new invitation link for a member who has not joined.
func (s *Site) memberLink(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	m, err := s.platform.Member(app, r.PostFormValue("email"))
	if err != nil {
		s.renderMembers(w, r, app, http.StatusNotFound, "This person is not a member of the app.", "")
		return
	}
	token, err := s.platform.InviteLink(app, m.Email)
	if err != nil {
		s.renderMembers(w, r, app, http.StatusBadRequest, m.Email+" already joined; they need no link.", "")
		return
	}
	s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "member.link", m.Role+" "+m.Email)
	s.showShare(w, r, u.ID, app, s.newShare(app, m.Email, m.Role, token, false))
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
		case !callerOf(u).Matches(inv.Email):
			errText = "This invitation is for " + inv.Email + ". " + strings.ToUpper(inv.SignInHint()[:1]) + inv.SignInHint()[1:] + "."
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
	slog.Info("member joined", "app", app, "role", inv.Role, "user", u.ID)
	s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "member.joined", inv.Role+" "+inv.Email)
	if inv.Role == platform.RoleEditor {
		s.editorJoined(r, app, u)
	}
	http.Redirect(w, r, "/apps/"+app, http.StatusSeeOther)
}
