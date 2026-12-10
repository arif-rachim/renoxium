package platform_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	platform.AgePickForTest(t, p, got.Code, 61*time.Minute)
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
	platform.AgePickForTest(t, p, old.Code, 61*time.Minute)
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
	// A pick of any app older than 1 hour goes with the next save.
	pickShop(t, p, "pk-other")
	stale, _ := platform.SavePickForTest(t, p, "pk-other", platform.Pick{URL: "/"})
	platform.AgePickForTest(t, p, stale.Code, 61*time.Minute)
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

// resolveShop is a shop whose home page has a button on line 7, a heading
// with a seeded product name, and a partial two routes include.
func resolveShop(t *testing.T, p *platform.Platform, name string) *appdef.App {
	t.Helper()
	if _, err := p.CreateApp("usr_test", name); err != nil {
		t.Fatal(err)
	}
	home := "<!doctype html>\n<html>\n<body>\n<h1>Shop</h1>\n{{template \"card\" .}}\n<p>Welcome</p>\n<button class=\"buy\" data-id=\"1\">Buy now</button>\n<p>Bye</p>\n</body>\n</html>"
	def := &appdef.App{
		Tables:    []appdef.Table{{Name: "products", Columns: []appdef.Column{{Name: "title", Type: "text"}, {Name: "price", Type: "integer"}}}},
		Seed:      map[string][]map[string]any{"products": {{"title": "Blue Kettle", "price": 10}, {"title": "Red Mug", "price": 5}}},
		Templates: map[string]string{"home": home, "card": "<div>card</div>", "about": "<p>About us</p>{{template \"card\" .}}"},
		Routes: []appdef.Route{
			{Method: "GET", Path: "/", Template: "home"},
			{Method: "GET", Path: "/about", Template: "about"},
		},
	}
	if res, err := p.ApplyChange(context.Background(), name, def); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	return def
}

