package platform_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// pickShop is an app with a parameter route, a token route and a signed-in
// route, published so it also has a live stage.
func pickShop(t *testing.T, p *platform.Platform, name string) {
	t.Helper()
	if _, err := p.CreateApp("usr_test", name); err != nil {
		t.Fatal(err)
	}
	page := "<!doctype html><html><head></head><body><p>hi</p></body></html>"
	def := &appdef.App{
		Tables: []appdef.Table{{Name: "orders", Columns: []appdef.Column{{Name: "token", Type: "text"}}}},
		Scripts: map[string]string{"order": `function handle(req) {
  const o = db.query('SELECT * FROM orders WHERE token = ?', String(req.params.token))[0];
  return {text: o ? 'ok' : 'none'};
}`},
		Templates: map[string]string{"home": page},
		Routes: []appdef.Route{
			{Method: "GET", Path: "/", Template: "home"},
			{Method: "GET", Path: "/products/:id", Template: "home"},
			{Method: "GET", Path: "/orders/:token", Script: "order", Access: "token"},
			{Method: "GET", Path: "/account", Template: "home", Auth: "user"},
		},
	}
	if res, err := p.ApplyChange(context.Background(), name, def); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	if _, err := p.Publish(name, 0); err != nil {
		t.Fatal(err)
	}
}

