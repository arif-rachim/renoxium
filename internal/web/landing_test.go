package web_test

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/web"
)

func TestLandingAndLegalPages(t *testing.T) {
	e := newEnv(t)
	r, _ := http.Get(e.base + "/")
	page := read(t, r)
	// The home page stays short: the details are on /features and /pricing, in English and Arabic.
	get := func(path, lang string) string {
		t.Helper()
		r, _ := http.Get(e.base + path)
		p := read(t, r)
		if r.StatusCode != 200 || r.Header.Get("Content-Language") != lang {
			t.Fatalf("%s: %d %q", path, r.StatusCode, r.Header.Get("Content-Language"))
		}
		return p
	}
	features, pricing := get("/features", ""), get("/pricing", "")
	for _, long := range []string{"One place behind every channel", "Not selling online? Run your work on it", "Questions owners ask", "Larger businesses"} {
		if strings.Contains(page, long) {
			t.Errorf("the home page still has %q; it belongs on /features or /pricing", long)
		}
	}
	for _, want := range []string{`href="/features"`, `href="/pricing"`, "See full pricing", "See everything it does"} {
		if !strings.Contains(page, want) {
			t.Errorf("the home page lacks %q", want)
		}
	}
	if !strings.Contains(features, `<h1 id="hero-h">Everything Renoxium does</h1>`) || !strings.Contains(features, `href="/ar/features" lang="ar"`) || !strings.Contains(pricing, `<h1 id="hero-h">Pricing</h1>`) || !strings.Contains(pricing, `href="/ar/pricing" lang="ar"`) {
		t.Error("/features or /pricing lacks its heading or its Arabic link")
	}
	all := page + features + pricing
	for _, want := range []string{"<h1 id=\"hero-h\" class=\"en\">Stop losing orders in WhatsApp chats.</h1>", "لا تخسر طلباتك بين محادثات واتساب.", "From lost chats to paid orders", `class="phone-demo"`, "New order #1042", "Example: a demo shop, and the WhatsApp alert its owner gets.", "listed in both plugin directories", "https://chatgpt.com/plugins/plugin_asdk_app_6afedb9606f081919a495fc30c665def", "https://claude.ai/plugins/id/plugin_01BvP1wSoYfn9pXnfV3svSzf", "Mariam is not a real customer.", `class="local"`, "Change your site as often as you like, free.", "You get paid first. Then we do.", "What Renoxium does for your business", "Delivery tracking", "See it working", "Simple site", "Your customers can ask their own AI assistant", "A real recording of ChatGPT (free plan) with Renoxium connected", "I sell products", "I take bookings", "I send quotes", "Try a demo", "AED 99", "AED 99", "Larger businesses", "Contact Renoxium", "Up to 3 apps on a free account, drafts included; save a card for up to 50. Saving a card charges nothing.", "Stripe keeps about AED 3.90 and Renoxium AED 2", "no VAT is charged", "Photo storage", "Download any list as a CSV file", "How many apps can I have?", "2% of card payments", "No credits. No limit on changes.", "Unlimited building and changes", "Are there credits, or a limit on changes?", "Claude's free plan is enough", "Renoxium takes AED 20", "Your customers can ask their own AI assistant", "One place behind every channel", "Coming next", `role="tab"`, "Property brokers", "Not selling online? Run your work on it", "Clinic queue", "Staff attendance", "Members' portal", "A work app: AED 99 a month per app, 5 staff included.", `class="paidfirst"`, `href="/privacy"`, `href="/terms"`} {
		if !strings.Contains(all, want) {
			t.Errorf("landing lacks %q", want)
		}
	}
	// The screenshots are served from the binary, cached for good under a versioned URL.
	i := strings.Index(page, "/static/img/")
	if i < 0 {
		t.Fatal("landing has no screenshots")
	}
	src := page[i : i+strings.IndexByte(page[i:], '"')]
	r, _ = http.Get(e.base + strings.ReplaceAll(src, "&amp;", "&"))
	if read(t, r); r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/webp" || !strings.Contains(r.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("photo %s: %d %s %s", src, r.StatusCode, r.Header.Get("Content-Type"), r.Header.Get("Cache-Control"))
	}
	if r, _ := http.Get(e.base + "/static/img/nothing.webp"); r.StatusCode != 404 {
		t.Fatalf("missing photo: %d", r.StatusCode)
	}
	// "How it works" plays real screen recordings in turn (no drawn chat), served as video with Range support.
	if strings.Contains(page, "Make a booking site for Lamsa") {
		t.Error("How it works still shows the drawn chat")
	}
	for _, name := range []string{"how-describe.mp4", "how-change.mp4", "how-publish.mp4", "how-connect.mp4"} {
		i := strings.Index(page, "/static/img/"+name+"?v=")
		if i < 0 {
			t.Fatalf("landing lacks the recording %s", name)
		}
		src := page[i : i+strings.IndexAny(page[i:], "\" ")]
		req, _ := http.NewRequest("GET", e.base+src, nil)
		req.Header.Set("Range", "bytes=0-99")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if b := read(t, r); r.StatusCode != 206 || r.Header.Get("Content-Type") != "video/mp4" || len(b) != 100 {
			t.Fatalf("recording %s: %d %s %d bytes", src, r.StatusCode, r.Header.Get("Content-Type"), len(b))
		}
	}
	r, _ = http.Get(e.base + "/privacy")
	if p := read(t, r); r.StatusCode != 200 || !strings.Contains(p, "Draft.") || !strings.Contains(p, "Privacy Policy") {
		t.Fatalf("privacy: %d", r.StatusCode)
	}
	e.site.Legal = web.Legal{Company: "Renoxium (FZC)", Email: "legal@renoxium.test", Reviewed: true}
	// Data deletion: the steps on /account, the email to write to, and a link from the privacy policy.
	r, _ = http.Get(e.base + "/data-deletion")
	if p := read(t, r); r.StatusCode != 200 || !strings.Contains(p, "Delete account") || !strings.Contains(p, `href="/account"`) || !strings.Contains(p, "mailto:legal@renoxium.test") {
		t.Fatalf("data deletion: %d %s", r.StatusCode, p)
	}
	r, _ = http.Get(e.base + "/data-deletion")
	if p := read(t, r); !strings.Contains(p, "a business that uses Renoxium on WhatsApp") {
		t.Error("data deletion does not tell a merchant's WhatsApp customers how to delete what the agent kept")
	}
	r, _ = http.Get(e.base + "/privacy")
	if p := read(t, r); !strings.Contains(p, `href="/data-deletion"`) {
		t.Fatal("the privacy policy does not link to data deletion")
	} else if !strings.Contains(p, "AI assistants you connect") || !strings.Contains(p, "new-order alerts") || !strings.Contains(p, "most recent 5,000 entries") {
		t.Error("the privacy policy does not say what connected assistants receive, what WhatsApp is used for, or how long logs are kept")
	}
	r, _ = http.Get(e.base + "/terms")
	if p := read(t, r); strings.Contains(p, "Draft.") || !strings.Contains(p, "Renoxium (FZC)") || !strings.Contains(p, "mailto:legal@renoxium.test") {
		t.Fatalf("reviewed terms: %s", p)
	}
	// The fee figure comes from the platform, so a legal page without it
	// would read "takes % of each card payment".
	r, _ = http.Get(e.base + "/terms")
	if p := read(t, r); !strings.Contains(p, fmt.Sprintf("Renoxium takes %d%% of each card payment as its platform fee", platform.FreePlanFeePercent)) || !strings.Contains(p, "Stripe and Ziina charge their own fees") ||
		!strings.Contains(p, "our 2% is returned in proportion") || !strings.Contains(p, "at least 90 days") || !strings.Contains(p, "separate agreement with Renoxium") || strings.Contains(p, " % ") {
		t.Fatalf("terms payments: %s", p)
	}
	// Fair use names the page views each kind of app is expected to stay under.
	r, _ = http.Get(e.base + "/terms")
	if p := read(t, r); !strings.Contains(p, "<h2>Fair use</h2>") || !strings.Contains(p, "a free site of pages and pictures 30,000, a shop 100,000, a work app 50,000") {
		t.Fatalf("terms fair use: %s", p)
	}
	// The home page in Arabic: right to left, the same sections, Arabic demos, and a way back to English.
	r, _ = http.Get(e.base + "/ar")
	ar := read(t, r)
	if r.StatusCode != 200 || r.Header.Get("Content-Language") != "ar" {
		t.Fatalf("/ar: %d %s", r.StatusCode, r.Header.Get("Content-Language"))
	}
	arFeatures, arPricing := get("/ar/features", "ar"), get("/ar/pricing", "ar")
	if !strings.Contains(arFeatures, `href="/features" lang="en"`) || !strings.Contains(arPricing, `href="/pricing" lang="en"`) || !strings.Contains(arPricing, `hreflang="ar" href="`+e.base+`/ar/pricing"`) {
		t.Error("/ar/features or /ar/pricing does not point to its English page")
	}
	arAll := ar + arFeatures + arPricing
	for _, want := range []string{`<html lang="ar" dir="rtl">`, "<h1 id=\"hero-h\" class=\"ar\">لا تخسر طلباتك بين محادثات واتساب.</h1>", "من محادثات ضائعة إلى طلبات مدفوعة", `class="phone-demo"`, "طلب جديد رقم 1042", "مُدرج في دليل الإضافات لدى كليهما", "ومريم ليست عميلة حقيقية.", "ما يقدمه Renoxium لنشاطك", "شاهده يعمل", "موقع بسيط", "بلا أرصدة. بلا حد للتعديلات.", "تطبيق عمل", "الخطة المجانية في Claude تكفي", "أبيع منتجات", "أستقبل حجوزات", "أرسل عروض أسعار",
		"يدفع لك عميلك أولاً، ثم تدفع لنا.", "عملاؤك يستطيعون سؤال مساعدهم الذكي", "مكان واحد خلف كل قناة", "الوسطاء العقاريون", "لا تبيع عبر الإنترنت؟ أدِر عملك عليه", "طابور العيادة", "حضور الموظفين", "بوابة الأعضاء", "تطبيق عمل: 99 درهماً شهرياً لكل تطبيق، و5 موظفين ضمن السعر.", `class="paidfirst"`, "99 درهماً", "بالاتفاق", "?lang=ar",
		"wide-booking-ar.webp", `hreflang="en"`, `href="/" lang="en"`, `href="/signup"`} {
		if !strings.Contains(arAll, want) {
			t.Errorf("/ar lacks %q", want)
		}
	}
	// Each page and its Arabic twin have the same sections and tabs, and point to each other.
	for _, pair := range [][3]string{{page, ar, `id="hero-h" id="how-h" id="does-h" id="demo-h" id="pricing-h" id="end-h"`},
		{features, arFeatures, `id="hero-h" id="ai-h" id="chan-h" id="panel-h" id="trade-h" id="work-h" id="end-h"`},
		{pricing, arPricing, `id="hero-h" id="plans" id="faq-h" id="end-h"`}} {
		for _, id := range strings.Fields(pair[2]) {
			if !strings.Contains(pair[0], id) || !strings.Contains(pair[1], id) {
				t.Errorf("section %s is not on both pages", id)
			}
		}
	}
	for _, n := range []string{`role="tab"`, "<details>", `class="chan"`, "<dt>", "<li data-r>"} {
		if a, b := strings.Count(all, n), strings.Count(arAll, n); a != b || a == 0 {
			t.Errorf("%s: %d in English, %d in Arabic", n, a, b)
		}
	}
	if !strings.Contains(page, `href="/ar" lang="ar"`) || !strings.Contains(page, `hreflang="ar"`) {
		t.Error("the English home page does not link to the Arabic one")
	}
	// The old wording that a paid assistant is needed is gone, and the connect page says which free plan works.
	if strings.Contains(page, "a paid plan with developer mode") || strings.Contains(ar, "خطة مدفوعة مع وضع المطوّر") {
		t.Error("the home page still says a paid assistant plan is needed")
	}
	r, _ = http.Get(e.base + "/connect")
	if p := read(t, r); !strings.Contains(p, "Renoxium has no credits") || !strings.Contains(p, "Claude&#39;s free plan") {
		t.Errorf("connect page lacks the no-credits or free-plan line")
	}
	// Signed in, / is still the dashboard.
	c := e.browser()
	e.signup(c, "abe@shop.ae")
	// Signed in, every account page has the same side menu with its own entry marked; signed out, Connect and Templates stay public pages.
	for path, title := range map[string]string{"/": "Your apps", "/templates": "Templates", "/billing": "Plan and billing", "/account": "Account settings", "/connect": "Connect and help"} {
		r, _ := c.Get(e.base + path)
		p := read(t, r)
		if r.StatusCode != 200 || !strings.Contains(p, `aria-label="Account"`) || !strings.Contains(p, `<a href="`+path+`" aria-current="page">`+title+`</a>`) {
			t.Errorf("%s signed in: %d, no side menu with %q marked", path, r.StatusCode, title)
		}
		if strings.Contains(p, `class="app"`) || strings.Contains(p, "\n.app{") {
			t.Errorf("%s: a card style named .app would also style the page body", path)
		}
	}
	for _, path := range []string{"/templates", "/connect"} {
		r, _ := http.Get(e.base + path)
		if p := read(t, r); r.StatusCode != 200 || strings.Contains(p, `aria-label="Account"`) {
			t.Errorf("%s signed out: %d, or it shows the account menu", path, r.StatusCode)
		}
	}
	if r, _ := c.Get(e.base + "/"); !strings.Contains(read(t, r), "Your apps") {
		t.Fatal("dashboard for signed-in owners")
	}
}