func TestResolvePickTemplateLine(t *testing.T) {
	p := newPlatform(t)
	resolveShop(t, p, "rp-line")
	pk, err := platform.SavePickForTest(t, p, "rp-line", platform.Pick{URL: "/",
		Element: platform.PickElement{Src: "home:7", Tag: "button", Text: "Buy now"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.ResolvePick(context.Background(), pk)
	if err != nil {
		t.Fatal(err)
	}
	if got.Template != "home" || got.Line != 7 || got.Changed || got.NotFound {
		t.Fatalf("resolved: %+v", got)
	}
	if got.StartTag != `<button class="buy" data-id="1">` || got.StartTagUses != 1 {
		t.Fatalf("start tag %q uses %d", got.StartTag, got.StartTagUses)
	}
	lines := strings.Split(got.Excerpt, "\n")
	if len(lines) != 7 || !strings.HasPrefix(lines[0], "4: ") || !strings.HasPrefix(lines[len(lines)-1], "10: ") || !strings.Contains(got.Excerpt, "7: <button") {
		t.Fatalf("excerpt:\n%s", got.Excerpt)
	}
	if !got.TextInTemplate || len(got.DataRows) != 0 {
		t.Fatalf("text: %+v", got)
	}
	// Marks now carry a column too: the template and line read the same.
	withCol, err := platform.SavePickForTest(t, p, "rp-line", platform.Pick{URL: "/",
		Element: platform.PickElement{Src: "home:7:3", Tag: "button", Text: "Buy now"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.ResolvePick(context.Background(), withCol); err != nil || got.Template != "home" || got.Line != 7 {
		t.Fatalf("with a column: %v %+v", err, got)
	}
	// An element drawn by browser JavaScript points at its nearest marked ancestor.
	js, _ := platform.SavePickForTest(t, p, "rp-line", platform.Pick{URL: "/",
		Element: platform.PickElement{NearestSrc: "home:4", Tag: "li", Path: []platform.PickNode{{Src: "home:4", Tag: "h1"}}}})
	got, err = p.ResolvePick(context.Background(), js)
	if err != nil || !got.FromBrowser || got.Template != "home" || got.StartTag != "<h1>" {
		t.Fatalf("from browser: %v %+v", err, got)
	}
}

func TestResolvePickDataRows(t *testing.T) {
	p := newPlatform(t)
	resolveShop(t, p, "rp-data")
	pk, _ := platform.SavePickForTest(t, p, "rp-data", platform.Pick{URL: "/",
		Element: platform.PickElement{Src: "home:4", Tag: "h1", Text: "Blue Kettle"}})
	got, err := p.ResolvePick(context.Background(), pk)
	if err != nil {
		t.Fatal(err)
	}
	if got.TextInTemplate || len(got.DataRows) != 1 || got.DataRows[0] != (platform.PickDataRow{Table: "products", Column: "title", Row: 1}) {
		t.Fatalf("data rows: %+v", got)
	}
	short, _ := platform.SavePickForTest(t, p, "rp-data", platform.Pick{URL: "/", Element: platform.PickElement{Src: "home:4", Tag: "h1", Text: "Re"}})
	if got, _ := p.ResolvePick(context.Background(), short); len(got.DataRows) != 0 {
		t.Fatalf("a 2-letter text was searched: %+v", got.DataRows)
	}
}

func TestResolvePickDataRowsTimeout(t *testing.T) {
	p := newPlatform(t)
	if _, err := p.CreateApp("usr_test", "rp-big"); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	for i := 0; i < 20001; i++ {
		rows = append(rows, map[string]any{"title": "Needle"})
	}
	def := &appdef.App{
		Tables:    []appdef.Table{{Name: "logs", Columns: []appdef.Column{{Name: "title", Type: "text"}}}, {Name: "items", Columns: []appdef.Column{{Name: "title", Type: "text"}}}},
		Seed:      map[string][]map[string]any{"logs": rows, "items": {{"title": "Needle"}}},
		Templates: map[string]string{"home": "<p>hi</p>"},
		Routes:    []appdef.Route{{Method: "GET", Path: "/", Template: "home"}},
	}
	if res, err := p.ApplyChange(context.Background(), "rp-big", def); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	pk, _ := platform.SavePickForTest(t, p, "rp-big", platform.Pick{URL: "/", Element: platform.PickElement{Src: "home:1", Tag: "p", Text: "Needle"}})
	got, err := p.ResolvePick(context.Background(), pk)
	if err != nil {
		t.Fatal(err)
	}
	// The table over 20000 rows is skipped; the small one is read.
	if len(got.DataRows) != 1 || got.DataRows[0].Table != "items" {
		t.Fatalf("data rows: %+v", got.DataRows)
	}
}

func TestResolvePickChangedAndHowToReach(t *testing.T) {
	p := newPlatform(t)
	pickShop(t, p, "rp-reach")
	pk, _ := platform.SavePickForTest(t, p, "rp-reach", platform.Pick{
		URL:     "/products/12",
		Trail:   []platform.PickStep{{URL: "/", Text: "Shop"}, {URL: "/products/12", Text: "Reviews"}},
		State:   platform.PickState{Overlay: &platform.PickNode{Tag: "dialog", Label: "Write a review"}},
		Element: platform.PickElement{Tag: "p"},
	})
	got, err := p.ResolvePick(context.Background(), pk)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Open /.", `tap "Shop"`, `tap "Reviews"`, `"Write a review"`} {
		if !strings.Contains(got.HowToReach, want) {
			t.Errorf("how to reach lacks %q: %s", want, got.HowToReach)
		}
	}
	if got.Changed || got.TextInTemplate {
		t.Fatalf("resolved: %+v", got)
	}
	visitor, _ := platform.SavePickForTest(t, p, "rp-reach", platform.Pick{URL: "/account", Element: platform.PickElement{Tag: "p"}})
	got, _ = p.ResolvePick(context.Background(), visitor)
	if !strings.HasPrefix(got.HowToReach, "Sign in as a test visitor (create_test_visitor), then ") {
		t.Fatalf("visitor: %s", got.HowToReach)
	}
	token, _ := platform.SavePickForTest(t, p, "rp-reach", platform.Pick{URL: "/orders/abc123", Element: platform.PickElement{Tag: "p"}})
	got, _ = p.ResolvePick(context.Background(), token)
	if !strings.Contains(got.HowToReach, "The page address held a private token; open the matching page of a test row instead.") || strings.Contains(got.HowToReach, "abc123") {
		t.Fatalf("token: %s", got.HowToReach)
	}
	// A new version makes the pick's version differ from the preview's.
	def, _, _ := p.Definition("rp-reach", 0)
	def.Templates["home"] += "<!-- x -->"
	if res, err := p.ApplyChange(context.Background(), "rp-reach", def); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	got, _ = p.ResolvePick(context.Background(), pk)
	if !got.Changed {
		t.Fatalf("not changed: %+v", got)
	}
}

func TestResolvePickMovedNotFoundGone(t *testing.T) {
	p := newPlatform(t)
	def := resolveShop(t, p, "rp-move")
	pk, _ := platform.SavePickForTest(t, p, "rp-move", platform.Pick{URL: "/",
		Element: platform.PickElement{Src: "home:7", Tag: "button", Text: "Buy now"}})
	apply := func(home string, drop bool) {
		t.Helper()
		next := *def
		next.Templates = map[string]string{"card": def.Templates["card"], "about": def.Templates["about"]}
		if !drop {
			next.Templates["home"] = home
		} else {
			next.Routes = []appdef.Route{{Method: "GET", Path: "/about", Template: "about"}}
		}
		if res, err := p.ApplyChange(context.Background(), "rp-move", &next); err != nil || !res.OK {
			t.Fatalf("apply: %v %+v", err, res)
		}
	}
	home := def.Templates["home"]
	apply("<!-- a -->\n<!-- b -->\n"+home, false)
	got, err := p.ResolvePick(context.Background(), pk)
	if err != nil || !got.Changed || got.Line != 9 || got.MovedFrom != 7 || got.NotFound || !strings.Contains(got.StartTag, "<button") {
		t.Fatalf("moved: %v %+v", err, got)
	}
	apply(strings.Replace(home, `<button class="buy" data-id="1">Buy now</button>`, "", 1), false)
	got, _ = p.ResolvePick(context.Background(), pk)
	if !got.NotFound || got.StartTag != "" || got.Excerpt == "" || got.MovedFrom != 0 {
		t.Fatalf("not found: %+v", got)
	}
	apply("", true)
	got, _ = p.ResolvePick(context.Background(), pk)
	if !got.TemplateGone || got.Excerpt != "" {
		t.Fatalf("gone: %+v", got)
	}
}

func TestResolvePickUsedBy(t *testing.T) {
	p := newPlatform(t)
	resolveShop(t, p, "rp-used")
	pk, _ := platform.SavePickForTest(t, p, "rp-used", platform.Pick{URL: "/", Element: platform.PickElement{Src: "card:1", Tag: "div", Text: "card"}})
	got, err := p.ResolvePick(context.Background(), pk)
	if err != nil || len(got.UsedBy) != 2 || got.UsedBy[0] != "/" || got.UsedBy[1] != "/about" {
		t.Fatalf("used by: %v %+v", err, got.UsedBy)
	}
}

// Assistants often write a whole template on one line: the column picks the
// right element there, and the excerpt is cut around it.
func TestResolvePickColumnOnOneLine(t *testing.T) {
	p := newPlatform(t)
	if _, err := p.CreateApp("usr_test", "rp-col"); err != nil {
		t.Fatal(err)
	}
	filler := strings.Repeat("<i>x</i>", 200)
	home := `<!doctype html><html><body>` + filler + `<button class="a">One</button>` + filler + `<button class="b">Two</button>` + filler + `</body></html>`
	def := &appdef.App{Templates: map[string]string{"home": home}, Routes: []appdef.Route{{Method: "GET", Path: "/", Template: "home"}}}
	if res, err := p.ApplyChange(context.Background(), "rp-col", def); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	col := strings.Index(home, `<button class="b">`) + 1 // the source is ASCII: bytes are characters
	pk, err := platform.SavePickForTest(t, p, "rp-col", platform.Pick{URL: "/",
		Element: platform.PickElement{Src: "home:1:" + strconv.Itoa(col), Tag: "button", Text: "Two"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.ResolvePick(context.Background(), pk)
	if err != nil {
		t.Fatal(err)
	}
	if got.Line != 1 || got.Column != col || got.StartTag != `<button class="b">` {
		t.Fatalf("line %d column %d start tag %q", got.Line, got.Column, got.StartTag)
	}
	if len(got.Excerpt) > 700 || !strings.Contains(got.Excerpt, `<button class="b">Two`) || !strings.Contains(got.Excerpt, "…") {
		t.Fatalf("excerpt (%d bytes): %s", len(got.Excerpt), got.Excerpt)
	}
}

// The picker makes the code, to copy it in the owner's tap: it is kept when
// it has the right form and is free, and replaced otherwise.
func TestSavePickKeepsThePickersCode(t *testing.T) {
	p := newPlatform(t)
	pickShop(t, p, "pk-code")
	save := func(code string) string {
		t.Helper()
		got, err := platform.SavePickForTest(t, p, "pk-code", platform.Pick{Code: code, URL: "/", Element: platform.PickElement{Tag: "p"}})
		if err != nil {
			t.Fatal(err)
		}
		return got.Code
	}
	if got := save("m4zu5mpz"); got != "M4ZU5MPZ" {
		t.Fatalf("picker's code: got %q", got)
	}
	if got := save("M4ZU5MPZ"); got == "M4ZU5MPZ" || len(got) != 8 {
		t.Fatalf("taken code reused: %q", got)
	}
	for _, bad := range []string{"SHORT", "M4ZU5MP0", "M4ZU5MPZ1", "M4ZU-MPZ"} {
		if got := save(bad); got == strings.ToUpper(bad) || len(got) != 8 {
			t.Fatalf("%q kept as %q", bad, got)
		}
	}
	if _, err := p.GetPick("M4ZU5MPZ"); err != nil {
		t.Fatal(err)
	}
}
