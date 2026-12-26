package platform_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// Names that imitate a bank, a company or a sign-in page are refused for
// new apps; ordinary business names are not.
func TestLookalikeNames(t *testing.T) {
	p := newPlatform(t)
	for _, name := range []string{"paypal-login", "mypaypal", "renoxium-support", "emiratesnbd-verify", "dubai-police-fines", "secure-bank-uae"} {
		if _, err := p.CreateApp("usr_a", name); err == nil || !strings.Contains(err.Error(), "looks like") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"al-noor-perfumes", "pineapple-cafe", "blogger-studio", "fake-store"} {
		if _, err := p.CreateApp("usr_a", name); err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}
	if _, err := p.RenameApp(context.Background(), "al-noor-perfumes", "paypal-verify"); err == nil {
		t.Error("renamed to a lookalike")
	}
}

// App pages may not ask for passwords or cards, and their forms may only
// send to the app itself and the pages the platform uses.
func TestPagesCannotCollectCredentials(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_a", "corner-shop")
	for _, field := range []string{`<input type="password" name="x">`, `<input name="card_number">`, `<input autocomplete="cc-number" name="n">`,
		`<input name="code" style="-webkit-text-security:disc">`, `<script>i.type = 'password'</script>`} {
		def, problems := appdef.Parse([]byte(`{"templates":{"home":` + jsonString(`<form method="post" action="/x">`+field+`</form>`) + `},"routes":[{"method":"GET","path":"/","template":"home"}]}`))
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		res, err := p.ApplyChange(ctx, "corner-shop", def)
		if err != nil || res.OK || len(res.Problems) == 0 || !strings.Contains(strings.Join(res.Problems, " "), "must not ask visitors") {
			t.Errorf("%s accepted: %v %+v", field, err, res.Problems)
		}
	}

	def, problems := appdef.Parse([]byte(`{"templates":{"home":"<h1>Hi</h1><form method=\"post\" action=\"/go\"><button>Go</button></form>"},
		"scripts":{"go":"function handle(req){ return {redirect: req.form.to || '/'} }"},
		"routes":[{"method":"GET","path":"/","template":"home"},{"method":"POST","path":"/go","script":"go"}]}`))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	if res, err := p.ApplyChange(ctx, "corner-shop", def); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	p.Publish("corner-shop", 0)
	home := do(t, p, "GET", "corner-shop.renoxium.test", "/", nil)
	csp := home.header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "form-action 'self' https://corner-shop--id.renoxium.test") || !strings.Contains(csp, "https://checkout.stripe.com") {
		t.Fatalf("CSP %q", csp)
	}

	post := func(to string) (int, string, string) {
		t.Helper()
		r := httptest.NewRequest("POST", "http://corner-shop.renoxium.test/go", strings.NewReader("to="+to))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Sec-Fetch-Mode", "navigate")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		p.ServeApp(w, r)
		return w.Code, w.Header().Get("Location"), w.Body.String()
	}
	if code, loc, _ := post("/thanks"); code != 303 || loc != "/thanks" {
		t.Fatalf("own page: %d %q", code, loc)
	}
}

func jsonString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
