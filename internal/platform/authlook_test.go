package platform_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// themedApp is the members app with a settings row the sign-in pages read.
func themedApp(brand *appdef.Brand, row map[string]any) *appdef.App {
	def := membersApp()
	def.Tables = append(def.Tables, appdef.Table{Name: "settings", Columns: []appdef.Column{
		{Name: "name", Type: "text"}, {Name: "name_ar", Type: "text"}, {Name: "color", Type: "text"}, {Name: "logo", Type: "image"},
		{Name: "bg", Type: "text"}, {Name: "mode", Type: "text"}, {Name: "title", Type: "text"}, {Name: "title_ar", Type: "text"},
		{Name: "lead", Type: "text"}, {Name: "lead_ar", Type: "text"},
	}})
	def.Brand = brand
	def.Seed = map[string][]map[string]any{"settings": {row}}
	return def
}

func fullBrand() *appdef.Brand {
	return &appdef.Brand{Table: "settings", Name: "name", NameAr: "name_ar", Color: "color", Logo: "logo", Background: "bg", Mode: "mode",
		WelcomeTitle: "title", WelcomeTitleAr: "title_ar", WelcomeText: "lead", WelcomeTextAr: "lead_ar"}
}

func logoPNG(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(1, 1, color.RGBA{shade, 20, 30, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func signInPageOf(t *testing.T, p *platform.Platform, host, query string) (string, string) {
	t.Helper()
	w := newVisitor(t, p, host).do("GET", "/_rx/auth/login"+query, nil)
	if w.Code != 200 {
		t.Fatalf("sign-in page: %d", w.Code)
	}
	return w.Body.String(), w.Header().Get("Content-Security-Policy")
}

// An app without the new options looks as it did: dots, auto mode, the
// first letter, the usual heading.
func TestSignInLookDefaults(t *testing.T) {
	p, _ := newAuthPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "club")
	p.ApplyChange(ctx, "club", themedApp(&appdef.Brand{Table: "settings", Name: "name", Color: "color"}, map[string]any{"name": "Palm Club", "color": "#0f766e"}))
	p.Publish("club", 0)
	page, csp := signInPageOf(t, p, "club.renoxium.test", "")
	for _, want := range []string{"color-scheme:light dark", "@media (prefers-color-scheme:dark)", "radial-gradient(", `<span class="mono" aria-hidden="true">P</span>`,
		"<h1>Sign in or create an account</h1>", "Secure sign-in by Renoxium", "club.renoxium.test", "--brand:#0f766e"} {
		if !strings.Contains(page, want) {
			t.Errorf("default sign-in page lacks %q", want)
		}
	}
	if strings.Contains(page, `class="logo"`) || strings.Contains(page, "linear-gradient(165deg") {
		t.Error("default sign-in page shows a theme option")
	}
	if !strings.Contains(csp, "img-src https://club.renoxium.test;") || !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "script-src") {
		t.Errorf("policy: %s", csp)
	}
}

// The owner's settings row themes every sign-in page, at once.
func TestSignInLookFromSettingsRow(t *testing.T) {
	p, _ := newAuthPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "club")
	p.CreateApp("usr_test", "other")
	logo, err := p.AddFile("club", bytes.NewReader(logoPNG(t, 10)))
	if err != nil {
		t.Fatal(err)
	}
	row := map[string]any{"name": "Palm Club", "name_ar": "نادي النخيل", "color": "#f5d90a", "logo": logo.URL, "bg": "gradient", "mode": "dark",
		"title": "Welcome back <b>friend</b>", "title_ar": "أهلًا بعودتك", "lead": `Members only. <script>alert(1)</script>`, "lead_ar": "للأعضاء فقط."}
	if res, err := p.ApplyChange(ctx, "club", themedApp(fullBrand(), row)); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	p.Publish("club", 0)
	host := "club.renoxium.test"
	page, _ := signInPageOf(t, p, host, "")
	for _, want := range []string{`<img class="logo" src="https://club.renoxium.test` + logo.URL + `?w=192"`, "linear-gradient(165deg", ":root{color-scheme:dark;",
		"Welcome back &lt;b&gt;friend&lt;/b&gt;", "Members only. &lt;script&gt;alert(1)&lt;/script&gt;", "Secure sign-in by Renoxium", ">club.renoxium.test<",
		// A light brand colour gets dark button text.
		"--brand:#f5d90a;--on-brand:#111827"} {
		if !strings.Contains(page, want) {
			t.Errorf("themed sign-in page lacks %q", want)
		}
	}
	if strings.Contains(page, "<script>") || strings.Contains(page, "<b>friend") || strings.Contains(page, "prefers-color-scheme") || strings.Contains(page, "radial-gradient(") {
		t.Error("themed page: markup not escaped, or auto mode / dots left in")
	}
	// Arabic: the Arabic welcome, right to left.
	ar, _ := signInPageOf(t, p, host, "?lang=ar")
	for _, want := range []string{`dir="rtl"`, "<h1>أهلًا بعودتك</h1>", "للأعضاء فقط.", "نادي النخيل"} {
		if !strings.Contains(ar, want) {
			t.Errorf("Arabic sign-in page lacks %q", want)
		}
	}
	// Every page that uses the header is themed.
	for _, path := range []string{"/_rx/auth/signup", "/_rx/auth/forgot", "/_rx/auth/logout"} {
		body := newVisitor(t, p, host).do("GET", path, nil).Body.String()
		if !strings.Contains(body, `class="logo"`) || !strings.Contains(body, "color-scheme:dark") {
			t.Errorf("%s is not themed", path)
		}
	}

	// A change in the admin panel shows at once, with no new version.
	settings, _, err := p.AdminList(ctx, "club", "settings", "", 1)
	if err != nil || len(settings) != 1 {
		t.Fatal(err, settings)
	}
	id := settings[0]["id"]
	values := map[string]string{"name": "Palm Club", "color": "#1f2937", "logo": logo.URL, "bg": "plain", "mode": "light", "title": "Hello members", "lead": ""}
	if _, err := p.AdminSave(ctx, "club", "settings", toID(id), values, "owner"); err != nil {
		t.Fatal(err)
	}
	page, _ = signInPageOf(t, p, host, "")
	for _, want := range []string{"color-scheme:light;", "<h1>Hello members</h1>", "--brand:#1f2937;--on-brand:#ffffff"} {
		if !strings.Contains(page, want) {
			t.Errorf("after the admin change, the page lacks %q", want)
		}
	}
	if strings.Contains(page, "prefers-color-scheme") || strings.Contains(page, "radial-gradient(") || strings.Contains(page, "linear-gradient(165deg") {
		t.Error("light mode and plain background not applied")
	}

	// Invalid values fall back; a logo from elsewhere is not used.
	other, err := p.AddFile("other", bytes.NewReader(logoPNG(t, 90))) // another app's image
	if err != nil || other.URL == "" {
		t.Fatal(err)
	}
	for _, bad := range []map[string]string{
		{"logo": "https://evil.example/logo.png"}, {"logo": "//evil.example/x.png"}, {"logo": other.URL},
		{"logo": "/_rx/files/0000000000000000000000000000000000000000000000000000000000000000.png"}, {"logo": "javascript:alert(1)"},
	} {
		vals := map[string]string{"name": "Palm Club", "color": "red", "bg": "url(https://evil.example)", "mode": "neon", "title": strings.Repeat("x", 81), "lead": "two\nlines"}
		for k, v := range bad {
			vals[k] = v
		}
		if _, err := p.AdminSave(ctx, "club", "settings", toID(id), vals, "owner"); err != nil {
			t.Fatal(err)
		}
		page, _ = signInPageOf(t, p, host, "")
		if strings.Contains(page, `class="logo"`) || strings.Contains(page, "evil.example") || !strings.Contains(page, `<span class="mono"`) {
			t.Errorf("logo %q was used", bad["logo"])
		}
		for _, want := range []string{"--brand:#13203a", "radial-gradient(", "color-scheme:light dark", "<h1>Sign in or create an account</h1>",
			"Send us one WhatsApp message, or get a 6-digit code"} {
			if !strings.Contains(page, want) {
				t.Errorf("invalid values: page lacks the default %q", want)
			}
		}
	}
}

func toID(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	}
	return 0
}

// brand is checked like the rest of the definition, and patch_app can add
// it to an existing app.
func TestBrandOptionsCheckedAndPatched(t *testing.T) {
	p, _ := newAuthPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "club")
	def := themedApp(nil, map[string]any{"name": "Palm Club"})
	if res, err := p.ApplyChange(ctx, "club", def); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	bad := themedApp(&appdef.Brand{Table: "settings", Name: "name", Logo: "name", Mode: "nothere"}, map[string]any{"name": "x"})
	res, _ := p.ApplyChange(ctx, "club", bad)
	if res.OK || !strings.Contains(strings.Join(res.Problems, " "), `no image column "name"`) || !strings.Contains(strings.Join(res.Problems, " "), `no text column "nothere"`) {
		t.Fatalf("bad brand: %+v", res)
	}
	res, err := p.ApplyPatch(ctx, "club", platform.Patch{Brand: fullBrand()})
	if err != nil || !res.OK {
		t.Fatalf("patch brand: %v %+v", err, res)
	}
	got, _, _ := p.Definition("club", 0)
	if got.Brand == nil || got.Brand.Mode != "mode" || got.Brand.Logo != "logo" {
		t.Fatalf("brand after patch: %+v", got.Brand)
	}
}