func pickPost(p *platform.Platform, host, path, body string, sameOrigin bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "https://"+host+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if sameOrigin {
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	w := httptest.NewRecorder()
	p.ServeApp(w, r)
	return w
}

func TestSavePickSetsRouteAndCode(t *testing.T) {
	p := newPlatform(t)
	pickShop(t, p, "pk-route")
	got, err := platform.SavePickForTest(t, p, "pk-route", platform.Pick{URL: "/products/12?x=1#r", Element: platform.PickElement{Tag: "p"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Code) != 8 || strings.Trim(got.Code, "ABCDEFGHJKMNPQRSTUVWXYZ23456789") != "" {
		t.Fatalf("code %q", got.Code)
	}
	if got.Route != "/products/:id" || got.Params["id"] != "12" || got.URL != "/products/12?x=1#r" || got.Redacted {
		t.Fatalf("route: %+v", got)
	}
	if got.Version < 1 || got.App != "pk-route" || !strings.HasSuffix(got.Link, "/pick/"+got.Code) {
		t.Fatalf("pick: %+v", got)
	}
	if _, err := platform.SavePickForTest(t, p, "pk-route", platform.Pick{URL: "http://evil/x"}); err == nil {
		t.Fatal("a url that does not start with / was saved")
	}
	acc, err := platform.SavePickForTest(t, p, "pk-route", platform.Pick{URL: "/account"})
	if err != nil || !acc.NeedsVisitor {
		t.Fatalf("account: %v %+v", err, acc)
	}
	if none, _ := platform.SavePickForTest(t, p, "pk-route", platform.Pick{URL: "/nowhere"}); none.Route != "" || none.Params != nil {
		t.Fatalf("no route: %+v", none)
	}
	back, err := p.GetPick(strings.ToLower(got.Code))
	if err != nil || back.Route != got.Route || back.Params["id"] != "12" {
		t.Fatalf("get: %v %+v", err, back)
	}
	if _, err := p.GetPick("ZZZZZZZZ"); !errors.Is(err, platform.ErrPickNotFound) {
		t.Fatalf("missing: %v", err)
	}
	platform.AgePickForTest(t, p, got.Code, 31*24*time.Hour)
	if _, err := p.GetPick(got.Code); !errors.Is(err, platform.ErrPickExpired) {
		t.Fatalf("expired: %v", err)
	}
}

func TestSavePickCutsLongFields(t *testing.T) {
	p := newPlatform(t)
	pickShop(t, p, "pk-cut")
	long := strings.Repeat("é", 300)
	var path []platform.PickNode
	for i := 0; i < 9; i++ {
		path = append(path, platform.PickNode{Tag: "div", Label: long})
	}
	got, err := platform.SavePickForTest(t, p, "pk-cut", platform.Pick{
		URL: "/",
		Element: platform.PickElement{Tag: "p", Text: long, Path: path,
			HTML: strings.Repeat(`<p data-rx="home:1">x</p>`, 700)},
		Note: strings.Repeat("n", 600),
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(got.Element.Text)); n != 200 {
		t.Errorf("text %d", n)
	}
	if n := len([]rune(got.Element.HTML)); n != 2000 || strings.Contains(got.Element.HTML, "data-rx") {
		t.Errorf("html %d", n)
	}
	if len(got.Element.Path) != 6 || len([]rune(got.Element.Path[0].Label)) != 80 {
		t.Errorf("path %d", len(got.Element.Path))
	}
	if len(got.Note) != 500 {
		t.Errorf("note %d", len(got.Note))
	}
	back, err := p.GetPick(got.Code)
	if err != nil || len([]rune(back.Element.Text)) != 200 || len(back.Element.Path) != 6 || len(back.Note) != 500 {
		t.Fatalf("stored: %v %+v", err, back)
	}
}

func TestPickEndpointGuards(t *testing.T) {
	p := newPlatform(t)
	pickShop(t, p, "pk-guard")
	const preview, live = "pk-guard--preview.renoxium.test", "pk-guard.renoxium.test"
	body := `{"url":"/products/12?x=1#r","element":{"tag":"p"}}`
	if w := pickPost(p, preview, "/_rx/pick", body, false); w.Code != 403 {
		t.Fatalf("no origin headers: %d", w.Code)
	}
	r := httptest.NewRequest("POST", "https://"+preview+"/_rx/pick", strings.NewReader(body))
	r.Header.Set("Origin", "https://evil.example")
	if w := httptest.NewRecorder(); func() bool { p.ServeApp(w, r); return w.Code != 403 }() {
		t.Fatal("another origin was accepted")
	}
	r = httptest.NewRequest("POST", "https://"+preview+"/_rx/pick", strings.NewReader(body))
	r.Header.Set("Origin", "https://"+preview)
	if w := httptest.NewRecorder(); func() bool { p.ServeApp(w, r); return w.Code != 200 }() {
		t.Fatal("own origin refused")
	}
	if w := pickPost(p, preview, "/_rx/pick", `{"url":"/","note":"`+strings.Repeat("a", 40<<10)+`"}`, true); w.Code != 413 && w.Code != 400 {
		t.Fatalf("40 KB: %d", w.Code)
	}
	if w := pickPost(p, live, "/_rx/pick", body, true); w.Code == 200 {
		t.Fatalf("live: %d", w.Code)
	}
	w := pickPost(p, preview, "/_rx/pick", body, true)
	var out struct{ Code, Link string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Code) != 8 || !strings.HasSuffix(out.Link, "/pick/"+out.Code) {
		t.Fatalf("valid: %d %s", w.Code, w.Body.String())
	}
	if got, err := p.GetPick(out.Code); err != nil || got.Route != "/products/:id" || got.Params["id"] != "12" {
		t.Fatalf("saved: %v %+v", err, got)
	}
	// 1 + 1 own-origin + 1 + the 40 KB one above are counted too; run out.
	limited := false
	for i := 0; i < 40; i++ {
		if pickPost(p, preview, "/_rx/pick", body, true).Code == 429 {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("no rate limit")
	}
}

func TestRecentPicksNewestFirst(t *testing.T) {
	p := newPlatform(t)
	pickShop(t, p, "pk-recent")
	var codes []string
	for _, u := range []string{"/", "/products/1", "/products/2"} {
		pk, err := platform.SavePickForTest(t, p, "pk-recent", platform.Pick{URL: u})
		if err != nil {
			t.Fatal(err)
		}
		codes = append(codes, pk.Code)
	}
	old, _ := platform.SavePickForTest(t, p, "pk-recent", platform.Pick{URL: "/old"})
	platform.AgePickForTest(t, p, old.Code, 25*time.Hour)
	got, err := p.RecentPicks("pk-recent", 10)
	if err != nil || len(got) != 3 || got[0].Code != codes[2] || got[2].Code != codes[0] {
		t.Fatalf("recent: %v %+v", err, got)
	}
	if got, _ := p.RecentPicks("pk-recent", 0); len(got) != 1 || got[0].Code != codes[2] {
		t.Fatalf("limit 0 clamps to 1: %+v", got)
	}
	if got, _ := p.RecentPicks("pk-recent", 99); len(got) != 3 {
		t.Fatalf("limit 99: %d", len(got))
	}
	if got, _ := p.RecentPicks("other", 5); len(got) != 0 {
		t.Fatalf("other app: %+v", got)
	}
}

func TestSavePickRedactsTokens(t *testing.T) {
	p := newPlatform(t)
	pickShop(t, p, "pk-redact")
	got, err := platform.SavePickForTest(t, p, "pk-redact", platform.Pick{
		URL: "/orders/abc123?x=1",
		Trail: []platform.PickStep{
			{URL: "/products/5?t=SECRET&x=1#top", Text: "a"},
			{URL: "/orders/zzz999"},
		},
		Element: platform.PickElement{Tag: "form", HTML: `<form><input type="hidden" name="a" value="H1"><input name="b" type='password' value='P1'>` +
			`<input TYPE=hidden value=H2 name=c><input type="text" value="keep"></form>`},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != "/orders/:token" || !got.Redacted || got.Route != "/orders/:token" || got.Params["token"] != ":token" {
		t.Fatalf("token route: %+v", got)
	}
	if got.Trail[0].URL != "/products/5?t=:t&x=1#top" || got.Trail[1].URL != "/orders/:token" {
		t.Fatalf("trail: %+v", got.Trail)
	}
	h := got.Element.HTML
	for _, s := range []string{"H1", "P1", "H2"} {
		if strings.Contains(h, s) {
			t.Errorf("%s left in %s", s, h)
		}
	}
	if !strings.Contains(h, `value="keep"`) {
		t.Errorf("text value lost: %s", h)
	}
	q, _ := platform.SavePickForTest(t, p, "pk-redact", platform.Pick{URL: "/products/1?key=K&code=C&page=2"})
	if q.URL != "/products/1?key=:key&code=:code&page=2" || !q.Redacted {
		t.Fatalf("query: %+v", q)
	}
	back, _ := p.GetPick(got.Code)
	if strings.Contains(back.URL+back.Trail[1].URL, "abc123") {
		t.Fatalf("stored: %+v", back)
	}
}

func TestPicksCappedDeletedAndRenamed(t *testing.T) {
	p := newPlatform(t)
	pickShop(t, p, "pk-cap")
	first, _ := platform.SavePickForTest(t, p, "pk-cap", platform.Pick{URL: "/"})
	for i := 0; i < 200; i++ {
		if _, err := platform.SavePickForTest(t, p, "pk-cap", platform.Pick{URL: "/"}); err != nil {
			t.Fatal(err)
		}
	}
	if n := platform.PickCountForTest(t, p, "pk-cap"); n != 200 {
		t.Fatalf("count %d", n)
	}
	if _, err := p.GetPick(first.Code); !errors.Is(err, platform.ErrPickNotFound) {
		t.Fatalf("oldest kept: %v", err)
	}
	// A pick of any app older than 30 days goes with the next save.
	pickShop(t, p, "pk-other")
	stale, _ := platform.SavePickForTest(t, p, "pk-other", platform.Pick{URL: "/"})
	platform.AgePickForTest(t, p, stale.Code, 31*24*time.Hour)
	platform.SavePickForTest(t, p, "pk-cap", platform.Pick{URL: "/"})
	if n := platform.PickCountForTest(t, p, "pk-other"); n != 0 {
		t.Fatalf("stale pick of another app kept: %d", n)
	}

	pickShop(t, p, "pk-old")
	pk, _ := platform.SavePickForTest(t, p, "pk-old", platform.Pick{URL: "/"})
	if _, err := p.RenameApp(context.Background(), "pk-old", "pk-new"); err != nil {
		t.Fatal(err)
	}
	if got, err := p.GetPick(pk.Code); err != nil || got.App != "pk-new" {
		t.Fatalf("renamed: %v %+v", err, got)
	}
	if err := p.DeleteApp("pk-new"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.GetPick(pk.Code); !errors.Is(err, platform.ErrPickNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func TestPickNoteUpdate(t *testing.T) {
	p := newPlatform(t)
	pickShop(t, p, "pk-note")
	pickShop(t, p, "pk-note2")
	pk, _ := platform.SavePickForTest(t, p, "pk-note", platform.Pick{URL: "/"})
	const host = "pk-note--preview.renoxium.test"
	note := func(host, code, text string) int {
		b, _ := json.Marshal(map[string]string{"code": code, "note": text})
		return pickPost(p, host, "/_rx/pick/note", string(b), true).Code
	}
	if c := note(host, pk.Code, strings.Repeat("w", 600)); c != 200 {
		t.Fatalf("fresh: %d", c)
	}
	if got, _ := p.GetPick(pk.Code); len(got.Note) != 500 {
		t.Fatalf("note %d", len(got.Note))
	}
	if c := note("pk-note2--preview.renoxium.test", pk.Code, "x"); c != http.StatusNotFound {
		t.Fatalf("other app: %d", c)
	}
	if w := pickPost(p, host, "/_rx/pick/note", `{"code":"`+pk.Code+`"}`, false); w.Code != 403 {
		t.Fatalf("cross-site: %d", w.Code)
	}
	platform.AgePickForTest(t, p, pk.Code, 61*time.Minute)
	if c := note(host, pk.Code, "late"); c != http.StatusNotFound {
		t.Fatalf("old: %d", c)
	}
}
