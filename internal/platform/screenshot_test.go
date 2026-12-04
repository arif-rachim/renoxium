package platform_test

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

// chromium finds a browser for screenshot tests: RENOXIUM_TEST_CHROMIUM, or
// the one this repository's end-to-end setup uses. Without one the tests skip.
func chromium(t *testing.T) string {
	for _, c := range []string{os.Getenv("RENOXIUM_TEST_CHROMIUM"), "/opt/pw-browsers/chromium", "/usr/bin/chromium", "/usr/bin/chromium-browser"} {
		if c == "" {
			continue
		}
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	t.Skip("no Chromium for screenshot tests; set RENOXIUM_TEST_CHROMIUM")
	return ""
}

// The agent sees its preview: the home page and a service page on a phone,
// and a booking page signed in as a test visitor. The browser loads
// nothing from addresses other than the preview and public CDNs.
func TestScreenshotPreview(t *testing.T) {
	bin := chromium(t)
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https",
		PreviewKey: []byte("0123456789abcdef0123456789abcdef"), Chromium: bin, ChromiumNoSandbox: true}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx := context.Background()
	if _, res, err := p.CreateFromExample(ctx, "usr_test", "bayti", "home-service-uae"); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	shot := func(in platform.ScreenshotInput) platform.ScreenshotResult {
		t.Helper()
		r, err := p.ScreenshotPreview(ctx, "bayti", in)
		if err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
		img, err := png.Decode(bytes.NewReader(r.PNG))
		if err != nil {
			t.Fatalf("%s: not a PNG: %v", in.Path, err)
		}
		if b := img.Bounds(); b.Dx() != r.Width || b.Dy() != r.Height {
			t.Fatalf("%s: image %v, reported %dx%d", in.Path, b, r.Width, r.Height)
		}
		if dir := os.Getenv("RENOXIUM_SHOT_DIR"); dir != "" { // to look at them
			name := strings.NewReplacer("/", "_", "?", "_").Replace(in.Path) + "-" + in.Viewport + in.AsVisitor + ".png"
			os.WriteFile(filepath.Join(dir, name), r.PNG, 0o644)
		}
		return r
	}
	home := shot(platform.ScreenshotInput{Path: "/"})
	if home.Status != 200 || home.Width != 390 || home.Height != 844 {
		t.Fatalf("home: %+v", home)
	}
	// The url opens for the owner; the preview's own host would answer 403.
	if r := shot(platform.ScreenshotInput{Path: "/s/1?lang=ar"}); !strings.HasSuffix(r.URL, "/apps/bayti/preview/s/1?lang=ar") || strings.Contains(r.URL, "--preview") {
		t.Fatalf("url: %s", r.URL)
	}
	full := shot(platform.ScreenshotInput{Path: "/s/1", FullPage: true})
	if full.Status != 200 || full.Height <= 844 {
		t.Fatalf("full service page: %d %dx%d %v", full.Status, full.Width, full.Height, full.BrowserLog)
	}
	if d := shot(platform.ScreenshotInput{Path: "/", Viewport: "desktop"}); d.Width != 1366 {
		t.Fatalf("desktop: %d", d.Width)
	}

	// Signed in as a test visitor with a booking of theirs.
	v, _ := p.CreateTestVisitor(ctx, "bayti", platform.TestVisitorInput{Name: "Fatima"})
	r, _ := p.TestRequest(ctx, "bayti", platform.TestRequestInput{Method: "POST", Path: "/book", UserEmail: v.Email, Form: map[string]string{
		"service": "1", "qty": "2", "zone": "1", "date": bookableDay(), "slot": "10:00", "repeat": "once", "payment": "cash",
		"name": "Fatima", "phone": "+971501234567", "address": "Villa 12", "flat": "12"}})
	if !strings.HasPrefix(r.Location, "/bookings/1") {
		t.Fatalf("booking: %+v", r)
	}
	if b := shot(platform.ScreenshotInput{Path: "/bookings/1", AsVisitor: v.Email}); b.Status != 200 {
		t.Fatalf("signed-in booking page: %+v", b)
	}
	// Signed out, the same page sends the browser to sign in, which a
	// screenshot does not open.
	if b := shot(platform.ScreenshotInput{Path: "/bookings/1"}); b.Status != 401 || !strings.Contains(strings.Join(b.BrowserLog, " "), "as_visitor") {
		t.Fatalf("signed-out booking page answered %d", b.Status)
	}

	for _, in := range []platform.ScreenshotInput{
		{Path: "https://example.com/"},
		{Path: "/_rx/auth/login"},
		{Path: "/", Viewport: "watch"},
		{Path: "/", Width: 100, Height: 100},
		{Path: "/", AsVisitor: "nobody@example.com"},
	} {
		if _, err := p.ScreenshotPreview(ctx, "bayti", in); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
}

// A page cannot make the server's browser load internal addresses.
func TestScreenshotBlocksOtherHosts(t *testing.T) {
	bin := chromium(t)
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", Chromium: bin, ChromiumNoSandbox: true}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx := context.Background()
	p.CreateApp("usr_test", "probe")
	def := catalog(t)
	def.Templates["probe"] = `<!doctype html><html><head><title>p</title></head><body><img src="http://169.254.169.254/latest/meta-data/"><img src="http://127.0.0.1:1/x.png"><script src="https://evil.example/x.js"></script><p>hello</p></body></html>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/probe", Template: "probe"})
	if res, err := p.ApplyChange(ctx, "probe", def); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	r, err := p.ScreenshotPreview(ctx, "probe", platform.ScreenshotInput{Path: "/probe"})
	if err != nil || r.Status != 200 {
		t.Fatal(err, r.Status)
	}
	got := strings.Join(r.BlockedHosts, " ")
	for _, h := range []string{"169.254.169.254", "127.0.0.1", "evil.example"} {
		if !strings.Contains(got, h) {
			t.Errorf("%s not reported as blocked: %v", h, r.BlockedHosts)
		}
	}
	// page_checks says why: images from other sites are never loaded by the
	// test browser and belong on the app (upload_file); a script from
	// another site is outside data for http.fetch.
	checks := strings.Join(r.PageChecks, "\n")
	if !strings.Contains(checks, "images from 127.0.0.1, 169.254.169.254 are missing: the preview's test browser loads only the preview itself and public CDNs") ||
		!strings.Contains(checks, "upload it with upload_file") || !strings.Contains(checks, "the page tried to reach evil.example") {
		t.Errorf("page_checks do not say why: %q", r.PageChecks)
	}
}

// What is wrong in the picture is also said in words, for assistants that
// cannot see images: a broken image, unreadable text, CSS shown as text, a
// page wider than the phone, text on text, a leftover dark block. A clean
// page reports none of these.
func TestScreenshotPageChecks(t *testing.T) {
	bin := chromium(t)
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", Chromium: bin, ChromiumNoSandbox: true}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx := context.Background()
	p.CreateApp("usr_test", "audit")
	def := catalog(t)
	def.Templates["bad"] = `<!doctype html><html><head><title>b</title><meta name="viewport" content="width=device-width, initial-scale=1"></head><body style="margin:0;background:#fff">
<header>.hero { color: red; padding: 4px; }</header>
<img src="/_rx/files/missing.png" alt="logo" width="80" height="80">
<p style="color:#fafafa">Our prices today</p>
<div style="width:900px;height:10px"></div>
<div style="position:relative;height:40px"><span style="position:absolute;top:0;left:0">Gold 22K</span><span style="position:absolute;top:2px;left:2px">Gold 24K</span></div>
<section style="background:#000;height:400px"></section>
<script>fetch("https://api.goldprice.example/rates").catch(()=>{})</script>
</body></html>`
	def.Templates["good"] = `<!doctype html><html><head><title>g</title><meta name="viewport" content="width=device-width, initial-scale=1"><style>body{font:16px sans-serif;color:#222;background:#fff;margin:0;padding:16px}</style></head><body><h1>Al Safa</h1><p>Open daily.</p></body></html>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/bad", Template: "bad"}, appdef.Route{Method: "GET", Path: "/good", Template: "good"})
	if res, err := p.ApplyChange(ctx, "audit", def); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	r, err := p.ScreenshotPreview(ctx, "audit", platform.ScreenshotInput{Path: "/bad"})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(r.PageChecks, "\n")
	for _, want := range []string{"image did not load", "hard to read", "CSS shows as text", "scrolls sideways", "text overlaps text", "empty dark block", "api.goldprice.example"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in page checks:\n%s", want, got)
		}
	}
	r, err = p.ScreenshotPreview(ctx, "audit", platform.ScreenshotInput{Path: "/good"})
	if err != nil || len(r.PageChecks) != 0 {
		t.Fatalf("clean page: %v %q", err, r.PageChecks)
	}
}

// Without a browser configured, the tool says so.
func TestScreenshotNeedsBrowser(t *testing.T) {
	p := newPlatform(t)
	p.CreateApp("usr_test", "nobrowser")
	if _, err := p.ScreenshotPreview(context.Background(), "nobrowser", platform.ScreenshotInput{Path: "/"}); err == nil || !strings.Contains(err.Error(), "not set up") {
		t.Fatal(err)
	}
}

// With the screenshot helper, Chromium runs in another process: the
// platform only talks to its socket, and the helper lets in one user.
func TestScreenshotThroughHelper(t *testing.T) {
	bin := chromium(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serve := func(name string, uid int) string {
		sock := filepath.Join(t.TempDir(), name)
		l, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		go platform.ShotHelper{Chromium: bin, NoSandbox: true, AllowUID: uid}.Serve(ctx, l)
		return sock
	}
	take := func(sock string) (platform.ScreenshotResult, error) {
		// No Chromium path at all: the platform cannot start a browser itself.
		p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https",
			PreviewKey: []byte("0123456789abcdef0123456789abcdef"), ChromiumSocket: sock}, sandbox.NewGoja())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		if _, res, err := p.CreateFromExample(ctx, "usr_test", "noor", "store-uae"); err != nil || !res.OK {
			t.Fatal(err, res)
		}
		return p.ScreenshotPreview(ctx, "noor", platform.ScreenshotInput{Path: "/"})
	}
	r, err := take(serve("ok.sock", os.Geteuid()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(r.PNG)); err != nil || r.Status != 200 || r.Width != 390 {
		t.Fatalf("shot through the helper: %v status=%d width=%d", err, r.Status, r.Width)
	}
	// Another user's connection gets no browser.
	if _, err := take(serve("other.sock", os.Geteuid()+1)); err == nil {
		t.Fatal("the helper served a user it does not allow")
	}
}

// Started inside the platform's own process, Chromium must have its
// sandbox: as root it has none, so there is no screenshot unless the
// operator declared a development machine.
func TestUnsandboxedChromiumIsRefused(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("Chromium can sandbox itself for this user")
	}
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https",
		PreviewKey: []byte("0123456789abcdef0123456789abcdef"), Chromium: chromium(t)}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx := context.Background()
	if _, res, err := p.CreateFromExample(ctx, "usr_test", "noor", "store-uae"); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	if _, err := p.ScreenshotPreview(ctx, "noor", platform.ScreenshotInput{Path: "/"}); err == nil || !strings.Contains(err.Error(), "screenshot helper") {
		t.Fatalf("unsandboxed browser started in the platform's process: %v", err)
	}
}

