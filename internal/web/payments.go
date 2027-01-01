package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/stripe"
	"github.com/arif-rachim/renoxium/internal/ziina"
)

// readLimited reads a request body of at most max bytes, answering 413 when
// it is larger.
func readLimited(w http.ResponseWriter, r *http.Request, max int64) ([]byte, error) {
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, max))
	if err != nil {
		http.Error(w, "too large", http.StatusRequestEntityTooLarge)
	}
	return payload, err
}

func decodeJSON(raw []byte, out any) error { return json.Unmarshal(raw, out) }

func (s *Site) registerPayments() {
	s.mux.HandleFunc("GET /apps/{app}/payments", s.adminPayments)
	s.mux.HandleFunc("POST /apps/{app}/payments/connect", s.connectStripe)
	// Stripe sends the owner here when an onboarding link expired.
	s.mux.HandleFunc("GET /apps/{app}/payments/connect", s.connectStripe)
	// Refund, capture or release one live payment; cancel a subscription.
	s.mux.HandleFunc("POST /apps/{app}/payments/{id}/{action}", s.paymentAction)
	s.mux.HandleFunc("POST /apps/{app}/subscriptions/{id}/cancel", s.cancelSubscription)
	s.mux.HandleFunc("POST /stripe/webhook", s.stripeWebhook)
	s.mux.HandleFunc("POST /apps/{app}/payments/ziina", s.connectZiina)
	s.mux.HandleFunc("POST /apps/{app}/payments/ziina/disconnect", s.disconnectZiina)
	s.mux.HandleFunc("POST "+platform.ZiinaWebhookPath, s.ziinaWebhook)
}

func (s *Site) adminPayments(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	s.renderPayments(w, r, u, app, http.StatusOK, "", "")
}

