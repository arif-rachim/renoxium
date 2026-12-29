package platform_test

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/examples"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

func newPreviewPlatform(t *testing.T) *platform.Platform {
	t.Helper()
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https",
		SiteURL: "https://site.test", PreviewKey: []byte("0123456789abcdef0123456789abcdef")}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// owner is a browser that opened the app's preview through its account.
func previewOwner(t *testing.T, p *platform.Platform, app string) *visitorBrowser {
	t.Helper()
	b := newVisitor(t, p, app+"--preview.renoxium.test")
	link, _ := url.Parse(p.PreviewLink(app))
	b.do("GET", link.RequestURI(), nil)
	return b
}

// tap posts a test account form of the sign-in page.
func (b *visitorBrowser) tap(next string, fields url.Values) (status int, location string) {
	b.t.Helper()
	page := b.do("GET", "/_rx/auth/login?next="+url.QueryEscape(next), nil)
	m := csrfField.FindStringSubmatch(page.Body.String())
	if m == nil {
		b.t.Fatalf("no form on the sign-in page: %d", page.Code)
	}
	fields.Set("csrf", m[1])
	fields.Set("next", next)
	w := b.do("POST", "/_rx/auth/test-visitor", fields)
	return w.Code, w.Header().Get("Location")
}

// On a preview, the sign-in page lists the test visitors: one tap signs in
// as one, with no code; it can make a new one, and the preview bar's
// "Switch account" goes from one to another.
func TestPreviewTestAccounts(t *testing.T) {
	p := newPreviewPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "club")
	p.ApplyChange(ctx, "club", membersApp())
	fatima, err := p.CreateTestVisitor(ctx, "club", platform.TestVisitorInput{Name: "Fatima"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fatima.Note, "Test accounts") || strings.Contains(fatima.Note, "use \"Forgot password\"") {
		t.Fatalf("note: %s", fatima.Note)
	}
	owner := previewOwner(t, p, "club")
	page := owner.do("GET", "/_rx/auth/login", nil).Body.String()
	for _, want := range []string{"Test accounts", "Fatima", fatima.Email, `action="/_rx/auth/test-visitor"`, "New test account"} {
		if !strings.Contains(page, want) {
			t.Fatalf("the preview's sign-in page lacks %q", want)
		}
	}
	// The Arabic page says it in Arabic.
	if ar := owner.do("GET", "/_rx/auth/login?lang=ar", nil).Body.String(); !strings.Contains(ar, "حسابات تجريبية") {
		t.Fatal("no Arabic test accounts heading")
	}

	// A tap signs in and returns to next.
	if code, loc := owner.tap("/account", url.Values{"id": {strconv.FormatInt(fatima.ID, 10)}}); code != 303 || loc != "/account" {
		t.Fatalf("tap: %d %s", code, loc)
	}
	if w := owner.do("GET", "/account", nil); w.Code != 200 || !strings.Contains(w.Body.String(), fatima.Email) {
		t.Fatalf("account after the tap: %d %s", w.Code, w.Body.String())
	}
	bar := owner.do("GET", "/", nil).Body.String()
	if !strings.Contains(bar, "Switch account") || !strings.Contains(bar, `name="switch"`) {
		t.Fatalf("no Switch account on the preview bar: %s", bar)
	}

	// Switch account: signed out, on to the sign-in page, back to the page.
	w := owner.do("POST", "/_rx/auth/logout", url.Values{"switch": {"1"}, "next": {"/account"}})
	if owner.cookies["__Host-rx_session"] != nil || w.Code != 303 || w.Header().Get("Location") != "/_rx/auth/login?next=%2Faccount" {
		t.Fatalf("switch account: %d %s", w.Code, w.Header().Get("Location"))
	}
	if page := owner.do("GET", w.Header().Get("Location"), nil).Body.String(); !strings.Contains(page, "Test accounts") || !strings.Contains(page, `name="next" value="/account"`) {
		t.Fatal("switch account did not open the sign-in page")
	}
	// A new test account, made and signed in as in one step.
	if code, loc := owner.tap("/account", url.Values{"new": {"1"}, "name": {"Zara"}}); code != 303 || loc != "/account" {
		t.Fatalf("new test account: %d %s", code, loc)
	}
	acct := owner.do("GET", "/account", nil).Body.String()
	if !strings.Contains(acct, "Zara") || strings.Contains(acct, fatima.Email) {
		t.Fatalf("signed in as the new account? %s", acct)
	}
	if page := owner.do("GET", "/_rx/auth/login", nil).Body.String(); !strings.Contains(page, "Zara") {
		t.Fatal("the new test account is not listed")
	}

	// clear_test_rows still removes these accounts.
	owner.do("POST", "/_rx/auth/logout", url.Values{})
	res, err := p.ClearTestRows(ctx, "club")
	if err != nil || res.Removed["rx_users"] != 2 {
		t.Fatalf("clear_test_rows: %v %+v", err, res)
	}
	if page := owner.do("GET", "/_rx/auth/login", nil).Body.String(); strings.Contains(page, "Zara") || strings.Contains(page, "Fatima") {
		t.Fatal("cleared test accounts are still listed")
	}
}

