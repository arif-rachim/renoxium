package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// A new person signs up with only a WhatsApp number, adds an email later,
// then signs in with either.
func TestWhatsAppSignUpAndLink(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	if r := e.signIn(c, "050 123 4567", "/account"); r.StatusCode != 303 || r.Header.Get("Location") != "/account" {
		t.Fatalf("sign-up with WhatsApp: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	u, err := e.acc.UserByIdent("+971501234567", "whatsapp")
	if err != nil || u.Email != "" || !u.Verified || u.HasPassword {
		t.Fatalf("account: %+v %v", u, err)
	}
	r, _ := c.Get(e.base + "/account")
	page := read(t, r)
	for _, want := range []string{"&#43;971501234567", "Add an email address"} {
		if !strings.Contains(page, want) {
			t.Errorf("account page lacks %q", want)
		}
	}
	if strings.Contains(page, "Change password") || strings.Contains(page, `name="password"`) {
		t.Error("password form for an account without a password")
	}
	// The dashboard works without an email.
	if r, _ := c.Get(e.base + "/"); r.StatusCode != 200 {
		t.Fatalf("dashboard: %d", r.StatusCode)
	}

	post := func(path string, form url.Values) (int, string) {
		form.Set("csrf", e.csrf(c, "/account"))
		r, _ := c.PostForm(e.base+path, form)
		return r.StatusCode, read(t, r)
	}
	// Add an email: a code goes to it, the wrong code does nothing.
	if code, page := post("/account/link", url.Values{"ident": {"Fatima@Shop.ae"}}); code != 200 || !strings.Contains(page, "Code sent by email to fatima@shop.ae") {
		t.Fatalf("link: %d", code)
	}
	sent := codeMailRE.FindStringSubmatch(e.mail.last(t, "fatima@shop.ae", "sign_in_code").Text)[1]
	wrong := "000000"
	if sent == wrong {
		wrong = "111111"
	}
	if code, _ := post("/account/link/check", url.Values{"ident": {"fatima@shop.ae"}, "code": {wrong}}); code != 401 {
		t.Fatalf("wrong link code: %d", code)
	}
	if code, page := post("/account/link/check", url.Values{"ident": {"fatima@shop.ae"}, "code": {sent}}); code != 200 || !strings.Contains(page, "fatima@shop.ae is added") {
		t.Fatalf("link check: %d", code)
	}
	// Both now sign in to the same account.
	if r := e.signIn(e.browser(), "fatima@shop.ae", "/"); r.StatusCode != 303 {
		t.Fatalf("email sign-in: %d", r.StatusCode)
	}
	if v, _ := e.acc.UserByIdent("fatima@shop.ae", "email"); v.ID != u.ID || !v.EmailConfirmed {
		t.Fatalf("email reaches %+v", v)
	}
	// Someone else's address is not just taken over: merging is offered
	// first (TestMergeAccounts covers it), and nothing is sent yet.
	e.signup(e.browser(), "taken@shop.ae")
	if code, page := post("/account/link", url.Values{"ident": {"taken@shop.ae"}}); code != 200 || !strings.Contains(page, "taken@shop.ae already has a Renoxium account") {
		t.Fatalf("taken address: %d", code)
	}

	// PIN sign-in is gone: no form, and its old addresses answer nothing.
	r, _ = e.browser().Get(e.base + "/login")
	if page := read(t, r); strings.Contains(page, "PIN") || !strings.Contains(page, "Sign in with email and password") {
		t.Error("login page offers a PIN, or lacks the password option")
	}
	b := e.browser()
	if r, _ := b.PostForm(e.base+"/login/pin", url.Values{"csrf": {e.csrf(b, "/login")}, "ident": {"fatima@shop.ae"}, "pin": {"482913"}}); r.StatusCode == 303 {
		t.Fatal("PIN sign-in still answers")
	}

	// Deleting the account asks for the email or number, not a password.
	if code, _ := post("/account/delete", url.Values{"confirm": {"someone@else.ae"}}); code != 400 {
		t.Fatalf("delete with the wrong confirmation: %d", code)
	}
	if code, page := post("/account/delete", url.Values{"confirm": {"fatima@shop.ae"}}); code != 200 || !strings.Contains(page, "Account deleted") {
		t.Fatalf("delete: %d", code)
	}
}

// The email link opens the code page with the code filled in, but only the
// person pressing Sign in uses it, so mail scanners cannot.
func TestEmailCodeLinkDoesNotSignInByItself(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	c.PostForm(e.base+"/login/code", url.Values{"csrf": {e.csrf(c, "/login")}, "ident": {"lina@shop.ae"}, "next": {"/billing"}})
	msg := e.mail.last(t, "lina@shop.ae", "sign_in_code")
	code := codeMailRE.FindStringSubmatch(msg.Text)[1]
	if !strings.Contains(msg.Subject, code) {
		t.Fatalf("subject: %q", msg.Subject)
	}
	link := ""
	for _, f := range strings.Fields(msg.Text) {
		if strings.Contains(f, "/login/code?") {
			link = f
		}
	}
	scanner := e.browser()
	r, _ := scanner.Get(link)
	page := read(t, r)
	if r.StatusCode != 200 || !strings.Contains(page, `value="`+code+`"`) || !strings.Contains(page, `name="next" value="/billing"`) {
		t.Fatalf("code page: %d", r.StatusCode)
	}
	if _, err := e.acc.UserByIdent("lina@shop.ae", "email"); err == nil {
		t.Fatal("opening the link created the account")
	}
	r, _ = scanner.PostForm(e.base+"/login/code/check", url.Values{"csrf": {csrfRE.FindStringSubmatch(page)[1]}, "ident": {"lina@shop.ae"}, "code": {code}, "next": {"/billing"}})
	// A new account is asked for its name first, then goes on to the page.
	if read(t, r); r.StatusCode != 303 || r.Header.Get("Location") != "/account/name?next=%2Fbilling" {
		t.Fatalf("sign in: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
}

func TestSignInCodeLimits(t *testing.T) {
	e := newEnv(t)
	send := func(c *http.Client, ident string) (int, string) {
		r, _ := c.PostForm(e.base+"/login/code", url.Values{"csrf": {e.csrf(c, "/login")}, "ident": {ident}})
		return r.StatusCode, read(t, r)
	}
	// Countries outside the list are asked for an email.
	e.site.SignIn.Countries = []string{"971"}
	if code, page := send(e.browser(), "+1 415 555 0100"); code != 400 || !strings.Contains(page, "not sent to numbers in this country") {
		t.Fatalf("other country: %d", code)
	}
	if len(e.wa.sent) != 0 {
		t.Fatal("code sent to another country")
	}
	// Three codes an hour per number.
	for i := 0; i < 3; i++ {
		if code, _ := send(e.browser(), "+971501111111"); code != 200 {
			t.Fatalf("code %d: %d", i, code)
		}
	}
	if code, page := send(e.browser(), "+971501111111"); code != 400 || !strings.Contains(page, "Too many codes") {
		t.Fatalf("fourth code: %d", code)
	}
	// A site-wide daily cap on WhatsApp codes.
	e.site.SignIn.WhatsAppPerDay = 3
	if code, page := send(e.browser(), "+971502222222"); code != 400 || !strings.Contains(page, "busy") {
		t.Fatalf("over the daily cap: %d", code)
	}
	// Five wrong guesses use the code up.
	c := e.browser()
	send(c, "guess@shop.ae")
	right := codeMailRE.FindStringSubmatch(e.mail.last(t, "guess@shop.ae", "sign_in_code").Text)[1]
	wrong := "000000"
	if right == wrong {
		wrong = "111111"
	}
	check := func(code string) int {
		r, _ := c.PostForm(e.base+"/login/code/check", url.Values{"csrf": {e.csrf(c, "/login")}, "ident": {"guess@shop.ae"}, "code": {code}})
		read(t, r)
		return r.StatusCode
	}
	for i := 0; i < 5; i++ {
		if code := check(wrong); code != 401 {
			t.Fatalf("wrong guess %d: %d", i, code)
		}
	}
	if code := check(right); code != 401 {
		t.Fatal("code works after five wrong guesses")
	}
	if code, _ := send(e.browser(), "not a number"); code != 400 {
		t.Fatalf("nonsense: %d", code)
	}
}

func TestTurnstileGuardsSendCode(t *testing.T) {
	e := newEnv(t)
	var got url.Values
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		got = r.PostForm
		if r.PostForm.Get("response") == "good-token" {
			w.Write([]byte(`{"success":true}`))
			return
		}
		w.Write([]byte(`{"success":false,"error-codes":["invalid-input-response"]}`))
	}))
	defer ts.Close()
	e.site.SignIn.TurnstileSiteKey, e.site.SignIn.TurnstileSecret, e.site.SignIn.TurnstileURL = "site-key", "secret-key", ts.URL

	c := e.browser()
	r, _ := c.Get(e.base + "/login")
	if page := read(t, r); !strings.Contains(page, `data-sitekey="site-key"`) || !strings.Contains(page, "challenges.cloudflare.com/turnstile") {
		t.Fatal("no Turnstile widget on the sign-in page")
	}
	send := func(token string) int {
		form := url.Values{"csrf": {e.csrf(c, "/login")}, "ident": {"bot@spam.ae"}}
		if token != "" {
			form.Set("cf-turnstile-response", token)
		}
		r, _ := c.PostForm(e.base+"/login/code", form)
		read(t, r)
		return r.StatusCode
	}
	if code := send(""); code != 400 {
		t.Fatalf("without a token: %d", code)
	}
	if code := send("forged"); code != 400 {
		t.Fatalf("bad token: %d", code)
	}
	if got.Get("secret") != "secret-key" {
		t.Fatalf("siteverify got %v", got)
	}
	e.mail.mu.Lock()
	n := len(e.mail.sent)
	e.mail.mu.Unlock()
	if n != 0 {
		t.Fatal("a code went out without passing Turnstile")
	}
	if code := send("good-token"); code != 200 {
		t.Fatalf("good token: %d", code)
	}
	e.mail.last(t, "bot@spam.ae", "sign_in_code")
}

// Connecting an agent goes through code sign-in and comes back to consent.
func TestAgentConnectWithCodeSignIn(t *testing.T) {
	e := newEnv(t)
	client := e.registerClient()
	c := e.browser()
	_, challenge := pkce()
	r, _ := c.Get(e.base + e.authorizeURL(client, challenge))
	read(t, r)
	next := strings.TrimPrefix(r.Header.Get("Location"), "/login?next=")
	next, _ = url.QueryUnescape(next)
	if !strings.HasPrefix(next, "/oauth/authorize?") {
		t.Fatalf("redirect: %q", r.Header.Get("Location"))
	}
	r = e.signIn(c, "+971503333333", next)
	if read(t, r); r.StatusCode != 303 || r.Header.Get("Location") != next {
		t.Fatalf("back to consent: %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	r, _ = c.Get(e.base + next)
	if page := read(t, r); r.StatusCode != 200 || !strings.Contains(page, "&#43;971503333333") {
		t.Fatalf("consent: %d", r.StatusCode)
	}
}

// The sign-in form sends a country and the number without its leading 0,
// or an email address, each under its own tab.
func TestSignInFormCountryAndNumber(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	r, _ := c.Get(e.base + "/login")
	page := read(t, r)
	for _, want := range []string{`name="country"`, `value="AE"`, `name="phone"`, `name="email"`, `value="whatsapp" id="i-wa" checked`} {
		if !strings.Contains(page, want) {
			t.Errorf("login page lacks %s", want)
		}
	}
	send := func(form url.Values) (int, string) {
		form.Set("csrf", e.csrf(c, "/login"))
		r, _ := c.PostForm(e.base+"/login/code", form)
		return r.StatusCode, read(t, r)
	}
	if code, page := send(url.Values{"method": {"whatsapp"}, "country": {"AE"}, "phone": {"0509018075"}}); code != 200 || !strings.Contains(page, "&#43;971509018075") {
		t.Fatalf("whatsapp with leading 0: %d", code)
	}
	if code, _ := send(url.Values{"method": {"whatsapp"}, "country": {"AE"}, "phone": {"509018076"}}); code != 200 {
		t.Fatalf("whatsapp without 0: %d", code)
	}
	if got := e.wa.sent[len(e.wa.sent)-1][0]; got != "+971509018076" {
		t.Fatalf("code went to %s", got)
	}
	if code, page := send(url.Values{"method": {"email"}, "email": {"Sara@Shop.ae"}, "phone": {"123"}}); code != 200 || !strings.Contains(page, "by email to <strong>sara@shop.ae") {
		t.Fatalf("email tab: %d", code)
	}
	// A wrong number comes back with the tab, country and number kept.
	code, page := send(url.Values{"method": {"whatsapp"}, "country": {"SA"}, "phone": {"12"}})
	if code != 400 || !strings.Contains(page, `value="SA" data-flag`) || !strings.Contains(page, `value="12"`) {
		t.Fatalf("bad number: %d", code)
	}
	if !strings.Contains(page, `<option value="SA" data-flag="🇸🇦" data-code="+966" data-name="Saudi Arabia" selected>`) {
		t.Error("the chosen country is not kept")
	}
	if code, page := send(url.Values{"method": {"email"}, "email": {""}}); code != 400 || !strings.Contains(page, `value="email" id="i-em" checked`) {
		t.Fatalf("empty email: %d", code)
	}
}

// The public header asks newcomers to start free, except on the sign-in
// pages, where it would only lead back to the same page.
func TestHeaderSignInLinks(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	for path, want := range map[string]bool{"/templates": true, "/support": true, "/login": false} {
		r, _ := c.Get(e.base + path)
		page := read(t, r)
		header := page[:strings.Index(page, "</header>")]
		if strings.Contains(header, "Start free") != want || strings.Contains(header, `href="/login"`) != want {
			t.Errorf("%s: header sign-in links shown %v, want %v", path, !want, want)
		}
		if strings.Contains(page, "Create account") {
			t.Errorf("%s still says Create account", path)
		}
	}
	r, _ := c.Get(e.base + "/")
	if page := read(t, r); !strings.Contains(page, ">Start free</a>") {
		t.Error("home page lacks Start free")
	}
}
