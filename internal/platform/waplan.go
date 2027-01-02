package platform

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// How the WhatsApp agent is paid for (docs/plans/2026-12-21-whatsapp-agent-pricing.md).
// The agent belongs to an account (tenant), not to an app: an account pays
// one monthly plan, which allows a number of agent replies a month. Meta's
// own message fees are paid by the merchant to Meta.
//
// Before a plan, an account may try the agent for AgentTrialDays or
// AgentTrialReplies replies, whichever ends first; the trial starts the
// first time the owner switches the agent on. Granted accounts get Starter
// included. Renoxium's own account (tenant zero), self-hosted servers and
// servers without agent prices (Config.AgentBilling false) are not limited.

// AgentPlan is one of the agent's monthly plans.
type AgentPlan struct {
	ID       string // starter, growth, pro
	Name     string
	PriceAED int
	Replies  int // agent replies a month
	Who      string
	Features []string
	Popular  bool
}

// AgentPlans are the plans, cheapest first. They differ only in how many
// replies they allow a month: every plan has every feature. Keep the Stripe prices
// (STRIPE_PRICE_AGENT_*) in step with them.
var AgentPlans = []AgentPlan{
	{ID: "starter", Name: "Starter", PriceAED: 249, Replies: 1000, Who: "A small business that answers WhatsApp by hand today",
		Features: []string{"Answers from your live shop or booking site", "Takes orders and bookings: the customer confirms with YES", "Order status and stock questions", "You take over any chat"}},
	{ID: "growth", Name: "Growth", PriceAED: 549, Replies: 5000, Who: "A busy shop, salon or clinic", Popular: true,
		Features: []string{"Everything in Starter", "5 times the replies"}},
	{ID: "pro", Name: "Pro", PriceAED: 1299, Replies: 20000, Who: "Several branches or many chats",
		Features: []string{"Everything in Starter", "20 times the replies"}},
}

const (
	// AgentTrialDays and AgentTrialReplies end the free trial, whichever comes first.
	AgentTrialDays    = 14
	AgentTrialReplies = 200
	// AgentSetupPriceAED is the one-time "we set it up for you" service,
	// arranged through support.
	AgentSetupPriceAED = 999
)

// AgentPlanByID returns the plan with that id.
func AgentPlanByID(id string) (AgentPlan, bool) {
	for _, pl := range AgentPlans {
		if pl.ID == id {
			return pl, true
		}
	}
	return AgentPlan{}, false
}

// Kinds of AgentAllowance.
const (
	AgentUnlimited = "unlimited" // not limited by a plan
	AgentIncluded  = "included"  // granted account: Starter included
	AgentPaid      = "paid"      // a plan paid through Stripe
	AgentTrial     = "trial"     // the free trial is running
	AgentNoPlan    = "none"      // no plan, trial not started
	AgentEnded     = "ended"     // trial over, or the plan was cancelled
)

// AgentAllowance is what an account's agent may still do this period.
type AgentAllowance struct {
	Kind      string
	Plan      AgentPlan // the plan paid for or included (zero on a trial)
	Status    string    // the Stripe subscription status, for a paid plan
	Quota     int       // replies allowed in the period; 0 when unlimited
	Used      int       // replies sent in the period
	Since     time.Time // start of the period
	Resets    time.Time // end of the period (a trial's end)
	CanTrial  bool      // the trial has not been used
	Exhausted bool      // no reply may be sent now
}

// Unlimited reports whether no plan limits the agent.
func (a AgentAllowance) Unlimited() bool { return a.Kind == AgentUnlimited }

// Left is the replies left in the period.
func (a AgentAllowance) Left() int {
	if a.Used >= a.Quota {
		return 0
	}
	return a.Quota - a.Used
}

// agentSentOutcomes are the agent runs that sent the customer a message;
// they count against the plan.
const agentSentOutcomes = `('reply', 'handover', 'fallback', 'step_limit')`