// Three viewports are one call that counts once; when the limit is
// reached, the error says when to try again, and refused calls are not
// counted.
func TestScreenshotViewportsAndLimit(t *testing.T) {
	bin := chromium(t)
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", Chromium: bin, ChromiumNoSandbox: true}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx := context.Background()
	if _, res, err := p.CreateFromExample(ctx, "usr_test", "shots", "booking-uae"); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	r, err := p.ScreenshotPreview(ctx, "shots", platform.ScreenshotInput{Path: "/", Viewports: []string{"mobile", "tablet", "desktop"}})
	if err != nil || len(r.PNGs) != 3 || len(r.Viewports) != 3 || r.Viewports[2].Width != 1366 || r.Viewports[1].Width != 820 {
		t.Fatalf("viewports: %v %d %+v", err, len(r.PNGs), r.Viewports)
	}
	for i := 1; i < 10; i++ { // the viewports call was the first of 10
		if _, err := p.ScreenshotPreview(ctx, "shots", platform.ScreenshotInput{Path: "/"}); err != nil {
			t.Fatalf("shot %d: %v", i+1, err)
		}
	}
	for i := 0; i < 2; i++ {
		_, err := p.ScreenshotPreview(ctx, "shots", platform.ScreenshotInput{Path: "/"})
		if err == nil || !strings.Contains(err.Error(), "try again in") || !strings.Contains(err.Error(), "viewports") {
			t.Fatalf("over the limit: %v", err)
		}
	}
	if _, err := p.ScreenshotPreview(ctx, "shots", platform.ScreenshotInput{Path: "/", Viewports: []string{"watch"}}); err == nil {
		t.Fatal("unknown viewport accepted")
	}
}

