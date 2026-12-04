package platform_test

import (
	"bytes"
	"context"
	"image/png"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

// shotPlatform is a platform with the test browser.
func shotPlatform(t *testing.T) *platform.Platform {
	t.Helper()
	bin := chromium(t)
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https",
		PreviewKey: []byte("0123456789abcdef0123456789abcdef"), Chromium: bin, ChromiumNoSandbox: true}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// A 3D scene (Three.js and the like) was "a large empty dark block" in
// every screenshot: the browser had no WebGL. It draws with a software
// renderer now.
func TestScreenshotDrawsWebGL(t *testing.T) {
	p := shotPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-gl")
	def := catalog(t)
	def.Templates["gl"] = `<!doctype html><html><head><title>gl</title><meta name="viewport" content="width=device-width, initial-scale=1"></head>
<body style="margin:0;background:#000"><canvas id="c" width="390" height="400" style="display:block;width:390px;height:400px"></canvas><p id="s" style="color:#fff">x</p>
<script>const gl = document.getElementById("c").getContext("webgl", {preserveDrawingBuffer: true});
document.getElementById("s").textContent = gl ? "webgl on" : "webgl off";
if (gl) { gl.clearColor(1, 0, 0, 1); gl.clear(gl.COLOR_BUFFER_BIT); }</script></body></html>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/gl", Template: "gl"})
	if res, err := p.ApplyChange(ctx, "t-gl", def); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	start := time.Now()
	r, err := p.ScreenshotPreview(ctx, "t-gl", platform.ScreenshotInput{Path: "/gl"})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("shot with WebGL took %s; log %q", time.Since(start), r.BrowserLog)
	img, err := png.Decode(bytes.NewReader(r.PNG))
	if err != nil {
		t.Fatal(err)
	}
	cr, cg, cb, _ := img.At(100, 100).RGBA()
	if cr>>8 < 200 || cg>>8 > 40 || cb>>8 > 40 {
		t.Fatalf("the canvas was not drawn: pixel %d,%d,%d; log %q checks %q", cr>>8, cg>>8, cb>>8, r.BrowserLog, r.PageChecks)
	}
	if strings.Contains(strings.Join(r.PageChecks, " "), "WebGL") {
		t.Fatalf("page checks: %q", r.PageChecks)
	}
}

// Where the test browser has no WebGL, the screenshot says the 3D scene
// is missing only here, instead of blaming a dark block or a broken page.
func TestScreenshotSaysWhenWebGLIsMissing(t *testing.T) {
	p := shotPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-nogl")
	def := catalog(t)
	def.Templates["scene"] = `<!doctype html><html><head><title>s</title><meta name="viewport" content="width=device-width, initial-scale=1">
<script>const g = HTMLCanvasElement.prototype.getContext; HTMLCanvasElement.prototype.getContext = function (k, ...a) { return /webgl/.test(k) ? null : g.call(this, k, ...a) };</script></head>
<body style="margin:0;background:#fff"><div id="scene" style="height:500px;background:#000"></div><p>Hello</p>
<script>const c = document.createElement("canvas"); if (!c.getContext("webgl")) throw new Error("Error creating WebGL context."); document.getElementById("scene").append(c);</script></body></html>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/scene", Template: "scene"})
	if res, err := p.ApplyChange(ctx, "t-nogl", def); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	r, err := p.ScreenshotPreview(ctx, "t-nogl", platform.ScreenshotInput{Path: "/scene"})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(r.PageChecks, "\n")
	if !strings.Contains(got, "no WebGL") || !strings.Contains(got, "3D scene this test browser cannot draw") || strings.Contains(got, "a script on this page failed") {
		t.Fatalf("page checks:\n%s", got)
	}
}

// checkoutApp sells from a page: a plain form, and a button whose script
// opens the checkout in a new tab. on_payment marks the order paid.
func checkoutApp(t *testing.T) *appdef.App {
	def := shopWithCheckout()
	def.Templates = map[string]string{
		"shop": `<!doctype html><html><head><title>shop</title><meta name="viewport" content="width=device-width, initial-scale=1"></head><body>
<form method="post" action="/buy"><button type="submit" id="buy">Buy now</button></form>
<button type="button" id="tab">Pay in a new tab</button>
<script>document.getElementById("tab").addEventListener("click", async () => {
  const r = await fetch("/buy-json", {method: "POST"}); const j = await r.json(); window.open(j.url, "_blank");
});</script></body></html>`,
		"thanks": `<!doctype html><html><head><title>t</title><meta name="viewport" content="width=device-width, initial-scale=1"></head><body><p>Order {{.order}}: {{.status}}</p></body></html>`,
	}
	def.Scripts["buyjson"] = `function handle(req) {
		const o = db.exec("INSERT INTO orders (status, total) VALUES ('awaiting payment', 500)");
		return {json: payments.checkout({items: [{name: "Item", price: 500}], reference: "order-" + o.lastInsertId, success_path: "/thanks?order=" + o.lastInsertId, cancel_path: "/shop"})};
	}`
	def.Scripts["thanks"] = `function handle(req) { const o = db.query("SELECT status FROM orders WHERE id = ?", Number(req.query.order))[0];
		return {template: "thanks", data: {order: req.query.order, status: o ? o.status : "none"}} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/shop", Template: "shop"}, appdef.Route{Method: "POST", Path: "/buy-json", Script: "buyjson"})
	return def
}

// The test tools could not finish a preview checkout: try_page's browser
// refused the simulator's Pay button (and a checkout opened in a new tab),
// and the results did not say what happened. Now the simulator is paid in
// the browser, on_payment marks the order, and the result says it was
// simulated.
func TestTryPagePaysOnTheSimulator(t *testing.T) {
	p := shotPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-pay")
	if res, err := p.ApplyChange(ctx, "t-pay", checkoutApp(t)); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	r, err := p.TryPage(ctx, "t-pay", platform.TryPageInput{Path: "/shop", Steps: []platform.PageStep{{Click: "#buy"}, {ClickText: "Pay (simulated)"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Text, "Order 1: paid") || !strings.Contains(r.Payment, "simulated") || !strings.Contains(r.Payment, "on_payment") {
		t.Fatalf("form checkout: steps %q text %q payment %q log %q notes %q", r.Steps, r.Text, r.Payment, r.BrowserLog, r.PlatformNotes)
	}
	r, err = p.TryPage(ctx, "t-pay", platform.TryPageInput{Path: "/shop", Steps: []platform.PageStep{{Click: "#tab", WaitMS: 500}, {ClickText: "Pay (simulated)"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("payment %q notes %q steps %q", r.Payment, r.PlatformNotes, r.Steps)
	if !strings.Contains(r.Text, "Order 2: paid") || !strings.Contains(strings.Join(r.PlatformNotes, " "), "new tab") {
		t.Fatalf("new-tab checkout: steps %q text %q payment %q log %q notes %q", r.Steps, r.Text, r.Payment, r.BrowserLog, r.PlatformNotes)
	}
}

// submit_form ends on the simulator page with follow_redirects and says
// how to pay there; paying says what on_payment got.
func TestSubmitFormReachesTheSimulator(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-pay2")
	if res, err := p.ApplyChange(ctx, "t-pay2", checkoutApp(t)); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	r, err := p.TestRequest(ctx, "t-pay2", platform.TestRequestInput{Method: "POST", Path: "/buy", FromPage: "/shop", Follow: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != 200 || !strings.Contains(r.Body, "Pay (simulated)") || !strings.Contains(r.Payment, `form: {decision: "pay"}`) {
		t.Fatalf("to the simulator: %d %q", r.Status, r.Payment)
	}
	pay := strings.Fields(r.Redirects[len(r.Redirects)-1])[1]
	paid, err := p.TestRequest(ctx, "t-pay2", platform.TestRequestInput{Method: "POST", Path: pay, Form: map[string]string{"decision": "pay"}, Follow: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(paid.Body, "Order 1: paid") || !strings.Contains(paid.Payment, "on_payment ran") {
		t.Fatalf("paid: %d %q %q", paid.Status, paid.Body, paid.Payment)
	}
}

// The assistant could not check that an open page receives a realtime
// message, and the test browser closing the stream showed as the app's
// "connection interrupted" warning. A send step now posts while the page
// stays open and says how the page changed; the stream is the test
// browser's to close, and said so.
func TestTryPageSeesRealtimeOnAnOpenPage(t *testing.T) {
	p := shotPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-live")
	def := catalog(t)
	def.Templates["board"] = `<!doctype html><html><head><title>b</title><meta name="viewport" content="width=device-width, initial-scale=1"></head><body>
<p id="pub">Queue: waiting</p><p id="own">Order: waiting</p>
<script>
const watch = (url, id, label) => { const es = new EventSource(url);
  es.onmessage = (e) => { document.getElementById(id).textContent = label + ": " + JSON.parse(e.data).state; };
  es.onerror = () => console.warn("realtime connection interrupted"); };
watch("/_rx/live/public:queue", "pub", "Queue");
watch("/_rx/live/order-1?token={{.token}}", "own", "Order");
const bump = (channel, state) => fetch("/bump", {method: "POST", headers: {"Content-Type": "application/x-www-form-urlencoded"},
  body: new URLSearchParams({channel, state})});
</script><button id="serve" onclick="bump('public:queue','served')">Serve</button><button id="ship" onclick="bump('order-1','on the way')">Ship</button></body></html>`
	def.Scripts["board"] = `function handle(req) { return {template: "board", data: {token: realtime.token("order-1")}} }`
	def.Scripts["bump"] = `function handle(req) { realtime.publish({channel: req.form.channel, data: {state: req.form.state}}); return {text: "ok"} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/board", Script: "board"}, appdef.Route{Method: "POST", Path: "/bump", Script: "bump"})
	if res, err := p.ApplyChange(ctx, "t-live", def); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	r, err := p.TryPage(ctx, "t-live", platform.TryPageInput{Path: "/board", Steps: []platform.PageStep{
		{WaitMS: 300},
		{Click: "#serve"}, {WatchMS: 3000},
		{Click: "#ship"}, {WatchMS: 3000},
		{WatchMS: 800},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(r.Steps[2], "ok: the page's text") || strings.Contains(r.Steps[2], "did not change") || !strings.Contains(r.Steps[2], `"Queue: served"`) ||
		!strings.Contains(r.Steps[4], `"Order: on the way"`) || !strings.Contains(r.Steps[5], "did not change") {
		t.Fatalf("steps %q\nlog %q\nnotes %q", r.Steps, r.BrowserLog, r.PlatformNotes)
	}
	if log := strings.Join(r.BrowserLog, " "); strings.Contains(log, "interrupted") {
		t.Fatalf("the test browser's stream showed as the app's warning: %q", r.BrowserLog)
	}
	if !strings.Contains(strings.Join(r.PlatformNotes, " "), "live updates") {
		t.Fatalf("notes %q", r.PlatformNotes)
	}
}

// Preview sign-ins are kept on the preview's own host, apart from the
// sign-in host, so a person could not tell who they were signed in as
// (a page answered 403 for another test visitor still signed in). Preview
// pages now say it, with a sign-out button; live pages and the test tools'
// pages do not.
func TestPreviewShowsWhoIsSignedIn(t *testing.T) {
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https",
		SiteURL: "https://site.test", PreviewKey: []byte("0123456789abcdef0123456789abcdef")}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx := context.Background()
	p.CreateApp("usr_test", "club")
	p.ApplyChange(ctx, "club", membersApp())
	owner := newVisitor(t, p, "club--preview.renoxium.test")
	link, _ := url.Parse(p.PreviewLink("club"))
	owner.do("GET", link.RequestURI(), nil)
	if w := owner.do("GET", "/", nil); strings.Contains(w.Body.String(), "Signed in as") {
		t.Fatalf("a signed-out page shows the bar: %s", w.Body.String())
	}
	w := owner.submit("/_rx/auth/signup?next=/", "/_rx/auth/signup", url.Values{"email": {"test@club.ae"}, "password": {"preview password"}, "next": {"/"}})
	if w.Code != 303 {
		t.Fatalf("sign-up: %d", w.Code)
	}
	home := owner.do("GET", "/", nil).Body.String()
	if !strings.Contains(home, "Signed in as") || !strings.Contains(home, "test@club.ae") || !strings.Contains(home, `action="/_rx/auth/logout"`) {
		t.Fatalf("no bar on the signed-in preview page: %s", home)
	}
	// The bar's button signs out.
	if w := owner.do("POST", "/_rx/auth/logout", url.Values{}); w.Code != 303 {
		t.Fatalf("sign out: %d", w.Code)
	}
	if home := owner.do("GET", "/", nil).Body.String(); strings.Contains(home, "Signed in as") || !strings.Contains(home, "Welcome, guest") {
		t.Fatalf("after sign-out: %s", home)
	}
	// The test tools see the page as the app makes it.
	v, _ := p.CreateTestVisitor(ctx, "club", platform.TestVisitorInput{Email: "visitor@example.com"})
	if r, _ := p.TestRequest(ctx, "club", platform.TestRequestInput{Path: "/", UserEmail: v.Email}); !strings.Contains(r.Body, "Hi ") || strings.Contains(r.Body, "Signed in as") {
		t.Fatalf("view_page: %s", r.Body)
	}
	// create_test_visitor says which links sign in and out as it.
	if !strings.Contains(v.SignInURL, "https://site.test/apps/club/preview/_rx/auth/login") || !strings.Contains(v.SignOutURL, "/apps/club/preview/_rx/auth/logout") ||
		!strings.Contains(v.Note, v.SignInURL) || !strings.Contains(v.Note, "Sign out") {
		t.Fatalf("test visitor: %+v", v)
	}
	// Those links open the sign-in and sign-out pages of the preview.
	for _, l := range []string{v.SignInURL, v.SignOutURL} {
		u, _ := url.Parse(l)
		next := strings.TrimPrefix(u.Path, "/apps/club/preview")
		to, _ := url.Parse(p.PreviewLinkTo("club", next))
		b := newVisitor(t, p, "club--preview.renoxium.test")
		w := b.do("GET", to.RequestURI(), nil)
		if loc := w.Header().Get("Location"); w.Code != 303 || loc != next {
			t.Fatalf("%s: %d %s", l, w.Code, loc)
		}
	}
}

// Animated pages (a script tweening text into place, as GSAP does) were
// checked mid-animation and reported "text overlaps text". The check now
// waits for the page to stop moving; on a page that never stops, an
// overlap is marked as possibly mid-animation.
func TestOverlapCheckWaitsForAnimations(t *testing.T) {
	p := shotPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-anim")
	def := catalog(t)
	page := func(endless bool) string {
		end := "if (k >= 1) clearInterval(timer);"
		if endless {
			end = "if (k >= 1) start = Date.now();"
		}
		return `<!doctype html><html><head><title>a</title><meta name="viewport" content="width=device-width, initial-scale=1"></head><body style="margin:0;background:#fff;color:#111;font:20px sans-serif">
<div style="position:relative;height:120px"><p style="position:absolute;top:0;left:10px;margin:0">Fresh bread daily</p><p id="m" style="position:absolute;top:0;left:10px;margin:0">Open every morning</p></div>
<script>const m = document.getElementById("m"); let start = Date.now();
const timer = setInterval(() => { const k = Math.min(1, (Date.now() - start) / 1500); m.style.transform = "translateY(" + (60 * k) + "px)"; ` + end + ` }, 16);</script></body></html>`
	}
	def.Templates["settles"], def.Templates["endless"] = page(false), page(true)
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/settles", Template: "settles"}, appdef.Route{Method: "GET", Path: "/endless", Template: "endless"})
	if res, err := p.ApplyChange(ctx, "t-anim", def); err != nil || !res.OK {
		t.Fatal(err, res)
	}
	r, err := p.ScreenshotPreview(ctx, "t-anim", platform.ScreenshotInput{Path: "/settles"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(r.PageChecks, "\n"); strings.Contains(got, "overlaps") {
		t.Fatalf("an animation that ends was checked mid-way:\n%s", got)
	}
	r, err = p.ScreenshotPreview(ctx, "t-anim", platform.ScreenshotInput{Path: "/endless"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(r.PageChecks, "\n"); strings.Contains(got, "overlaps") && !strings.Contains(got, "mid-animation") {
		t.Fatalf("an overlap on a moving page is not marked:\n%s", got)
	}
}

// try_page only does what a visitor does on the page (choose, type, tick,
// click, wait, watch): it has no step that runs a request or job of its own,
// which submit_form and try_scheduled_jobs expose as tools.
func TestTryPageStepsArePageActionsOnly(t *testing.T) {
	allowed := map[string]bool{"select": true, "fill": true, "check": true, "click": true, "click_text": true, "value": true, "wait_ms": true, "watch_ms": true}
	ty := reflect.TypeOf(platform.PageStep{})
	for i := 0; i < ty.NumField(); i++ {
		name := strings.Split(ty.Field(i).Tag.Get("json"), ",")[0]
		if !allowed[name] {
			t.Errorf("try_page step field %q is not something a visitor does on the page", name)
		}
	}
}
