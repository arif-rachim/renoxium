package web

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/email"
)

// mergeOffer is what the account page explains before two accounts are
// merged: the email or number being added belongs to other.
type mergeOffer struct {
	Ident, Kind string
	KeepCurrent bool   // this account stays; the other (empty) one goes
	Other       string // the other account, as people know it
	OtherApps   int    // apps of the account that stays, when it is the other
	OtherNamed  bool   // the other account has a name (so this one's does not move)
}

// emptyAccount reports whether u has nothing a merge could lose: no apps,
// the free plan, no Stripe customer, and no staff access by an email that
// would not move with it (keptEmail is the email the merged account has).
func (s *Site) emptyAccount(u accounts.User, keptEmail string) bool {
	if apps, err := s.platform.Apps(u.ID); err != nil || len(apps) > 0 {
		return false
	}
	b, err := s.accounts.Billing(u.ID)
	if err != nil || b.Customer != "" || s.accounts.Plan(u.ID) != accounts.PlanFree {
		return false
	}
	if u.Email != "" && u.Email != keptEmail {
		if staff, _ := s.platform.StaffApps(u.Email); len(staff) > 0 {
			return false
		}
	}
	return true
}

// mergePlan says whether u can take ident (of kind) from other by merging,
// and which account stays. why explains a refusal.
func (s *Site) mergePlan(u, other accounts.User, ident, kind string) (offer mergeOffer, ok bool, why string) {
	offer = mergeOffer{Ident: ident, Kind: kind, Other: other.Label(), OtherNamed: other.FirstName != ""}
	if (kind == accounts.KindEmail && u.Phone != "" && other.Phone != "") ||
		(kind == accounts.KindWhatsApp && u.Email != "" && other.Email != "") {
		return offer, false, ident + " belongs to another Renoxium account, which has its own " +
			map[string]string{accounts.KindEmail: "WhatsApp number", accounts.KindWhatsApp: "email"}[kind] +
			", so the two cannot be merged here. Sign in with it to use that account, or ask us at /support to merge them."
	}
	// The email the merged account ends with: ident, or whichever had one.
	keptEmail := u.Email
	if kind == accounts.KindEmail {
		keptEmail = ident
	} else if keptEmail == "" {
		keptEmail = other.Email
	}
	switch {
	case s.emptyAccount(u, keptEmail): // the usual case: a new account finds the older one
		if apps, err := s.platform.Apps(other.ID); err == nil {
			offer.OtherApps = len(apps)
		}
		return offer, true, ""
	case s.emptyAccount(other, keptEmail):
		offer.KeepCurrent = true
		return offer, true, ""
	}
	return offer, false, ident + " belongs to another Renoxium account, and both accounts have apps or a plan, so they cannot be merged here. " +
		"Sign in with it to use that account, or ask us at /support to merge them."
}

// tellMerged emails the kept account about the merge.
func (s *Site) tellMerged(r *http.Request, kept accounts.User, gone string) {
	if kept.Email == "" || !kept.EmailConfirmed {
		return
	}
	s.send(r.Context(), email.Message{To: kept.Email, Tag: "accounts_merged", Subject: "Your Renoxium accounts were merged",
		Text: "The Renoxium account of " + gone + " was merged into this one. You now sign in with " + kept.Label() +
			func() string {
				if kept.Email != "" && kept.Phone != "" {
					return " or " + kept.Phone
				}
				return ""
			}() + ", and both lead to this account.\n\n" +
			"If you did not do this, reply to this email or write to us at " + s.base + "/support straight away.\n"})
}

// checkMergeCode merges with the code typed. When the other account stays,
// the person is signed in to it (this one is gone).
func (s *Site) checkMergeCode(w http.ResponseWriter, r *http.Request, u accounts.User, ident, kind string) {
	other, err := s.accounts.UserByIdent(ident, kind)
	if err != nil {
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	}
	offer, ok, why := s.mergePlan(u, other, ident, kind) // again: either account may have changed since
	if !ok {
		s.renderAccount(w, r, u, http.StatusConflict, map[string]any{"LinkError": why})
		return
	}
	kept, err := s.accounts.MergeWithCode(u.ID, other.ID, ident, kind, r.PostFormValue("code"), offer.KeepCurrent)
	switch {
	case errors.Is(err, accounts.ErrBadCode):
		s.renderAccount(w, r, u, http.StatusUnauthorized, map[string]any{"LinkPending": ident, "LinkKind": kind, "Merging": true,
			"LinkError": "That code is wrong or has expired."})
		return
	case errors.Is(err, accounts.ErrMergeClash), errors.Is(err, accounts.ErrIdentTaken), errors.Is(err, accounts.ErrNotFound):
		s.renderAccount(w, r, u, http.StatusConflict, map[string]any{"LinkError": "The accounts changed in the meantime and were not merged. Try again."})
		return
	case err != nil:
		serverError(w, err)
		return
	}
	gone := u.Label()
	if offer.KeepCurrent {
		gone = other.Label()
	}
	slog.Info("accounts merged", "kept", kept.ID, "deleted", map[bool]string{true: other.ID, false: u.ID}[offer.KeepCurrent], "kind", kind)
	s.tellMerged(r, kept, gone)
	if offer.KeepCurrent {
		s.renderAccount(w, r, kept, http.StatusOK, map[string]any{"Merged": gone})
		return
	}
	s.startSession(w, r, kept, "/account?merged=1")
}
