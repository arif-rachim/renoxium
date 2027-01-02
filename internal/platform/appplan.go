package platform

import (
	"fmt"
	"net/http"
	"time"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// How an app is paid for. Every app of a free or member account is one of:
//   - static: only pages and pictures (appdef.App.Static). Free, and it keeps
//     its Renoxium address;
//   - a shop: it takes money from its customers through payments.checkout,
//     and Renoxium takes ShopFeePercent of each card payment. It goes live
//     only once Stripe or Ziina can take its card payments: a shop that takes
//     only cash is a work app (Pricing). Once Stripe takes its payments its
//     account gets the member limits;
//   - a work app: it does not charge its customers (a CRM, a queue, staff
//     attendance) and pays a monthly subscription, WorkAppPriceAED.
//
// Saving a card (a member) changes none of this; only granted accounts
// (Renoxium's agreement with the owner) need neither. The owner chooses shop or work app before a
// non-static app first goes live; apps that were live before this rule keep
// running until they are published again.
const (
	KindShop = "shop"
	KindWork = "work"

	// ShopFeePercent is Renoxium's cut of card payments, in shops and work
	// apps alike.
	ShopFeePercent = FreePlanFeePercent

	// WorkAppPriceAED is a work app's monthly price; keep the Stripe price in
	// step with it.
	WorkAppPriceAED = 99
	// WorkAppUsers is how many staff members a work app's price includes.
	WorkAppUsers = 5
	// WorkSeatPriceAED is the monthly price of each staff member beyond
	// WorkAppUsers; keep the Stripe price in step with it.
	WorkSeatPriceAED = 25
	// WorkAppMaxUsers is the most staff members a work app may have, until
	// staff can be given roles of their own.
	WorkAppMaxUsers = 10
	// ShopStaff is how many staff members a shop may have.
	ShopStaff = 2
)

// Fair use: the page views by people (traffic_days, bots not counted) one
// live app is expected to stay under each month. They are not enforced by
// code: past them Renoxium reviews the app and may ask the owner to move to
// a paid plan or agree a price (Terms of Service, "Fair use").
const (
	FairUseStaticViews = 30000  // a free site: pages and pictures only
	FairUseShopViews   = 100000 // a shop paying ShopFeePercent of card payments
	FairUseWorkViews   = 50000  // a work app at WorkAppPriceAED a month
)

// paying statuses keep a work app's subscription in force; past_due gives
// Stripe's retries time.
var workPaying = map[string]bool{"active": true, "trialing": true, "past_due": true}

// WorkGrace is how long a work app keeps running after Stripe gives up on
// a failed payment, so the owner can renew before it is paused. An owner
// who cancels gets none: the app runs to the end of the paid month.
const WorkGrace = 7 * 24 * time.Hour

// workInForce reports whether a work app's subscription, as last seen,
// keeps it running: a paying status, or the grace after a failed payment.
func workInForce(status string, graceUntil int64) bool {
	return workPaying[status] || (graceUntil > 0 && time.Now().Unix() < graceUntil)
}

// workInForceSQL is workInForce in SQL, on the apps table.
const workInForceSQL = `(work_status IN ('active', 'trialing', 'past_due') OR work_grace_until > strftime('%s', 'now'))`

// AppPlan is how an app is paid for and whether it may go live.
type AppPlan struct {
	Kind     string // KindShop, KindWork or "" (not chosen)
	Static   bool   // the definition is only pages and pictures
	Included bool   // the account's grant covers the app
	// StripeReady is set when the app's Stripe account can take card payments.
	StripeReady bool
	// The work app subscription, as last seen from Stripe.
	WorkSubscription string
	WorkStatus       string
	WorkPeriodEnd    time.Time
	WorkPaid         bool
	// WorkSeats is how many staff members beyond WorkAppUsers the
	// subscription pays for, as last recorded.
	WorkSeats int
	// WorkGraceUntil is set while a work app runs on after a failed payment
	// (WorkGrace): it is paused at that time unless renewed.
	WorkGraceUntil time.Time
	// Ready is whether the app may be published; Problem says what to do
	// when it may not.
	Ready   bool
	Problem string
}

type appPlanRow struct {
	kind, sub, status string
	end, grace        int64
	seats             int
}

func (p *Platform) appPlanRow(app string) appPlanRow {
	var r appPlanRow
	p.db.QueryRow(`SELECT plan_kind, work_sub, work_status, work_period_end, work_seats, work_grace_until FROM apps WHERE name = ?`, app).
		Scan(&r.kind, &r.sub, &r.status, &r.end, &r.seats, &r.grace)
	return r
}

// paid reports whether the row is a work app whose subscription is in force.
func (r appPlanRow) paid() bool { return r.kind == KindWork && workInForce(r.status, r.grace) }

func (p *Platform) appKind(app string) string { return p.appPlanRow(app).kind }

// workPaid reports whether the app is a work app with a subscription in force.
func (p *Platform) workPaid(app string) bool {
	return p.appPlanRow(app).paid()
}

// AppPlan describes how the app is paid for, judged on its newest version.
func (p *Platform) AppPlan(app string) (AppPlan, error) {
	if _, err := p.Info(app); err != nil {
		return AppPlan{}, err
	}
	def, _, err := p.Definition(app, 0)
	if err != nil {
		def = &appdef.App{} // nothing applied yet
	}
	return p.planFor(app, def), nil
}

// planFor judges the app as if def were live.
func (p *Platform) planFor(app string, def *appdef.App) AppPlan {
	r := p.appPlanRow(app)
	pl := AppPlan{Kind: r.kind, Static: def.Static(), WorkSubscription: r.sub, WorkStatus: r.status,
		WorkPaid: r.paid(), WorkSeats: r.seats}
	if r.end > 0 {
		pl.WorkPeriodEnd = time.Unix(r.end, 0)
	}
	if pl.WorkPaid && !workPaying[r.status] {
		pl.WorkGraceUntil = time.Unix(r.grace, 0)
	}
	if pa, err := p.PaymentAccount(app); err == nil {
		pl.StripeReady = pa.StripeAccount != "" && pa.ChargesEnabled
	}
	if p.cfg.OwnerPlan == nil || p.cfg.SelfHosted || p.granted(app) {
		pl.Included, pl.Ready = true, true
		return pl
	}
	site := p.cfg.SiteURL
	switch {
	case pl.Static:
		pl.Ready = true
	case r.kind == KindShop && (pl.StripeReady || p.ziinaActive(app)):
		// A shop pays Renoxium through its card payments, so it goes live
		// only once Stripe or Ziina can take them.
		pl.Ready = true
	case r.kind == KindShop:
		pl.Problem = fmt.Sprintf("%s is a shop: connect Stripe or Ziina at %s/apps/%s/payments before it goes live, so it can take card payments. "+
			"An app that takes only cash or bank transfer is a work app (AED %d a month), chosen at %s/apps/%s/plan", app, site, app, WorkAppPriceAED, site, app)
	case pl.WorkPaid:
		pl.Ready = true
	case r.kind == KindWork:
		pl.Problem = fmt.Sprintf("%s is a work app: subscribe (AED %d a month) at %s/apps/%s/plan before it goes live", app, WorkAppPriceAED, site, app)
	default:
		pl.Problem = fmt.Sprintf("before %s goes live, the owner chooses at %s/apps/%s/plan how it is paid for: "+
			"a shop (Renoxium takes %d%% of card payments) or a work app (AED %d a month)", app, site, app, ShopFeePercent, WorkAppPriceAED)
	}
	return pl
}

// ziinaActive reports whether live checkouts of the app go to Ziina.
func (p *Platform) ziinaActive(app string) bool {
	za, _ := p.ZiinaAccount(app)
	return za.Active()
}

// SetAppKind records whether the app is a shop or a work app ("" clears it).
func (p *Platform) SetAppKind(app, kind string) error {
	if kind != KindShop && kind != KindWork && kind != "" {
		return fmt.Errorf("kind must be %q or %q", KindShop, KindWork)
	}
	if _, err := p.Info(app); err != nil {
		return err
	}
	_, err := p.db.Exec(`UPDATE apps SET plan_kind = ? WHERE name = ?`, kind, app)
	p.lapsed.Delete(app)
	return err
}

// SetWorkSubscription records the app's work app subscription as Stripe has
// it. A subscription in force makes the app a work app. It emails the owner
// when a payment fails (past_due) and when Stripe gives up on it: the app
// then runs on for WorkGrace and is paused unless renewed.
func (p *Platform) SetWorkSubscription(app, subscription, status string, periodEnd time.Time) error {
	var end int64
	if !periodEnd.IsZero() {
		end = periodEnd.Unix()
	}
	before := p.appPlanRow(app)
	grace := before.grace
	switch {
	case workPaying[status]:
		grace = 0
	case workPaying[before.status] && before.sub == subscription && (before.status == "past_due" || status == "unpaid"):
		// Stripe gave up on a failed payment: not a cancellation by the owner.
		grace = time.Now().Add(WorkGrace).Unix()
	}
	_, err := p.db.Exec(`UPDATE apps SET work_sub = ?, work_status = ?, work_period_end = ?, work_grace_until = ?,
		plan_kind = CASE WHEN ? THEN 'work' ELSE plan_kind END WHERE name = ?`, subscription, status, end, grace, workPaying[status], app)
	p.lapsed.Delete(app)
	if err != nil || before.sub != subscription {
		return err
	}
	site := p.cfg.SiteURL
	switch {
	case status == "past_due" && before.status != "past_due":
		p.mailAppOwner(app, "Payment for "+app+" failed",
			fmt.Sprintf("Stripe could not charge the card for %s's work app subscription (AED %d a month). The app keeps running while Stripe tries again over the next days.\n\n"+
				"Update your card at %s/billing (Manage billing) so the next try works.", app, WorkAppPriceAED, site))
	case grace > 0 && before.grace == 0:
		p.mailAppOwner(app, app+" will be paused on "+time.Unix(grace, 0).UTC().Format("2 January"),
			fmt.Sprintf("Stripe could not charge the card for %s's work app subscription and has stopped trying. "+
				"The app keeps running until %s (UTC); then visitors see \"This app is paused\".\n\n"+
				"Subscribe again at %s/apps/%s/plan to keep it running. Its data is kept: see the Terms of Service.",
				app, time.Unix(grace, 0).UTC().Format("2 January 2006, 15:04"), site, app))
	}
	return nil
}

// SetWorkSeats records how many extra staff members the app's work app
// subscription pays for.
func (p *Platform) SetWorkSeats(app string, seats int) error {
	_, err := p.db.Exec(`UPDATE apps SET work_seats = ? WHERE name = ?`, max(seats, 0), app)
	return err
}

// WorkSeatsNeeded is how many extra staff members a work app with its
// current staff and editors must pay for.
func (p *Platform) WorkSeatsNeeded(app string) int {
	return max(p.MemberCount(app)-WorkAppUsers, 0)
}

// AppOfWorkSubscription is the app a work app subscription pays for, or "".
func (p *Platform) AppOfWorkSubscription(subscription string) string {
	var app string
	if subscription != "" {
		p.db.QueryRow(`SELECT name FROM apps WHERE work_sub = ?`, subscription).Scan(&app)
	}
	return app
}

// PaidWorkApps is how many work apps have a subscription in force.
func (p *Platform) PaidWorkApps() int {
	var n int
	p.db.QueryRow(`SELECT count(*) FROM apps WHERE plan_kind = ? AND `+workInForceSQL, KindWork).Scan(&n)
	return n
}

// quotaPlan is the plan whose limits an account's apps get, planFree or
// planMember: members (a card saved, or a grant) get the member limits, and
// so does a free account that pays for a work app or has a shop whose
// Stripe account takes payments (Stripe has checked who it is).
func (p *Platform) quotaPlan(owner string) string {
	plan := limitPlan(p.planOf(owner))
	if plan != planFree {
		return plan
	}
	var n int
	p.db.QueryRow(`SELECT count(*) FROM apps a LEFT JOIN payment_accounts pa ON pa.app = a.name WHERE a.owner = ? AND
		((a.plan_kind = ? AND (a.work_status IN ('active', 'trialing', 'past_due') OR a.work_grace_until > strftime('%s', 'now'))) OR (a.plan_kind = ? AND pa.charges_enabled = 1))`,
		owner, KindWork, KindShop).Scan(&n)
	if n > 0 {
		return planMember
	}
	return plan
}

// moreHint says where the owner gets more than the limits of plan (a
// quotaPlan or appQuotaPlan): on the free limits, by saving a card or
// making the app a shop that takes card payments or a work app; on the
// member limits, only by an agreement with Renoxium.
func (p *Platform) moreHint(plan, app string) string {
	if plan == planFree {
		return fmt.Sprintf("save a card at %s/billing (saving a card charges nothing), or make %s a shop that takes card payments or a work app at %s/apps/%s/plan",
			p.cfg.SiteURL, app, p.cfg.SiteURL, app)
	}
	return fmt.Sprintf("contact Renoxium at %s/support", p.cfg.SiteURL)
}

// appQuotaPlan is the plan whose per-app limits the app gets, planFree or
// planMember: a member's app, a paid work app, or a shop whose Stripe
// account takes payments, gets the member limits.
func (p *Platform) appQuotaPlan(app string) string {
	if plan := limitPlan(p.planOf(p.ownerOf(app))); plan != planFree {
		return plan
	}
	if p.workPaid(app) {
		return planMember
	}
	if p.appKind(app) == KindShop {
		if pa, err := p.PaymentAccount(app); err == nil && pa.StripeAccount != "" && pa.ChargesEnabled {
			return planMember
		}
	}
	return planFree
}

type lapsedState struct {
	lapsed bool
	at     time.Time
}

// planLapsed reports whether the live app is a work app whose subscription
// ended: it then shows a notice instead of its pages. Cached for 30 seconds.
func (p *Platform) planLapsed(app string) bool {
	if p.cfg.OwnerPlan == nil || p.cfg.SelfHosted {
		return false
	}
	if c, ok := p.lapsed.Load(app); ok && time.Since(c.(lapsedState).at) < 30*time.Second {
		return c.(lapsedState).lapsed
	}
	r := p.appPlanRow(app)
	lapsed := r.kind == KindWork && !r.paid() && !p.granted(app)
	p.lapsed.Store(app, lapsedState{lapsed: lapsed, at: time.Now()})
	return lapsed
}

// lapsedPage is what visitors of a work app whose subscription ended see.
func (p *Platform) lapsedPage(w http.ResponseWriter) {
	writeSysPage(w, http.StatusPaymentRequired, sysPageData{Title: "Paused", Heading: "This app is paused",
		Body: "<p>Its owner's subscription has ended. It comes back as soon as it is renewed.</p>"})
}
