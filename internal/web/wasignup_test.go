package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
	"github.com/arif-rachim/renoxium/internal/whatsapp/watest"
)

func newSignupEnv(t *testing.T, on bool) (*env, *watest.Graph) {
	t.Helper()
	g := watest.NewGraph(t)
	g.Edit(func(g *watest.Graph) {
		g.Codes = map[string]string{"good-code": "biz-token", "rival-code": "rival-token"}
		g.Tokens["biz-token"] = watest.GraphToken{AppID: "4242", WABAs: []string{"70001"}}
		g.Tokens["rival-token"] = watest.GraphToken{AppID: "4242", WABAs: []string{"70001"}}
		g.WABAs = map[string]watest.GraphWABA{"70001": {Business: "7000001", Numbers: []watest.GraphNumber{{ID: "77777", Display: "+971 50 000 0777", Name: "Flower Shop"}}}}
	})
	e := newEnvPlans(t, false, func(c *platform.Config) {
		if on {
			c.WhatsAppOnboarding = &whatsapp.Onboarding{AppID: "4242", AppSecret: "app-secret", BaseURL: g.URL}
		}
	})
	if on {
		e.site.WhatsApp.SignupAppID, e.site.WhatsApp.SignupConfigID = "4242", "cfg-9"
	}
	return e, g
}

// signupPost posts one signup call and reads its JSON answer.
func signupPost(t *testing.T, e *env, c *http.Client, path string, v url.Values) (int, map[string]any) {
	t.Helper()
	r, err := c.PostForm(e.base+"/account/whatsapp/connect/"+path, v)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	json.NewDecoder(r.Body).Decode(&out)
	r.Body.Close()
	return r.StatusCode, out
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
	if r.StatusCode != 200 || !strings.Contains(body, "connect.facebook.net/en_US/sdk.js") || !strings.Contains(body, `"cfg-9"`) ||
		!strings.Contains(body, `"v27.0"`) || !strings.Contains(body, "whatsapp_business_app_onboarding") ||
		!strings.Contains(body, `data-mode="cloud_api"`) || !strings.Contains(body, `data-mode="coexistence"`) || !strings.Contains(body, "Not connected") {
		t.Fatalf("connect page %d: %s", r.StatusCode, body)
	}
	if strings.Contains(body, "app-secret") {
		t.Fatal("app secret on the page")
	}
	token := e.csrf(c, "/account/whatsapp/connect")
	if code, _ := signupPost(t, e, c, "start", url.Values{"mode": {"cloud_api"}}); code != 403 {
		t.Fatalf("without csrf: %d", code)
	}
	start := func(c *http.Client, token string) string {
		code, out := signupPost(t, e, c, "start", url.Values{"csrf": {token}, "mode": {"cloud_api"}, "business_name": {"Flower Shop Dubai"}})
		id, _ := out["id"].(string)
		if code != 200 || id == "" || out["status"] != "waiting" {
			t.Fatalf("start: %d %v", code, out)
		}
		return id
	}

	// An expired code ends the try; the page can show why.
	id := start(c, token)
	if code, out := signupPost(t, e, c, "code", url.Values{"csrf": {token}, "id": {id}, "code": {"old-code"}}); code != 200 || out["status"] != "failed" ||
		!strings.Contains(out["error"].(string), "expired") || out["retryable"] == true {
		t.Fatalf("expired code: %d %v", code, out)
	}

	// Code first, then Meta's event; the answer never holds the token.
	id = start(c, token)
	code, out := signupPost(t, e, c, "code", url.Values{"csrf": {token}, "id": {id}, "code": {"good-code"}})
	if code != 200 || out["status"] != "connected" || !strings.HasPrefix(out["redirect"].(string), "/account/whatsapp/agent?flash=") ||
		!strings.Contains(out["redirect"].(string), "business.facebook.com") {
		t.Fatalf("connect: %d %v", code, out)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "biz-token") || strings.Contains(string(raw), g.PINs["77777"]) {
		t.Fatalf("secret in the answer: %s", raw)
	}
	if code, out := signupPost(t, e, c, "event", url.Values{"csrf": {token}, "id": {id}, "event": {"FINISH"}, "waba_id": {"70001"}, "phone_number_id": {"77777"}}); code != 200 || out["status"] != "connected" {
		t.Fatalf("late event: %d %v", code, out)
	}
	if g.Count("/77777/register") != 1 {
		t.Fatalf("calls %v", g.Calls())
	}
	u, _ := e.acc.UserByEmail("florist@shop.test")
	acc, ok, _ := e.p.WhatsAppAccountByNumber("77777")
	if !ok || acc.TenantID != u.ID || acc.AgentEnabled {
		t.Fatalf("account %+v", acc)
	}
	if prof, _ := e.p.AgentProfile(u.ID); prof.BusinessName != "Flower Shop Dubai" {
		t.Fatalf("profile %+v", prof)
	}
	// Agent page: the number, the PIN button, a payment reminder and a disconnect form.
	r, _ = c.Get(e.base + "/account/whatsapp/agent")
	body = read(t, r)
	if !strings.Contains(body, "50 000 0777") || !strings.Contains(body, `action="/account/whatsapp/disconnect"`) ||
		!strings.Contains(body, `action="/account/whatsapp/pin"`) || !strings.Contains(body, "Add a payment method") {
		t.Fatalf("agent page: %s", body)
	}
	if strings.Contains(body, g.PINs["77777"]) {
		t.Fatal("PIN shown without asking")
	}
	// The owner asks for the PIN: shown on a page of its own.
	token = e.csrf(c, "/account/whatsapp/agent")
	r, _ = c.PostForm(e.base+"/account/whatsapp/pin", url.Values{"csrf": {token}, "account_id": {itoa(acc.ID)}})
	if body := read(t, r); r.StatusCode != 200 || !strings.Contains(body, g.PINs["77777"]) || r.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("pin page %d", r.StatusCode)
	}

	// Another account cannot connect the same number...
	c2 := e.browser()
	e.signup(c2, "rival@shop.test")
	t2 := e.csrf(c2, "/account/whatsapp/connect")
	id2 := start(c2, t2)
	if code, out := signupPost(t, e, c2, "code", url.Values{"csrf": {t2}, "id": {id2}, "code": {"rival-code"}}); code != 200 || out["status"] != "failed" ||
		!strings.Contains(out["error"].(string), "another Renoxium account") {
		t.Fatalf("taken: %d %v", code, out)
	}
	// ...nor read the first account's try, nor its PIN, nor disconnect it.
	if code, _ := signupPost(t, e, c2, "retry", url.Values{"csrf": {t2}, "id": {id}}); code != 404 {
		t.Fatalf("other account's try: %d", code)
	}
	r, _ = c2.PostForm(e.base+"/account/whatsapp/pin", url.Values{"csrf": {t2}, "account_id": {itoa(acc.ID)}})
	if read(t, r); r.StatusCode != 404 {
		t.Fatalf("other account's PIN: %d", r.StatusCode)
	}
	r, _ = c2.PostForm(e.base+"/account/whatsapp/disconnect", url.Values{"csrf": {t2}, "account_id": {itoa(acc.ID)}, "confirm": {"1"}})
	if read(t, r); r.StatusCode != 404 {
		t.Fatalf("other account's disconnect: %d", r.StatusCode)
	}

	// Disconnect needs the box ticked, then removes the number, which the
	// connect page then shows as disconnected.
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
	if calls := g.Calls(); calls[len(calls)-1] != "DELETE /70001/subscribed_apps" {
		t.Fatalf("calls %v", calls)
	}
	r, _ = c.Get(e.base + "/account/whatsapp/connect")
	if body := read(t, r); !strings.Contains(body, "Disconnected") || !strings.Contains(body, "you disconnected it here") {
		t.Fatalf("connect page after disconnect: %s", body)
	}
}