// The action is refused wherever it does not belong; hiding the buttons
// is not enough.
func TestPreviewTestAccountsRefused(t *testing.T) {
	p := newPreviewPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "club")
	p.ApplyChange(ctx, "club", membersApp())
	if _, err := p.Publish("club", 0); err != nil {
		t.Fatal(err)
	}
	fatima, err := p.CreateTestVisitor(ctx, "club", platform.TestVisitorInput{Name: "Fatima"})
	if err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(fatima.ID, 10)

	// Live: no section, and the action does nothing.
	guest := newVisitor(t, p, "club.renoxium.test")
	if page := guest.do("GET", "/_rx/auth/login", nil).Body.String(); strings.Contains(page, "Test accounts") || strings.Contains(page, "test-visitor") {
		t.Fatal("the live sign-in page shows test accounts")
	}
	if code, _ := guest.tap("/account", url.Values{"id": {id}}); code != 403 || guest.cookies["__Host-rx_session"] != nil {
		t.Fatalf("test account on live: %d", code)
	}
	if code, _ := guest.tap("/account", url.Values{"new": {"1"}}); code != 403 {
		t.Fatalf("new test account on live: %d", code)
	}

	// Without preview access.
	stranger := newVisitor(t, p, "club--preview.renoxium.test")
	if w := stranger.doAt("club--preview--id.renoxium.test", "POST", "/_rx/auth/test-visitor", url.Values{"id": {id}}); w.Code != 403 || stranger.cookies["__Host-rx_session"] != nil {
		t.Fatalf("without preview access: %d", w.Code)
	}

	// Without a valid form token.
	owner := previewOwner(t, p, "club")
	owner.do("GET", "/_rx/auth/login", nil)
	if w := owner.do("POST", "/_rx/auth/test-visitor", url.Values{"id": {id}, "csrf": {strings.Repeat("x", 43)}}); w.Code != 403 || owner.cookies["__Host-rx_session"] != nil {
		t.Fatalf("without a valid token: %d", w.Code)
	}

	// A visitor that is not a test visitor (a real customer in a copy of
	// live data) is neither listed nor accepted.
	real := previewOwner(t, p, "club")
	real.submit("/_rx/auth/signup", "/_rx/auth/signup", url.Values{"name": {"Khalid"}, "email": {"khalid@club.ae"}, "password": {"khalid's password"}})
	real.do("POST", "/_rx/auth/logout", url.Values{})
	if page := owner.do("GET", "/_rx/auth/login", nil).Body.String(); strings.Contains(page, "khalid@club.ae") {
		t.Fatal("a visitor that is not a test visitor is listed")
	}
	for n := int64(1); n <= fatima.ID+2; n++ {
		if n == fatima.ID {
			continue
		}
		if code, _ := owner.tap("/account", url.Values{"id": {strconv.FormatInt(n, 10)}}); code != 403 || owner.cookies["__Host-rx_session"] != nil {
			t.Fatalf("visitor %d, not a test visitor: %d", n, code)
		}
	}
}

// A public demo skips the preview's guard, so it has no test accounts.
func TestDemoHasNoTestAccounts(t *testing.T) {
	p, _ := newDemoPlatform(t)
	ctx := context.Background()
	if err := p.EnsureDemos(ctx, []examples.Example{demoExample(t)}); err != nil {
		t.Fatal(err)
	}
	v, err := p.CreateTestVisitor(ctx, "demo-club", platform.TestVisitorInput{Name: "Fatima"})
	if err != nil {
		t.Fatal(err)
	}
	b := newVisitor(t, p, "demo-club.renoxium.test")
	if page := b.do("GET", "/_rx/auth/login", nil).Body.String(); strings.Contains(page, "Test accounts") {
		t.Fatal("the demo's sign-in page shows test accounts")
	}
	if code, _ := b.tap("/", url.Values{"id": {strconv.FormatInt(v.ID, 10)}}); code != 403 || b.cookies["__Host-rx_session"] != nil {
		t.Fatalf("test account on a demo: %d", code)
	}
}