func (s *Site) renderPayments(w http.ResponseWriter, r *http.Request, u accounts.User, app string, status int, notice, problem string) {
	fee := 0
	// Shops pay the fee on free and member accounts alike; a paid work app
	// and a granted account's apps do not.
	if b, _ := s.accounts.Billing(u.ID); !b.Granted() {
		if pl, _ := s.platform.AppPlan(app); !pl.WorkPaid {
			fee = platform.ShopFeePercent
		}
	}
	pa, err := s.platform.PaymentAccount(app)
	if err == nil && pa.StripeAccount != "" && r.URL.Query().Get("returned") == "1" && s.apiLimiter.allow("stripe:"+u.ID) {
		// Back from Stripe: read the account's state now rather than wait for the webhook.
		pa, err = s.platform.RefreshPaymentAccount(r.Context(), app)
	}
	if err != nil {
		slog.Error("payment account", "app", app, "err", err)
	}
	za, zerr := s.platform.ZiinaAccount(app)
	if zerr != nil {
		slog.Error("ziina account", "app", app, "err", zerr)
	}
	qv := r.URL.Query()
	filter, view := qv.Get("status"), qv.Get("view")
	if !slices.Contains([]string{"", "paid", "pending", "authorized", "refunded", "released", "failed", "expired"}, filter) {
		filter = ""
	}
	if view != "subscriptions" {
		view = ""
	}
	page, size, search := pageParam(r), listSize(r), qv.Get("q")
	csrf := s.csrfToken(w, r)
	_, subCount, _ := s.platform.SubscriptionsSearch(r.Context(), app, "", 1, 1)
	keepSize := ""
	if qv.Get("size") != "" {
		keepSize = "&size=" + strconv.Itoa(size)
	}
	var filters []shellLink
	for _, f := range []struct{ v, l string }{{"", "All"}, {"paid", "Paid"}, {"pending", "Waiting"}, {"authorized", "Card holds"}, {"refunded", "Refunded"}} {
		filters = append(filters, shellLink{Label: f.l, Href: "?status=" + f.v + keepSize, Current: view == "" && f.v == filter})
	}
	if subCount > 0 || view != "" {
		filters = append(filters, shellLink{Label: "Subscriptions", Href: "?view=subscriptions" + keepSize, Current: view != ""})
	}
	lv := &ListView{ID: "payments", Title: "Payments", Noun: "payment", SearchHint: "Search by order or customer",
		Page: page, PageSize: size, Query: search, Filters: filters, CSRF: csrf}
	preview := platform.PreviewData(r.Context())
	if view == "" {
		list, total, _ := s.platform.PaymentsSearch(r.Context(), app, filter, search, page, size)
		paidFor := s.platform.PaymentsPaidFor(r.Context(), app, list)
		lv.Total = total
		lv.Columns = []ListColumn{{Key: "ref", Label: "Order"}, {Key: "for", Label: "Paid for", Mobile: "hidden"}, {Key: "status", Label: "Status", Type: "status", Mobile: "secondary"},
			{Key: "amount", Label: "Amount", Type: "money", Mobile: "secondary"}, {Key: "customer", Label: "Customer", Tablet: "hidden"}, {Key: "created_at", Label: "Date", Type: "date", Tablet: "show"}}
		for _, pm := range list {
			row := ListRow{Name: pm.Reference, Values: map[string]any{"ref": pm.Reference, "customer": pm.CustomerEmail, "created_at": pm.CreatedAt}}
			st := pm.Status
			if st == "authorized" {
				st = "card hold"
				if pm.HoldExpiresAt != "" {
					st += ", take by " + pm.HoldExpiresAt + " UTC"
				}
			}
			row.Values["status"] = st
			m := ListMoney{Amount: pm.Amount, Currency: pm.Currency}
			if pm.Refunded > 0 {
				m.Sub = fmt.Sprintf("%.2f refunded", pm.Refunded)
			}
			row.Values["amount"] = m
			if pf, ok := paidFor[pm.ID]; ok {
				v := ListValue{Sub: pf.Items}
				if pf.Table != "" {
					v.Text, v.Href = fmt.Sprintf("%s #%d", pf.Table, pf.RowID), fmt.Sprintf("/apps/%s/t/%s/%d", app, pf.Table, pf.RowID)
				} else {
					v.Text, v.Sub = pf.Items, ""
				}
				row.Values["for"] = v
			}
			base := "/apps/" + app + "/payments/" + pm.ID
			switch {
			case preview:
			case pm.Refundable() > 0:
				left := fmt.Sprintf("%.2f", pm.Refundable())
				row.Actions = []ListAction{{Label: "Refund", Style: "secondary", Post: base + "/refund",
					Input:   &ListInput{Name: "amount", Mask: "dec", Placeholder: left, Label: "Amount to refund (empty = " + left + ")"},
					Confirm: "Refund this payment?", ConfirmOK: "Refund to the card",
					ConfirmDetail: "The amount you typed, or all " + left + " " + pm.Currency + " left when the box is empty, goes back to the customer's card. This cannot be undone."}}
			case pm.Status == "authorized":
				held := fmt.Sprintf("%.2f", pm.Authorized)
				row.Actions = []ListAction{{Label: "Capture", Post: base + "/capture", Input: &ListInput{Name: "amount", Mask: "dec", Placeholder: held, Label: "Amount to take (empty = all " + held + ")"}},
					{Label: "Release", Style: "secondary", Post: base + "/release", Confirm: "Release the card hold?", ConfirmOK: "Release the hold",
						ConfirmDetail: "Nothing is charged and the hold on " + held + " " + pm.Currency + " ends. You cannot take the money later."}}
			}
			lv.Rows = append(lv.Rows, row)
		}
		if preview {
			lv.Note = "Simulated payments from tests of the preview: no money moved, and there is nothing to refund."
		} else if total > 0 {
			lv.Note = "Refund: leave the amount empty to refund everything that is left, or type part of it. In a shop Renoxium's fee is refunded with it. Card holds: capture all or part (e.g. a damage charge) before the date shown, or release them; most cards drop a hold after about 7 days."
		}
		lv.EmptyState = "No payments yet."
		if filter != "" {
			lv.EmptyState = "No payments with this status."
		}
		// Simulated payments of preview tests are in the preview's data: say where they are when live has none.
		if !preview && total == 0 && filter == "" && search == "" && !s.platform.IsDemo(app) {
			if n := s.platform.PaymentCount(r.Context(), app, platform.Preview); n > 0 {
				lv.EmptyState = fmt.Sprintf("No payments yet. %d simulated payment(s) from tests of the preview are in the preview's data.", n)
				lv.EmptyLink = ListAction{Label: "Show the preview's payments", Href: "/apps/" + app + "/data-stage?stage=preview&back=/apps/" + app + "/payments"}
			}
		}
	} else {
		subs, total, _ := s.platform.SubscriptionsSearch(r.Context(), app, search, page, size)
		lv.Title, lv.Noun, lv.Total = "Subscriptions", "subscription", total
		lv.Columns = []ListColumn{{Key: "ref", Label: "Reference"}, {Key: "status", Label: "Status", Type: "status"}, {Key: "amount", Label: "Amount", Type: "money"},
			{Key: "next", Label: "Next payment", Type: "date"}, {Key: "customer", Label: "Customer"}}
		for _, sb := range subs {
			st := sb.Status
			if sb.CancelAtPeriodEnd && sb.Status != "canceled" {
				st += ", ends at period end"
			}
			every := sb.Interval
			if sb.IntervalCount > 1 {
				every = fmt.Sprintf("%d %ss", sb.IntervalCount, sb.Interval)
			}
			row := ListRow{Name: sb.Reference, Values: map[string]any{"ref": sb.Reference, "status": st, "customer": sb.CustomerEmail,
				"amount": ListMoney{Amount: sb.Amount, Currency: sb.Currency, Sub: fmt.Sprintf("every %s · %d paid", every, sb.PaymentsMade)}}}
			if sb.Status != "canceled" && !sb.CancelAtPeriodEnd {
				row.Values["next"] = sb.CurrentPeriodEnd
			}
			if sb.Status != "canceled" {
				who := "The customer is"
				if sb.CustomerEmail != "" {
					who = sb.CustomerEmail + " is"
				}
				row.Actions = []ListAction{{Label: "Cancel", Style: "danger", Post: "/apps/" + app + "/subscriptions/" + sb.ID + "/cancel",
					Select:  &ListSelect{Name: "when", Label: "When", Options: []listKeep{{"At period end", "period_end"}, {"Now", "now"}}},
					Confirm: "Cancel this subscription?", ConfirmOK: "Cancel subscription",
					ConfirmDetail: who + " not charged again, now or at the end of the period, as you chose. Payments already made are not refunded."}}
			}
			lv.Rows = append(lv.Rows, row)
		}
		lv.EmptyState = "No subscriptions yet."
		lv.Note = "Cancelling never refunds a payment already made; refund it under All payments if needed."
	}
	// The account cards fold into one line once payments can flow, so the list
	// gets the screen; they stay open while something needs the owner's action.
	setupOpen := problem != "" || (pa.StripeAccount != "" && !pa.ChargesEnabled) ||
		(!pa.ChargesEnabled && !za.Connected && lv.Total == 0 && filter == "" && view == "" && lv.Query == "")
	render(w, status, "admin_payments", map[string]any{"Shell": s.shell(r, u, app, "Payments", "/apps/"+app+"/payments", false),
		"App": app, "Account": pa, "Ziina": za, "List": lv.Build(r), "SetupOpen": setupOpen, "CSRF": csrf, "Fee": fee, "Notice": notice, "Error": problem})
}