// A page whose script does not even parse looks fine to every server-side
// check; /my-route was blank in a real browser while view_page said
// "Page loaded". page_checks says so in plain words, and the change that
// broke the page says so in its warnings, signed-in pages included.
func TestScriptErrorsAreProblems(t *testing.T) {
	bin := chromium(t)
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", Chromium: bin, ChromiumNoSandbox: true}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx := context.Background()
	p.CreateApp("usr_test", "route")
	def := catalog(t)
	def.Templates["myroute"] = `<!doctype html><html><head><title>r</title><meta name="viewport" content="width=device-width"></head><body><div id="list"></div>
<script>const shops = [1, 2,;
document.getElementById("list").textContent = shops.length;</script></body></html>`
	def.Templates["fine"] = `<!doctype html><html><head><title>f</title><meta name="viewport" content="width=device-width"></head><body><p id="x"></p><script>document.getElementById("x").textContent = "ok";</script></body></html>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/my-route", Template: "myroute", Auth: "user"},
		appdef.Route{Method: "GET", Path: "/fine", Template: "fine"})
	res, err := p.ApplyChange(ctx, "route", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	got := strings.Join(res.Warnings, "\n")
	if !strings.Contains(got, "GET /my-route (opened in a browser): a script on this page failed") || strings.Contains(got, "/fine") {
		t.Fatalf("change warnings:\n%s", got)
	}
	v, _ := p.CreateTestVisitor(ctx, "route", platform.TestVisitorInput{Name: "Salesman"})
	r, err := p.ScreenshotPreview(ctx, "route", platform.ScreenshotInput{Path: "/my-route", AsVisitor: v.Email})
	if err != nil || !strings.Contains(strings.Join(r.PageChecks, " "), "a script on this page failed") || !strings.Contains(strings.Join(r.PageChecks, " "), "Unexpected token") {
		t.Fatalf("page_checks: %v %q", err, r.PageChecks)
	}
	// A change that does not touch the page does not open it again.
	def.Templates["fine"] += "<!-- -->"
	if res, _ := p.ApplyChange(ctx, "route", def); strings.Contains(strings.Join(res.Warnings, " "), "/my-route") {
		t.Fatalf("untouched page reported: %q", res.Warnings)
	}
}

// The no-order form shows its reason radios only after a script-made
// select changes, so from_page could not fill it. try_page does it in a
// real browser: choose, click the label, send, and read the next page.
func TestTryPageRunsTheFormInABrowser(t *testing.T) {
	bin := chromium(t)
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", Chromium: bin, ChromiumNoSandbox: true}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx := context.Background()
	p.CreateApp("usr_test", "noorder")
	def := catalog(t)
	def.Tables = append(def.Tables, appdef.Table{Name: "no_orders", Columns: []appdef.Column{{Name: "reason", Type: "text"}}})
	def.Templates["visit"] = `<!doctype html><html><head><title>v</title><meta name="viewport" content="width=device-width"></head><body>
<form method="post" action="/no-order"><div id="slot"></div><div id="reasons" hidden>
<label><input type="radio" name="reason" value="owner_absent"> Owner not there</label>
<label><input type="radio" name="reason" value="closed"> Shop closed</label></div><button type="submit">Save</button></form>
<script>const s = document.createElement("select"); s.id = "outcome"; s.innerHTML = '<option value="">Choose</option><option value="none">No order</option>';
s.addEventListener("change", () => { document.getElementById("reasons").hidden = s.value !== "none"; });
document.getElementById("slot").append(s);</script></body></html>`
	def.Scripts["noorder"] = `function handle(req) { if (!req.form.reason) return {status: 400, text: "reason missing"};
	  db.exec("INSERT INTO no_orders (reason) VALUES (?)", req.form.reason); return {redirect: "/saved?r=" + req.form.reason} }`
	def.Templates["saved"] = `<!doctype html><html><head><title>s</title><meta name="viewport" content="width=device-width"></head><body><p>Saved: {{.query.r}}</p></body></html>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/visit", Template: "visit"}, appdef.Route{Method: "POST", Path: "/no-order", Script: "noorder"},
		appdef.Route{Method: "GET", Path: "/saved", Template: "saved"})
	if res, err := p.ApplyChange(ctx, "noorder", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	r, err := p.TryPage(ctx, "noorder", platform.TryPageInput{Path: "/visit", Steps: []platform.PageStep{
		{Select: "#outcome", Value: "none"}, {ClickText: "Owner not there"}, {Click: "button[type=submit]"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Text, "Saved: owner_absent") || len(r.Steps) != 3 || !strings.HasPrefix(r.Steps[1], "ok") || fmt.Sprint(r.TestRows) != "[no_orders#1]" {
		t.Fatalf("try_page: steps %q text %q rows %v log %q", r.Steps, r.Text, r.TestRows, r.BrowserLog)
	}
	// A hidden radio cannot be clicked before the select changes: said, not faked.
	r, _ = p.TryPage(ctx, "noorder", platform.TryPageInput{Path: "/visit", Steps: []platform.PageStep{{ClickText: "Owner not there"}}})
	if !strings.Contains(r.Steps[0], "not shown") {
		t.Fatalf("hidden label: %q", r.Steps)
	}
}

// The route map was a Google Maps embed, which screenshots blocked, so
// every shot showed a grey box. The embed is loaded now; a map from a
// provider screenshots do not load is said to be missing only in the
// picture, not on the page.
func TestScreenshotMaps(t *testing.T) {
	bin := chromium(t)
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", Chromium: bin, ChromiumNoSandbox: true}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx := context.Background()
	p.CreateApp("usr_test", "maps")
	def := catalog(t)
	def.Templates["map"] = `<!doctype html><html><head><title>m</title><meta name="viewport" content="width=device-width"></head><body>
<iframe src="https://www.google.com/maps/embed?pb=!1m18" width="300" height="200"></iframe><img src="https://api.mapbox.com/styles/v1/tile.png" alt="" width="10" height="10">
<img src="https://www.google.com/images/logo.png" alt="" width="10" height="10"></body></html>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/map", Template: "map"})
	if res, err := p.ApplyChange(ctx, "maps", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	r, err := p.ScreenshotPreview(ctx, "maps", platform.ScreenshotInput{Path: "/map"})
	if err != nil {
		t.Fatal(err)
	}
	blocked := strings.Join(r.BlockedHosts, " ")
	checks := strings.Join(r.PageChecks, " ")
	if !strings.Contains(blocked, "api.mapbox.com") || !strings.Contains(checks, "the map from api.mapbox.com is missing only in this screenshot") {
		t.Fatalf("mapbox: %q %q", r.BlockedHosts, r.PageChecks)
	}
	// Only the map embed of www.google.com is let through.
	if !strings.Contains(checks, "images from www.google.com are missing") {
		t.Fatalf("www.google.com outside /maps: %q", r.PageChecks)
	}
	def.Templates["map"] = strings.Replace(def.Templates["map"], `<img src="https://www.google.com/images/logo.png" alt="" width="10" height="10">`, "", 1)
	p.ApplyChange(ctx, "maps", def)
	r, _ = p.ScreenshotPreview(ctx, "maps", platform.ScreenshotInput{Path: "/map"})
	if strings.Contains(strings.Join(r.BlockedHosts, " "), "google") {
		t.Fatalf("the Google Maps embed was blocked: %q", r.BlockedHosts)
	}
}

// A page script's console.log lines reach browser_log, marked as such and
// capped, and the page's errors are still there after many log lines.
func TestBrowserLogCarriesConsoleLog(t *testing.T) {
	bin := chromium(t)
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", Chromium: bin, ChromiumNoSandbox: true}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-console")
	def := catalog(t)
	def.Templates["logs"] = `<!doctype html><html><head><title>l</title><meta name="viewport" content="width=device-width"></head><body><p>hi</p>
<script>console.log("items loaded", 3); console.info("long", "x".repeat(1000));
for (let i = 0; i < 40; i++) console.log("line " + i);
console.error("after the logs");</script></body></html>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/logs", Template: "logs"})
	if res, err := p.ApplyChange(ctx, "t-console", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	r, err := p.ScreenshotPreview(ctx, "t-console", platform.ScreenshotInput{Path: "/logs"})
	if err != nil {
		t.Fatal(err)
	}
	logs, long, errs := 0, "", 0
	for _, l := range r.BrowserLog {
		switch {
		case strings.HasPrefix(l, "console.log: ") || strings.HasPrefix(l, "console.info: "):
			logs++
			if strings.HasPrefix(l, "console.info: long") {
				long = l
			}
		case l == "console.error: after the logs":
			errs++
		}
	}
	if !slices.Contains(r.BrowserLog, "console.log: items loaded 3") || logs != 20 || errs != 1 || len(long) > 320 || !strings.HasSuffix(long, "…") {
		t.Fatalf("browser_log (%d log lines, %d errors): %q", logs, errs, r.BrowserLog)
	}
}
