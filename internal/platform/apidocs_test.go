package platform_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

const apiDocsApp = `{
 "api": {"cors_origins": ["https://pos.example.com"], "description": "Orders for the POS."},
 "templates": {"home": "<h1>Shop</h1>"},
 "scripts": {"list": "function handle(req) { return {json: {orders: []}} }"},
 "routes": [
  {"method": "GET", "path": "/", "template": "home"},
  {"method": "POST", "path": "/contact", "script": "list"},
  {"method": "GET", "path": "/api/orders/:id", "script": "list", "auth": "api_key",
   "doc": {"summary": "One order.", "query": {"lang": "en or ar"}, "response": {"id": 3, "status": "new"}}},
  {"method": "POST", "path": "/api/orders", "script": "list", "auth": "api_key", "doc": {"summary": "Make an order.", "body": {"item": "dates"}}}
 ]
}`

func serve(p *platform.Platform, method, host, path string, header map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+host+path, nil)
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	p.ServeApp(w, r)
	return w
}

func TestAPIDocsAndCORS(t *testing.T) {
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https",
		SiteURL: "https://site.test", PreviewKey: []byte("0123456789abcdef0123456789abcdef")}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if _, err := p.CreateApp("usr_test", "al-noor"); err != nil {
		t.Fatal(err)
	}
	def, problems := appdef.Parse([]byte(apiDocsApp))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	if res, err := p.ApplyChange(context.Background(), "al-noor", def); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	if _, err := p.Publish("al-noor", 0); err != nil {
		t.Fatal(err)
	}
	_, liveKey, _ := p.CreateAPIKey("al-noor", "POS", false)
	_, testKey, _ := p.CreateAPIKey("al-noor", "POS test", true)

	// Preflight: only the listed origin, only API paths.
	pre := serve(p, "OPTIONS", liveHost, "/api/orders/3", map[string]string{"Origin": "https://pos.example.com", "Access-Control-Request-Method": "GET"})
	if pre.Code != 204 || pre.Header().Get("Access-Control-Allow-Origin") != "https://pos.example.com" || !strings.Contains(pre.Header().Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Fatalf("preflight: %d %v", pre.Code, pre.Header())
	}
	if w := serve(p, "OPTIONS", liveHost, "/api/orders/3", map[string]string{"Origin": "https://evil.example"}); w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("other origin: %d", w.Code)
	}
	if w := serve(p, "OPTIONS", liveHost, "/", map[string]string{"Origin": "https://pos.example.com"}); w.Code != 403 {
		t.Fatalf("page preflight: %d", w.Code)
	}
	// The answer carries the header for the listed origin, also a cross-site POST.
	w := serve(p, "POST", liveHost, "/api/orders", map[string]string{"Origin": "https://pos.example.com", "Sec-Fetch-Site": "cross-site", "Authorization": "Bearer " + liveKey})
	if w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "https://pos.example.com" {
		t.Fatalf("cross-site API call: %d %v %s", w.Code, w.Header(), w.Body)
	}
	// A key does not let another site post to a page's form.
	if w := serve(p, "POST", liveHost, "/contact", map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site", "Authorization": "Bearer " + liveKey}); w.Code != 403 {
		t.Fatalf("cross-site form with key: %d", w.Code)
	}

	// Docs.
	doc := serve(p, "GET", liveHost, platform.APIDocsPath, nil)
	if doc.Code != 200 || !strings.Contains(doc.Body.String(), "One order.") || !strings.Contains(doc.Body.String(), "Orders for the POS.") {
		t.Fatalf("docs: %d %s", doc.Code, doc.Body)
	}
	oa := serve(p, "GET", liveHost, platform.OpenAPIPath, nil)
	var spec map[string]any
	if oa.Code != 200 || json.Unmarshal(oa.Body.Bytes(), &spec) != nil || spec["paths"].(map[string]any)["/api/orders/{id}"] == nil {
		t.Fatalf("openapi: %d %s", oa.Code, oa.Body)
	}

	// The private preview lets a test key reach its API routes only.
	if w := serve(p, "GET", previewHost, "/api/orders/3", nil); w.Code != 403 {
		t.Fatalf("preview without key: %d", w.Code)
	}
	if w := serve(p, "GET", previewHost, "/api/orders/3", map[string]string{"Authorization": "Bearer " + testKey}); w.Code != 200 {
		t.Fatalf("preview API with test key: %d %s", w.Code, w.Body)
	}
	if w := serve(p, "GET", previewHost, "/", map[string]string{"Authorization": "Bearer " + testKey}); w.Code != 403 || strings.Contains(w.Body.String(), "Shop") {
		t.Fatalf("preview page with test key: %d", w.Code)
	}

	// Private docs are not served.
	def.API.Docs = "private"
	if res, err := p.ApplyChange(context.Background(), "al-noor", def); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	p.Publish("al-noor", 0)
	if w := serve(p, "GET", liveHost, platform.APIDocsPath, nil); w.Code != 404 {
		t.Fatalf("private docs: %d", w.Code)
	}
	if html, err := p.APIDocsHTML("al-noor", platform.Live); err != nil || !strings.Contains(string(html), "One order.") {
		t.Fatalf("owner's docs: %v", err)
	}
}

func TestAPISettingsAreChecked(t *testing.T) {
	_, problems := appdef.Parse([]byte(`{"api": {"cors_origins": ["*", "http://shop.ae", "https://ok.ae/path"], "docs": "maybe"},
		"templates": {"h": "x"}, "routes": [{"method": "GET", "path": "/", "template": "h", "doc": {"summary": "x"}}]}`))
	all := strings.Join(problems, "\n")
	for _, want := range []string{`"*"`, `"http://shop.ae"`, `"https://ok.ae/path"`, "api.docs", "doc is for API routes"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
}

func TestDataAppWithoutRoutes(t *testing.T) {
	p := newPlatform(t)
	if _, err := p.CreateApp("usr_test", "al-noor"); err != nil {
		t.Fatal(err)
	}
	def, problems := appdef.Parse([]byte(`{"tables": [{"name": "notes", "columns": [{"name": "body", "type": "text"}]}], "routes": []}`))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	if res, err := p.ApplyChange(context.Background(), "al-noor", def); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	if _, err := p.Publish("al-noor", 0); err != nil {
		t.Fatal(err)
	}
	if r := do(t, p, "GET", liveHost, "/", nil); r.status != 200 || !strings.Contains(r.body, "no web pages") {
		t.Fatalf("home: %d %s", r.status, r.body)
	}
	if _, problems := appdef.Parse([]byte(`{"routes": []}`)); len(problems) == 0 {
		t.Fatal("an app with nothing in it was accepted")
	}
}
