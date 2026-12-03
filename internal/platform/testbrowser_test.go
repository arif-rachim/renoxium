package platform_test

import (
	"bytes"
	"context"
	"image/png"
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