func (p *Platform) ensureAgentPlanTable() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS wa_agent_plans (tenant_id TEXT PRIMARY KEY, plan TEXT NOT NULL DEFAULT '',
		subscription TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT '', period_end INTEGER NOT NULL DEFAULT 0,
		trial_start INTEGER NOT NULL DEFAULT 0)`)
	return err
}

type agentPlanRow struct {
	plan, sub, status string
	periodEnd, trial  int64
}

func (p *Platform) agentPlanRow(tenantID string) (agentPlanRow, error) {
	var r agentPlanRow
	err := p.db.QueryRow(`SELECT plan, subscription, status, period_end, trial_start FROM wa_agent_plans WHERE tenant_id = ?`, tenantID).
		Scan(&r.plan, &r.sub, &r.status, &r.periodEnd, &r.trial)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return r, err
}

// AgentAllowance says how the account's agent is paid for and how many
// replies it has left.
func (p *Platform) AgentAllowance(tenantID string) (AgentAllowance, error) {
	return p.agentAllowanceAt(tenantID, time.Now())
}

func (p *Platform) agentAllowanceAt(tenantID string, now time.Time) (AgentAllowance, error) {
	if !p.cfg.AgentBilling || p.cfg.SelfHosted || tenantID == "" || tenantID == p.cfg.WhatsAppAgentTenant {
		return AgentAllowance{Kind: AgentUnlimited}, nil
	}
	r, err := p.agentPlanRow(tenantID)
	if err != nil {
		return AgentAllowance{}, err
	}
	a := AgentAllowance{CanTrial: r.trial == 0, Status: r.status}
	monthStart := func() time.Time {
		y, m, _ := now.In(agentDay).Date()
		return time.Date(y, m, 1, 0, 0, 0, 0, agentDay)
	}
	switch {
	case p.planOf(tenantID) == planGranted:
		a.Kind, a.Plan = AgentIncluded, AgentPlans[0]
		a.Since = monthStart()
		a.Resets = a.Since.AddDate(0, 1, 0)
		a.Quota = a.Plan.Replies
	case r.plan != "" && workPaying[r.status]:
		pl, ok := AgentPlanByID(r.plan)
		if !ok {
			pl = AgentPlans[0]
		}
		a.Kind, a.Plan, a.Quota = AgentPaid, pl, pl.Replies
		a.Resets = time.Unix(r.periodEnd, 0)
		if r.periodEnd == 0 || !a.Resets.After(now) {
			// No period from Stripe yet, or it ended without a renewal
			// seen: count the calendar month.
			a.Since = monthStart()
			a.Resets = a.Since.AddDate(0, 1, 0)
		} else {
			a.Since = a.Resets.AddDate(0, -1, 0)
		}
	case r.trial > 0 && now.Before(time.Unix(r.trial, 0).AddDate(0, 0, AgentTrialDays)):
		a.Kind, a.Quota = AgentTrial, AgentTrialReplies
		a.Since = time.Unix(r.trial, 0)
		a.Resets = a.Since.AddDate(0, 0, AgentTrialDays)
	case r.trial == 0:
		a.Kind = AgentNoPlan
	default:
		a.Kind = AgentEnded
	}
	if a.Quota > 0 {
		if err := p.db.QueryRow(`SELECT count(*) FROM wa_agent_runs WHERE tenant_id = ? AND at >= ? AND outcome IN `+agentSentOutcomes,
			tenantID, a.Since.Unix()).Scan(&a.Used); err != nil {
			return AgentAllowance{}, err
		}
	}
	a.Exhausted = a.Used >= a.Quota
	return a, nil
}

// StartAgentTrial starts the account's free trial, once. It reports
// whether the trial started now.
func (p *Platform) StartAgentTrial(tenantID string) (bool, error) {
	res, err := p.db.Exec(`INSERT INTO wa_agent_plans (tenant_id, trial_start) VALUES (?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET trial_start = excluded.trial_start WHERE wa_agent_plans.trial_start = 0`, tenantID, time.Now().Unix())
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// SetAgentSubscription records the account's agent plan as last seen from
// Stripe. A trial already used stays used.
func (p *Platform) SetAgentSubscription(tenantID, plan, subscription, status string, periodEnd time.Time) error {
	var end int64
	if !periodEnd.IsZero() {
		end = periodEnd.Unix()
	}
	_, err := p.db.Exec(`INSERT INTO wa_agent_plans (tenant_id, plan, subscription, status, period_end, trial_start) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET plan = excluded.plan, subscription = excluded.subscription, status = excluded.status,
		period_end = excluded.period_end, trial_start = CASE WHEN wa_agent_plans.trial_start = 0 THEN excluded.trial_start ELSE wa_agent_plans.trial_start END`,
		tenantID, plan, subscription, status, end, time.Now().Unix())
	return err
}

// AgentSubscription is the Stripe subscription recorded for the account's
// agent plan, or "".
func (p *Platform) AgentSubscription(tenantID string) string {
	r, _ := p.agentPlanRow(tenantID)
	return r.sub
}

// reasonQuota is why a conversation waits for the owner when the plan's
// replies are used up.
const reasonQuota = "the agent's replies for this period are used up"

// agentQuotaNotice emails the owner once a period when 80% and when all of
// the plan's replies are used.
func (p *Platform) agentQuotaNotice(tenantID string, a AgentAllowance) {
	if p.cfg.OwnerNotify == nil || a.Quota == 0 {
		return
	}
	level := 0
	switch {
	case a.Used >= a.Quota:
		level = 100
	case a.Used*100 >= a.Quota*80:
		level = 80
	default:
		return
	}
	key := fmt.Sprintf("wa-quota:%s:%d:%d", tenantID, a.Since.Unix(), level)
	if !p.allowDurable(key, 1, 45*24*time.Hour) {
		return
	}
	what := "your WhatsApp agent's free trial"
	if a.Kind != AgentTrial {
		what = "your WhatsApp agent's " + a.Plan.Name + " plan"
	}
	var subject, text string
	if level == 100 {
		subject = "WhatsApp agent: replies used up"
		text = fmt.Sprintf("All %s replies of %s are used. The agent stops answering until %s; new messages wait for you in Conversations.\n\n",
			thousands(a.Quota), what, a.Resets.In(agentDay).Format("2 Jan"))
	} else {
		subject = "WhatsApp agent: 80% of replies used"
		text = fmt.Sprintf("%s of the %s replies of %s are used. When they run out, the agent stops answering until %s.\n\n",
			thousands(a.Used), thousands(a.Quota), what, a.Resets.In(agentDay).Format("2 Jan"))
	}
	text += "Choose a plan with more replies: " + p.cfg.SiteURL + "/account/whatsapp/agent#plan\n"
	p.cfg.OwnerNotify(context.Background(), tenantID, subject, text)
}

// thousands writes n with comma separators: 20000 -> "20,000".
func thousands(n int) string {
	s := fmt.Sprint(n)
	if n < 0 {
		return s
	}
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

// checkAgentAllowance is run before the agent answers: false means the
// plan's replies are used up (the conversation then waits for the owner).
func (p *Platform) checkAgentAllowance(tenantID string, conversationID int64) (bool, string) {
	a, err := p.AgentAllowance(tenantID)
	if err != nil {
		slog.Error("whatsapp agent allowance", "tenant", tenantID, "err", err)
		return true, "" // a database error should not silence the agent
	}
	if a.Unlimited() {
		return true, ""
	}
	if !a.Exhausted {
		p.agentQuotaNotice(tenantID, AgentAllowance{Kind: a.Kind, Plan: a.Plan, Quota: a.Quota, Used: a.Used + 1, Since: a.Since, Resets: a.Resets})
		return true, ""
	}
	why := "no agent plan"
	switch a.Kind {
	case AgentTrial, AgentPaid, AgentIncluded:
		why = fmt.Sprintf("%d of %d replies used", a.Used, a.Quota)
		p.agentQuotaNotice(tenantID, a)
	case AgentEnded:
		why = "the trial or plan ended"
	}
	if err := p.flagForOwner(tenantID, conversationID, reasonQuota); err != nil {
		slog.Error("flag whatsapp conversation", "err", err)
	}
	return false, why
}