// paymentAction refunds a paid payment (all, or the amount typed), or
// captures (all or part) or releases a card hold. Owner only: staff cannot
// move money. Every action is written to the app log with the owner's email.
func (s *Site) paymentAction(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	id, amount := r.PathValue("id"), r.PostFormValue("amount")
	var pm platform.Payment
	var err error
	notice := ""
	switch r.PathValue("action") {
	case "refund":
		pm, err = s.platform.AdminRefund(r.Context(), app, id, amount, u.Label())
		notice = fmt.Sprintf("Refunded. %.2f %s of the payment for %s is refunded in all.", pm.Refunded, strings.ToUpper(pm.Currency), pm.Reference)
	case "capture":
		pm, err = s.platform.AdminCapture(r.Context(), app, id, amount, u.Label())
		notice = fmt.Sprintf("Captured %.2f %s for %s; the rest of the hold is released.", pm.Amount, strings.ToUpper(pm.Currency), pm.Reference)
	case "release":
		pm, err = s.platform.AdminRelease(r.Context(), app, id, u.Label())
		notice = "The card hold for " + pm.Reference + " is released."
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Info("payment action refused", "app", app, "action", r.PathValue("action"), "err", err)
		s.renderPayments(w, r, u, app, http.StatusBadRequest, "", moneyError(err))
		return
	}
	s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "payment."+r.PathValue("action"), pm.Reference)
	s.renderPayments(w, r, u, app, http.StatusOK, notice, "")
}

// cancelSubscription cancels a live subscription now or at the end of the
// paid period. Owner only.
func (s *Site) cancelSubscription(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	atEnd := r.PostFormValue("when") != "now"
	sub, err := s.platform.AdminCancelSubscription(r.Context(), app, r.PathValue("id"), atEnd, u.Label())
	if err != nil {
		s.renderPayments(w, r, u, app, http.StatusBadRequest, "", moneyError(err))
		return
	}
	s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "payment.cancel_subscription", sub.Reference)
	notice := "The subscription for " + sub.Reference + " is cancelled."
	if atEnd && sub.Status != "canceled" {
		notice = "The subscription for " + sub.Reference + " ends on " + sub.CurrentPeriodEnd + " UTC; no further payments are taken."
	}
	s.renderPayments(w, r, u, app, http.StatusOK, notice, "")
}

