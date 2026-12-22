package web_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/stripe"
	"github.com/arif-rachim/renoxium/internal/web"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// The WhatsApp agent's plans: the trial starts when the owner switches the
// agent on, a plan is bought through Stripe Checkout, and the public pages
// show the prices once merchants can connect a number.
func TestAgentPlans(t *testing.T) {
	e := newEnvPlans(t, true, func(c *platform.Config) {
		c.AgentBilling = true
		c.WhatsAppOnboarding = &whatsapp.Onboarding{AppID: "4242", AppSecret: "app-secret", BaseURL: "http://127.0.0.1:1"}
	})
	e.site.WhatsApp.SignupAppID, e.site.WhatsApp.SignupConfigID = "4242", "cfg-9"
	fb := &fakeBilling{}
	e.site.Billing = web.Billing{Stripe: &stripe.Client{Key: "sk_test_x", BaseURL: fb.server(t).URL}, WebhookSecret: "whsec_billing",
		AgentPrices: map[string]string{"starter": "price_starter", "growth": "price_growth", "pro": "price_pro"}}
	c := e.browser()
	e.signup(c, "salon@shop.test")
	uid := mustUser(t, e, "salon@shop.test")
	page := func(path string) string {
		t.Helper()
		r, err := c.Get(e.base + path)
		if err != nil {
			t.Fatal(err)
		}
		return read(t, r)
	}
	post := func(path string, form url.Values) (int, string) {
		t.Helper()
		form.Set("csrf", e.csrf(c, "/account/whatsapp/agent"))
		r, err := c.PostForm(e.base+path, form)
		if err != nil {
			t.Fatal(err)
		}
		read(t, r)
		return r.StatusCode, r.Header.Get("Location")
	}

	for path, want := range map[string][]string{
		"/":           {"From AED 249 a month · 14 days free", "/pricing#agent"},
		"/pricing":    {`id="agent"`, "AED 1,299", "Most popular", "20,000 replies a month", "Start 14 days free"},
		"/ar/pricing": {"الأكثر اختياراً", "1,299 درهماً"},
		"/features":   {"From AED 249 a month"},
	} {
		r, err := e.browser().Get(e.base + path)
		if err != nil {
			t.Fatal(err)
		}
		p := read(t, r)
		for _, w := range want {
			if !strings.Contains(p, w) {
				t.Fatalf("%s lacks %q", path, w)
			}
		}
	}

	p := page("/account/whatsapp/agent")
	if !strings.Contains(p, "0 of 5 steps done") || !strings.Contains(p, "starts a 14-day free trial") || !strings.Contains(p, "Choose Growth") {
		t.Fatalf("agent page before a number: %s", p)
	}
	if err := e.p.UpsertWhatsAppAccount(platform.WAAccount{TenantID: uid, PhoneNumberID: "555"}, "tok"); err != nil {
		t.Fatal(err)
	}
	accs, _ := e.p.WhatsAppAccounts(uid)
	code, loc := post("/account/whatsapp/agent/enabled", url.Values{"account_id": {itoa(accs[0].ID)}, "on": {"1"}})
	if code != 303 || !strings.Contains(loc, "free+trial+started") {
		t.Fatalf("switch on: %d %s", code, loc)
	}
	if a, _ := e.p.AgentAllowance(uid); a.Kind != platform.AgentTrial || a.Quota != platform.AgentTrialReplies {
		t.Fatalf("after switching on: %+v", a)
	}
	if p := page("/account/whatsapp/agent"); !strings.Contains(p, "Free trial") || !strings.Contains(p, "<b>0</b> of 200") {
		t.Fatalf("agent page in the trial: %s", p)
	}

	code, loc = post("/account/whatsapp/agent/plan", url.Values{"action": {"subscribe"}, "plan": {"growth"}})
	if code != 303 || loc != "https://checkout.stripe.com/c/pay/cs_sub" {
		t.Fatalf("subscribe: %d %s", code, loc)
	}
	co := fb.checkouts[len(fb.checkouts)-1]
	if co.Get("mode") != "subscription" || co.Get("line_items[0][price]") != "price_growth" || co.Get("subscription_data[metadata][rx_plan]") != "agent_growth" {
		t.Fatalf("checkout: %v", co)
	}
	if code, loc := post("/account/whatsapp/agent/plan", url.Values{"action": {"subscribe"}, "plan": {"gold"}}); code != 303 || !strings.Contains(loc, "Choose+a+plan") {
		t.Fatalf("unknown plan: %d %s", code, loc)
	}

	fb.status, fb.price = "active", "price_growth"
	p = page("/account/whatsapp/agent?plan=done")
	if !strings.Contains(p, "Growth · AED 549 a month") || !strings.Contains(p, "Change or cancel the plan") || !strings.Contains(p, "of 5,000") {
		t.Fatalf("agent page with a plan: %s", p)
	}
	if a, _ := e.p.AgentAllowance(uid); a.Kind != platform.AgentPaid || a.Plan.ID != "growth" {
		t.Fatalf("after paying: %+v", a)
	}
	if p := page("/billing"); !strings.Contains(p, "WhatsApp agent") || !strings.Contains(p, "Growth") || !strings.Contains(p, "Change plan") {
		t.Fatalf("billing page: %s", p)
	}

	// A cancelled plan, after the trial, stops the agent.
	fb.status = "canceled"
	page("/account/whatsapp/agent?plan=done")
	if a, _ := e.p.AgentAllowance(uid); a.Kind != platform.AgentTrial && a.Kind != platform.AgentEnded {
		t.Fatalf("after cancelling: %+v", a)
	}
}

// Without agent prices nothing changes: the agent is not limited and the
// home page still says the agent is coming.
func TestAgentPlansOff(t *testing.T) {
	e := newEnvPlans(t, true)
	if a, _ := e.p.AgentAllowance("anyone"); !a.Unlimited() {
		t.Fatalf("allowance: %+v", a)
	}
	r, err := e.browser().Get(e.base + "/")
	if err != nil {
		t.Fatal(err)
	}
	if p := read(t, r); !strings.Contains(p, "Coming soon") || strings.Contains(p, "From AED 249") {
		t.Fatal("home page shows agent prices without plans")
	}
}
