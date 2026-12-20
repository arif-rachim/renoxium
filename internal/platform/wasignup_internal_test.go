package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/llm"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// fakeGraph answers the Embedded Signup calls and records them.
type fakeGraph struct {
	mu    sync.Mutex
	calls []string
	fail  map[string]int // "METHOD /path" -> HTTP status to answer with an error
}

func (g *fakeGraph) log() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.calls...)
}

func newFakeGraph(t *testing.T) (*fakeGraph, *whatsapp.Onboarding) {
	g := &fakeGraph{fail: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		body, _ := io.ReadAll(r.Body)
		g.mu.Lock()
		g.calls = append(g.calls, key)
		status := g.fail[key]
		g.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			io.WriteString(w, `{"error":{"message":"no","code":100}}`)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/oauth/access_token"):
			if r.URL.Query().Get("code") != "good-code" || r.URL.Query().Get("client_secret") != "app-secret" {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":{"message":"bad code","code":100}}`)
				return
			}
			io.WriteString(w, `{"access_token":"biz-token","token_type":"bearer"}`)
		case r.Header.Get("Authorization") != "Bearer biz-token":
			w.WriteHeader(401)
			io.WriteString(w, `{"error":{"message":"bad token","code":190}}`)
		case strings.HasSuffix(r.URL.Path, "/register"):
			var b struct{ MessagingProduct, Pin string }
			json.Unmarshal(body, &b)
			if len(b.Pin) != 6 {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":{"message":"pin","code":100}}`)
				return
			}
			io.WriteString(w, `{"success":true}`)
		case strings.HasSuffix(r.URL.Path, "/subscribed_apps"):
			io.WriteString(w, `{"success":true}`)
		default:
			io.WriteString(w, `{"display_phone_number":"+971 50 000 0222","verified_name":"Cake Corner","id":"222"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return g, &whatsapp.Onboarding{AppID: "app", AppSecret: "app-secret", BaseURL: srv.URL}
}

func TestWhatsAppConnect(t *testing.T) {
	g, o := newFakeGraph(t)
	a := newAgentTest(t, &llm.Stub{}, func(c *Config) { c.WhatsAppOnboarding = o })
	acc, err := a.p.ConnectWhatsApp(context.Background(), "u2", WhatsAppConnect{Code: "good-code", WABAID: "90001", PhoneNumberID: "22222", BusinessName: "Flower Shop"})
	if err != nil {
		t.Fatal(err)
	}
	want := "GET /v27.0/oauth/access_token,POST /v27.0/90001/subscribed_apps,POST /v27.0/22222/register,GET /v27.0/22222"
	if got := strings.Join(g.log(), ","); got != want {
		t.Fatalf("calls %s", got)
	}
	if acc.TenantID != "u2" || acc.AgentEnabled || acc.DisplayNumber != "+971 50 000 0222" || acc.Coexistence {
		t.Fatalf("account %+v", acc)
	}
	if tok, err := a.p.WhatsAppAccountToken("u2", "22222"); err != nil || tok != "biz-token" {
		t.Fatalf("token %q %v", tok, err)
	}
	var raw []byte
	a.p.db.QueryRow(`SELECT token FROM wa_accounts WHERE phone_number_id = '22222'`).Scan(&raw)
	if strings.Contains(string(raw), "biz-token") {
		t.Fatal("token stored in clear")
	}
	var pin []byte
	a.p.db.QueryRow(`SELECT pin FROM wa_accounts WHERE phone_number_id = '22222'`).Scan(&pin)
	if len(pin) == 0 {
		t.Fatal("PIN not kept")
	}
	if prof, err := a.p.AgentProfile("u2"); err != nil || prof.BusinessName != "Flower Shop" || prof.Fallback != DefaultAgentFallback {
		t.Fatalf("profile %+v %v", prof, err)
	}
	// A message to the new number lands under its tenant.
	in, ok, _ := a.p.WhatsAppAccountByNumber("22222")
	if !ok || in.TenantID != "u2" {
		t.Fatalf("lookup %+v", in)
	}

	// Another tenant cannot take the number; Meta is not even called.
	before := len(g.log())
	if _, err := a.p.ConnectWhatsApp(context.Background(), "u3", WhatsAppConnect{Code: "good-code", WABAID: "90001", PhoneNumberID: "22222"}); !errors.Is(err, ErrNumberTaken) {
		t.Fatalf("taken: %v", err)
	}
	if len(g.log()) != before {
		t.Fatal("Meta called for a taken number")
	}
	// Renoxium's own number is never connected from the merchant pages.
	if _, err := a.p.ConnectWhatsApp(context.Background(), "u3", WhatsAppConnect{Code: "good-code", WABAID: "90001", PhoneNumberID: "111"}); err == nil {
		t.Fatal("another tenant's number accepted")
	}
	// A wrong code is reported, nothing stored.
	if _, err := a.p.ConnectWhatsApp(context.Background(), "u4", WhatsAppConnect{Code: "old", WABAID: "90002", PhoneNumberID: "33333"}); err == nil || !strings.Contains(err.Error(), "5 minutes") {
		t.Fatalf("bad code: %v", err)
	}
	if a.p.TenantHasWhatsApp("u4") {
		t.Fatal("row stored after a failed exchange")
	}
	// Garbage IDs never reach Meta.
	if _, err := a.p.ConnectWhatsApp(context.Background(), "u4", WhatsAppConnect{Code: "good-code", WABAID: "../x", PhoneNumberID: "1"}); err == nil {
		t.Fatal("bad IDs accepted")
	}
}

func TestWhatsAppConnectCoexistence(t *testing.T) {
	g, o := newFakeGraph(t)
	a := newAgentTest(t, &llm.Stub{}, func(c *Config) { c.WhatsAppOnboarding = o })
	acc, err := a.p.ConnectWhatsApp(context.Background(), "u2", WhatsAppConnect{Code: "good-code", WABAID: "90001", PhoneNumberID: "22222", Coexistence: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range g.log() {
		if strings.HasSuffix(c, "/register") {
			t.Fatal("coexistence number registered")
		}
	}
	if !acc.Coexistence {
		t.Fatal("coexistence not stored")
	}
	if prof, _ := a.p.AgentProfile("u2"); prof.BusinessName != "Cake Corner" { // the verified name
		t.Fatalf("profile %+v", prof)
	}
}

func TestWhatsAppConnectOff(t *testing.T) {
	a := newAgentTest(t, &llm.Stub{}, nil)
	if _, err := a.p.ConnectWhatsApp(context.Background(), "u2", WhatsAppConnect{Code: "c", WABAID: "90001", PhoneNumberID: "22222"}); !errors.Is(err, ErrSignupOff) {
		t.Fatalf("off: %v", err)
	}
}

func TestWhatsAppDisconnect(t *testing.T) {
	g, o := newFakeGraph(t)
	a := newAgentTest(t, &llm.Stub{}, func(c *Config) { c.WhatsAppOnboarding = o })
	acc, err := a.p.ConnectWhatsApp(context.Background(), "u2", WhatsAppConnect{Code: "good-code", WABAID: "90001", PhoneNumberID: "22222"})
	if err != nil {
		t.Fatal(err)
	}
	_, conv, _, err := a.p.RecordInboundAndEnqueue(acc, whatsappIncoming("wamid.d1", "+971500000009", "Hello"), "reply")
	if err != nil {
		t.Fatal(err)
	}
	// Another tenant cannot disconnect it.
	if err := a.p.DisconnectWhatsApp(context.Background(), "u1", acc.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("other tenant: %v", err)
	}
	g.fail["DELETE /v27.0/90001/subscribed_apps"] = 403 // already removed on Meta's side
	if err := a.p.DisconnectWhatsApp(context.Background(), "u2", acc.ID); err != nil {
		t.Fatal(err)
	}
	if got := g.log(); got[len(got)-1] != "DELETE /v27.0/90001/subscribed_apps" {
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
	// Renoxium's own number cannot be disconnected here.
	a.p.cfg.WhatsAppSignInNumberID = "111"
	if err := a.p.DisconnectWhatsApp(context.Background(), "u1", a.acc.ID); !errors.Is(err, ErrOwnNumber) {
		t.Fatalf("own number: %v", err)
	}
}

// The merchant disconnects Renoxium in the WhatsApp Business app.
func TestWhatsAppPartnerRemoved(t *testing.T) {
	_, o := newFakeGraph(t)
	n := &notices{}
	a := newAgentTest(t, &llm.Stub{}, func(c *Config) { c.WhatsAppOnboarding = o; c.OwnerNotify = n.add; c.WhatsAppAgentTenant = "u1" })
	if _, err := a.p.ConnectWhatsApp(context.Background(), "u2", WhatsAppConnect{Code: "good-code", WABAID: "90001", PhoneNumberID: "22222", Coexistence: true}); err != nil {
		t.Fatal(err)
	}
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
