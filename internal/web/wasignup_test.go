package web_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// signupGraph is Meta's Graph API for Embedded Signup.
type signupGraph struct {
	mu    sync.Mutex
	calls []string
}

func (g *signupGraph) log() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return strings.Join(g.calls, ",")
}

func newSignupEnv(t *testing.T, on bool) (*env, *signupGraph) {
	t.Helper()
	g := &signupGraph{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.calls = append(g.calls, r.Method+" "+r.URL.Path)
		g.mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/oauth/access_token"):
			if r.URL.Query().Get("code") != "good-code" {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":{"message":"This authorization code has expired","code":100}}`)
				return
			}
			io.WriteString(w, `{"access_token":"biz-token","token_type":"bearer"}`)
		case strings.HasSuffix(r.URL.Path, "/subscribed_apps"), strings.HasSuffix(r.URL.Path, "/register"):
			io.WriteString(w, `{"success":true}`)
		default:
			json.NewEncoder(w).Encode(map[string]string{"display_phone_number": "+971 50 000 0777", "verified_name": "Flower Shop"})
		}
	}))
	t.Cleanup(srv.Close)
	e := newEnvPlans(t, false, func(c *platform.Config) {
		if on {
			c.WhatsAppOnboarding = &whatsapp.Onboarding{AppID: "4242", AppSecret: "app-secret", BaseURL: srv.URL}
		}
	})
	if on {
		e.site.WhatsApp.SignupAppID, e.site.WhatsApp.SignupConfigID = "4242", "cfg-9"
	}
	return e, g
}

