package web_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// fakeGraph answers the four WhatsApp Business Account calls like Meta.
type fakeGraph struct {
	mu        sync.Mutex
	calls     []string // "METHOD /path"
	auth      []string
	templates []map[string]string
	created   map[string]any
	failNums  bool
}

func (g *fakeGraph) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, r.Method+" "+r.URL.Path)
	g.auth = append(g.auth, r.Header.Get("Authorization"))
	w.Header().Set("Content-Type", "application/json")
	switch r.Method + " " + r.URL.Path {
	case "GET /v23.0/waba-1/phone_numbers":
		if g.failNums {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"(#200) Permissions error","code":200,"fbtrace_id":"Atrace"}}`)
			return
		}
		if f := r.URL.Query().Get("fields"); !strings.Contains(f, "quality_rating") || !strings.Contains(f, "messaging_limit_tier") {
			w.WriteHeader(400)
			return
		}
		io.WriteString(w, `{"data":[{"verified_name":"Renoxium (FZC)","display_phone_number":"+971 50 731 8075","id":"pn-1","quality_rating":"GREEN","messaging_limit_tier":"TIER_250","status":"CONNECTED"}]}`)
	case "GET /v23.0/waba-1/message_templates":
		json.NewEncoder(w).Encode(map[string]any{"data": g.templates})
	case "POST /v23.0/waba-1/message_templates":
		json.NewDecoder(r.Body).Decode(&g.created)
		g.templates = append(g.templates, map[string]string{"id": "tpl-9", "name": g.created["name"].(string),
			"language": g.created["language"].(string), "category": "UTILITY", "status": "PENDING"})
		io.WriteString(w, `{"id":"tpl-9","status":"PENDING","category":"UTILITY"}`)
	case "GET /v23.0/waba-1/subscribed_apps":
		io.WriteString(w, `{"data":[{"whatsapp_business_api_data":{"id":"app-7","link":"https://www.renoxium.com","name":"Renoxium (FZC)"}}]}`)
	default:
		w.WriteHeader(404)
	}
}

func TestWhatsAppAccountPage(t *testing.T) {
	e := newEnv(t)
	graph := &fakeGraph{templates: []map[string]string{
		{"id": "1", "name": "login_code", "language": "en", "category": "AUTHENTICATION", "status": "APPROVED"},
		{"id": "2", "name": "owner_notice", "language": "en", "category": "UTILITY", "status": "APPROVED"}}}
	srv := httptest.NewServer(graph)
	defer srv.Close()
	e.site.WhatsApp.Account = &whatsapp.CloudAPI{Token: "secret-token", PhoneNumberID: "pn-1", WABAID: "waba-1", BaseURL: srv.URL}
	e.site.WhatsApp.AppID = "app-7"
	e.site.Operators = []string{"ops@renoxium.ae"}

	// Strangers do not see it.
	if r, _ := e.browser().Get(e.base + "/operator/whatsapp/account"); r.StatusCode != 404 {
		t.Fatalf("stranger: %d", r.StatusCode)
	}

	ops := e.browser()
	e.signup(ops, "ops@renoxium.ae")
	r, _ := ops.Get(e.base + "/operator/whatsapp")
	if !strings.Contains(read(t, r), `href="/operator/whatsapp/account"`) {
		t.Error("inbox does not link to the account page")
	}
	r, _ = ops.Get(e.base + "/operator/whatsapp/account")
	page := read(t, r)
	for _, want := range []string{"&#43;971 50 731 8075", "Renoxium (FZC)", `<span class="pill live">GREEN</span>`, "TIER_250",
		"CONNECTED", "login_code", "owner_notice", "AUTHENTICATION", "Our Meta app (app-7) is subscribed", "Create template"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(page, "secret-token") {
		t.Fatal("the token reached the page")
	}

	// A template with a variable needs an example: refused before Meta is called.
	csrf := e.csrf(ops, "/operator/whatsapp/account")
	follow := func(r *http.Response, err error) *http.Response {
		t.Helper()
		if err != nil || r.StatusCode != http.StatusSeeOther {
			t.Fatalf("post: %v %v", r, err)
		}
		read(t, r)
		r, err = ops.Get(e.base + r.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r = follow(ops.PostForm(e.base+"/operator/whatsapp/templates", url.Values{"csrf": {csrf}, "name": {"order_update"},
		"language": {"en"}, "body": {"Your order {{1}} is on its way."}}))
	if page := read(t, r); !strings.Contains(page, "give exactly 1 example value") || !strings.Contains(page, "Your order {{1}} is on its way.") {
		t.Errorf("missing example not explained, or form not kept: %s", page)
	}
	if graph.created != nil {
		t.Fatal("an invalid template reached Meta")
	}

	// Creating order_update (EN) returns Meta's id and shows it as PENDING.
	r = follow(ops.PostForm(e.base+"/operator/whatsapp/templates", url.Values{"csrf": {csrf}, "name": {"order_update"},
		"language": {"en"}, "category": {"MARKETING"}, "body": {"Your order {{1}} is on its way."}, "examples": {"#1024\n"}}))
	page = read(t, r)
	if !strings.Contains(page, "Meta accepted template order_update (en): id tpl-9, status PENDING.") ||
		!strings.Contains(page, `<td>order_update</td><td>en</td><td>UTILITY</td><td><span class="pill wait">PENDING</span>`) {
		t.Errorf("created template not shown: %s", page)
	}
	if graph.created["category"] != "UTILITY" {
		t.Errorf("category %v: only UTILITY may be created", graph.created["category"])
	}
	comps, _ := json.Marshal(graph.created["components"])
	if string(comps) != `[{"example":{"body_text":[["#1024"]]},"text":"Your order {{1}} is on its way.","type":"BODY"}]` {
		t.Errorf("components sent: %s", comps)
	}

	// All four calls were made, each with the server's token.
	seen := map[string]bool{}
	for i, c := range graph.calls {
		seen[c] = true
		if graph.auth[i] != "Bearer secret-token" {
			t.Errorf("%s sent %q", c, graph.auth[i])
		}
	}
	for _, c := range []string{"GET /v23.0/waba-1/phone_numbers", "GET /v23.0/waba-1/message_templates",
		"POST /v23.0/waba-1/message_templates", "GET /v23.0/waba-1/subscribed_apps"} {
		if !seen[c] {
			t.Errorf("never called %s", c)
		}
	}

	// Meta's errors are shown, not swallowed.
	graph.failNums = true
	r, _ = ops.Get(e.base + "/operator/whatsapp/account")
	if page := read(t, r); !strings.Contains(page, "Meta answered with an error: whatsapp error 200 (HTTP 400): (#200) Permissions error. Check: the token lacks whatsapp_business_management") ||
		!strings.Contains(page, "order_update") {
		t.Errorf("error not shown, or the rest of the page lost: %s", page)
	}

	// Without a WABA ID the page says what to set.
	e.site.WhatsApp.Account = &whatsapp.CloudAPI{Token: "secret-token", BaseURL: srv.URL}
	r, _ = ops.Get(e.base + "/operator/whatsapp/account")
	if page := read(t, r); !strings.Contains(page, "WHATSAPP_WABA_ID") {
		t.Error("missing WABA ID not explained")
	}
}
