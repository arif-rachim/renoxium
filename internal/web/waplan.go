package web

import (
	"log/slog"
	"net/http"
	"net/url"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/stripe"
)

// The WhatsApp agent's plans: buying one through Stripe Checkout, and the
// plan card on the agent and billing pages.

func (s *Site) registerAgentPlan() {
	s.mux.HandleFunc("POST /account/whatsapp/agent/plan", s.agentPlanAction)
}

// agentPlanView is what the agent and billing pages show of the plan.
type agentPlanView struct {
	On        bool // plans are sold on this server
	Kind      string
	Name      string // "Growth", "Free trial", ...
	Price     int
	Status    string
	Used      string
	Quota     string
	Pct       int
	Warn      bool
	Resets    string
	Left      int
	Exhausted bool
	CanTrial  bool
	Plans     []agentPlanCard
}

type agentPlanCard struct {
	platform.AgentPlan
	RepliesText string
	PriceText   string // 1,299
	Current     bool
}

func agentPlanCards(current string) []agentPlanCard {
	var out []agentPlanCard
	for _, pl := range platform.AgentPlans {
		out = append(out, agentPlanCard{AgentPlan: pl, RepliesText: thousands(pl.Replies), PriceText: thousands(pl.PriceAED), Current: pl.ID == current})
	}
	return out
}

// agentPlan describes the account's agent plan; ok is false when plans do
// not apply (not sold here, or Renoxium's own account).
func (s *Site) agentPlan(userID string) (agentPlanView, bool) {
	a, err := s.platform.AgentAllowance(userID)
	if err != nil {
		slog.Error("whatsapp agent allowance", "user", userID, "err", err)
		return agentPlanView{}, false
	}
	if a.Unlimited() {
		return agentPlanView{}, false
	}
	v := agentPlanView{On: s.Billing.agentReady(), Kind: a.Kind, Status: a.Status, CanTrial: a.CanTrial, Exhausted: a.Exhausted, Left: a.Left()}
	current := ""
	switch a.Kind {
	case platform.AgentPaid, platform.AgentIncluded:
		v.Name, v.Price, current = a.Plan.Name, a.Plan.PriceAED, a.Plan.ID
	case platform.AgentTrial:
		v.Name = "Free trial"
	case platform.AgentEnded:
		v.Name = "No plan"
	default:
		v.Name = "Not started"
	}
	v.Plans = agentPlanCards(current)
	if a.Quota > 0 {
		m := newMeter("", int64(a.Used), int64(a.Quota), "")
		v.Used, v.Quota, v.Pct, v.Warn = m.Used, m.Quota, m.Pct, m.Warn
		v.Resets = a.Resets.In(dubai).Format("2 Jan")
	}
	return v, true
}

// agentPlanAction starts a plan (Stripe Checkout) or opens Stripe's
// billing portal to change or cancel it.
func (s *Site) agentPlanAction(w http.ResponseWriter, r *http.Request) {
	u, ok := s.waOwner(w, r)
	if !ok {
		return
	}
	back := "/account/whatsapp/agent"
	fail := func(text string) {
		http.Redirect(w, r, back+"?flash="+url.QueryEscape(text)+"#plan", http.StatusSeeOther)
	}
	if !s.Billing.agentReady() {
		fail("Agent plans are not available on this server yet.")
		return
	}
	switch r.PostFormValue("action") {
	case "manage":
		s.billingPortal(w, r)
		return
	case "subscribe":
	default:
		fail("Choose a plan.")
		return
	}
	pl, found := platform.AgentPlanByID(r.PostFormValue("plan"))
	if !found {
		fail("Choose a plan.")
		return
	}
	if a, err := s.platform.AgentAllowance(u.ID); err == nil && (a.Kind == platform.AgentPaid || a.Kind == platform.AgentIncluded) {
		// One plan per account: change it in Stripe's billing portal.
		s.billingPortal(w, r)
		return
	}
	if !s.apiLimiter.allow("stripe:" + u.ID) {
		fail("Too many attempts. Try again in a few minutes.")
		return
	}
	cus, err := s.customer(r.Context(), u)
	if err != nil {
		slog.Error("billing customer", "user", u.ID, "err", err)
		fail("Stripe is not reachable right now. Try again in a minute.")
		return
	}
	url, err := s.Billing.Stripe.SubscriptionCheckout(r.Context(), cus, s.Billing.AgentPrices[pl.ID], s.base+back+"?plan=done", s.base+back+"#plan",
		map[string]string{"rx_user": u.ID, "rx_plan": "agent_" + pl.ID})
	if err != nil {
		slog.Error("agent plan checkout", "user", u.ID, "plan", pl.ID, "err", err)
		fail("Stripe could not start the payment: " + err.Error())
		return
	}
	http.Redirect(w, r, url, http.StatusSeeOther)
}

// syncAgentPlan records the account's agent plan from its Stripe
// subscriptions: the one in force wins; without one, the last recorded
// subscription keeps its latest status (cancelled, unpaid).
func (s *Site) syncAgentPlan(userID string, subs []stripe.Subscription) {
	if !s.Billing.agentReady() {
		return
	}
	planOf := map[string]string{}
	for id, price := range s.Billing.AgentPrices {
		planOf[price] = id
	}
	recorded := s.platform.AgentSubscription(userID)
	paying := func(st string) bool { return st == "active" || st == "trialing" || st == "past_due" }
	var best *stripe.Subscription
	bestPlan := ""
	for i, sub := range subs {
		plan := ""
		for _, it := range sub.Items.Data {
			if id, ok := planOf[it.Price.ID]; ok {
				plan = id
			}
		}
		switch {
		case plan == "":
		case paying(sub.Status):
			best, bestPlan = &subs[i], plan // in force: it wins
		case best == nil || (sub.ID == recorded && !paying(best.Status)):
			best, bestPlan = &subs[i], plan
		default:
			continue
		}
		if best != nil && paying(best.Status) {
			break
		}
	}
	if best == nil {
		return
	}
	if err := s.platform.SetAgentSubscription(userID, bestPlan, best.ID, best.Status, best.PeriodEnd()); err != nil {
		slog.Error("agent plan subscription", "user", userID, "err", err)
		return
	}
	slog.Info("agent plan", "user", userID, "plan", bestPlan, "status", best.Status)
}

// agentSteps are the five steps of the agent page, and which are done.
type agentSteps struct{ Number, Profile, Knowledge, Store, On bool }

func (st agentSteps) count() int {
	n := 0
	for _, d := range []bool{st.Number, st.Profile, st.Knowledge, st.Store, st.On} {
		if d {
			n++
		}
	}
	return n
}

// open is the step shown open: the first one not done, else none.
func (st agentSteps) open() int {
	for i, d := range []bool{st.Number, st.Profile, st.Knowledge, st.Store, st.On} {
		if !d {
			return i + 1
		}
	}
	return 0
}