func TestWhatsAppConnectPage(t *testing.T) {
	e, g := newSignupEnv(t, true)
	c := e.browser()
	e.signup(c, "florist@shop.test")
	// No number yet: the WhatsApp page leads to the connect page.
	r, err := c.Get(e.base + "/account/whatsapp")
	if err != nil {
		t.Fatal(err)
	}
	if read(t, r); r.StatusCode != 303 || r.Header.Get("Location") != "/account/whatsapp/connect" {
		t.Fatalf("whatsapp page: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	r, _ = c.Get(e.base + "/account/whatsapp/connect")
	body := read(t, r)
	if r.StatusCode != 200 || !strings.Contains(body, "connect.facebook.net/en_US/sdk.js") ||
		!strings.Contains(body, `"cfg-9"`) || !strings.Contains(body, "whatsapp_business_app_onboarding") {
		t.Fatalf("connect page %d: %s", r.StatusCode, body)
	}
	if strings.Contains(body, "app-secret") {
		t.Fatal("app secret on the page")
	}
	token := e.csrf(c, "/account/whatsapp/connect")
	post := func(v url.Values) (int, map[string]string) {
		r, err := c.PostForm(e.base+"/account/whatsapp/connect", v)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]string
		json.NewDecoder(r.Body).Decode(&out)
		r.Body.Close()
		return r.StatusCode, out
	}
	if code, _ := post(url.Values{"code": {"good-code"}, "waba_id": {"70001"}, "phone_number_id": {"77777"}}); code != 403 {
		t.Fatalf("without csrf: %d", code)
	}
	if code, out := post(url.Values{"csrf": {token}, "code": {"old-code"}, "waba_id": {"70001"}, "phone_number_id": {"77777"}}); code != 400 || !strings.Contains(out["error"], "expired") {
		t.Fatalf("expired code: %d %v", code, out)
	}
	code, out := post(url.Values{"csrf": {token}, "code": {"good-code"}, "waba_id": {"70001"}, "phone_number_id": {"77777"},
		"event": {"FINISH"}, "business_name": {"Flower Shop Dubai"}})
	if code != 200 || !strings.HasPrefix(out["redirect"], "/account/whatsapp/agent?flash=") || !strings.Contains(out["redirect"], "business.facebook.com") {
		t.Fatalf("connect: %d %v", code, out)
	}
	if !strings.Contains(g.log(), "POST /v27.0/77777/register") {
		t.Fatalf("calls %s", g.log())
	}
	u, _ := e.acc.UserByEmail("florist@shop.test")
	acc, ok, _ := e.p.WhatsAppAccountByNumber("77777")
	if !ok || acc.TenantID != u.ID || acc.AgentEnabled {
		t.Fatalf("account %+v", acc)
	}
	if prof, _ := e.p.AgentProfile(u.ID); prof.BusinessName != "Flower Shop Dubai" {
		t.Fatalf("profile %+v", prof)
	}
	// Agent page: the number, with a disconnect form.
	r, _ = c.Get(e.base + "/account/whatsapp/agent")
	body = read(t, r)
	if !strings.Contains(body, "50 000 0777") || !strings.Contains(body, `action="/account/whatsapp/disconnect"`) {
		t.Fatalf("agent page: %s", body)
	}

	// Another account cannot connect the same number.
	c2 := e.browser()
	e.signup(c2, "rival@shop.test")
	t2 := e.csrf(c2, "/account/whatsapp/connect")
	r, _ = c2.PostForm(e.base+"/account/whatsapp/connect", url.Values{"csrf": {t2}, "code": {"good-code"}, "waba_id": {"70001"}, "phone_number_id": {"77777"}})
	if body := read(t, r); r.StatusCode != 400 || !strings.Contains(body, "already connected to another Renoxium account") {
		t.Fatalf("taken: %d %s", r.StatusCode, body)
	}
	// ...nor disconnect it.
	r, _ = c2.PostForm(e.base+"/account/whatsapp/disconnect", url.Values{"csrf": {t2}, "account_id": {itoa(acc.ID)}, "confirm": {"1"}})
	if read(t, r); r.StatusCode != 404 {
		t.Fatalf("other account's disconnect: %d", r.StatusCode)
	}

	// Disconnect needs the box ticked, then removes the number.
	token = e.csrf(c, "/account/whatsapp/agent")
	r, _ = c.PostForm(e.base+"/account/whatsapp/disconnect", url.Values{"csrf": {token}, "account_id": {itoa(acc.ID)}})
	read(t, r)
	if _, ok, _ := e.p.WhatsAppAccountByNumber("77777"); !ok {
		t.Fatal("disconnected without confirmation")
	}
	r, _ = c.PostForm(e.base+"/account/whatsapp/disconnect", url.Values{"csrf": {token}, "account_id": {itoa(acc.ID)}, "confirm": {"1"}})
	read(t, r)
	if _, ok, _ := e.p.WhatsAppAccountByNumber("77777"); ok {
		t.Fatal("number kept")
	}
	if !strings.HasSuffix(g.log(), "DELETE /v27.0/70001/subscribed_apps") {
		t.Fatalf("calls %s", g.log())
	}
}

// Without the signup settings nothing changes: no page, no link.
func TestWhatsAppConnectOff(t *testing.T) {
	e, _ := newSignupEnv(t, false)
	c := e.browser()
	e.signup(c, "florist@shop.test")
	for _, p := range []string{"/account/whatsapp", "/account/whatsapp/connect"} {
		r, err := c.Get(e.base + p)
		if err != nil {
			t.Fatal(err)
		}
		if read(t, r); r.StatusCode != 404 {
			t.Fatalf("%s: %d", p, r.StatusCode)
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// A number is linked to one of the account's live apps; another account's
// app cannot be linked.
func TestWhatsAppStoreSettings(t *testing.T) {
	a := newOwnerEnv(t)
	ctx := context.Background()
	def := &appdef.App{
		Scripts:   map[string]string{"s": `function handle(req) { return {json: []}; }`},
		Templates: map[string]string{"t": "shop"},
		Routes:    []appdef.Route{{Method: "GET", Path: "/", Template: "t"}},
		Tools: []appdef.Tool{{Name: "search_products", Description: "Find products.", Script: "s", ReadOnly: true},
			{Name: "create_order_draft", Description: "Make a draft order.", Script: "s"}},
	}
	for _, app := range []struct{ owner, name string }{{a.tenant, "myshop"}, {"someone-else", "theirshop"}} {
		if _, err := a.p.CreateApp(app.owner, app.name); err != nil {
			t.Fatal(err)
		}
		if res, err := a.p.ApplyChange(ctx, app.name, def); err != nil || !res.OK {
			t.Fatal(err, res)
		}
		a.p.Publish(app.name, 0)
	}
	tok := a.csrf(a.owner, "/account/whatsapp/agent")
	id := itoa(a.acc.ID)
	if code, _, _ := a.form(a.owner, "/account/whatsapp/agent/store", url.Values{"csrf": {tok}, "account_id": {id}, "app": {"theirshop"}}); code != 404 {
		t.Fatalf("another account's app: %d", code)
	}
	if code, _, _ := a.form(a.owner, "/account/whatsapp/agent/store", url.Values{"csrf": {tok}, "account_id": {id}, "app": {"myshop"}}); code != 303 {
		t.Fatalf("link: %d", code)
	}
	if code, _, _ := a.form(a.owner, "/account/whatsapp/agent/actions", url.Values{"csrf": {tok}, "account_id": {id}, "action": {"create_order_draft"}}); code != 303 {
		t.Fatalf("actions: %d", code)
	}
	_, body := a.get(a.owner, "/account/whatsapp/agent")
	if !strings.Contains(body, `<option value="myshop" selected>`) || strings.Contains(body, "theirshop") ||
		!strings.Contains(body, `value="create_order_draft" checked`) || !strings.Contains(body, "reads only") {
		t.Fatalf("agent page: %s", body)
	}
}

// Without an app to link, the agent page offers a data store.
func TestWhatsAppDataStore(t *testing.T) {
	a := newOwnerEnv(t)
	_, body := a.get(a.owner, "/account/whatsapp/agent")
	if !strings.Contains(body, "Make a data store") {
		t.Fatalf("no data store offer: %s", body)
	}
	tok := a.csrf(a.owner, "/account/whatsapp/agent")
	code, loc, _ := a.form(a.owner, "/account/whatsapp/agent/datastore", url.Values{"csrf": {tok}})
	if code != 303 || !strings.HasPrefix(loc, "/apps/") || !strings.Contains(loc, "-data") {
		t.Fatalf("make: %d %q", code, loc)
	}
	app := strings.TrimPrefix(strings.SplitN(loc, "?", 2)[0], "/apps/")
	info, err := a.p.Info(app)
	if err != nil || info.PreviewVersion == 0 || a.p.OwnerOf(app) != a.tenant {
		t.Fatalf("app %q: %+v %v", app, info, err)
	}
}
