package platform_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
)

const apiApp = `{
 "tables": [{"name": "orders", "columns": [{"name": "item", "type": "text"}, {"name": "status", "type": "text"}]}],
 "seed": {"orders": [{"item": "dates", "status": "new"}]},
 "templates": {"home": "<h1>Shop</h1>"},
 "scripts": {
  "list": "function handle(req) { return {json: {orders: db.query('SELECT id, item, status FROM orders'), caller: req.api_key, user: req.user, accept: req.headers.accept || ''}} }",
  "update": "function handle(req) { db.exec('UPDATE orders SET status = ? WHERE id = ?', req.body.status, Number(req.params.id)); return {json: {ok: true}} }"
 },
 "routes": [
  {"method": "GET", "path": "/", "template": "home"},
  {"method": "GET", "path": "/api/orders", "script": "list", "auth": "api_key"},
  {"method": "PATCH", "path": "/api/orders/:id", "script": "update", "auth": "api_key"}
 ]
}`

func apiCall(t *testing.T, p *platform.Platform, method, host, path, key, body string) (int, map[string]any) {
	t.Helper()
	r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	r.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	if !p.ServeApp(w, r) {
		t.Fatalf("%s %s not served", method, path)
	}
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestAPIKeyRoutes(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	if _, err := p.CreateApp("usr_test", "al-noor"); err != nil {
		t.Fatal(err)
	}
	def, problems := appdef.Parse([]byte(apiApp))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	res, err := p.ApplyChange(ctx, "al-noor", def)
	if err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	for _, c := range res.Checks {
		if c.Status != 200 {
			t.Errorf("check %s: %d %s", c.Route, c.Status, c.Error)
		}
	}
	if _, err := p.Publish("al-noor", 0); err != nil {
		t.Fatal(err)
	}
	live, liveKey, err := p.CreateAPIKey("al-noor", "Mobile app", false)
	if err != nil || !strings.HasPrefix(liveKey, "rx_live_") {
		t.Fatalf("create: %v %q", err, liveKey)
	}
	_, testKey, _ := p.CreateAPIKey("al-noor", "Tests", true)

	if code, out := apiCall(t, p, "GET", liveHost, "/api/orders", "", ""); code != 401 || out["error"] == nil {
		t.Fatalf("no key: %d %v", code, out)
	}
	if code, _ := apiCall(t, p, "GET", liveHost, "/api/orders", "rx_live_wrong", ""); code != 401 {
		t.Fatalf("wrong key: %d", code)
	}
	if code, _ := apiCall(t, p, "GET", liveHost, "/api/orders", testKey, ""); code != 401 {
		t.Fatalf("test key on live: %d", code)
	}
	code, out := apiCall(t, p, "GET", liveHost, "/api/orders", liveKey, "")
	if code != 200 || out["caller"].(map[string]any)["name"] != "Mobile app" || out["user"] != nil || out["accept"] != "application/json" {
		t.Fatalf("live key: %d %v", code, out)
	}
	if code, out := apiCall(t, p, "PATCH", liveHost, "/api/orders/1", liveKey, `{"status":"shipped"}`); code != 200 {
		t.Fatalf("patch: %d %v", code, out)
	}
	if _, out := apiCall(t, p, "GET", liveHost, "/api/orders", liveKey, ""); !strings.Contains(mustJSON(out), "shipped") {
		t.Fatalf("after patch: %v", out)
	}
	if code, _ := apiCall(t, p, "GET", previewHost, "/api/orders", testKey, ""); code != 200 {
		t.Fatalf("test key on preview: %d", code)
	}
	keys, _ := p.APIKeys("al-noor")
	if len(keys) != 2 || keys[0].LastUsed.IsZero() && keys[1].LastUsed.IsZero() {
		t.Fatalf("keys: %+v", keys)
	}
	if err := p.RevokeAPIKey("al-noor", live.ID); err != nil {
		t.Fatal(err)
	}
	if code, _ := apiCall(t, p, "GET", liveHost, "/api/orders", liveKey, ""); code != 401 {
		t.Fatalf("revoked key: %d", code)
	}

	// An assistant's test sends a test key only when asked.
	tr, err := p.TestRequest(ctx, "al-noor", platform.TestRequestInput{Path: "/api/orders"})
	if err != nil || tr.Status != http.StatusUnauthorized {
		t.Fatalf("test without key: %v %d", err, tr.Status)
	}
	tr, err = p.TestRequest(ctx, "al-noor", platform.TestRequestInput{Method: "PATCH", Path: "/api/orders/1", JSON: map[string]any{"status": "packed"}, APIKey: true})
	if err != nil || tr.Status != http.StatusOK {
		t.Fatalf("test with key: %v %d %s", err, tr.Status, tr.Body)
	}
}

func TestOtherMethodsOnlyOnAPIRoutes(t *testing.T) {
	_, problems := appdef.Parse([]byte(`{"templates": {"h": "x"}, "scripts": {"s": "function handle(req) { return {json: 1} }"},
		"routes": [{"method": "GET", "path": "/", "template": "h"}, {"method": "DELETE", "path": "/x", "script": "s"}]}`))
	if len(problems) == 0 || !strings.Contains(strings.Join(problems, " "), "only for API routes") {
		t.Fatalf("problems: %v", problems)
	}
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