// Directory listings (ChatGPT apps) need a support page and a domain
// verification token served on /.well-known/openai-apps-challenge.
func TestSupportAndOpenAIChallenge(t *testing.T) {
	e := newEnv(t)
	r, _ := http.Get(e.base + "/.well-known/openai-apps-challenge")
	if read(t, r); r.StatusCode != 404 {
		t.Fatalf("challenge without token: %d", r.StatusCode)
	}
	e.site.OpenAIAppsChallenge = "tok_abc123"
	r, _ = http.Get(e.base + "/.well-known/openai-apps-challenge")
	if p := read(t, r); r.StatusCode != 200 || p != "tok_abc123" || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("challenge: %d %q %s", r.StatusCode, p, r.Header.Get("Content-Type"))
	}
	// Muse: only its own token, as "muse-challenge=<token>" in plain text.
	const muse = "7abd4ba9f9e76c40d57b924450f4b4f80a471eee1c7bb2aef62aeeaa17be4879"
	r, _ = http.Get(e.base + "/.well-known/muse-challenge/" + muse)
	if read(t, r); r.StatusCode != 404 {
		t.Fatalf("muse challenge without MUSE_CHALLENGE: %d", r.StatusCode)
	}
	e.site.MuseChallenge = muse
	r, _ = http.Get(e.base + "/.well-known/muse-challenge/" + muse)
	if p := read(t, r); r.StatusCode != 200 || strings.TrimSpace(p) != "muse-challenge="+muse || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain") || len(r.Request.URL.String()) != len(e.base+"/.well-known/muse-challenge/"+muse) {
		t.Fatalf("muse challenge: %d %q %s", r.StatusCode, p, r.Header.Get("Content-Type"))
	}
	r, _ = http.Get(e.base + "/.well-known/muse-challenge/0bd4ba9f9e76c40d57b924450f4b4f80a471eee1c7bb2aef62aeeaa17be4879")
	if read(t, r); r.StatusCode != 404 {
		t.Fatalf("muse challenge with another token: %d", r.StatusCode)
	}
	e.site.Legal = web.Legal{Email: "help@renoxium.test"}
	r, _ = http.Get(e.base + "/support")
	p := read(t, r)
	for _, want := range []string{"Support", "mailto:help@renoxium.test", e.base + "/mcp", `href="/privacy"`, `href="/terms"`, `href="/connect"`} {
		if r.StatusCode != 200 || !strings.Contains(p, want) {
			t.Fatalf("support: %d, missing %q", r.StatusCode, want)
		}
	}
	// /contact permanently redirects to the support page, so guessed
	// addresses, old links and uptime monitors land somewhere real.
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, _ = noFollow.Get(e.base + "/contact")
	if read(t, r); r.StatusCode != http.StatusMovedPermanently || r.Header.Get("Location") != "/support" {
		t.Fatalf("contact: %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	r, _ = http.Get(e.base + "/")
	if !strings.Contains(read(t, r), `href="/support"`) {
		t.Fatal("no support link in the footer")
	}
}

// The connect page names the chat app's own limits and the way through:
// a new chat naming the app and its version.
func TestConnectPageSaysHowPastChatLimits(t *testing.T) {
	e := newEnv(t)
	r, err := http.Get(e.base + "/llms.txt")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(r.Body)
	r.Body.Close()
	body := string(raw)
	for _, want := range []string{"hourly limit", "memory full", "error in the message stream", "failed upload",
		"connection that keeps expiring", "start a new chat and name your app and its version"} {
		if !strings.Contains(body, want) {
			t.Errorf("connect page lacks %q", want)
		}
	}
}

// The home page says Renoxium is a WhatsApp Tech Provider in plain text only (no Meta
// badge or logo), and marks the WhatsApp agent as coming soon, in English and Arabic.
func TestLandingWhatsAppTechProvider(t *testing.T) {
	e := newEnv(t)
	for path, wants := range map[string][]string{
		"/":   {`<p class="tp-mark" data-r>`, "<strong>Tech Provider for the WhatsApp Business Platform</strong>", "business verified by Meta", `id="whatsapp-agent"`, `<p class="soon">Coming soon</p>`, "It is not available yet", "Not a real customer."},
		"/ar": {`<p class="tp-mark" data-r>`, "مزوّد تقني (Tech Provider) لمنصة WhatsApp Business", "نشاط تجاري موثّق من Meta", `id="whatsapp-agent"`, `<p class="soon">قريباً</p>`, "الميزة غير متاحة بعد", "وليس عميلاً حقيقياً"},
	} {
		r, _ := http.Get(e.base + path)
		page := read(t, r)
		for _, want := range wants {
			if !strings.Contains(page, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
		// Meta's logo needs Meta's written approval (Brand Review), so the mark is our own icon and text.
		if strings.Contains(page, "Meta Business Partner") || strings.Contains(strings.ToLower(page), "meta-logo") {
			t.Errorf("%s claims the Meta Business Partner badge, which a Tech Provider may not use", path)
		}
	}
}

// The "chat with our agent" link appears only when the agent number is set.
func TestLandingAgentWhatsApp(t *testing.T) {
	e := newEnv(t)
	get := func(path string) string {
		r, _ := http.Get(e.base + path)
		return read(t, r)
	}
	for _, path := range []string{"/", "/ar", "/support"} {
		if page := get(path); strings.Contains(page, "wa.me/971500000000") || strings.Contains(page, `class="wafab"`) {
			t.Fatalf("%s shows the agent link or button without a number", path)
		}
	}
	e.site.Legal.AgentWhatsApp = "971500000000"
	for path, wants := range map[string][]string{
		"/":        {`https://wa.me/971500000000?text=Hi%20Renoxium%2C%20I%27d%20like%20to%20know%20how%20it%20works`, "Chat with our agent on WhatsApp", "Answered by an AI agent. A person can take over at any time.", `<a class="wafab" href="https://wa.me/971500000000?text=Hi%20Renoxium`, `aria-label="Chat with our agent on WhatsApp"`},
		"/ar":      {`https://wa.me/971500000000?text=`, "تحدث مع وكيلنا على واتساب", "يرد عليك وكيل ذكاء اصطناعي", `<a class="wafab" href="https://wa.me/971500000000?text=`, `aria-label="تحدث مع وكيلنا على واتساب"`},
		"/support": {`https://wa.me/971500000000?text=Hi%20Renoxium`, "Answered by an AI agent."},
	} {
		page := get(path)
		for _, want := range wants {
			if !strings.Contains(page, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
	}
}

// The privacy policy covers WhatsApp messages and the AI agent.
func TestLandingPrivacyWhatsAppAgent(t *testing.T) {
	e := newEnv(t)
	r, _ := http.Get(e.base + "/privacy")
	page := read(t, r)
	for _, want := range []string{"WhatsApp messages and our AI agent", "Anthropic", "developer@renoxium.com", "12 months"} {
		if !strings.Contains(page, want) {
			t.Errorf("/privacy lacks %q", want)
		}
	}
}

// Public pages come from a shared cache, so they are the same for a signed-in
// and a signed-out browser; a cookie without a secret (rx_in) lets the
// page's script show "Go to dashboard" instead of "Sign in".
func TestPublicHeaderSignedHint(t *testing.T) {
	e := newEnv(t)
	signed, anon := e.browser(), e.browser()
	e.signup(signed, "rania@shop.ae")
	hint := func() string {
		u, _ := url.Parse(e.base)
		for _, c := range signed.Jar.Cookies(u) {
			if c.Name == "rx_in" {
				return c.Value
			}
		}
		return ""
	}
	if hint() != "1" {
		t.Fatal("sign-in should set rx_in=1")
	}
	r1, _ := signed.Get(e.base + "/pricing")
	r2, _ := anon.Get(e.base + "/pricing")
	a, b := read(t, r1), read(t, r2)
	if a != b {
		t.Fatal("/pricing differs for a signed-in browser")
	}
	if !strings.Contains(a, "data-in") || !strings.Contains(a, "Go to dashboard") || !strings.Contains(a, `href="/pricing" aria-current="page">Pricing</a>`) {
		t.Fatalf("/pricing lacks the signed-in hint or the Pricing link: %s", a)
	}
	for _, path := range []string{"/ar", "/abuse"} {
		r, _ := anon.Get(e.base + path)
		if page := read(t, r); !strings.Contains(page, "data-in") {
			t.Errorf("%s lacks the signed-in hint", path)
		}
	}
	if r, err := signed.PostForm(e.base+"/logout", url.Values{"csrf": {e.csrf(signed, "/account")}}); err != nil || r.StatusCode != http.StatusSeeOther {
		t.Fatalf("logout: %v %v", err, r)
	}
	if hint() != "" {
		t.Fatal("sign-out should clear rx_in")
	}
}
