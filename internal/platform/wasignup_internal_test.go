package platform

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/llm"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
	"github.com/arif-rachim/renoxium/internal/whatsapp/watest"
)

// newSignupTest is an agent test whose Embedded Signup calls go to a fake
// Graph API (watest.Graph).
func newSignupTest(t *testing.T, cfg func(*Config)) (*agentTest, *watest.Graph) {
	t.Helper()
	g := watest.NewGraph(t)
	a := newAgentTest(t, &llm.Stub{}, func(c *Config) {
		c.WhatsAppOnboarding = &whatsapp.Onboarding{AppID: g.AppID, AppSecret: g.AppSecret, BaseURL: g.URL}
		if cfg != nil {
			cfg(c)
		}
	})
	return a, g
}

// signup runs a whole try: start, then the browser's messages in order.
func signup(t *testing.T, a *agentTest, tenant, mode string, steps ...func(id string) (WASignup, error)) WASignup {
	t.Helper()
	s, err := a.p.StartWhatsAppSignup(tenant, tenant, mode, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range steps {
		if s, err = step(s.ID); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func (a *agentTest) code(tenant, code string) func(string) (WASignup, error) {
	return func(id string) (WASignup, error) {
		return a.p.SignupCode(context.Background(), tenant, tenant, id, code)
	}
}

func (a *agentTest) event(tenant string, ev SignupEvent) func(string) (WASignup, error) {
	return func(id string) (WASignup, error) {
		return a.p.SignupSession(context.Background(), tenant, tenant, id, ev)
	}
}

var finish = SignupEvent{Event: "FINISH", WABAID: "90001", PhoneNumberID: "22222", BusinessID: "7770001"}

// A new number: the IDs come before the code, every ID is checked with the
// token, the number is registered with a PIN the owner can read, and the
// token and PIN are stored encrypted.
func TestWhatsAppSignupCloud(t *testing.T) {
	a, g := newSignupTest(t, nil)
	s := signup(t, a, "u2", SignupCloudAPI, a.event("u2", finish), a.code("u2", "good-code"))
	if s.Status != SignupConnected || s.Error != "" || s.AccountID == 0 {
		t.Fatalf("signup %+v", s)
	}
	want := "GET /oauth/access_token,GET /debug_token,GET /90001/phone_numbers,GET /90001,POST /90001/subscribed_apps,POST /22222/register"
	if got := strings.Join(g.Calls(), ","); got != want {
		t.Fatalf("calls\n%s\nwant\n%s", got, want)
	}
	acc, ok, _ := a.p.WhatsAppAccountByNumber("22222")
	if !ok || acc.TenantID != "u2" || acc.AgentEnabled || acc.Coexistence || acc.DisplayNumber != "+971 50 000 0222" || acc.BusinessID != "7770001" || acc.WABAID != "90001" {
		t.Fatalf("account %+v", acc)
	}
	if tok, err := a.p.WhatsAppAccountToken("u2", "22222"); err != nil || tok != "biz-token" {
		t.Fatalf("token %q %v", tok, err)
	}
	var raw, rawPIN, tryToken []byte
	a.p.db.QueryRow(`SELECT token, pin FROM wa_accounts WHERE phone_number_id = '22222'`).Scan(&raw, &rawPIN)
	pin, err := a.p.WhatsAppPIN("u2", acc.ID)
	if err != nil || len(pin) != 6 || pin != g.PINs["22222"] {
		t.Fatalf("PIN %q (Meta has %q) %v", pin, g.PINs["22222"], err)
	}
	if strings.Contains(string(raw), "biz-token") || strings.Contains(string(rawPIN), pin) {
		t.Fatal("token or PIN stored in clear")
	}
	a.p.db.QueryRow(`SELECT token FROM wa_signups WHERE id = ?`, s.ID).Scan(&tryToken)
	if len(tryToken) != 0 {
		t.Fatal("the try kept the token after connecting")
	}
	if _, err := a.p.WhatsAppPIN("u3", acc.ID); err == nil {
		t.Fatal("another tenant read the PIN")
	}
	if prof, err := a.p.AgentProfile("u2"); err != nil || prof.BusinessName != "Cake Corner" || prof.Fallback != DefaultAgentFallback {
		t.Fatalf("profile %+v %v", prof, err)
	}
	if g.Count("/smb_app_data") != 0 {
		t.Fatal("a new number was synced")
	}
	// The same code again, or the event again, changes nothing.
	n := len(g.Calls())
	a.p.SignupCode(context.Background(), "u2", "u2", s.ID, "good-code")
	a.p.SignupSession(context.Background(), "u2", "u2", s.ID, finish)
	if len(g.Calls()) != n {
		t.Fatalf("a finished try called Meta again: %v", g.Calls()[n:])
	}
	// The try belongs to its user and tenant.
	if _, err := a.p.WhatsAppSignup("u3", "u3", s.ID); !errors.Is(err, ErrSignupNotFound) {
		t.Fatalf("other tenant read the try: %v", err)
	}
	if _, err := a.p.SignupCode(context.Background(), "u3", "u3", s.ID, "x"); !errors.Is(err, ErrSignupNotFound) {
		t.Fatalf("other tenant sent a code: %v", err)
	}
}

// The code alone is enough when the token has one account with one number:
// the server does not wait for Meta's event.
func TestWhatsAppSignupCodeFirst(t *testing.T) {
	a, _ := newSignupTest(t, nil)
	s := signup(t, a, "u2", SignupCloudAPI, a.code("u2", "good-code"))
	if s.Status != SignupConnected {
		t.Fatalf("signup %+v", s)
	}
	// The late event is ignored.
	if s, _ = a.p.SignupSession(context.Background(), "u2", "u2", s.ID, finish); s.Status != SignupConnected {
		t.Fatalf("after event %+v", s)
	}
}

// A WhatsApp Business app number: no register, then the contacts and the
// history are asked once each, in that order, and their request IDs kept.
func TestWhatsAppSignupCoexistence(t *testing.T) {
	a, g := newSignupTest(t, nil)
	g.Edit(func(g *watest.Graph) {
		w := g.WABAs["90001"]
		w.Numbers[0].OnBizApp = true
		g.WABAs["90001"] = w
	})
	s := signup(t, a, "u2", SignupCoexistence, a.code("u2", "good-code"),
		a.event("u2", SignupEvent{Event: "FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING", WABAID: "90001", PhoneNumberID: "22222"}))
	if s.Status != SignupConnected {
		t.Fatalf("signup %+v", s)
	}
	if g.Count("/register") != 0 {
		t.Fatal("coexistence number registered")
	}
	var syncs []string
	for _, c := range g.Calls() {
		if strings.HasSuffix(c, "/smb_app_data") {
			syncs = append(syncs, c)
		}
	}
	if len(syncs) != 2 {
		t.Fatalf("syncs %v", g.Calls())
	}
	acc, _, _ := a.p.WhatsAppAccountByNumber("22222")
	if !acc.Coexistence || acc.SyncContactsID != "req-22222-smb_app_state_sync" || acc.SyncHistoryID != "req-22222-history" || acc.SyncError != "" {
		t.Fatalf("account %+v", acc)
	}
	if pin, _ := a.p.WhatsAppPIN("u2", acc.ID); pin != "" {
		t.Fatal("a PIN for an app number")
	}
	// Asked once only: again (the owner's button, the sweep) calls nothing.
	a.p.SyncWhatsAppApp(context.Background(), "u2", acc.ID)
	a.p.retryWhatsAppSyncs(context.Background(), time.Now().Add(time.Hour))
	if g.Count("/smb_app_data") != 2 {
		t.Fatalf("synced twice: %v", g.Calls())
	}
}

// A failed history request is asked again, once; contacts are not asked
// twice.
func TestWhatsAppSyncRetry(t *testing.T) {
	a, g := newSignupTest(t, nil)
	g.Edit(func(g *watest.Graph) {
		w := g.WABAs["90001"]
		w.Numbers[0].OnBizApp = true
		g.WABAs["90001"] = w
		g.Fail["POST /22222/smb_app_data"] = 1
	})
	signup(t, a, "u2", SignupCoexistence, a.code("u2", "good-code"))
	acc, _, _ := a.p.WhatsAppAccountByNumber("22222")
	if acc.SyncContactsID != "" || acc.SyncError == "" {
		t.Fatalf("after failure %+v", acc)
	}
	g.Edit(func(g *watest.Graph) { delete(g.Fail, "POST /22222/smb_app_data") })
	if err := a.p.SyncWhatsAppApp(context.Background(), "u2", acc.ID); err != nil {
		t.Fatal(err)
	}
	acc, _, _ = a.p.WhatsAppAccountByNumber("22222")
	if acc.SyncContactsID == "" || acc.SyncHistoryID == "" || acc.SyncError != "" {
		t.Fatalf("after retry %+v", acc)
	}
	// After 24 hours Meta refuses; Renoxium does not even ask.
	a.p.db.Exec(`UPDATE wa_accounts SET sync_history_id = '', connected_at = ? WHERE tenant_id = 'u2'`, time.Now().Add(-25*time.Hour).Unix())
	n := g.Count("/smb_app_data")
	a.p.SyncWhatsAppApp(context.Background(), "u2", acc.ID)
	if g.Count("/smb_app_data") != n {
		t.Fatal("synced after 24 hours")
	}
	if acc, _, _ = a.p.WhatsAppAccountByNumber("22222"); !strings.Contains(acc.SyncError, "24 hours") {
		t.Fatalf("late sync error %q", acc.SyncError)
	}
}

// Closing Meta's window, or Meta's error, ends the try and keeps the
// session ID and error code for Meta support.
func TestWhatsAppSignupCancelAndError(t *testing.T) {
	a, g := newSignupTest(t, nil)
	s := signup(t, a, "u2", SignupCloudAPI, a.event("u2", SignupEvent{Event: "CANCEL", CurrentStep: "PHONE_NUMBER_SETUP"}))
	if s.Status != SignupCancelled || !strings.Contains(s.Error, "PHONE_NUMBER_SETUP") || !s.Done() {
		t.Fatalf("cancel %+v", s)
	}
	s = signup(t, a, "u2", SignupCloudAPI, a.event("u2", SignupEvent{Event: "ERROR", SessionID: "sess-1", ErrorCode: "524126", Message: "The number is not eligible"}))
	if s.Status != SignupFailed || s.Retryable || s.SessionID != "sess-1" || s.ErrorCode != "524126" || !strings.Contains(s.Error, "not eligible") {
		t.Fatalf("error %+v", s)
	}
	if latest, ok, _ := a.p.LatestWhatsAppSignup("u2"); !ok || latest.ID != s.ID {
		t.Fatalf("latest %+v %v", latest, ok)
	}
	if len(g.Calls()) != 0 || a.p.TenantHasWhatsApp("u2") {
		t.Fatalf("Meta called or number stored: %v", g.Calls())
	}
}

// A code Meta refuses (expired or used) ends the try; it is never retried.
func TestWhatsAppSignupExpiredCode(t *testing.T) {
	a, g := newSignupTest(t, nil)
	s := signup(t, a, "u2", SignupCloudAPI, a.code("u2", "old-code"))
	if s.Status != SignupFailed || s.Retryable || s.Step != "code" || !strings.Contains(s.Error, "expired") {
		t.Fatalf("signup %+v", s)
	}
	if s, _ = a.p.SignupRetry(context.Background(), "u2", "u2", s.ID); s.Status != SignupFailed {
		t.Fatalf("retry %+v", s)
	}
	a.p.SignupCode(context.Background(), "u2", "u2", s.ID, "good-code")
	if g.Count("/oauth/access_token") != 1 || a.p.TenantHasWhatsApp("u2") {
		t.Fatalf("calls %v", g.Calls())
	}
	// Meta's later FINISH event does not revive it.
	if s, _ = a.p.SignupSession(context.Background(), "u2", "u2", s.ID, finish); s.Status != SignupFailed {
		t.Fatalf("after event %+v", s)
	}
}

// IDs from the browser are never trusted: an account the token was not
// given, a number outside the account, a malformed ID, or a token of
// another app all fail without storing anything.
func TestWhatsAppSignupFakeIDs(t *testing.T) {
	a, g := newSignupTest(t, nil)
	g.Edit(func(g *watest.Graph) {
		for _, c := range []string{"c1", "c2", "c3"} {
			g.Codes[c] = "biz-token"
		}
		g.Codes["c4"] = "other-app-token"
		g.Tokens["other-app-token"] = watest.GraphToken{AppID: "9999", WABAs: []string{"90001"}}
		g.WABAs["90002"] = watest.GraphWABA{Business: "888", Numbers: []watest.GraphNumber{{ID: "44444", Display: "+1 555 0100"}}}
	})
	cases := []struct {
		name, code string
		ev         SignupEvent
		want       string
	}{
		{"waba of someone else", "c1", SignupEvent{Event: "FINISH", WABAID: "90002", PhoneNumberID: "44444"}, "not shared"},
		{"number outside the waba", "c2", SignupEvent{Event: "FINISH", WABAID: "90001", PhoneNumberID: "44444"}, "not in the WhatsApp account"},
		{"malformed id", "c3", SignupEvent{Event: "FINISH", WABAID: "../90001", PhoneNumberID: "22222"}, "does not understand"},
		{"token of another app", "c4", finish, "does not belong to Renoxium"},
	}
	for _, c := range cases {
		s := signup(t, a, "u2", SignupCloudAPI, a.event("u2", c.ev), a.code("u2", c.code))
		if s.Status != SignupFailed || s.Retryable || !strings.Contains(s.Error, c.want) {
			t.Errorf("%s: %+v", c.name, s)
		}
	}
	if a.p.TenantHasWhatsApp("u2") || g.Count("/subscribed_apps") != 0 || g.Count("/register") != 0 {
		t.Fatalf("stored or onboarded: %v", g.Calls())
	}
}

// A WhatsApp Business account or number of another tenant is refused.
func TestWhatsAppSignupTaken(t *testing.T) {
	a, g := newSignupTest(t, nil)
	g.Edit(func(g *watest.Graph) {
		g.Codes["rival-code"], g.Codes["rival-code-2"] = "rival-token", "rival-token"
		g.Tokens["rival-token"] = watest.GraphToken{AppID: "4242", WABAs: []string{"90001"}}
	})
	if s := signup(t, a, "u2", SignupCloudAPI, a.code("u2", "good-code")); s.Status != SignupConnected {
		t.Fatalf("first %+v", s)
	}
	s := signup(t, a, "u3", SignupCloudAPI, a.code("u3", "rival-code"))
	if s.Status != SignupFailed || !strings.Contains(s.Error, "another Renoxium account") {
		t.Fatalf("taken WABA %+v", s)
	}
	if acc, _, _ := a.p.WhatsAppAccountByNumber("22222"); acc.TenantID != "u2" {
		t.Fatalf("number moved to %s", acc.TenantID)
	}
	// Renoxium's own number (tenant zero's) cannot be connected either.
	a.p.cfg.WhatsAppAgentTenant = "u1"
	g.Edit(func(g *watest.Graph) {
		g.WABAs["90003"] = watest.GraphWABA{Numbers: []watest.GraphNumber{{ID: "111"}}}
		g.Tokens["rival-token"] = watest.GraphToken{AppID: "4242", WABAs: []string{"90003"}}
	})
	if s := signup(t, a, "u3", SignupCloudAPI, a.code("u3", "rival-code-2")); s.Status != SignupFailed || !strings.Contains(s.Error, "Renoxium's own number") {
		t.Fatalf("own number %+v", s)
	}
}

// Several numbers in the account: the owner picks one.
func TestWhatsAppSignupPick(t *testing.T) {
	a, g := newSignupTest(t, nil)
	g.Edit(func(g *watest.Graph) {
		w := g.WABAs["90001"]
		w.Numbers = append(w.Numbers, watest.GraphNumber{ID: "33333", Display: "+971 50 000 0333", Name: "Cake Corner 2"})
		g.WABAs["90001"] = w
	})
	s := signup(t, a, "u2", SignupCloudAPI, a.code("u2", "good-code"))
	if s.Status != SignupWaiting { // Meta's window may still name the number
		t.Fatalf("before event %+v", s)
	}
	s, _ = a.p.SignupSession(context.Background(), "u2", "u2", s.ID, SignupEvent{Event: "FINISH_ONLY_WABA", WABAID: "90001"})
	if s.Status != SignupPick || len(s.Choices) != 2 {
		t.Fatalf("pick %+v", s)
	}
	if _, err := a.p.SignupPickNumber(context.Background(), "u2", "u2", s.ID, "55555"); err == nil {
		t.Fatal("a number not offered was picked")
	}
	s, err := a.p.SignupPickNumber(context.Background(), "u2", "u2", s.ID, "33333")
	if err != nil || s.Status != SignupConnected || s.DisplayNumber != "+971 50 000 0333" {
		t.Fatalf("picked %+v %v", s, err)
	}
}

// A number that already has a two-step PIN: the owner types it.
func TestWhatsAppSignupExistingPIN(t *testing.T) {
	a, g := newSignupTest(t, nil)
	g.Edit(func(g *watest.Graph) { g.PINs["22222"] = "123456" })
	s := signup(t, a, "u2", SignupCloudAPI, a.code("u2", "good-code"))
	if s.Status != SignupNeedPIN {
		t.Fatalf("signup %+v", s)
	}
	if _, err := a.p.SignupPIN(context.Background(), "u2", "u2", s.ID, "12ab"); err == nil {
		t.Fatal("bad PIN format accepted")
	}
	s, _ = a.p.SignupPIN(context.Background(), "u2", "u2", s.ID, "000000")
	if s.Status != SignupNeedPIN || !strings.Contains(s.Error, "not the number's PIN") {
		t.Fatalf("wrong PIN %+v", s)
	}
	s, _ = a.p.SignupPIN(context.Background(), "u2", "u2", s.ID, "123456")
	if s.Status != SignupConnected {
		t.Fatalf("right PIN %+v", s)
	}
	if pin, _ := a.p.WhatsAppPIN("u2", s.AccountID); pin != "123456" {
		t.Fatalf("stored PIN %q", pin)
	}
}

// A step that fails at Meta continues from that step: the code is not
// exchanged again.
func TestWhatsAppSignupRetry(t *testing.T) {
	a, g := newSignupTest(t, nil)
	g.Edit(func(g *watest.Graph) { g.Fail["POST /90001/subscribed_apps"] = 1 })
	s := signup(t, a, "u2", SignupCloudAPI, a.code("u2", "good-code"))
	if s.Status != SignupFailed || !s.Retryable || s.Step != "subscribe" {
		t.Fatalf("failed %+v", s)
	}
	g.Edit(func(g *watest.Graph) { delete(g.Fail, "POST /90001/subscribed_apps") })
	s, err := a.p.SignupRetry(context.Background(), "u2", "u2", s.ID)
	if err != nil || s.Status != SignupConnected {
		t.Fatalf("retry %+v %v", s, err)
	}
	if g.Count("/oauth/access_token") != 1 || g.Count("/debug_token") != 1 || g.Count("/subscribed_apps") != 2 {
		t.Fatalf("calls %v", g.Calls())
	}
	// A token Meta no longer accepts cannot be retried.
	g.Edit(func(g *watest.Graph) {
		g.Codes["c2"] = "t2"
		g.Tokens["t2"] = watest.GraphToken{AppID: "4242", WABAs: []string{"90002"}}
		g.WABAs["90002"] = watest.GraphWABA{Numbers: []watest.GraphNumber{{ID: "66666"}}}
		g.Fail["POST /90002/subscribed_apps"] = 190
	})
	if s := signup(t, a, "u3", SignupCloudAPI, a.code("u3", "c2")); s.Status != SignupFailed || s.Retryable {
		t.Fatalf("190 %+v", s)
	}
}

func TestWhatsAppSignupOff(t *testing.T) {
	a := newAgentTest(t, &llm.Stub{}, nil)
	if _, err := a.p.StartWhatsAppSignup("u2", "u2", SignupCloudAPI, ""); !errors.Is(err, ErrSignupOff) {
		t.Fatalf("off: %v", err)
	}
}

func TestWhatsAppDisconnect(t *testing.T) {
	a, g := newSignupTest(t, nil)
	signup(t, a, "u2", SignupCloudAPI, a.code("u2", "good-code"))
	acc, _, _ := a.p.WhatsAppAccountByNumber("22222")
	_, conv, _, err := a.p.RecordInboundAndEnqueue(acc, whatsappIncoming("wamid.d1", "+971500000009", "Hello"), "reply")
	if err != nil {
		t.Fatal(err)
	}
	// Another tenant cannot disconnect it.
	if err := a.p.DisconnectWhatsApp(context.Background(), "u1", acc.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other tenant: %v", err)
	}
	g.Edit(func(g *watest.Graph) { g.Fail["DELETE /90001/subscribed_apps"] = 200 }) // already removed on Meta's side
	if err := a.p.DisconnectWhatsApp(context.Background(), "u2", acc.ID); err != nil {
		t.Fatal(err)
	}
	if got := g.Calls(); got[len(got)-1] != "DELETE /90001/subscribed_apps" {
		t.Fatalf("calls %v", got)
	}
	if _, ok, _ := a.p.WhatsAppAccountByNumber("22222"); ok {
		t.Fatal("row kept")
	}
	if _, err := a.p.WhatsAppAccountToken("u2", "22222"); err == nil {
		t.Fatal("token kept")
	}
	var status, lastErr string
	a.p.db.QueryRow(`SELECT status, last_error FROM wa_jobs WHERE tenant_id = 'u2' AND conversation_id = ?`, conv).Scan(&status, &lastErr)
	if status != "dead" || lastErr != "disconnected" {
		t.Fatalf("job %s %q", status, lastErr)
	}
	if msgs, _ := a.p.ConversationMessages("u2", conv, 10); len(msgs) != 1 || !a.p.TenantHasWhatsAppData("u2") {
		t.Fatalf("conversation not kept: %d", len(msgs))
	}
	if d, _ := a.p.WhatsAppDisconnects("u2"); len(d) != 1 || d[0].PhoneNumberID != "22222" || d[0].Reason != "disconnected" {
		t.Fatalf("disconnects %+v", d)
	}
	// Connecting it again clears the disconnected state.
	g.Edit(func(g *watest.Graph) { g.Codes["again"] = "biz-token" })
	if s := signup(t, a, "u2", SignupCloudAPI, a.code("u2", "again")); s.Status != SignupConnected {
		t.Fatalf("again %+v", s)
	}
	if d, _ := a.p.WhatsAppDisconnects("u2"); len(d) != 0 {
		t.Fatalf("disconnects after reconnect %+v", d)
	}
	// Renoxium's own number cannot be disconnected here.
	a.p.cfg.WhatsAppSignInNumberID = "111"
	if err := a.p.DisconnectWhatsApp(context.Background(), "u1", a.acc.ID); !errors.Is(err, ErrOwnNumber) {
		t.Fatalf("own number: %v", err)
	}
}

// The merchant disconnects Renoxium in the WhatsApp Business app: the
// number is shown as disconnected and nothing more is sent on it.
func TestWhatsAppPartnerRemoved(t *testing.T) {
	n := &notices{}
	a, g := newSignupTest(t, func(c *Config) { c.OwnerNotify = n.add; c.WhatsAppAgentTenant = "u1" })
	g.Edit(func(g *watest.Graph) {
		w := g.WABAs["90001"]
		w.Numbers[0].OnBizApp = true
		g.WABAs["90001"] = w
	})
	signup(t, a, "u2", SignupCoexistence, a.code("u2", "good-code"))
	ev, err := whatsapp.ParseWebhook([]byte(`{"object":"whatsapp_business_account","entry":[{"id":"55555","time":1,"changes":[{"field":"account_update",
		"value":{"event":"PARTNER_REMOVED","waba_info":{"waba_id":"90001"},"disconnection_info":{"initiated_by":"USER","reason":"PRIMARY_INACTIVITY"}}}]}]}`))
	if err != nil || len(ev.AccountUpdates) != 1 || ev.AccountUpdates[0].WABAID != "90001" {
		t.Fatalf("parse %+v %v", ev, err)
	}
	if err := a.p.ApplyWhatsAppAccountUpdate(ev.AccountUpdates[0]); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := a.p.WhatsAppAccountByNumber("22222"); ok {
		t.Fatal("number kept after PARTNER_REMOVED")
	}
	if d, _ := a.p.WhatsAppDisconnects("u2"); len(d) != 1 || d[0].Reason != "partner removed" {
		t.Fatalf("disconnects %+v", d)
	}
	if got := strings.Join(n.all(), "|"); !strings.Contains(got, "u2|WhatsApp: your number was disconnected") {
		t.Fatalf("notices %s", got)
	}
	// For Renoxium's own number it only marks the health.
	a.p.db.Exec(`UPDATE wa_accounts SET waba_id = '90009' WHERE phone_number_id = '111'`)
	if err := a.p.ApplyWhatsAppAccountUpdate(whatsapp.AccountUpdate{WABAID: "90009", Event: "PARTNER_REMOVED"}); err != nil {
		t.Fatal(err)
	}
	if own, ok, _ := a.p.WhatsAppAccountByNumber("111"); !ok || own.Health != HealthRestricted {
		t.Fatalf("own number %+v %v", own, ok)
	}
}

// The history and contacts of a coexistence number are stored for the
// owner without waking the agent or opening the 24-hour window.
func TestWhatsAppHistoryAndContacts(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "agent answer", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, nil)
	a.p.db.Exec(`UPDATE wa_accounts SET waba_id = '90001', coexistence = 1 WHERE phone_number_id = '111'`)
	a.p.SetWhatsAppAgentEnabled("u1", a.acc.ID, true)
	payload := `{"object":"whatsapp_business_account","entry":[{"id":"90001","changes":[
	{"field":"history","value":{"messaging_product":"whatsapp","metadata":{"display_phone_number":"15550001111","phone_number_id":"111"},
	 "history":[{"metadata":{"phase":0,"chunk_order":1,"progress":100},"threads":[
	  {"id":"971500000042","messages":[
	   {"from":"971500000042","id":"wamid.h1","timestamp":"1700000000","type":"text","text":{"body":"Is the cake ready?"},"history_context":{"status":"read"}},
	   {"from":"15550001111","id":"wamid.h2","timestamp":"1700000100","type":"text","text":{"body":"Yes, come at 5"},"history_context":{"status":"delivered"}}]},
	  {"context":{"user_id":"US.1"},"messages":[{"from_user_id":"US.1","id":"wamid.h3","timestamp":"1700000200","type":"text","text":{"body":"no phone"}}]}]}]}},
	{"field":"smb_app_state_sync","value":{"messaging_product":"whatsapp","metadata":{"display_phone_number":"15550001111","phone_number_id":"111"},
	 "state_sync":[{"type":"contact","contact":{"full_name":"Layla Hassan","first_name":"Layla","phone_number":"+971 50 000 0042"},"action":"add","metadata":{"timestamp":"1700000300"}},
	  {"type":"contact","contact":{"phone_number":"971500000043"},"action":"remove","metadata":{"timestamp":"1700000300"}}]}}]}]}`
	ev, err := whatsapp.ParseWebhook([]byte(payload))
	if err != nil || len(ev.History) != 1 || len(ev.Contacts) != 1 || len(ev.Messages) != 0 {
		t.Fatalf("parse %+v %v", ev, err)
	}
	h := ev.History[0]
	if h.WABAID != "90001" || h.Progress != 100 || len(h.Threads) != 2 || h.Threads[0].Phone != "+971500000042" || h.Threads[1].Phone != "" {
		t.Fatalf("history %+v", h)
	}
	if n, err := a.p.ApplyWhatsAppHistory(h); n != 2 || err != nil {
		t.Fatalf("apply history %d %v", n, err)
	}
	if n, _ := a.p.ApplyWhatsAppHistory(h); n != 0 {
		t.Fatalf("history stored twice: %d", n)
	}
	if n, err := a.p.ApplyWhatsAppContacts(ev.Contacts[0]); n != 1 || err != nil {
		t.Fatalf("apply contacts %d %v", n, err)
	}
	var conv, inbound int64
	var name string
	a.p.db.QueryRow(`SELECT c.id, c.last_inbound_at, k.name FROM wa_conversations c JOIN wa_contacts k ON k.id = c.contact_id
		WHERE c.tenant_id = 'u1' AND k.wa_id = '+971500000042'`).Scan(&conv, &inbound, &name)
	if inbound != 0 || name != "Layla Hassan" {
		t.Fatalf("conversation window %d name %q", inbound, name)
	}
	msgs, _ := a.p.ConversationMessages("u1", conv, 10)
	if len(msgs) != 2 || msgs[0].Direction != "in" || msgs[0].Author != "customer" || msgs[1].Direction != "out" || msgs[1].Author != "owner" {
		t.Fatalf("messages %+v", msgs)
	}
	var jobs int
	a.p.db.QueryRow(`SELECT count(*) FROM wa_jobs WHERE tenant_id = 'u1'`).Scan(&jobs)
	a.run()
	a.idle()
	if jobs != 0 || len(a.texts()) != 0 || len(stub.Calls()) != 0 {
		t.Fatalf("history woke the agent: jobs %d texts %q", jobs, a.texts())
	}
	// Another WhatsApp Business account's history for the number is dropped.
	h.WABAID = "90002"
	h.Threads[0].Messages[0].ID = "wamid.h9"
	if n, _ := a.p.ApplyWhatsAppHistory(h); n != 0 {
		t.Fatal("history of another account stored")
	}
	// The business declined to share its history.
	if _, err := a.p.ApplyWhatsAppHistory(whatsapp.History{PhoneNumberID: "111", ErrorCode: whatsapp.CodeHistoryDeclined}); err != nil {
		t.Fatal(err)
	}
	if acc, _, _ := a.p.WhatsAppAccountByNumber("111"); !strings.Contains(acc.SyncError, "chose not to share") {
		t.Fatalf("sync error %q", acc.SyncError)
	}
}

// An echo from the WhatsApp Business app is the owner's message: the
// agent steps back.
func TestWhatsAppEcho(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "agent answer", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, nil)
	conv := a.write("Do you deliver?") // reply job waiting
	ts := strconv.FormatInt(time.Now().Unix()+1, 10)
	ev, err := whatsapp.ParseWebhook([]byte(`{"object":"whatsapp_business_account","entry":[{"id":"90001","changes":[{"field":"smb_message_echoes",
		"value":{"messaging_product":"whatsapp","metadata":{"display_phone_number":"15550783881","phone_number_id":"111"},
		"message_echoes":[{"from":"15550783881","to":"971500000001","id":"wamid.echo1","timestamp":"` + ts + `","type":"text","text":{"body":"Yes, we deliver!"}},
		{"from":"15550783881","to_user_id":"US.123","id":"wamid.echo2","timestamp":"1700255122","type":"text","text":{"body":"no number"}}]}}]}]}`))
	if err != nil || len(ev.Echoes) != 1 {
		t.Fatalf("parse %+v %v", ev.Echoes, err)
	}
	e := ev.Echoes[0]
	if e.To != "+971500000001" || e.Text != "Yes, we deliver!" || e.PhoneNumberID != "111" {
		t.Fatalf("echo %+v", e)
	}
	if ok, err := a.p.ApplyWhatsAppEcho(e); !ok || err != nil {
		t.Fatalf("apply %v %v", ok, err)
	}
	if ok, _ := a.p.ApplyWhatsAppEcho(e); ok {
		t.Fatal("echo stored twice")
	}
	if ok, _ := a.p.ApplyWhatsAppEcho(whatsapp.Echo{ID: "wamid.x", PhoneNumberID: "999", To: "+1", Time: time.Now()}); ok {
		t.Fatal("echo for unknown number stored")
	}
	a.p.db.Exec(`UPDATE wa_accounts SET waba_id = '90001' WHERE phone_number_id = '111'`)
	if ok, _ := a.p.ApplyWhatsAppEcho(whatsapp.Echo{ID: "wamid.y", PhoneNumberID: "111", WABAID: "90002", To: "+971500000001", Time: time.Now()}); ok {
		t.Fatal("echo named under another WhatsApp Business account stored")
	}
	if mode, _ := a.conv(conv); mode != "human" {
		t.Fatalf("mode %s", mode)
	}
	msgs, _ := a.p.ConversationMessages("u1", conv, 10)
	if last := msgs[len(msgs)-1]; last.Author != "owner" || last.Body != "Yes, we deliver!" || last.Direction != "out" {
		t.Fatalf("last %+v", last)
	}
	a.run()
	a.idle()
	if len(a.texts()) != 0 || len(stub.Calls()) != 0 {
		t.Fatalf("agent answered after the owner: %q", a.texts())
	}
	var inbound int64
	a.p.db.QueryRow(`SELECT last_inbound_at FROM wa_conversations WHERE id = ?`, conv).Scan(&inbound)
	if inbound == 0 {
		t.Fatal("echo cleared the window")
	}
}