// Meta's window closed or failed: the try ends with the reason, and
// Meta's session ID for support is on the connect page.
func TestWhatsAppConnectCancel(t *testing.T) {
	e, g := newSignupEnv(t, true)
	c := e.browser()
	e.signup(c, "florist@shop.test")
	token := e.csrf(c, "/account/whatsapp/connect")
	_, out := signupPost(t, e, c, "start", url.Values{"csrf": {token}, "mode": {"coexistence"}})
	id := out["id"].(string)
	code, out := signupPost(t, e, c, "event", url.Values{"csrf": {token}, "id": {id}, "event": {"ERROR"}, "session_id": {"sess-42"}, "error_code": {"524126"}, "error_message": {"Number not eligible"}})
	if code != 200 || out["status"] != "failed" || out["session_id"] != "sess-42" || out["error_code"] != "524126" {
		t.Fatalf("error: %d %v", code, out)
	}
	r, _ := c.Get(e.base + "/account/whatsapp/connect")
	if body := read(t, r); !strings.Contains(body, "Number not eligible") || !strings.Contains(body, "sess-42") {
		t.Fatalf("connect page: %s", body)
	}
	if code, out := signupPost(t, e, c, "start", url.Values{"csrf": {token}, "mode": {"something"}}); code != 400 || out["error"] == nil {
		t.Fatalf("bad mode: %d %v", code, out)
	}
	if len(g.Calls()) != 0 {
		t.Fatalf("Meta called: %v", g.Calls())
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