func moneyError(err error) string {
	if errors.Is(err, platform.ErrNotFound) {
		return "That payment is not in this app."
	}
	return "Not done: " + err.Error()
}

// connectStripe sends the owner to Stripe's onboarding, creating the
// account on first use. GET is only Stripe's refresh link for an existing
// account; creating one needs the POST with its CSRF token.
func (s *Site) connectStripe(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodPost && !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodGet {
		if pa, err := s.platform.PaymentAccount(app); err != nil || pa.StripeAccount == "" {
			http.Redirect(w, r, "/apps/"+app+"/payments", http.StatusSeeOther)
			return
		}
	}
	if !s.apiLimiter.allow("stripe:" + u.ID) {
		http.Error(w, "too many attempts; try again in a few minutes", http.StatusTooManyRequests)
		return
	}
	page := s.base + "/apps/" + app + "/payments"
	link, err := s.platform.StripeOnboardingURL(r.Context(), app, u.Email, page+"?returned=1", page+"/connect")
	if err != nil {
		slog.Error("stripe onboarding", "app", app, "err", err)
		render(w, http.StatusServiceUnavailable, "error", map[string]any{"Message": "Stripe could not start the setup: " + err.Error()})
		return
	}
	http.Redirect(w, r, link, http.StatusSeeOther)
}

// stripeWebhook receives events from connected accounts. Only events with
// a valid signature are applied.
func (s *Site) stripeWebhook(w http.ResponseWriter, r *http.Request) {
	if s.StripeWebhookSecret == "" {
		http.Error(w, "webhooks are not configured", http.StatusServiceUnavailable)
		return
	}
	payload, err := readLimited(w, r, 1<<20)
	if err != nil {
		return
	}
	e, err := stripe.VerifyWebhook(payload, r.Header.Get("Stripe-Signature"), s.StripeWebhookSecret, time.Now())
	if err != nil {
		http.Error(w, "bad signature", http.StatusBadRequest)
		return
	}
	if err := s.platform.HandleStripeEvent(r.Context(), e); err != nil {
		slog.Error("stripe event", "id", e.ID, "type", e.Type, "err", err)
		http.Error(w, "try again", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// connectZiina checks the pasted Ziina API key and links its account to the
// app. Owner only: the key can move the owner's money.
func (s *Site) connectZiina(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	if !s.apiLimiter.allow("ziina:" + u.ID) {
		http.Error(w, "too many attempts; try again in a few minutes", http.StatusTooManyRequests)
		return
	}
	za, err := s.platform.ConnectZiina(r.Context(), app, r.PostFormValue("key"), r.PostFormValue("agree_fee") == "1")
	if err != nil {
		slog.Info("ziina connect refused", "app", app, "err", err)
		s.renderPayments(w, r, u, app, http.StatusBadRequest, "", "Ziina not connected: "+err.Error())
		return
	}
	s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "payment.connect_ziina", za.Ziiname)
	notice := "Ziina is connected. One-off card payments on your live app now go to your Ziina account."
	if !za.WebhookOK {
		notice += " Ziina did not accept Renoxium's notification address, so payments are confirmed when the shopper returns to your site."
	}
	s.renderPayments(w, r, u, app, http.StatusOK, notice, "")
}

// disconnectZiina forgets the app's Ziina key; checkouts go back to Stripe.
func (s *Site) disconnectZiina(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	if err := s.platform.DisconnectZiina(app); err != nil {
		s.renderPayments(w, r, u, app, http.StatusInternalServerError, "", "Not done: "+err.Error())
		return
	}
	s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "payment.disconnect_ziina", "")
	s.renderPayments(w, r, u, app, http.StatusOK, "Ziina is disconnected. Delete the key in Ziina too if you no longer use it.", "")
}

// ziinaWebhook receives Ziina's payment events. The payment is read again
// from Ziina before anything is recorded.
func (s *Site) ziinaWebhook(w http.ResponseWriter, r *http.Request) {
	payload, err := readLimited(w, r, 1<<20)
	if err != nil {
		return
	}
	if err := s.platform.HandleZiinaEvent(r.Context(), payload, r.Header.Get(ziina.SignatureHeader)); err != nil {
		if errors.Is(err, platform.ErrZiinaSignature) {
			http.Error(w, "bad signature", http.StatusBadRequest)
			return
		}
		slog.Error("ziina event", "err", err)
		http.Error(w, "try again", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
