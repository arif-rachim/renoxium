package web

import (
	"bytes"
	"crypto/subtle"
	"github.com/arif-rachim/renoxium/internal/platform"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Legal holds the company details shown on the Privacy Policy and Terms.
// Until Reviewed is true, both pages say they are drafts.
type Legal struct {
	Company  string // legal name as on the trade license
	Address  string
	Email    string // contact for privacy and legal questions
	Reviewed bool
	WhatsApp string   // the company's WhatsApp number, e.g. +9715...; shown in the footer when set
	Social   []string // the company's profile pages (LinkedIn, Instagram, ...); shown in the footer and as sameAs
	// AgentWhatsApp is the number answered by Renoxium's AI agent, digits with
	// the country code (RENOXIUM_AGENT_WHATSAPP). Empty: no "chat with our
	// agent" button.
	AgentWhatsApp string
}

// waText is a wa.me link's text parameter: spaces as %20, not +.
func waText(text string) string { return strings.ReplaceAll(url.QueryEscape(text), "+", "%20") }

// AgentLink opens a WhatsApp chat with Renoxium's agent, with a first
// message typed in; "" when there is no agent number.
func (l Legal) AgentLink() string {
	return l.agentLink("Hi Renoxium, I'd like to know how it works")
}

// AgentLinkAR is AgentLink with the first message in Arabic.
func (l Legal) AgentLinkAR() string {
	return l.agentLink("مرحبا رينوكسيوم، أريد أن أعرف كيف يعمل")
}

func (l Legal) agentLink(text string) string {
	var b strings.Builder
	for _, r := range l.AgentWhatsApp {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "https://wa.me/" + b.String() + "?text=" + waText(text)
}

// WA is the WhatsApp number as digits, for a wa.me link.
func (l Legal) WA() string {
	var b strings.Builder
	for _, r := range l.WhatsApp {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SocialLink is one profile page with the name of its network.
type SocialLink struct{ Name, URL string }

// Socials names each profile page by its host.
func (l Legal) Socials() []SocialLink {
	names := map[string]string{"linkedin.com": "LinkedIn", "instagram.com": "Instagram", "x.com": "X", "twitter.com": "X", "github.com": "GitHub",
		"facebook.com": "Facebook", "youtube.com": "YouTube", "tiktok.com": "TikTok"}
	var out []SocialLink
	for _, raw := range l.Social {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || u.Scheme != "https" || u.Host == "" {
			continue
		}
		host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
		name := names[host]
		if name == "" {
			name = host
		}
		out = append(out, SocialLink{name, u.String()})
	}
	return out
}

func (s *Site) registerLanding() {
	s.mux.HandleFunc("GET /ar", s.landingAR)
	// The home page stays short; the details are on their own pages.
	s.mux.HandleFunc("GET /features", s.landingPage("features", false))
	s.mux.HandleFunc("GET /pricing", s.landingPage("pricing", false))
	s.mux.HandleFunc("GET /ar/features", s.landingPage("features", true))
	s.mux.HandleFunc("GET /ar/pricing", s.landingPage("pricing", true))
	s.mux.HandleFunc("GET /privacy", s.legalPage("privacy"))
	s.mux.HandleFunc("GET /terms", s.legalPage("terms"))
	s.mux.HandleFunc("GET /data-deletion", s.legalPage("data-deletion"))
	s.mux.HandleFunc("GET /support", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		data := map[string]any{"Legal": s.legalOrDefaults(), "Base": s.base, "MCP": s.base + "/mcp", "Abuse": s.AbuseEmail}
		// Signed in, the page sits in the console like Connect and help, with the same text.
		if u, ok := s.currentUser(r); ok && s.SingleApp == "" {
			var body bytes.Buffer
			if err := landingPages.ExecuteTemplate(&body, "support_body", data); err == nil {
				render(w, http.StatusOK, "support_console", map[string]any{"Shell": s.ownerShell(u, "Support", "/support", s.csrfToken(w, r)), "Body": template.HTML(body.String())})
				return
			}
		}
		landingPages.ExecuteTemplate(w, "support", data)
	})
	// /contact is the address people guess (and old links and monitors
	// still use); the contact page itself lives at /support.
	s.mux.HandleFunc("GET /contact", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/support", http.StatusMovedPermanently)
	})
	s.mux.HandleFunc("GET /.well-known/openai-apps-challenge", func(w http.ResponseWriter, r *http.Request) {
		if s.OpenAIAppsChallenge == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, s.OpenAIAppsChallenge)
	})
	// Muse fetches the token it issued, without cookies or redirects, and
	// expects only "muse-challenge=<token>" as plain text.
	s.mux.HandleFunc("GET /.well-known/muse-challenge/{token}", func(w http.ResponseWriter, r *http.Request) {
		token := r.PathValue("token")
		if s.MuseChallenge == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.MuseChallenge)) != 1 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "muse-challenge="+s.MuseChallenge+"\n")
	})
}

func (s *Site) landingData(ar bool) map[string]any {
	cards := s.galleryCards()
	// The pricing example: what a shop's fee costs on AED 10,000 of card
	// sales, and the card sales above which AED 99 a month is cheaper.
	const fee, pro = platform.FreePlanFeePercent, 99
	calendar, hero := screens["admin-calendar"], screens["store-uae"]
	if ar {
		calendar, hero = screensAR["admin-calendar"], screensAR["store-uae"]
	}
	return map[string]any{"MCP": s.base + "/mcp", "Fee": fee, "FeeOn10k": 10000 * fee / 100, "FeeOn1k": 1000 * fee / 100, "WorkPrice": platform.WorkAppPriceAED, "WorkUsers": platform.WorkAppUsers, "SeatPrice": platform.WorkSeatPriceAED, "ShopStaff": platform.ShopStaff, "ProFrom": thousands(pro * 100 / fee), "WorkMaxUsers": platform.WorkAppMaxUsers, "Lim": planLimits(),
		"Legal": s.legalOrDefaults(), "Paths": s.sitePaths(cards, ar), "Trades": s.siteTrades(cards, ar),
		"Calendar": calendar, "HeroShot": hero, "Base": s.base, "Rec": howRecordings,
		"AgentOn": s.waSignupOn() && s.Billing.agentReady(), "AgentPlans": agentPlanCards(""), "AgentFrom": platform.AgentPlans[0].PriceAED,
		"AgentTrialDays": platform.AgentTrialDays, "AgentSetup": platform.AgentSetupPriceAED}
}

// limitPair is one limit on the free and on the member limits, as shown.
type limitPair struct{ Free, Member string }

// planLimits are the monthly limits of free and member accounts that
// Pricing shows, from the platform's own figures.
func planLimits() map[string]limitPair {
	n := func(m map[string]int) limitPair { return limitPair{thousands(m["free"]), thousands(m["member"])} }
	mb := func(v int64) string {
		if v >= 1024 {
			return strconv.FormatInt(v/1024, 10) + " GB"
		}
		return strconv.FormatInt(v, 10) + " MB"
	}
	return map[string]limitPair{
		"Emails": n(platform.AppEmailsPerPlan), "Live": n(platform.LiveSubscribersPerPlan), "Fetch": n(platform.FetchCallsPerPlan),
		"WA":      n(platform.WhatsAppCodesPerPlan),
		"Storage": {mb(platform.StorageMBPerPlan["free"]), mb(platform.StorageMBPerPlan["member"])},
	}
}

// howRecordings are the screen recordings in "How it works": real course
// recordings of ChatGPT (free plan) with Renoxium connected, building a test
// salon site (fictional data). Waiting is sped up and marked "4×" in the
// picture. The page plays them in turn and marks the step each one shows.
var howRecordings = map[string]string{
	"Poster": staticURL("how-poster.webp"), "Describe": staticURL("how-describe.mp4"), "Change": staticURL("how-change.mp4"),
	"Publish": staticURL("how-publish.mp4"), "Connect": staticURL("how-connect.mp4"),
}

// thousands writes n with a comma between thousands: 4950 is "4,950".
func thousands(n int) string {
	out := strconv.Itoa(n)
	for i := len(out) - 3; i > 0; i -= 3 {
		out = out[:i] + "," + out[i:]
	}
	return out
}

func (s *Site) legalOrDefaults() Legal {
	l := s.Legal
	if l.Company == "" {
		l.Company = "Renoxium"
	}
	if l.Email == "" {
		l.Email = s.AbuseEmail
	}
	return l
}

func (s *Site) legalPage(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		landingPages.ExecuteTemplate(w, name, map[string]any{"Legal": s.legalOrDefaults(), "Base": s.base, "Fee": platform.FreePlanFeePercent,
			"FairStatic": thousands(platform.FairUseStaticViews), "FairShop": thousands(platform.FairUseShopViews), "FairWork": thousands(platform.FairUseWorkViews)})
	}
}

func renderLanding(w http.ResponseWriter, data map[string]any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	landingPages.ExecuteTemplate(w, "landing", data)
}

// landingAR is the home page in Arabic, for everyone: a signed-in owner
// reaches the console from its Sign in link.
func (s *Site) landingAR(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Language", "ar")
	w.Header().Set("Cache-Control", "no-store")
	data := s.landingData(true)
	data["Title"], data["Page"], data["Path"], data["ARPath"] = "Renoxium: الطلبات والحجوزات والمدفوعات على موقعك", "home", "/", "/ar"
	landingPages.ExecuteTemplate(w, "landing-ar", data)
}

// arTitles are the Arabic titles of the pages after the home page.
var arTitles = map[string]string{
	"features": "مزايا Renoxium: مساعدو الذكاء الاصطناعي ولوحة واحدة والقوالب وتطبيقات العمل",
	"pricing":  "أسعار Renoxium: بلا أرصدة، وتدفع بحسب ما يفعله كل تطبيق",
}

// landingPage serves a page after the home page (features or pricing), in
// English or Arabic, with the same data as the home page.
func (s *Site) landingPage(page string, ar bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		data := s.landingData(ar)
		name := page
		if ar {
			w.Header().Set("Content-Language", "ar")
			name += "-ar"
			data["Title"], data["Page"], data["Path"], data["ARPath"] = arTitles[page], page, "/"+page, "/ar/"+page
		}
		landingPages.ExecuteTemplate(w, name, data)
	}
}

// The public pages share one small design system: navy ink on white with
// mist bands, gold only for the hero rule and the Pro plan, one family
// (Readex Pro) for English and Arabic, and real screenshots of the demos.
var landingPages = template.Must(template.New("").Parse(brandDefines + `
{{define "lhead"}}<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.}}</title><meta name="description" content="UAE online store, booking and WhatsApp orders on your own website, with card payments. Built by describing your business to ChatGPT or Claude.">
{{template "lcommon"}}{{end}}

{{define "lcommon"}}{{template "icons"}}
<link rel="preconnect" href="https://fonts.googleapis.com"><link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Readex+Pro:wght@400;500;600&display=swap" rel="stylesheet">
<style>
:root{color-scheme:light dark;--paper:#ffffff;--mist:#eef1f5;--ink:#13203a;--slate:#4b5870;--gold:#b8892e;--line:#d6dce5;--on-ink:#ffffff;
--shot-shadow:0 1px 2px rgb(19 32 58 / .08),0 24px 48px -24px rgb(19 32 58 / .45)}
@media (prefers-color-scheme:dark){:root{--paper:#0b1424;--mist:#121d33;--ink:#e7ecf4;--slate:#a3afc4;--gold:#d2a955;--line:#263552;--on-ink:#0b1424;
--shot-shadow:0 24px 48px -24px rgb(0 0 0 / .8)}}
*{box-sizing:border-box}html{-webkit-text-size-adjust:100%}
body{margin:0;background:var(--paper);color:var(--ink);font:17px/1.6 "Readex Pro",system-ui,-apple-system,"Segoe UI",sans-serif;-webkit-font-smoothing:antialiased;overflow-wrap:break-word}
img{max-width:100%;height:auto;display:block}
a{color:var(--ink);text-decoration-color:var(--slate);text-decoration-thickness:1px;text-underline-offset:4px}
a:hover{text-decoration-color:var(--gold);text-decoration-thickness:2px}
:focus-visible{outline:2px solid var(--ink);outline-offset:3px;border-radius:4px}
h1,h2,h3{font-weight:600;margin:0;text-wrap:balance}
h2{font-size:clamp(28px,3vw,36px);line-height:1.15;letter-spacing:-.02em}
h3{font-size:22px;line-height:1.25;letter-spacing:-.01em}
.wrap{max-width:1200px;margin:0 auto;padding:0 20px}
.skip{position:absolute;left:-9999px;top:12px}.skip:focus{left:16px;z-index:20;background:var(--paper);color:var(--ink);padding:8px 14px;border:1px solid var(--ink);border-radius:8px}
nav.top{display:flex;align-items:center;justify-content:space-between;gap:8px 20px;padding:20px 0;flex-wrap:wrap}
.logo{display:inline-flex;align-items:center;gap:9px;font-weight:600;font-size:22px;color:var(--ink);text-decoration:none;letter-spacing:-.02em}.logo .mark{height:30px;width:auto;flex:none}
nav.top .links{display:flex;align-items:center;gap:4px 22px;font-size:15px;flex-wrap:wrap}
nav.top .links a{color:var(--slate);text-decoration:none}nav.top .links a:hover{color:var(--ink)}
nav.top .links a[aria-current]{color:var(--ink);text-decoration:underline;text-decoration-color:var(--gold);text-decoration-thickness:2px}
nav.top .links a.btn{color:var(--on-ink)}
@media(max-width:600px){nav.top .links .wide{display:none}nav.top .links{gap:4px 16px}}
.btn{display:inline-flex;align-items:center;justify-content:center;min-height:48px;padding:12px 22px;border-radius:8px;font:inherit;font-weight:500;font-size:16px;line-height:1.2;text-decoration:none;cursor:pointer;background:var(--ink);color:var(--on-ink);border:1px solid var(--ink)}
.btn:hover{background:color-mix(in srgb,var(--ink) 86%,var(--paper))}
.btn.line{background:transparent;color:var(--ink);border-color:var(--slate)}.btn.line:hover{border-color:var(--ink);background:var(--mist)}
.btn.sm{min-height:40px;padding:8px 16px;font-size:15px}
.cta{display:flex;gap:12px;flex-wrap:wrap;align-items:center}
.band{background:var(--mist)}
.block{padding:clamp(64px,8vw,104px) 0}
.sub{color:var(--slate);max-width:36em;margin:12px 0 0;font-size:19px;line-height:1.55}
.shot{border-radius:22px;border:1px solid var(--line);box-shadow:var(--shot-shadow);background:var(--paper)}
footer.site{border-top:1px solid var(--line);padding:32px 0 48px;font-size:15px;color:var(--slate);display:flex;gap:14px 24px;flex-wrap:wrap;justify-content:space-between;align-items:center}
footer.site .links{display:flex;gap:6px 20px;flex-wrap:wrap}
footer.site .contact{flex-basis:100%;display:flex;gap:6px 20px;flex-wrap:wrap;font-style:normal;font-size:14px}footer.site a{color:var(--slate)}footer.site a:hover{color:var(--ink)}
</style>{{end}}

{{define "nav"}}<a class="skip" href="#main">Skip to content</a><header class="wrap"><nav class="top" aria-label="Main"><a class="logo" href="/" aria-label="Renoxium home">{{template "brandlogo"}}</a><div class="links">
<a href="/templates"{{if eq . "templates"}} aria-current="page"{{end}}>Templates</a><a class="wide" href="/features"{{if eq . "features"}} aria-current="page"{{end}}>Features</a><a href="/pricing"{{if eq . "pricing"}} aria-current="page"{{end}}>Pricing</a><a class="wide" href="/academy"{{if eq . "academy"}} aria-current="page"{{end}}>Academy</a><a class="wide" href="/connect">Connect</a><a href="/ar{{if eq . "features"}}/features{{else if eq . "pricing"}}/pricing{{end}}" lang="ar">العربية</a><a href="/login" data-out>Sign in</a><a class="btn sm" href="/signup" data-out>Start free</a><a class="btn sm" href="/" data-in hidden>Go to dashboard</a></div></nav></header>{{template "signedhint"}}{{end}}

{{define "contact"}}{{if or .Email .WA .Address .Socials}}<address class="contact">{{with .Email}}<a href="mailto:{{.}}">{{.}}</a>{{end}}{{with .WA}}<a href="https://wa.me/{{.}}" rel="noopener">WhatsApp <bdi dir="ltr">{{$.WhatsApp}}</bdi></a>{{end}}{{with .Address}}<span>{{.}}</span>{{end}}{{range .Socials}}<a href="{{.URL}}" rel="me noopener">{{.Name}}</a>{{end}}</address>{{end}}{{end}}

{{define "footer"}}<div class="wrap"><footer class="site"><span>© {{.Company}}</span><div class="links"><a href="/templates">Templates</a><a href="/features">Features</a><a href="/pricing">Pricing</a><a href="/academy">Academy</a><a href="/connect">Connect</a><a href="/privacy">Privacy</a><a href="/terms">Terms</a><a href="/support">Support</a><a href="/abuse">Report a site</a><a href="/login">Sign in</a></div>{{template "contact" .}}</footer></div>{{end}}

{{define "og"}}<meta property="og:type" content="website"><meta property="og:site_name" content="Renoxium"><meta property="og:locale" content="en_AE"><meta property="og:locale:alternate" content="ar_AE"><meta property="og:title" content="Renoxium: orders, bookings and payments on your own website">
<meta property="og:description" content="UAE online store, booking and WhatsApp orders on your own website, with card payments. Built by describing your business to ChatGPT or Claude.">
<meta property="og:image" content="{{.}}/og-image.png"><meta property="og:image:width" content="1200"><meta property="og:image:height" content="630"><meta name="twitter:card" content="summary_large_image">
<meta name="twitter:title" content="Renoxium: orders, bookings and payments on your own website"><meta name="twitter:description" content="UAE online store, booking and WhatsApp orders on your own website, with card payments. Built by describing your business to ChatGPT or Claude."><meta name="twitter:image" content="{{.}}/og-image.png">{{end}}

{{define "landing"}}{{template "lhead" "Renoxium: orders, bookings and payments on your own website"}}{{template "landing-css"}}<link rel="alternate" hreflang="en" href="{{.Base}}/"><link rel="alternate" hreflang="ar" href="{{.Base}}/ar"><link rel="alternate" hreflang="x-default" href="{{.Base}}/">{{template "og" .Base}}</head><body>
{{template "nav" "home"}}
<main id="main">
<section class="hero" aria-labelledby="hero-h"><div class="wrap">
<div class="sign"><h1 id="hero-h" class="en">Stop losing orders in WhatsApp chats.</h1><span class="rule" aria-hidden="true"></span><p class="ar" lang="ar" dir="rtl">لا تخسر طلباتك بين محادثات واتساب.</p></div>
<div class="hero-grid"><div class="hero-copy">
<p class="how-it">For shops and service businesses in the UAE. Your own website takes orders, bookings and card payments, and Renoxium sends you a WhatsApp alert for every new order. You build it by telling ChatGPT or Claude what you sell.</p>
<p class="paidfirst"><strong>You get paid first. Then we do.</strong> No monthly fee for a shop: {{.Fee}}% of card payments only. Change your site as often as you like, free.</p>
<div class="cta"><a class="btn" href="/signup">Create your account</a><a class="btn line" href="/templates">Try a demo</a></div>
<p class="listed">Available in <a href="https://chatgpt.com/plugins/plugin_asdk_app_6afedb9606f081919a495fc30c665def" rel="noopener">ChatGPT</a> and <a href="https://claude.ai/plugins/id/plugin_01BvP1wSoYfn9pXnfV3svSzf" rel="noopener">Claude</a>: listed in both plugin directories.</p>
<ul class="local" aria-label="Made for the UAE"><li>Prices in AED</li><li>VAT invoices</li><li lang="ar" dir="rtl">العربية</li><li>Cash on delivery</li><li>Your own .ae address</li><li>WhatsApp alerts</li></ul>
</div>
<figure class="phone-demo"><div class="phone"><img src="{{.HeroShot.Src}}" width="{{.HeroShot.W}}" height="{{.HeroShot.H}}" alt="{{.HeroShot.Alt}}" fetchpriority="high"></div>
<div class="wa-alert"><span class="wa-ico">{{template "waicon"}}</span><div><p class="wa-top"><strong>Renoxium</strong><span>now</span></p><p>New order #1042</p><p>2 items · <b>AED 360</b> · paid by card</p></div></div>
<figcaption>Example: a demo shop, and the WhatsApp alert its owner gets.</figcaption></figure>
</div>
</div></section>

<section class="block story" aria-labelledby="story-h"><div class="wrap">
<div data-r><h2 id="story-h">From lost chats to paid orders</h2><p class="sub">An example shop. Mariam is not a real customer.</p></div>
<ol class="moments">
<li data-r><span class="when">Before</span><p>Mariam sells oud and perfumes from Sharjah. Orders come in on WhatsApp, and on busy weekends some get lost between chats.</p></li>
<li data-r><span class="when">The turn</span><p>She tells ChatGPT what she sells and her prices. That evening she checks a private copy on her phone and presses Publish.</p></li>
<li data-r><span class="when">After</span><p>Customers order and pay by card on her website, not in her chats. For each new order, Renoxium sends her a WhatsApp alert. Renoxium takes its {{.Fee}}% only after she is paid.</p></li>
</ol>
<p class="tp-mark" data-r><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 3l7 3v5c0 4.5-3 8.5-7 10-4-1.5-7-5.5-7-10V6z"/><path d="M8.5 12l2.5 2.5 4.5-5"/></svg><span><strong>Tech Provider for the WhatsApp Business Platform</strong><span>{{.Legal.Company}} · business verified by Meta. It lets a shop link its own WhatsApp Business number to Renoxium.</span></span></p>
<p class="trust" data-r>Card payments go straight to your account · Nothing goes live until you press Publish · Run by {{.Legal.Company}} in Sharjah, UAE</p>
</div></section>

<section class="block band demos" aria-labelledby="demo-h"><div class="wrap">
<div data-r><h2 id="demo-h">See it working</h2><p class="sub">Try a demo as a customer, then open the owner's panel.</p></div>
<div class="ways">{{range .Paths}}<section class="way" id="{{.ID}}" aria-labelledby="{{.ID}}-h" data-r>
{{template "shot" .}}
<h3 id="{{.ID}}-h">{{.Title}}</h3><p>{{.Text}}</p>
<ul>{{range .Demos}}<li><a href="{{.URL}}">{{.Label}}</a></li>{{end}}</ul></section>{{end}}</div>
<p class="also"><a href="/templates">See every template</a> · <a href="/templates#delivery-tracking">Live delivery tracking demo</a></p>
</div></section>

<section class="block" aria-labelledby="does-h"><div class="wrap">
<div data-r><h2 id="does-h">What Renoxium does for your business</h2></div>
<ul class="does"><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 5h16v11H9l-5 4z"/><path d="M8 10h8"/></svg><div><h3>Website by chat</h3><p>Describe it. It is built and tested for you.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c3 3.5 3 14.5 0 18M12 3c-3 3.5-3 14.5 0 18"/></svg><div><h3>Your own address</h3><p>Online at www.yourshop.ae when you press Publish.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="6" width="18" height="12" rx="2"/><path d="M3 10h18M7 15h3"/></svg><div><h3>Payments</h3><p>Card straight to your account, or cash on delivery.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="4" y="5" width="16" height="15" rx="2"/><path d="M4 10h16M9 3v4M15 3v4"/></svg><div><h3>Bookings</h3><p>Customers pick a time. It lands in your calendar.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 3h7l4 4v14H7z"/><path d="M14 3v4h4M10 12h5M10 16h5"/></svg><div><h3>Quotes</h3><p>Clients ask, accept and pay a deposit online.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 21s-6-6-6-11a6 6 0 0 1 12 0c0 5-6 11-6 11z"/><circle cx="12" cy="10" r="2"/></svg><div><h3>Delivery tracking</h3><p>Customers follow the courier on a map.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 16v-5a6 6 0 0 1 12 0v5l2 2H4z"/><path d="M10 21h4"/></svg><div><h3>WhatsApp alerts</h3><p>A message for every order and booking.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="7" y="3" width="10" height="18" rx="2"/><path d="M10 7h4M10 11h4M10 15h2"/></svg><div><h3>Admin panel</h3><p>Orders, products and prices on your phone.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 6h10M9 4v2c0 5-3 9-5 10M7 10c1 3 4 5 7 6"/><path d="M14 20l4-9 4 9M15.5 17h5"/></svg><div><h3>Arabic, AED and VAT</h3><p>English and Arabic, dirham prices, tax invoices.</p></div></li></ul>
<p class="more" data-r><a class="btn line" href="/features">See everything it does</a></p>
</div></section>

<section class="block" aria-labelledby="how-h"><div class="wrap split">
<div data-r><h2 id="how-h">How it works</h2><p class="sub">You describe. It builds. You decide what goes live.</p>
<ol class="steps" data-w>
<li><div><h3>Connect Renoxium</h3><p>Add it to ChatGPT or Claude once. <a href="/connect">Here is how</a>.</p></div></li>
<li><div><h3>Describe your business</h3><p>What you sell and your prices, in English or Arabic.</p></div></li>
<li><div><h3>Check it, then go live</h3><p>See a private copy on your phone. Press Publish when you are happy.</p></div></li>
</ol></div>
<figure class="rec"><video poster="{{.Rec.Poster}}" width="540" height="720" autoplay muted loop playsinline preload="none" data-rec="{{.Rec.Describe}} 1 {{.Rec.Change}} 1 {{.Rec.Publish}} 2 {{.Rec.Connect}} 0" aria-label="Screen recording: one message to ChatGPT builds a salon booking site with Renoxium, a change by chat, then publishing"></video>
<figcaption>A real recording of ChatGPT (free plan) with Renoxium connected. Waiting is sped up.</figcaption></figure>
</div></section>

<section class="block band" id="pricing" aria-labelledby="pricing-h"><div class="wrap">
<div data-r><h2 id="pricing-h">Simple pricing</h2><p class="sub">No credits. No limit on changes.</p></div>
<div class="prices" style="grid-template-columns:repeat(auto-fit,minmax(min(100%,15em),1fr))">
<div class="plan" data-r><h3>Simple site</h3><p class="for">Pages and photos</p><p class="amount">Free</p></div>
<div class="plan pick" data-r><h3>Shop</h3><p class="for">You get paid first. Then we do.</p><p class="amount">AED 0 <span>+ {{.Fee}}% of card payments</span></p></div>
<div class="plan" data-r><h3>Work app</h3><p class="for">For apps that take no payments</p><p class="amount">AED {{.WorkPrice}} <span>a month</span></p></div>
</div>
<p class="more" data-r><a class="btn line" href="/pricing">See full pricing</a></p></div></section>

<section class="block wa-agent" id="whatsapp-agent" aria-labelledby="wa-h"><div class="wrap split">
<div data-r><p class="soon">{{if .AgentOn}}From AED {{.AgentFrom}} a month · {{.AgentTrialDays}} days free{{else}}Coming soon{{end}}</p><h2 id="wa-h">An AI agent on your own WhatsApp number</h2><p class="sub">Customers ask on WhatsApp. The agent answers from your website's prices and free times, and takes the order or booking. {{if .AgentOn}}<a href="/pricing#agent">See the plans</a>{{else}}It is not available yet: here is how it will work.{{end}}</p>
<ol class="steps" data-w>
<li><div><h3>Connect your WhatsApp Business number</h3><p>From your Renoxium account, on Meta's own sign-up screen. The number and its chats stay yours.</p></div></li>
<li><div><h3>The agent answers your customers</h3><p>Prices, opening hours, free times and orders, in English or Arabic, using only what is on your site.</p></div></li>
<li><div><h3>You stay in charge</h3><p>Every chat, order and booking lands in your panel. Step in and reply yourself at any time.</p></div></li>
</ol></div>
<div class="wa-side">
<figure class="chat" data-seq>
<p class="me">Do you have Royal Oud? I need it by Friday.</p>
<p class="reply">Yes. Royal Oud is AED 250, and delivery is free on orders over AED 200, so it reaches you by Friday. <u>Order and pay here</u></p>
<figcaption>An example of how the agent will reply. Not a real customer.</figcaption></figure>
<p class="fine">WhatsApp and Meta are trademarks of Meta Platforms, Inc.</p>
</div>
</div></section>

<section class="block end" aria-labelledby="end-h"><div class="wrap" data-r>
<h2 id="end-h">Try a demo before you sign up</h2><p class="sub">Order, book or ask for a quote, then see the owner's panel.</p>
<div class="cta"><a class="btn" href="/templates">Try a demo</a><a class="btn line" href="/signup">Create your account</a></div>
{{with .Legal.AgentLink}}<p class="agentchat"><a href="{{.}}" rel="noopener">Chat with our agent on WhatsApp</a><small>Answered by an AI agent. A person can take over at any time.</small></p>{{end}}</div></section>
</main>
{{with .Legal.AgentLink}}{{template "wafab" .}}{{end}}
{{template "footer" .Legal}}
{{template "landing-js"}}
</body></html>{{end}}

{{/* shot is a demo's screenshot: the desktop one, or on a small screen the phone one, whose text stays readable there. */}}
{{define "shot"}}<img class="shot" src="{{.Screen.Src}}" width="{{.Screen.W}}" height="{{.Screen.H}}" alt="{{.Screen.Alt}}" loading="lazy">{{end}}
{{/* wafab (wafab-ar on /ar) is the round WhatsApp button that stays in the corner of the landing page and opens a chat with Renoxium's agent. */}}
{{define "wafab"}}<a class="wafab" href="{{.}}" rel="noopener" aria-label="Chat with our agent on WhatsApp" title="Chat with our agent on WhatsApp">{{template "waicon"}}<span class="wafab-tip" aria-hidden="true">Questions? Chat with us</span></a>{{end}}
{{define "wafab-ar"}}<a class="wafab" href="{{.}}" rel="noopener" aria-label="تحدث مع وكيلنا على واتساب" title="تحدث مع وكيلنا على واتساب">{{template "waicon"}}<span class="wafab-tip" aria-hidden="true">عندك سؤال؟ راسلنا</span></a>{{end}}
{{define "waicon"}}<svg viewBox="0 0 32 32" width="30" height="30" aria-hidden="true" focusable="false"><path fill="currentColor" d="M16 3C8.8 3 3 8.7 3 15.8c0 2.3.6 4.5 1.8 6.5L3 29l6.9-1.8c1.9 1 4 1.6 6.1 1.6 7.2 0 13-5.7 13-12.8S23.2 3 16 3zm0 23.4c-1.9 0-3.8-.5-5.4-1.5l-.4-.2-4.1 1.1 1.1-4-.3-.4c-1.1-1.7-1.6-3.6-1.6-5.6C5.3 10 10.1 5.3 16 5.3S26.7 10 26.7 15.8 21.9 26.4 16 26.4zm5.9-7.9c-.3-.2-1.9-.9-2.2-1-.3-.1-.5-.2-.7.2-.2.3-.8 1-1 1.2-.2.2-.4.2-.7.1-.3-.2-1.4-.5-2.6-1.6-1-.9-1.6-1.9-1.8-2.2-.2-.3 0-.5.1-.7l.5-.6c.2-.2.2-.3.3-.6.1-.2 0-.4 0-.6l-1-2.4c-.3-.6-.5-.5-.7-.5h-.6c-.2 0-.6.1-.9.4-.3.3-1.2 1.1-1.2 2.8s1.2 3.2 1.4 3.5c.2.2 2.4 3.6 5.8 5 .8.3 1.4.5 1.9.7.8.3 1.5.2 2.1.1.6-.1 1.9-.8 2.2-1.5.3-.7.3-1.4.2-1.5-.1-.1-.3-.2-.6-.4z"/></svg>{{end}}

{{define "landing-css"}}<style>
#limits{overflow-x:auto;margin:18px 0 6px}.limits{width:100%;border-collapse:collapse;font-size:.95em}.limits caption{text-align:start;font-weight:600;margin-bottom:8px}.limits th,.limits td{padding:9px 10px;text-align:start;border-bottom:1px solid color-mix(in srgb,currentColor 14%,transparent)}.limits thead th{font-weight:600;font-size:.9em;opacity:.8}.limits td{white-space:nowrap}
.wafab{position:fixed;inset-inline-end:18px;bottom:18px;z-index:50;display:flex;align-items:center;justify-content:center;width:58px;height:58px;border-radius:50%;background:#25d366;color:#fff;box-shadow:0 6px 18px rgba(0,0,0,.25);transition:transform .15s ease}.wafab:hover,.wafab:focus-visible{transform:scale(1.07)}.wafab:focus-visible{outline:3px solid var(--gold);outline-offset:3px}
.wafab::before,.wafab::after{content:"";position:absolute;inset:0;border-radius:50%;background:#25d366;z-index:-1;animation:wafab-ring 2.6s cubic-bezier(.2,.6,.4,1) infinite}.wafab::after{animation-delay:1.3s}
.wafab svg{animation:wafab-nudge 6s ease-in-out 2s infinite;transform-origin:50% 60%}
.wafab-tip{position:absolute;inset-inline-end:68px;top:50%;white-space:nowrap;padding:8px 12px;border-radius:12px;background:var(--paper);color:var(--ink);font-size:14px;font-weight:600;box-shadow:0 4px 14px rgba(0,0,0,.18);pointer-events:none;opacity:0;transform:translate(0,-50%) scale(.9);animation:wafab-tip 10s ease 3s 1 both}
.wafab:hover .wafab-tip,.wafab:focus-visible .wafab-tip{animation:none;opacity:1;transform:translate(0,-50%)}
@keyframes wafab-ring{0%{transform:scale(1);opacity:.55}100%{transform:scale(1.9);opacity:0}}
@keyframes wafab-nudge{0%,84%,100%{transform:rotate(0)}87%{transform:rotate(-14deg)}90%{transform:rotate(12deg)}93%{transform:rotate(-8deg)}96%{transform:rotate(5deg)}}
@keyframes wafab-tip{0%{opacity:0;transform:translate(0,-50%) scale(.9)}6%,90%{opacity:1;transform:translate(0,-50%) scale(1)}100%{opacity:0;transform:translate(0,-50%) scale(.9)}}
@media(prefers-reduced-motion:reduce){.wafab{transition:none}.wafab:hover,.wafab:focus-visible{transform:none}.wafab::before,.wafab::after,.wafab svg{animation:none}.wafab::before,.wafab::after{opacity:0}.wafab-tip{animation:none;opacity:0}}
@media(max-width:700px){.sign>p,.sign>.rule{display:none}
main .does{grid-template-columns:1fr 1fr;gap:10px}main .does li{flex-direction:column;gap:8px;padding:14px}main .does svg{width:34px;height:34px;padding:7px}main .does h3{font-size:16px}main .does p{display:none}
main .ways{grid-auto-flow:column;grid-auto-columns:82%;grid-template-columns:none;gap:16px;overflow-x:auto;scroll-snap-type:x mandatory;margin-inline:-20px;padding:0 20px 12px;scroll-padding-inline:20px;overscroll-behavior-x:contain}main .way{scroll-snap-align:start}main .way h3{font-size:20px;margin-top:16px}}
.wafab.away{opacity:0;visibility:hidden;transform:scale(.6);transition:opacity .2s,transform .2s,visibility 0s .2s}.wafab:not(.away){transition:opacity .2s,transform .15s ease,visibility 0s}@media print{.wafab{display:none}}
.hero-grid{display:grid;gap:40px}@media(min-width:960px){.hero-grid{grid-template-columns:minmax(0,1fr) minmax(260px,310px);column-gap:clamp(56px,7vw,112px);align-items:start;margin-top:8px}}@media(max-width:959px){.hero-copy{display:flex;flex-direction:column}.hero-copy .cta{order:1;margin-bottom:24px}.hero-copy .paidfirst{order:2;margin-top:0}.hero-copy .listed,.hero-copy .local{order:3}}.phone-demo{position:relative;margin:0 auto;width:min(100%,300px);padding-inline-start:28px}.phone{border:9px solid var(--ink);border-radius:38px;overflow:hidden;aspect-ratio:600/1010;background:var(--paper);box-shadow:0 30px 60px -24px color-mix(in srgb,var(--ink) 45%,transparent)}.phone img{display:block;width:100%;height:auto}.wa-alert{position:absolute;inset-inline-start:-36px;inset-inline-end:8px;bottom:20%;display:flex;gap:10px;align-items:flex-start;padding:12px 14px;border-radius:16px;background:var(--paper);border:1px solid var(--line);box-shadow:0 16px 36px -12px color-mix(in srgb,var(--ink) 40%,transparent);font-size:14px;line-height:1.4;color:var(--ink);animation:wa-in .6s cubic-bezier(.2,.8,.2,1) .7s both}.wa-alert p{margin:0}.wa-alert .wa-top{display:flex;justify-content:space-between;gap:8px;font-size:13px;color:var(--slate)}.wa-alert .wa-top strong{color:var(--ink)}.wa-alert b{font-weight:700}.wa-ico{flex:none;display:grid;place-items:center;width:34px;height:34px;border-radius:50%;background:#25d366;color:#fff}.wa-ico svg{width:20px;height:20px}.phone-demo figcaption{margin-top:12px;font-size:13px;color:var(--slate);text-align:center}@keyframes wa-in{from{opacity:0;transform:translateY(14px) scale(.96)}to{opacity:1;transform:none}}@media(prefers-reduced-motion:reduce){.wa-alert{animation:none}}.story .tp-mark{margin:28px 0 0}.end .agentchat{margin-top:20px}
.tp-mark{display:inline-flex;gap:14px;align-items:center;margin:6px 0 22px;padding:14px 20px 14px 16px;border:1px solid var(--gold);border-radius:14px;background:color-mix(in srgb,var(--gold) 10%,var(--paper));max-width:100%}
.tp-mark svg{flex:none;width:34px;height:34px;fill:none;stroke:var(--gold);stroke-width:1.6;stroke-linecap:round;stroke-linejoin:round}
.tp-mark>span{display:grid;gap:3px}.tp-mark strong{font-size:clamp(17px,2.2vw,20px);line-height:1.3;color:var(--ink)}.tp-mark>span>span{font-size:15px;color:var(--slate)}.tp-mark a{color:inherit}
.agentchat{margin:16px 0 0;font-size:16px}.agentchat a{color:var(--ink);font-weight:600;text-decoration:underline;text-underline-offset:3px}.agentchat small{display:block;margin-top:4px;font-size:14px;color:var(--slate)}
.soon{display:inline-block;margin:0 0 14px;font-size:13px;line-height:1;padding:6px 10px;border-radius:99px;border:1px solid var(--gold);color:var(--ink);background:color-mix(in srgb,var(--gold) 12%,transparent)}
.wa-side{display:grid;gap:20px;min-width:0}.wa-side .chat{max-width:none}
.tp-card p{margin:0}.tp-card .wa-cta{margin-top:16px}
.wa-side .fine{margin:0;font-size:13px;color:var(--slate)}
[hidden]{display:none!important}
html,body{overflow-x:clip}
@media(min-width:760px){header.wrap{position:sticky;top:0;z-index:10}
header.wrap::before{content:"";position:absolute;inset:0 calc(50% - 50vw);z-index:-1;background:var(--paper);border-bottom:1px solid var(--line);opacity:0;transition:opacity .25s}
.scrolled header.wrap::before{opacity:1}}
.hero{position:relative;isolation:isolate;overflow-x:clip;padding:clamp(32px,6vw,80px) 0 0}
.hero::before,.end::before{content:"";position:absolute;z-index:-1;pointer-events:none;
background:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='72' height='72'%3E%3Cpath d='M18 18H54V54H18ZM36 10.5L61.5 36L36 61.5L10.5 36ZM36 0V10.5M36 61.5V72M0 36H10.5M61.5 36H72' fill='none' stroke='%23b8892e' stroke-width='1'/%3E%3C/svg%3E")}
.hero::before{inset:-96px 0 auto 0;height:760px;opacity:.34;-webkit-mask-image:radial-gradient(ellipse 62% 78% at 92% 4%,#000 0,transparent 72%);mask-image:radial-gradient(ellipse 62% 78% at 92% 4%,#000 0,transparent 72%)}
.hero::after{content:"";position:absolute;z-index:-1;pointer-events:none;top:-260px;right:-8%;width:min(720px,90vw);aspect-ratio:1;border-radius:50%;
background:radial-gradient(closest-side,color-mix(in srgb,var(--gold) 15%,transparent),transparent);animation:drift 64s ease-in-out infinite alternate}
@keyframes drift{from{transform:translate(0,0)}to{transform:translate(-14%,9%)}}
.sign{display:grid;grid-template-columns:1fr 1px 1fr;column-gap:clamp(32px,4vw,64px);align-items:start;font-size:clamp(30px,3.3vw,48px)}
.sign>h1,.sign>p{margin:0;font-size:inherit;font-weight:600;text-wrap:balance}
.sign .en{line-height:1.08;letter-spacing:-.03em}
.sign .ar{font-size:.9em;line-height:1.4;letter-spacing:0;text-align:right;font-weight:600}
.sign .rule{align-self:stretch;background:var(--gold)}
@media(max-width:760px){.sign{grid-template-columns:1fr;row-gap:20px}.sign .rule{height:2px;width:56px;justify-self:end}}
.how-it{font-size:19px;line-height:1.55;color:var(--slate);max-width:40em;margin:clamp(28px,4vw,44px) 0 28px}
.ways{display:grid;gap:64px;margin-top:clamp(64px,8vw,104px)}
.does{list-style:none;padding:0;margin:32px 0 0;display:grid;gap:14px}@media(min-width:640px){.does{grid-template-columns:1fr 1fr}}@media(min-width:960px){.does{grid-template-columns:repeat(3,1fr)}}.does li{display:flex;gap:14px;align-items:flex-start;padding:18px;border-radius:14px;background:var(--mist)}.does svg{flex:none;width:40px;height:40px;padding:8px;border-radius:10px;background:var(--paper);fill:none;stroke:var(--ink);stroke-width:1.6;stroke-linecap:round;stroke-linejoin:round}.does h3{margin:0 0 2px;font-size:18px;font-weight:600;line-height:1.3}.does p{margin:0;color:var(--slate);font-size:16px}.demos .ways{margin-top:40px}.more{margin:32px 0 0}.page-head{padding-bottom:clamp(32px,4vw,48px)}.page-head+.block{padding-top:clamp(32px,4vw,56px)}.page-head h1{max-width:18em}.way h3{font-size:24px;margin:28px 0 6px}
@media(min-width:760px){.ways{grid-template-columns:repeat(2,1fr);gap:56px 48px}}
.way .shot{width:100%;aspect-ratio:16/10;object-fit:cover;object-position:top;border-radius:14px;transition:transform .35s cubic-bezier(.2,.7,.2,1),box-shadow .35s}
@media(hover:hover){.way:hover .shot{transform:translateY(-6px)}}

.way p{margin:0;color:var(--slate);max-width:28em}
.way ul{list-style:none;padding:0;margin:14px 0 0;display:grid;gap:6px}
.also{margin:64px 0 0;color:var(--slate);border-top:1px solid var(--line);padding-top:24px}
.split{display:grid;gap:48px;align-items:start}@media(min-width:960px){.split{grid-template-columns:1fr 1fr;gap:80px}}
.steps{list-style:none;padding:0;margin:40px 0 0;display:grid;gap:32px;counter-reset:s;position:relative}
.steps::before{content:"";position:absolute;left:17px;top:18px;bottom:18px;width:1px;background:var(--line);transform-origin:top}
.steps li{counter-increment:s;display:grid;grid-template-columns:36px 1fr;gap:18px;position:relative}
.steps li::before{content:counter(s);width:36px;height:36px;border-radius:50%;border:1px solid var(--line);background:var(--paper);display:grid;place-items:center;font-size:16px;font-weight:600;line-height:1;color:var(--ink)}
.steps h3{font-size:20px;margin:4px 0 4px}.steps p{margin:0;color:var(--slate)}
.rec{margin:0;max-width:420px;width:100%;justify-self:center}
.rec video{display:block;width:100%;height:auto;aspect-ratio:3/4;border:1px solid var(--line);border-radius:12px;background:var(--paper)}
.rec figcaption{font-size:14px;color:var(--slate);margin-top:12px}
.steps li::before{transition:background .3s,color .3s,border-color .3s}
.steps li.on::before{background:var(--ink);border-color:var(--ink);color:var(--paper)}
.chat{margin:0;background:var(--paper);border:1px solid var(--line);border-radius:12px;padding:24px;display:flex;flex-direction:column;gap:14px;font-size:16px;max-width:540px}
.chat .me{align-self:flex-end;max-width:82%;background:var(--mist);border-radius:18px;padding:10px 16px;margin:0}
.band .chat .me{background:color-mix(in srgb,var(--mist) 60%,var(--line))}
.chat .me[lang=ar]{direction:rtl}
.chat .used{font-size:14px;color:var(--slate);margin:6px 0 -8px}
.chat .reply{margin:0;max-width:92%}
.chat .reply u{text-decoration-color:var(--gold);text-decoration-thickness:2px;text-underline-offset:4px}
.chat figcaption{font-size:14px;color:var(--slate);border-top:1px solid var(--line);padding-top:12px;margin-top:4px}
.relay{display:grid;gap:40px;margin-top:40px;align-items:start}
@media(min-width:960px){.relay{grid-template-columns:minmax(0,540px) 1fr;gap:80px}}
.lands{display:grid;gap:16px;max-width:460px}
.lands .lab{margin:0;font-weight:500}
.card{background:var(--paper);border:1px solid var(--line);border-radius:12px;padding:18px 20px;font-size:16px}
.card .from{display:block;font-size:14px;color:var(--slate);margin-bottom:4px}
.card p{margin:0}
.slot{display:grid;grid-template-columns:auto 1fr auto;gap:4px 16px;align-items:start;border-left:3px solid var(--gold);border-radius:4px 12px 12px 4px}
.slot .t{font-weight:600;font-variant-numeric:tabular-nums}.slot .who{color:var(--slate);font-size:15px;grid-column:2}
.tag{font-size:13px;line-height:1;padding:5px 9px;border-radius:99px;border:1px solid var(--line);color:var(--slate);white-space:nowrap}
.lands .fine{margin:4px 0 0;color:var(--slate);font-size:15px}
.chans{display:grid;gap:16px;margin-top:40px}@media(min-width:900px){.chans{grid-template-columns:repeat(3,1fr);gap:24px}}
.chan{border:1px solid var(--line);border-radius:12px;padding:24px;background:var(--paper)}
.chan h3{font-size:20px}
.chan dl{margin:14px 0 0;display:grid;gap:14px}
.chan dt{font-size:14px;font-weight:500;color:var(--slate)}.chan dd{margin:2px 0 0}
.chan .next{border-top:1px dashed var(--line);padding-top:14px}.chan .next dd{color:var(--slate)}
.join{display:none}
@media(min-width:900px){.join{display:grid;grid-template-columns:repeat(3,1fr);column-gap:24px;height:72px;position:relative}
.join i{justify-self:center;width:1px;height:36px;background:var(--line);transform-origin:top}
.join b{position:absolute;top:36px;left:calc((100% - 48px)/6);right:calc((100% - 48px)/6);height:1px;background:var(--line);transform-origin:center}
.join u{position:absolute;top:36px;left:50%;width:1px;height:36px;background:var(--line);transform-origin:top}
.join u::after{content:"";position:absolute;bottom:-4px;left:-4px;width:9px;height:9px;border-radius:50%;background:var(--gold)}}
.panel-head{margin-top:56px}@media(min-width:900px){.panel-head{margin-top:20px;text-align:center}.panel-head .sub{margin-inline:auto}}
.panel-head h3{font-size:clamp(24px,2.4vw,30px);letter-spacing:-.02em}
.panel-shot{margin:40px 0 0}.panel-shot img{border-radius:12px;border:1px solid var(--line);width:100%;box-shadow:var(--shot-shadow)}
.panel-shot figcaption{font-size:15px;color:var(--slate);margin-top:12px;max-width:48em}
.tabs{display:none;gap:8px;margin-top:32px;overflow-x:auto;padding:4px 20px 6px;margin-inline:-20px;scrollbar-width:none}.tabs::-webkit-scrollbar{display:none}
.tabbed .tabs{display:flex}
.tabs button{flex:none;font:inherit;font-size:16px;font-weight:500;min-height:44px;padding:8px 16px;border-radius:99px;border:1px solid var(--line);background:transparent;color:var(--slate);cursor:pointer;transition:background .2s,color .2s,border-color .2s}
.tabs button:hover{color:var(--ink);border-color:var(--slate)}
.tabs button[aria-selected=true]{background:var(--ink);color:var(--on-ink);border-color:var(--ink)}
.trade{display:grid;gap:32px;margin-top:40px;align-items:start}
.trade+.trade{border-top:1px solid var(--line);padding-top:40px}.tabbed .trade+.trade{border-top:0;padding-top:0}
@media(min-width:900px){.trade{grid-template-columns:minmax(0,1.1fr) minmax(0,1fr);gap:56px}}
.trade .shot{width:100%;aspect-ratio:16/10;object-fit:cover;object-position:top;border-radius:14px}

.trade h3{font-size:26px}.tabbed .trade h3{position:absolute;left:-9999px}
.trade .cols{display:grid;gap:28px}@media(min-width:640px){.trade .cols{grid-template-columns:1fr 1fr;gap:36px}}
.trade h4{margin:0;font-size:15px;font-weight:500;color:var(--slate)}
.trade ul{list-style:none;padding:0;margin:10px 0 0}
.trade li{padding:13px 0;border-top:1px solid var(--line)}
.trade .go{margin:28px 0 0;display:flex;gap:10px 24px;flex-wrap:wrap}
.tabbed .trade:not([hidden]){animation:tabin .35s cubic-bezier(.2,.7,.2,1)}
@keyframes tabin{from{opacity:0;transform:translateY(8px)}}
.paidfirst{margin:-8px 0 28px;padding:14px 18px;border-inline-start:3px solid var(--gold);background:color-mix(in srgb,var(--gold) 9%,transparent);border-radius:4px 10px 10px 4px;color:var(--slate);font-size:17px;line-height:1.55;max-width:44em}[dir=rtl] .paidfirst{border-radius:10px 4px 4px 10px}.listed{margin:20px 0 0;font-size:16px;color:var(--slate)}.listed a{color:var(--ink);font-weight:600;text-decoration:underline;text-underline-offset:3px}.listed+.local{margin-top:14px}.local{list-style:none;padding:0;margin:24px 0 0;display:flex;flex-wrap:wrap;gap:8px}.local li{padding:6px 12px;border:1px solid var(--line);border-radius:999px;font-size:15px;color:var(--ink);background:var(--paper)}.moments{list-style:none;padding:0;margin:32px 0 0;display:grid;gap:14px}@media(min-width:760px){.moments{grid-template-columns:repeat(3,1fr)}}.moments li{padding:20px;border-radius:14px;background:var(--mist)}.moments .when{display:block;font-size:13px;font-weight:600;letter-spacing:.06em;text-transform:uppercase;color:var(--gold);margin-bottom:6px}[dir=rtl] .moments .when{letter-spacing:0}.moments p{margin:0;font-size:17px;line-height:1.55;color:var(--ink)}.story .trust{margin:24px 0 0;color:var(--slate);font-size:15px}.paidfirst strong{display:block;color:var(--ink);font-size:clamp(20px,2vw,24px);font-weight:600;letter-spacing:-.01em;margin-bottom:2px}
.workapp{padding:clamp(48px,6vw,72px) 0}.workapp .sub{font-size:17px}
.wk{display:grid;gap:40px;margin-top:40px;align-items:start}@media(min-width:960px){.wk{grid-template-columns:minmax(0,420px) 1fr;gap:72px}}
.queue{margin:0;background:var(--mist);border-radius:12px;padding:20px;display:grid;gap:8px;font-size:15px;min-width:0}
.queue .qh{margin:0 0 6px;display:flex;justify-content:space-between;gap:12px;flex-wrap:wrap;font-weight:600}
.queue .dim{color:var(--slate);font-weight:400}
.qrow{display:grid;grid-template-columns:auto 1fr auto;gap:14px;align-items:center;background:var(--paper);border-radius:8px;padding:10px 14px;border-inline-start:3px solid transparent}
.qrow.now{border-inline-start-color:var(--gold)}.qrow .tag{background:var(--paper)}
.qn{font-weight:600;font-variant-numeric:tabular-nums;min-width:2ch}
.uses{list-style:none;padding:0;margin:28px 0 0;display:grid;gap:20px}@media(min-width:640px){.uses{grid-template-columns:1fr 1fr;gap:28px}}@media(min-width:1000px){.uses{grid-template-columns:repeat(4,1fr)}}
.uses li{border-top:1px solid var(--ink);padding-top:12px}.uses h3{margin:0 0 4px;font-size:17px;font-weight:600;line-height:1.3}.uses p{margin:0;color:var(--slate);font-size:16px}
.wkprice{margin:28px 0 0;padding:20px 24px;border-inline-start:3px solid var(--gold);background:var(--mist);border-radius:4px 12px 12px 4px;display:flex;flex-wrap:wrap;gap:16px 32px;align-items:center;justify-content:space-between}
[dir=rtl] .wkprice{border-radius:12px 4px 4px 12px}
.wkprice p{margin:0;max-width:44em;color:var(--slate)}.wkprice strong{display:block;color:var(--ink);font-size:19px;font-weight:600;margin-bottom:2px}
.prices{display:grid;gap:16px;margin-top:40px}@media(min-width:900px){.prices{grid-template-columns:repeat(3,1fr);gap:24px}}
.plan{padding:28px;border:2px solid transparent;border-radius:12px;display:flex;flex-direction:column}
.plan.pick{border-color:var(--gold);background:var(--paper)}
.plan .pop{display:inline-block;font-size:12px;font-weight:600;line-height:1;padding:6px 10px;border-radius:99px;background:var(--ink);color:#fff;vertical-align:middle;margin-inline-start:6px;letter-spacing:0}
@media(max-width:899px){.plan{border-color:var(--line)}.plan.pick{border-color:var(--gold)}}
.plan h3{font-size:22px}.plan .for{color:var(--slate);font-size:16px;margin:4px 0 0}
.amount{font-size:40px;font-weight:600;letter-spacing:-.02em;margin:20px 0 0;line-height:1.1}.amount span{font-size:16px;font-weight:400;color:var(--slate);letter-spacing:0}
.plan ul{padding:0;margin:20px 0 28px;list-style:none;display:grid;gap:8px;font-size:16px}
.plan .btn{margin-top:auto}.note{color:var(--slate);font-size:16px;margin:32px 0 0;max-width:48em}
.nocredit{margin:28px 0 0;padding:20px 24px;border-radius:12px;background:var(--ink);color:var(--on-ink);font-size:18px;line-height:1.55;max-width:none}.nocredit strong{display:block;font-size:clamp(22px,2.2vw,28px);font-weight:600;letter-spacing:-.02em;line-height:1.2;margin-bottom:6px;color:var(--on-ink)}
.never{list-style:none;padding:0;margin:14px 0 0;display:grid;gap:12px}@media(min-width:900px){.never{grid-template-columns:repeat(3,1fr);gap:24px}}
.never li{border-top:2px solid var(--gold);padding-top:12px;color:var(--slate);font-size:16px;line-height:1.5}.never strong{display:block;color:var(--ink);font-size:18px;font-weight:600;margin-bottom:2px}
.prices{margin-top:28px!important}
.sum{margin:32px 0 0;padding:20px 24px;border-left:3px solid var(--gold);background:var(--paper);border-radius:4px 12px 12px 4px;max-width:48em}
.sum b{font-weight:600}
.note+.note,.sum+.note{margin-top:16px}
.faq{max-width:820px;margin-top:32px;border-bottom:1px solid var(--line)}
.faq details{border-top:1px solid var(--line)}
.faq summary{cursor:pointer;font-weight:500;font-size:19px;padding:18px 0;list-style:none;display:flex;justify-content:space-between;gap:16px}
.faq summary::-webkit-details-marker{display:none}
.faq summary::after{content:"+";color:var(--slate);font-weight:400}.faq details[open] summary::after{content:"\2212"}
.faq p{margin:0 0 20px;color:var(--slate);max-width:44em}
.end{position:relative;isolation:isolate}
.end::before{inset:0;opacity:.3;-webkit-mask-image:radial-gradient(ellipse 55% 110% at 100% 100%,#000 0,transparent 70%);mask-image:radial-gradient(ellipse 55% 110% at 100% 100%,#000 0,transparent 70%)}
.end .cta{margin-top:28px}
.js [data-r]{opacity:0;transform:translateY(12px)}
.js [data-r].in{opacity:1;transform:none;transition:opacity .55s cubic-bezier(.2,.7,.2,1),transform .55s cubic-bezier(.2,.7,.2,1);transition-delay:calc(var(--i,0)*70ms)}
.js [data-seq]>*{opacity:0;transform:translateY(8px)}
.js [data-seq]>.in{opacity:1;transform:none;transition:opacity .4s ease-out,transform .4s cubic-bezier(.2,.7,.2,1)}
.js .steps::before{transform:scaleY(0)}.js .steps.in::before{transform:none;transition:transform 1.1s cubic-bezier(.4,0,.2,1) .15s}
.js .join i,.js .join u{transform:scaleY(0)}.js .join b{transform:scaleX(0)}.js .join u::after{opacity:0}
.js .join.in i,.js .join.in b,.js .join.in u{transform:none;transition:transform .45s cubic-bezier(.4,0,.2,1)}
.js .join.in b{transition-delay:.4s}.js .join.in u{transition-delay:.8s}.js .join.in u::after{opacity:1;transition:opacity .3s 1.2s}
.js .now,.js .now *{transition:none!important}
@media(prefers-reduced-motion:reduce){.hero::after{animation:none}.way .shot,.tabs button,header.wrap::before{transition:none}.tabbed .trade:not([hidden]){animation:none}.way:hover .shot{transform:none}}
</style><script>(function(){var h=document.documentElement;if("IntersectionObserver" in window&&!matchMedia("(prefers-reduced-motion: reduce)").matches){h.classList.add("js");setTimeout(function(){if(!window.__rv)h.classList.remove("js")},3000)}})()</script>{{end}}

{{define "landing-js"}}<script>(function(){var d=document,h=d.documentElement;window.__rv=1;
var fab=d.querySelector(".wafab"),hc=d.querySelector(".hero-copy");
if(fab&&hc&&"IntersectionObserver" in window&&matchMedia("(max-width: 700px)").matches)new IntersectionObserver(function(es){fab.classList.toggle("away",es[0].isIntersecting)}).observe(hc);
var tabs=[].slice.call(d.querySelectorAll("[role=tab]"));
function pick(t,f){tabs.forEach(function(x){var s=x===t;x.setAttribute("aria-selected",s?"true":"false");x.tabIndex=s?0:-1;d.getElementById(x.getAttribute("aria-controls")).hidden=!s});if(f){t.focus();t.scrollIntoView({block:"nearest",inline:"center"})}}
tabs.forEach(function(t,i){t.addEventListener("click",function(){pick(t)});t.addEventListener("keydown",function(e){var n=tabs.length,r=h.dir==="rtl",j=e.key===(r?"ArrowLeft":"ArrowRight")?(i+1)%n:e.key===(r?"ArrowRight":"ArrowLeft")?(i+n-1)%n:e.key==="Home"?0:e.key==="End"?n-1:-1;if(j>=0){e.preventDefault();pick(tabs[j],true)}})});
if(tabs.length){d.getElementById("trades").classList.add("tabbed");pick(tabs[0])}
function sc(){h.classList.toggle("scrolled",window.scrollY>8)}sc();addEventListener("scroll",sc,{passive:true});
[].forEach.call(d.querySelectorAll("video[data-rec]"),function(v){var l=v.getAttribute("data-rec").split(" "),k=0,st=v.closest(".split").querySelectorAll(".steps li");
function mark(){[].forEach.call(st,function(x,j){x.classList.toggle("on",j==+l[k+1])})}
if(matchMedia("(prefers-reduced-motion: reduce)").matches){v.removeAttribute("autoplay");v.controls=true;v.src=l[0];return}
v.loop=false;mark();v.addEventListener("ended",function(){k=(k+2)%l.length;v.src=l[k];mark();v.play()});
function load(){v.src=l[0];v.play().catch(function(){})}
if(!("IntersectionObserver" in window)){load();return}
var vo=new IntersectionObserver(function(es){if(es[0].isIntersecting){vo.disconnect();load()}},{rootMargin:"300px 0px"});vo.observe(v)});
if(!h.classList.contains("js"))return;
var first=true,io=new IntersectionObserver(function(es){var n=0;es.forEach(function(e){if(!e.isIntersecting)return;var t=e.target;io.unobserve(t);
if(t.hasAttribute("data-seq")){[].forEach.call(t.children,function(c,i){setTimeout(function(){c.classList.add("in")},first?0:200+i*520)});if(first)t.classList.add("now");return}
if(first)t.classList.add("now");else t.style.setProperty("--i",Math.min(n++,5));t.classList.add("in")});first=false},{rootMargin:"0px 0px -8% 0px",threshold:.12});
[].forEach.call(d.querySelectorAll("[data-r],[data-w],[data-seq]"),function(x){io.observe(x)})})()</script>{{end}}

{{define "features"}}{{template "lhead" "Renoxium features: AI assistants, one panel, templates and work apps"}}{{template "landing-css"}}<link rel="alternate" hreflang="en" href="{{.Base}}/features"><link rel="alternate" hreflang="ar" href="{{.Base}}/ar/features">{{template "og" .Base}}</head><body>
{{template "nav" "features"}}
<main id="main">
<section class="hero page-head" aria-labelledby="hero-h"><div class="wrap">
<h1 id="hero-h">Everything Renoxium does</h1>
<p class="how-it">Your website, your customers' AI assistants and WhatsApp, all in one panel.</p>
<div class="cta"><a class="btn" href="/signup">Create your account</a><a class="btn line" href="/templates">Try a demo</a></div>
</div></section>

<section class="block band" aria-labelledby="ai-h"><div class="wrap">
<div data-r><h2 id="ai-h">Your customers can ask their own AI assistant</h2>
<p class="sub">Your site answers ChatGPT and Claude with your real prices and free times, and sends customers to book or pay.</p></div>
<div class="relay">
<figure class="chat" data-seq>
<p class="me">Can I get a haircut at Lamsa Beauty Lounge tomorrow after 5?</p>
<p class="used">Used Lamsa Beauty Lounge</p>
<p class="reply">Yes. Tomorrow Layla is free at 17:30 and 18:15, and Priya at 19:00. A haircut and blow-dry takes an hour and costs AED 150; a AED 50 deposit holds your time. <u>Book with Layla at Lamsa</u></p>
<figcaption>Example: a customer asks ChatGPT, then books on the salon's site.</figcaption></figure>
<div class="lands" data-seq>
<p class="lab">What reaches you a minute later</p>
<div class="card"><span class="from">WhatsApp message to the owner</span><p>New booking: Haircut and blow-dry, tomorrow 18:15 with Layla. Sara A., deposit AED 50 paid by card.</p></div>
<div class="card slot"><span class="t">18:15</span><span>Haircut and blow-dry</span><span class="tag">Confirmed</span><span class="who">Sara A. · Layla's lane in your calendar</span></div>
<p class="fine">Same when she books from your site or your Instagram bio.</p>
</div></div>
</div></section>

<section class="block" aria-labelledby="chan-h"><div class="wrap">
<div data-r><h2 id="chan-h">One place behind every channel</h2>
<p class="sub">Website, AI assistants or WhatsApp: every order lands in one panel.</p></div>
<div class="chans">
<article class="chan" data-r><h3>Your website</h3><dl><div><dt>Today</dt><dd>Customers order, book and pay.</dd></div></dl></article>
<article class="chan" data-r><h3>Customers' AI assistants</h3><dl><div><dt>Today</dt><dd>They find your prices and free times.</dd></div><div class="next"><dt>Coming next</dt><dd>Booking inside the chat.</dd></div></dl></article>
<article class="chan" data-r><h3>WhatsApp</h3><dl><div><dt>Today</dt><dd>Sign-in codes and order alerts.</dd></div><div class="next"><dt>{{if .AgentOn}}Now{{else}}Coming next{{end}}</dt><dd>An AI agent that answers and takes orders on your own number. {{if .AgentOn}}<a href="/pricing#agent">From AED {{.AgentFrom}} a month</a>{{else}}<a href="/#whatsapp-agent">How it will work</a>{{end}}</dd></div></dl></article>
</div>
<div class="join" data-w aria-hidden="true"><i></i><i></i><i></i><b></b><u></u></div>
<div class="panel-head" data-r><h3 id="panel-h">Every order and booking in one panel</h3>
<p class="sub">Change a price or a photo yourself, or ask your assistant.</p></div>
<figure class="panel-shot" data-r><img src="{{.Calendar.Src}}" width="{{.Calendar.W}}" height="{{.Calendar.H}}" alt="{{.Calendar.Alt}}" loading="lazy">
<figcaption>The salon demo's calendar. <a href="/templates/booking-uae/admin">Open the demo's panel</a> (read-only).</figcaption></figure>
</div></section>

<section class="block band" aria-labelledby="trade-h"><div class="wrap" id="trades">
<div data-r><h2 id="trade-h">Made for your kind of business</h2>
<p class="sub">Complete, working sites. Change the names, prices and photos.</p></div>
<div class="tabs" role="tablist" aria-label="Kinds of business">{{range .Trades}}<button type="button" role="tab" id="tab-{{.ID}}" aria-controls="trade-{{.ID}}" aria-selected="false">{{.Tab}}</button>{{end}}</div>
{{range .Trades}}<div class="trade" role="tabpanel" id="trade-{{.ID}}" aria-labelledby="tab-{{.ID}}">
{{template "shot" .}}
<div><h3>{{.Tab}}</h3><div class="cols">
<div><h4>Your customers</h4><ul>{{range .Customers}}<li>{{.}}</li>{{end}}</ul></div>
<div><h4>You</h4><ul>{{range .Owner}}<li>{{.}}</li>{{end}}</ul></div></div>
<p class="go"><a href="{{.DemoURL}}">Try the demo as a customer</a><a href="{{.AdminURL}}">See the owner's panel</a></p></div>
</div>{{end}}
</div></section>

<section class="block workapp" id="work" aria-labelledby="work-h"><div class="wrap">
<div data-r><h2 id="work-h">Not selling online? Run your work on it</h2>
<p class="sub">Clinic queue, staff attendance, customer list, members' portal.</p></div>
<ul class="uses">
<li data-r><h3>Clinic queue</h3><p>Patients take a number and see their turn.</p></li>
<li data-r><h3>Staff attendance</h3><p>Check in and out by phone; hours per month.</p></li>
<li data-r><h3>Customer list</h3><p>Customers and follow-ups, with reminders.</p></li>
<li data-r><h3>Members' portal</h3><p>Members see their plan, renewal and notices.</p></li>
</ul>
<div class="wkprice" data-r><p><strong>A work app: AED {{.WorkPrice}} a month per app, {{.WorkUsers}} staff included.</strong> Each extra: AED {{.SeatPrice}} a month. Card payments, if it takes any: {{.Fee}}%, as in a shop.</p><a class="btn line" href="/templates#clinic-queue-uae">Try the clinic queue</a></div>
</div></section>

{{template "page-end" "en"}}
</main>
{{template "footer" .Legal}}
{{template "landing-js"}}
</body></html>{{end}}

{{define "pricing"}}{{template "lhead" "Renoxium pricing: no credits, pay by what each app does"}}{{template "landing-css"}}<link rel="alternate" hreflang="en" href="{{.Base}}/pricing"><link rel="alternate" hreflang="ar" href="{{.Base}}/ar/pricing">{{template "og" .Base}}</head><body>
{{template "nav" "pricing"}}
<main id="main">
<section class="hero page-head" aria-labelledby="hero-h"><div class="wrap">
<h1 id="hero-h">Pricing</h1>
<p class="how-it">Pay by what each app does. No credits, no limit on changes.</p>
</div></section>

<section class="block band" id="plans" aria-label="Plans"><div class="wrap">
<p class="nocredit" data-r><strong>No credits. No limit on changes.</strong> Change it as often as you like.</p>
<ul class="never" data-r><li><strong>Never paused for credits.</strong> Nothing to run out.</li>
<li><strong>Public from day one.</strong> Anyone can open your site.</li>
<li><strong>No Renoxium branding.</strong> Your name only.</li></ul>
<div class="prices" style="grid-template-columns:repeat(auto-fit,minmax(min(100%,15em),1fr))">
<div class="plan" data-r><h3>Simple site</h3><p class="for">A profile, a menu or a portfolio</p><p class="amount">Free</p><ul><li>Pages and photos</li><li>At yourname.renoxium.app</li><li>No forms, admin panel or sign-in: a contact or booking form, or anything you edit from the panel, makes it a shop or a work app</li></ul><a class="btn line" href="/signup">Create your account</a></div>
<div class="plan pick" data-r><h3>Shop</h3><p class="for">Takes payments from customers</p><p class="amount">AED 0 <span>+ {{.Fee}}% of card payments</span></p><ul><li>Orders, bookings and an admin panel</li><li>On AED 1,000 of card sales Renoxium takes AED {{.FeeOn1k}}</li><li>Your own web address, {{.ShopStaff}} staff or editors</li></ul><a class="btn" href="/signup">Create your account</a></div>
<div class="plan" data-r><h3>Work app</h3><p class="for">Customer list, queue, attendance, portal</p><p class="amount">AED {{.WorkPrice}} <span>an app, a month</span></p><ul><li>No payments from customers</li><li>Or a shop paid only in cash</li><li>Card payments, if it takes any: {{.Fee}}%, as in a shop</li><li>Your own web address, {{.WorkUsers}} staff or editors; up to {{.WorkMaxUsers}} at AED {{.SeatPrice}} a month each, charged from the day you add them</li></ul><a class="btn line" href="/signup">Create your account</a></div>
<div class="plan" data-r><h3>Larger businesses</h3><p class="for">Many staff, branches or brands</p><p class="amount">By agreement</p><ul><li>A price agreed with Renoxium</li><li>Higher limits where you need them</li></ul><a class="btn line" href="/support">Contact Renoxium</a></div>
</div>
<p class="note" id="app-limit"><strong>Up to 3 apps on a free account, drafts included; save a card for up to 50. Saving a card charges nothing.</strong></p>
<p class="note" id="card-fees">Stripe charges its own fee on every card payment, paid by you to Stripe: in the UAE about 2.9% + AED 1, more for cards from abroad or in another currency, plus VAT if you have not given Stripe a VAT number. Example: on an AED 100 order, Stripe keeps about AED 3.90 and Renoxium AED 2. Renoxium's {{.Fee}}% is of the full amount the customer pays by card, delivery and VAT included, and of each renewal of a customer subscription. Refund a payment from Renoxium and our {{.Fee}}% comes back in proportion; Stripe keeps its own fee. Renoxium is not registered for VAT: no VAT is charged on its prices.</p>
<div class="scroll" id="limits" data-r><table class="limits"><caption>Limits of each account</caption><thead><tr><th scope="col"></th><th scope="col">Free account</th><th scope="col">Member</th></tr></thead><tbody>
<tr><th scope="row">Emails from your apps, a day</th><td>{{.Lim.Emails.Free}}</td><td>{{.Lim.Emails.Member}}</td></tr>
<tr><th scope="row">Photo storage</th><td>{{.Lim.Storage.Free}}</td><td>{{.Lim.Storage.Member}}</td></tr>
<tr><th scope="row">Visitors on a live page at once</th><td>{{.Lim.Live.Free}}</td><td>{{.Lim.Live.Member}}</td></tr>
<tr><th scope="row">Calls to other services, a month</th><td>{{.Lim.Fetch.Free}}</td><td>{{.Lim.Fetch.Member}}</td></tr>
<tr><th scope="row">WhatsApp sign-in codes, a month</th><td>{{.Lim.WA.Free}}</td><td>{{.Lim.WA.Member}}</td></tr>
</tbody></table></div>
<p class="note">A member account has a card saved (saving one charges nothing), a paid work app, or a shop whose Stripe takes card payments. Claude's free plan is enough.</p></div></section>

<section class="block" id="agent" aria-labelledby="agent-h"><div class="wrap">
<div data-r>{{if not .AgentOn}}<p class="soon">Coming soon</p>{{end}}<h2 id="agent-h">WhatsApp AI agent</h2><p class="sub">It answers your customers on your own WhatsApp number, from your live site, and takes the order or booking. One monthly price with the AI included: no seats, no AI credits.{{if .AgentOn}} {{.AgentTrialDays}} days free.{{end}}</p></div>
<div class="prices" style="grid-template-columns:repeat(auto-fit,minmax(min(100%,15em),1fr))">
{{range .AgentPlans}}<div class="plan{{if .Popular}} pick{{end}}" data-r><h3>{{.Name}}{{if .Popular}} <span class="pop">Most popular</span>{{end}}</h3><p class="for">{{.Who}}</p><p class="amount">AED {{.PriceText}} <span>a month</span></p><ul><li><strong>{{.RepliesText}} replies a month</strong></li>{{range .Features}}<li>{{.}}</li>{{end}}</ul>{{if $.AgentOn}}<a class="btn{{if not .Popular}} line{{end}}" href="/account/whatsapp/agent">Start {{$.AgentTrialDays}} days free</a>{{end}}</div>
{{end}}</div>
<p class="note">Meta bills its WhatsApp message fees to you directly, at cost; your first 1,000 replies each month are free from Meta. When a month's replies run out, the agent pauses and new chats wait in your inbox. We can set it up for you for AED {{.AgentSetup}} once: <a href="/support">write to us</a>.</p></div></section>

<section class="block" aria-labelledby="faq-h"><div class="wrap"><h2 id="faq-h" data-r>Questions owners ask</h2><div class="faq" data-r>
<details><summary>Do I need to know anything technical?</summary><p>No. You describe your business in your own words, in English or Arabic. The assistant does the building and testing, and you check a private copy of your site before it goes live.</p></details>
<details><summary>Which AI assistant do I need?</summary><p>ChatGPT or Claude, with your own account. Renoxium is listed in the plugin directories of both, so you install it from there; no developer mode is needed. On Claude's free plan you can also add Renoxium as its one custom connector. You add Renoxium once; the <a href="/connect">connect page</a> shows the steps.</p></details>
<details><summary>How many apps can I have?</summary><p>Up to 3 on a free account. Save a card on your Plan and billing page for up to 50: saving a card charges nothing, and each app is still paid for as Pricing shows. If you remove the card later, your apps keep running; you just cannot add a new one beyond 3.</p></details>
<details><summary>Are there credits, or a limit on changes?</summary><p>No. Renoxium has no credits. Ask your assistant to build, change and test your site as often as you like, on every plan. What you pay depends on what each app does: see Pricing.</p></details>
<details><summary>I already talk to customers on WhatsApp and Instagram. Where does the site fit?</summary><p>Keep chatting with them there. Share your site's link in your bio and your replies: the site and its AI-assistant tools take the order, the payment and the booking and put them in your panel and schedule, so nothing gets lost in a chat.</p></details>
<details><summary>Can my customers use ChatGPT or Claude to order?</summary><p>They can add your business to ChatGPT or Claude and ask about your products, prices and free times. To book or pay, the assistant sends them to the right page of your site.</p></details>
<details><summary>What if the assistant makes a mistake?</summary><p>Changes always go to a private preview first, and only you can publish. If something slips through, roll back to an earlier version from your panel; live data is backed up before every publish.</p></details>
<details><summary>Do I need Stripe?</summary><p>For a shop, yes, or Ziina: a shop goes live once one of them can take its card payments. Card payments go straight to your own account, and Renoxium takes {{.Fee}}% of each. A shop paid only in cash or by bank transfer needs neither and is a work app, AED {{.WorkPrice}} a month.</p></details>
<details><summary>Can I use my own domain?</summary><p>Yes, for shops and work apps, for example www.yourshop.ae. A free simple site lives at yourname.renoxium.app.</p></details>
<details><summary>Who owns the customers and orders?</summary><p>You do. Download any list as a CSV file for Excel or Google Sheets from your panel, or the whole app at once, at any time; or delete your account and all of its data.</p></details>
</div></div></section>

{{template "page-end" "en"}}
</main>
{{template "footer" .Legal}}
{{template "landing-js"}}
</body></html>{{end}}

{{define "page-end"}}{{if eq . "ar"}}<section class="block end" aria-labelledby="end-h"><div class="wrap" data-r>
<h2 id="end-h">جرّب نسخة تجريبية قبل التسجيل</h2><p class="sub">اطلب أو احجز أو اطلب عرض سعر، ثم شاهد لوحة صاحب النشاط.</p>
<div class="cta"><a class="btn" href="/templates">جرّب نسخة تجريبية</a><a class="btn line" href="/signup">أنشئ حسابك</a></div></div></section>{{else}}<section class="block end" aria-labelledby="end-h"><div class="wrap" data-r>
<h2 id="end-h">Try a demo before you sign up</h2><p class="sub">Order, book or ask for a quote, then see the owner's panel.</p>
<div class="cta"><a class="btn" href="/templates">Try a demo</a><a class="btn line" href="/signup">Create your account</a></div></div></section>{{end}}{{end}}

{{define "arhead"}}<!doctype html><html lang="ar" dir="rtl"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title><meta name="description" content="متجر إلكتروني وحجوزات وطلبات واتساب في الإمارات على موقعك الخاص، مع الدفع بالبطاقة. يُبنى بوصف نشاطك لـ ChatGPT أو Claude.">
{{template "lcommon"}}{{template "landing-css"}}<style>
h1,h2,h3,h4,.amount{letter-spacing:0}h2{line-height:1.4}h3{line-height:1.5}
.sign .en{font-size:.82em;line-height:1.15;text-align:left;font-weight:600}
.sign .ar{font-size:1em;line-height:1.45}
.hero::before{-webkit-mask-image:radial-gradient(ellipse 62% 78% at 8% 4%,#000 0,transparent 72%);mask-image:radial-gradient(ellipse 62% 78% at 8% 4%,#000 0,transparent 72%)}
.hero::after{right:auto;left:-8%;animation-name:drift-r}
@keyframes drift-r{from{transform:translate(0,0)}to{transform:translate(14%,9%)}}
.end::before{-webkit-mask-image:radial-gradient(ellipse 55% 110% at 0 100%,#000 0,transparent 70%);mask-image:radial-gradient(ellipse 55% 110% at 0 100%,#000 0,transparent 70%)}
.steps::before{left:auto;right:17px}
.slot,.sum{border-left:0;border-right:3px solid var(--gold);border-radius:12px 4px 4px 12px}
.spec .lanes span{border-left:0;border-right:3px solid var(--gold);border-radius:6px 3px 3px 6px}
.skip{left:auto;right:-9999px}.skip:focus{right:16px}
.tabbed .trade h3{left:auto;right:-9999px}
.amount{font-size:36px}
</style>
<link rel="alternate" hreflang="en" href="{{.Base}}{{.Path}}"><link rel="alternate" hreflang="ar" href="{{.Base}}{{.ARPath}}"><link rel="alternate" hreflang="x-default" href="{{.Base}}{{.Path}}">
<meta property="og:type" content="website"><meta property="og:site_name" content="Renoxium"><meta property="og:locale" content="ar_AE"><meta property="og:locale:alternate" content="en_AE"><meta property="og:title" content="Renoxium: الطلبات والحجوزات والمدفوعات على موقعك">
<meta property="og:description" content="متجر إلكتروني وحجوزات وطلبات واتساب في الإمارات على موقعك الخاص، مع الدفع بالبطاقة. يُبنى بوصف نشاطك لـ ChatGPT أو Claude.">
<meta property="og:image" content="{{.Base}}/og-image.png"><meta property="og:image:width" content="1200"><meta property="og:image:height" content="630"><meta name="twitter:card" content="summary_large_image">
<meta name="twitter:title" content="Renoxium: الطلبات والحجوزات والمدفوعات على موقعك"><meta name="twitter:description" content="متجر إلكتروني وحجوزات وطلبات واتساب في الإمارات على موقعك الخاص، مع الدفع بالبطاقة. يُبنى بوصف نشاطك لـ ChatGPT أو Claude."><meta name="twitter:image" content="{{.Base}}/og-image.png"></head><body>
<a class="skip" href="#main">انتقل إلى المحتوى</a><header class="wrap"><nav class="top" aria-label="القائمة الرئيسية"><a class="logo" href="/ar" aria-label="الصفحة الرئيسية لـ Renoxium" dir="ltr">{{template "brandlogo"}}</a><div class="links">
<a class="wide" href="/templates">القوالب</a><a class="wide" href="/ar/features"{{if eq .Page "features"}} aria-current="page"{{end}}>المزايا</a><a href="/ar/pricing"{{if eq .Page "pricing"}} aria-current="page"{{end}}>الأسعار</a><a class="wide" href="/connect">الربط</a><a href="{{.Path}}" lang="en" dir="ltr">English</a><a href="/login" data-out>تسجيل الدخول</a><a class="btn sm" href="/signup" data-out>ابدأ مجاناً</a><a class="btn sm" href="/" data-in hidden>لوحة التحكم</a></div></nav></header>{{template "signedhint"}}
{{end}}

{{define "arfoot"}}<div class="wrap"><footer class="site"><span>© {{.Legal.Company}}</span><div class="links"><a href="/templates">القوالب</a><a href="/ar/features">المزايا</a><a href="/ar/pricing">الأسعار</a><a href="/connect">الربط</a><a href="/privacy">الخصوصية</a><a href="/terms">الشروط</a><a href="/support">الدعم</a><a href="/abuse">الإبلاغ عن موقع</a><a href="/" lang="en" dir="ltr">English</a><a href="/login">تسجيل الدخول</a></div>{{template "contact" .Legal}}</footer></div>
{{template "landing-js"}}
{{end}}

{{define "landing-ar"}}{{template "arhead" .}}<main id="main">
<section class="hero" aria-labelledby="hero-h"><div class="wrap">
<div class="sign"><h1 id="hero-h" class="ar">لا تخسر طلباتك بين محادثات واتساب.</h1><span class="rule" aria-hidden="true"></span><p class="en" lang="en" dir="ltr">Stop losing orders in WhatsApp chats.</p></div>
<div class="hero-grid"><div class="hero-copy">
<p class="how-it">للمتاجر وأنشطة الخدمات في الإمارات. موقعك الخاص يستقبل الطلبات والحجوزات ومدفوعات البطاقة، ويرسل لك Renoxium تنبيهاً على واتساب عن كل طلب جديد. وتبنيه بأن تخبر ChatGPT أو Claude بما تبيعه.</p>
<p class="paidfirst"><strong>يدفع لك عميلك أولاً، ثم تدفع لنا.</strong> لا رسوم شهرية على المتجر: {{.Fee}}% من مدفوعات البطاقة فقط. عدّل موقعك كلما شئت، مجاناً.</p>
<div class="cta"><a class="btn" href="/signup">أنشئ حسابك</a><a class="btn line" href="/templates">جرّب نسخة تجريبية</a></div>
<p class="listed">متوفر في <a href="https://chatgpt.com/plugins/plugin_asdk_app_6afedb9606f081919a495fc30c665def" rel="noopener">ChatGPT</a> و<a href="https://claude.ai/plugins/id/plugin_01BvP1wSoYfn9pXnfV3svSzf" rel="noopener">Claude</a>: مُدرج في دليل الإضافات لدى كليهما.</p>
<ul class="local" aria-label="مصمم للإمارات"><li>الأسعار بالدرهم</li><li>فواتير ضريبية</li><li lang="en" dir="ltr">English</li><li>الدفع عند الاستلام</li><li>عنوانك الخاص <bdi dir="ltr">.ae</bdi></li><li>تنبيهات واتساب</li></ul>
</div>
<figure class="phone-demo"><div class="phone"><img src="{{.HeroShot.Src}}" width="{{.HeroShot.W}}" height="{{.HeroShot.H}}" alt="{{.HeroShot.Alt}}" fetchpriority="high"></div>
<div class="wa-alert"><span class="wa-ico">{{template "waicon"}}</span><div><p class="wa-top"><strong>Renoxium</strong><span>الآن</span></p><p>طلب جديد رقم 1042</p><p>منتجان · <b>360 درهماً</b> · مدفوع بالبطاقة</p></div></div>
<figcaption>مثال: متجر تجريبي وتنبيه واتساب الذي يصل إلى صاحبه.</figcaption></figure>
</div>
</div></section>

<section class="block story" aria-labelledby="story-h"><div class="wrap">
<div data-r><h2 id="story-h">من محادثات ضائعة إلى طلبات مدفوعة</h2><p class="sub">متجر للتوضيح فقط، ومريم ليست عميلة حقيقية.</p></div>
<ol class="moments">
<li data-r><span class="when">قبل</span><p>تبيع مريم العود والعطور من الشارقة. تصلها الطلبات على واتساب، وفي عطلات نهاية الأسبوع المزدحمة يضيع بعضها بين المحادثات.</p></li>
<li data-r><span class="when">نقطة التحول</span><p>تخبر ChatGPT بما تبيعه وبأسعارها. وفي المساء نفسه تراجع نسخة خاصة على هاتفها وتضغط «نشر».</p></li>
<li data-r><span class="when">بعد</span><p>يطلب العملاء ويدفعون بالبطاقة على موقعها، لا في المحادثات. ومع كل طلب جديد يرسل لها Renoxium تنبيهاً على واتساب. ولا يأخذ Renoxium نسبته {{.Fee}}% إلا بعد أن تقبض.</p></li>
</ol>
<p class="tp-mark" data-r><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 3l7 3v5c0 4.5-3 8.5-7 10-4-1.5-7-5.5-7-10V6z"/><path d="M8.5 12l2.5 2.5 4.5-5"/></svg><span><strong>مزوّد تقني (Tech Provider) لمنصة WhatsApp Business</strong><span><bdi>{{.Legal.Company}}</bdi> · نشاط تجاري موثّق من Meta، وهذا ما يتيح للمتجر ربط رقم WhatsApp Business الخاص به بـ Renoxium.</span></span></p>
<p class="trust" data-r>مدفوعات البطاقة تصل إلى حسابك مباشرة · لا يُنشر شيء قبل أن تضغط «نشر» · تديره {{.Legal.Company}} في الشارقة، الإمارات</p>
</div></section>

<section class="block band demos" aria-labelledby="demo-h"><div class="wrap">
<div data-r><h2 id="demo-h">شاهده يعمل</h2><p class="sub">جرّب نسخة تجريبية كعميل، ثم افتح لوحة صاحب النشاط.</p></div>
<div class="ways">{{range .Paths}}<section class="way" id="{{.ID}}" aria-labelledby="{{.ID}}-h" data-r>
{{template "shot" .}}
<h3 id="{{.ID}}-h">{{.Title}}</h3><p>{{.Text}}</p>
<ul>{{range .Demos}}<li><a href="{{.URL}}">{{.Label}}</a></li>{{end}}</ul></section>{{end}}</div>
<p class="also"><a href="/templates">شاهد كل القوالب</a> · <a href="/templates#delivery-tracking">تجربة تتبع التوصيل المباشر</a></p>
</div></section>

<section class="block" aria-labelledby="does-h"><div class="wrap">
<div data-r><h2 id="does-h">ما يقدمه Renoxium لنشاطك</h2></div>
<ul class="does"><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 5h16v11H9l-5 4z"/><path d="M8 10h8"/></svg><div><h3>موقع بالمحادثة</h3><p>صِفه، فيُبنى ويُختبر لك.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c3 3.5 3 14.5 0 18M12 3c-3 3.5-3 14.5 0 18"/></svg><div><h3>عنوانك الخاص</h3><p>يظهر على <span dir="ltr">www.yourshop.ae</span> عندما تضغط «نشر».</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="6" width="18" height="12" rx="2"/><path d="M3 10h18M7 15h3"/></svg><div><h3>المدفوعات</h3><p>بالبطاقة مباشرة إلى حسابك، أو نقداً عند الاستلام.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="4" y="5" width="16" height="15" rx="2"/><path d="M4 10h16M9 3v4M15 3v4"/></svg><div><h3>الحجوزات</h3><p>يختار العميل موعداً، فيظهر في تقويمك.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 3h7l4 4v14H7z"/><path d="M14 3v4h4M10 12h5M10 16h5"/></svg><div><h3>عروض الأسعار</h3><p>يطلب العميل عرضاً ويقبله ويدفع عربوناً.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 21s-6-6-6-11a6 6 0 0 1 12 0c0 5-6 11-6 11z"/><circle cx="12" cy="10" r="2"/></svg><div><h3>تتبع التوصيل</h3><p>يتابع العميل المندوب على الخريطة.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 16v-5a6 6 0 0 1 12 0v5l2 2H4z"/><path d="M10 21h4"/></svg><div><h3>تنبيهات واتساب</h3><p>رسالة عن كل طلب وحجز.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="7" y="3" width="10" height="18" rx="2"/><path d="M10 7h4M10 11h4M10 15h2"/></svg><div><h3>لوحة التحكم</h3><p>الطلبات والمنتجات والأسعار على هاتفك.</p></div></li><li data-r><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 6h10M9 4v2c0 5-3 9-5 10M7 10c1 3 4 5 7 6"/><path d="M14 20l4-9 4 9M15.5 17h5"/></svg><div><h3>العربية والدرهم والضريبة</h3><p>بالعربية والإنجليزية، بالدرهم، مع فواتير ضريبية.</p></div></li></ul>
<p class="more" data-r><a class="btn line" href="/ar/features">شاهد كل ما يقدمه</a></p>
</div></section>

<section class="block" aria-labelledby="how-h"><div class="wrap split">
<div data-r><h2 id="how-h">كيف يعمل</h2><p class="sub">أنت تصف، وهو يبني، وأنت تقرر ما يُنشر.</p>
<ol class="steps" data-w>
<li><div><h3>اربط Renoxium</h3><p>أضفه إلى ChatGPT أو Claude مرة واحدة. <a href="/connect">إليك الطريقة</a>.</p></div></li>
<li><div><h3>صِف نشاطك</h3><p>ما تبيعه وأسعارك، بالعربية أو الإنجليزية.</p></div></li>
<li><div><h3>راجع موقعك ثم أطلقه</h3><p>شاهد نسخة خاصة على هاتفك، واضغط «نشر» عندما يعجبك.</p></div></li>
</ol></div>
<figure class="rec"><video poster="{{.Rec.Poster}}" width="540" height="720" autoplay muted loop playsinline preload="none" data-rec="{{.Rec.Describe}} 1 {{.Rec.Change}} 1 {{.Rec.Publish}} 2 {{.Rec.Connect}} 0" aria-label="تسجيل شاشة: رسالة واحدة إلى ChatGPT تبني موقع حجوزات لصالون عبر Renoxium، ثم تعديل بالمحادثة، ثم النشر"></video>
<figcaption>تسجيل حقيقي لـ ChatGPT (الخطة المجانية) بعد ربط Renoxium. واجهة ChatGPT بالإنجليزية، والانتظار مُسرَّع.</figcaption></figure>
</div></section>

<section class="block band" id="pricing" aria-labelledby="pricing-h"><div class="wrap">
<div data-r><h2 id="pricing-h">أسعار بسيطة</h2><p class="sub">بلا أرصدة. بلا حد للتعديلات.</p></div>
<div class="prices" style="grid-template-columns:repeat(auto-fit,minmax(min(100%,15em),1fr))">
<div class="plan" data-r><h3>موقع بسيط</h3><p class="for">صفحات وصور</p><p class="amount">مجاناً</p></div>
<div class="plan pick" data-r><h3>متجر</h3><p class="for">يدفع لك عميلك أولاً، ثم تدفع لنا.</p><p class="amount">0 درهم <span>+ {{.Fee}}% من مدفوعات البطاقة</span></p></div>
<div class="plan" data-r><h3>تطبيق عمل</h3><p class="for">لتطبيقات لا تستقبل مدفوعات</p><p class="amount">{{.WorkPrice}} درهماً <span>شهرياً</span></p></div>
</div>
<p class="more" data-r><a class="btn line" href="/ar/pricing">شاهد كل الأسعار</a></p></div></section>

<section class="block wa-agent" id="whatsapp-agent" aria-labelledby="wa-h"><div class="wrap split">
<div data-r><p class="soon">{{if .AgentOn}}من {{.AgentFrom}} درهماً شهرياً · {{.AgentTrialDays}} يوماً مجاناً{{else}}قريباً{{end}}</p><h2 id="wa-h">وكيل ذكاء اصطناعي على رقم واتساب الخاص بك</h2><p class="sub">يسأل عملاؤك على واتساب، فيجيبهم الوكيل من أسعار موقعك ومواعيده المتاحة، ويستلم الطلب أو الحجز. {{if .AgentOn}}<a href="/ar/pricing#agent">اطّلع على الخطط</a>{{else}}الميزة غير متاحة بعد، وهذه طريقة عملها.{{end}}</p>
<ol class="steps" data-w>
<li><div><h3>اربط رقم WhatsApp Business الخاص بك</h3><p>من حسابك في Renoxium، عبر شاشة التسجيل الخاصة بـ Meta. يبقى الرقم ومحادثاته ملكك.</p></div></li>
<li><div><h3>الوكيل يجيب عملاءك</h3><p>الأسعار وساعات العمل والمواعيد المتاحة والطلبات، بالعربية أو الإنجليزية، اعتماداً فقط على ما في موقعك.</p></div></li>
<li><div><h3>القرار بيدك</h3><p>كل محادثة وطلب وحجز يصل إلى لوحتك، ويمكنك أن تتدخل وترد بنفسك في أي وقت.</p></div></li>
</ol></div>
<div class="wa-side">
<figure class="chat" data-seq>
<p class="me">عندكم العود الملكي؟ أحتاجه قبل الجمعة.</p>
<p class="reply">نعم. العود الملكي بسعر 250 درهماً، والتوصيل مجاني للطلبات فوق 200 درهم، فيصلك قبل الجمعة. <u>اطلب وادفع من هنا</u></p>
<figcaption>مثال على طريقة رد الوكيل، وليس عميلاً حقيقياً.</figcaption></figure>
<p class="fine">WhatsApp وMeta علامتان تجاريتان لشركة <bdi dir="ltr">Meta Platforms, Inc.</bdi></p>
</div>
</div></section>

<section class="block end" aria-labelledby="end-h"><div class="wrap" data-r>
<h2 id="end-h">جرّب نسخة تجريبية قبل التسجيل</h2><p class="sub">اطلب أو احجز أو اطلب عرض سعر، ثم شاهد لوحة صاحب النشاط.</p>
<div class="cta"><a class="btn" href="/templates">جرّب نسخة تجريبية</a><a class="btn line" href="/signup">أنشئ حسابك</a></div>
{{with .Legal.AgentLinkAR}}<p class="agentchat"><a href="{{.}}" rel="noopener">تحدث مع وكيلنا على واتساب</a><small>يرد عليك وكيل ذكاء اصطناعي، ويمكن لشخص أن يتولى المحادثة في أي وقت.</small></p>{{end}}
<p class="note">صفحات إنشاء الحساب والقوالب والربط ولوحة التحكم متاحة بالإنجليزية حالياً. أما المواقع التي تبنيها فتعمل بالعربية والإنجليزية.</p></div></section>
</main>
{{with .Legal.AgentLinkAR}}{{template "wafab-ar" .}}{{end}}
{{template "arfoot" .}}
</body></html>{{end}}

{{define "features-ar"}}{{template "arhead" .}}<main id="main">
<section class="hero page-head" aria-labelledby="hero-h"><div class="wrap">
<h1 id="hero-h">كل ما يقدمه Renoxium</h1>
<p class="how-it">موقعك ومساعدو الذكاء الاصطناعي لدى عملائك وواتساب، في لوحة واحدة.</p>
<div class="cta"><a class="btn" href="/signup">أنشئ حسابك</a><a class="btn line" href="/templates">جرّب نسخة تجريبية</a></div>
</div></section>

<section class="block band" aria-labelledby="ai-h"><div class="wrap">
<div data-r><h2 id="ai-h">عملاؤك يستطيعون سؤال مساعدهم الذكي</h2>
<p class="sub">يجيب موقعك ChatGPT و Claude بأسعارك وأوقاتك المتاحة الفعلية، ويوجّه العملاء للحجز أو الدفع.</p></div>
<div class="relay">
<figure class="chat" data-seq>
<p class="me">هل أستطيع حجز قص شعر في لمسة بيوتي لاونج غداً بعد الخامسة؟</p>
<p class="used">تم استخدام لمسة بيوتي لاونج</p>
<p class="reply">نعم. ليلى متاحة غداً الساعة 17:30 و18:15، وبريا الساعة 19:00. قص الشعر مع السشوار يستغرق ساعة وسعره 150 درهماً، وعربون 50 درهماً يحجز موعدك. <u>احجزي مع ليلى في لمسة</u></p>
<figcaption>مثال: عميلة تسأل ChatGPT، ثم تحجز على موقع الصالون.</figcaption></figure>
<div class="lands" data-seq>
<p class="lab">ما يصلك بعد دقيقة</p>
<div class="card"><span class="from">رسالة واتساب إلى صاحب النشاط</span><p>حجز جديد: قص شعر مع سشوار، غداً 18:15 مع ليلى. سارة أ.، دُفع عربون 50 درهماً بالبطاقة.</p></div>
<div class="card slot"><span class="t">18:15</span><span>قص شعر مع سشوار</span><span class="tag">مؤكد</span><span class="who">سارة أ. · عمود ليلى في تقويمك</span></div>
<p class="fine">وكذلك عندما تحجز من موقعك أو من رابط إنستغرام.</p>
</div></div>
</div></section>

<section class="block" aria-labelledby="chan-h"><div class="wrap">
<div data-r><h2 id="chan-h">مكان واحد خلف كل قناة</h2>
<p class="sub">من موقعك أو مساعدي الذكاء الاصطناعي أو واتساب: كل طلب يصل إلى لوحة واحدة.</p></div>
<div class="chans">
<article class="chan" data-r><h3>موقعك</h3><dl><div><dt>اليوم</dt><dd>يطلب العملاء ويحجزون ويدفعون.</dd></div></dl></article>
<article class="chan" data-r><h3>مساعدو الذكاء الاصطناعي لدى العملاء</h3><dl><div><dt>اليوم</dt><dd>يعرفون أسعارك وأوقاتك المتاحة.</dd></div><div class="next"><dt>قريباً</dt><dd>الحجز داخل المحادثة.</dd></div></dl></article>
<article class="chan" data-r><h3>واتساب</h3><dl><div><dt>اليوم</dt><dd>رموز الدخول وتنبيهات الطلبات.</dd></div><div class="next"><dt>{{if .AgentOn}}الآن{{else}}قريباً{{end}}</dt><dd>وكيل ذكاء اصطناعي يجيب ويستلم الطلبات على رقمك. {{if .AgentOn}}<a href="/ar/pricing#agent">من {{.AgentFrom}} درهماً شهرياً</a>{{else}}<a href="/ar#whatsapp-agent">كيف سيعمل</a>{{end}}</dd></div></dl></article>
</div>
<div class="join" data-w aria-hidden="true"><i></i><i></i><i></i><b></b><u></u></div>
<div class="panel-head" data-r><h3 id="panel-h">كل طلب وحجز في لوحة واحدة</h3>
<p class="sub">غيّر سعراً أو صورة بنفسك، أو اطلب ذلك من مساعدك.</p></div>
<figure class="panel-shot" data-r><img src="{{.Calendar.Src}}" width="{{.Calendar.W}}" height="{{.Calendar.H}}" alt="{{.Calendar.Alt}}" loading="lazy">
<figcaption>تقويم تجربة الصالون. <a href="/templates/booking-uae/admin">افتح اللوحة التجريبية</a> (للقراءة فقط، بالإنجليزية).</figcaption></figure>
</div></section>

<section class="block band" aria-labelledby="trade-h"><div class="wrap" id="trades">
<div data-r><h2 id="trade-h">مصمَّم لنوع نشاطك</h2>
<p class="sub">مواقع كاملة جاهزة. غيّر الأسماء والأسعار والصور.</p></div>
<div class="tabs" role="tablist" aria-label="أنواع الأنشطة">{{range .Trades}}<button type="button" role="tab" id="tab-{{.ID}}" aria-controls="trade-{{.ID}}" aria-selected="false">{{.Tab}}</button>{{end}}</div>
{{range .Trades}}<div class="trade" role="tabpanel" id="trade-{{.ID}}" aria-labelledby="tab-{{.ID}}">
{{template "shot" .}}
<div><h3>{{.Tab}}</h3><div class="cols">
<div><h4>عملاؤك</h4><ul>{{range .Customers}}<li>{{.}}</li>{{end}}</ul></div>
<div><h4>أنت</h4><ul>{{range .Owner}}<li>{{.}}</li>{{end}}</ul></div></div>
<p class="go"><a href="{{.DemoURL}}">جرّب الموقع كعميل</a><a href="{{.AdminURL}}">شاهد لوحة صاحب النشاط</a></p></div>
</div>{{end}}
</div></section>

<section class="block workapp" id="work" aria-labelledby="work-h"><div class="wrap">
<div data-r><h2 id="work-h">لا تبيع عبر الإنترنت؟ أدِر عملك عليه</h2>
<p class="sub">طابور العيادة، حضور الموظفين، إدارة العملاء، بوابة الأعضاء.</p></div>
<ul class="uses">
<li data-r><h3>طابور العيادة</h3><p>يأخذ المريض رقماً ويرى دوره.</p></li>
<li data-r><h3>حضور الموظفين</h3><p>حضور وانصراف من الهاتف، وساعات كل شهر.</p></li>
<li data-r><h3>إدارة العملاء</h3><p>العملاء والمتابعات، مع تذكير.</p></li>
<li data-r><h3>بوابة الأعضاء</h3><p>يرى العضو خطته وموعد تجديده وإعلاناتك.</p></li>
</ul>
<div class="wkprice" data-r><p><strong>تطبيق عمل: {{.WorkPrice}} درهماً شهرياً لكل تطبيق، و{{.WorkUsers}} موظفين ضمن السعر.</strong> وكل موظف إضافي بـ {{.SeatPrice}} درهماً شهرياً. وإن استقبل مدفوعات بالبطاقة: {{.Fee}}% منها كما في المتجر.</p><a class="btn line" href="/templates#clinic-queue-uae">جرّب طابور العيادة</a></div>
</div></section>

{{template "page-end" "ar"}}
</main>
{{template "arfoot" .}}
{{template "landing-js"}}
</body></html>{{end}}

{{define "pricing-ar"}}{{template "arhead" .}}<main id="main">
<section class="hero page-head" aria-labelledby="hero-h"><div class="wrap">
<h1 id="hero-h">الأسعار</h1>
<p class="how-it">تدفع عن كل تطبيق بحسب ما يفعله. بلا أرصدة، وبلا حد للتعديلات.</p>
</div></section>

<section class="block band" id="plans" aria-label="الخطط"><div class="wrap">
<p class="nocredit" data-r><strong>بلا أرصدة. بلا حد للتعديلات.</strong> عدّل بقدر ما تشاء.</p>
<ul class="never" data-r><li><strong>لا يتوقف بسبب الأرصدة.</strong> لا شيء ينفد.</li>
<li><strong>متاح للجميع من اليوم الأول.</strong> أي شخص يستطيع فتح موقعك.</li>
<li><strong>بلا علامة Renoxium.</strong> اسمك فقط.</li></ul>
<div class="prices" style="grid-template-columns:repeat(auto-fit,minmax(min(100%,15em),1fr))">
<div class="plan" data-r><h3>موقع بسيط</h3><p class="for">تعريف أو قائمة طعام أو معرض أعمال</p><p class="amount">مجاناً</p><ul><li>صفحات وصور</li><li>على <span dir="ltr">yourname.renoxium.app</span></li><li>بلا نماذج أو لوحة تحكم أو تسجيل دخول: نموذج تواصل أو حجز، أو أي شيء تعدّله من اللوحة، يجعله متجراً أو تطبيق عمل</li></ul><a class="btn line" href="/signup">أنشئ حسابك</a></div>
<div class="plan pick" data-r><h3>متجر</h3><p class="for">يستقبل المدفوعات من العملاء</p><p class="amount">0 درهم <span>+ {{.Fee}}% من مدفوعات البطاقة</span></p><ul><li>طلبات وحجوزات ولوحة تحكم</li><li>عن كل 1,000 درهم مبيعات بالبطاقة يأخذ Renoxium {{.FeeOn1k}} درهماً</li><li>عنوان موقعك الخاص، و{{.ShopStaff}} موظفين أو محررين</li></ul><a class="btn" href="/signup">أنشئ حسابك</a></div>
<div class="plan" data-r><h3>تطبيق عمل</h3><p class="for">إدارة العملاء، طابور، حضور، بوابة</p><p class="amount">{{.WorkPrice}} درهماً <span>للتطبيق شهرياً</span></p><ul><li>بلا مدفوعات من العملاء</li><li>أو متجر يُدفع له نقداً فقط</li><li>وإن استقبل مدفوعات بالبطاقة: {{.Fee}}% منها كما في المتجر</li><li>عنوان موقعك الخاص، و{{.WorkUsers}} موظفين أو محررين؛ وحتى {{.WorkMaxUsers}} بـ {{.SeatPrice}} درهماً شهرياً لكل إضافي، من يوم إضافته</li></ul><a class="btn line" href="/signup">أنشئ حسابك</a></div>
<div class="plan" data-r><h3>الأنشطة الأكبر</h3><p class="for">موظفون كثيرون أو فروع أو علامات تجارية</p><p class="amount">بالاتفاق</p><ul><li>سعر تتفق عليه مع Renoxium</li><li>حدود أعلى حيث تحتاجها</li></ul><a class="btn line" href="/support">تواصل مع Renoxium</a></div>
</div>
<p class="note" id="app-limit"><strong>حتى 3 تطبيقات في الحساب المجاني، والمسودات منها؛ احفظ بطاقة لتصل إلى 50. حفظ البطاقة لا يكلّفك شيئاً.</strong></p>
<p class="note" id="card-fees">تأخذ Stripe رسمها الخاص على كل دفعة بالبطاقة وتدفعه أنت لـ Stripe: في الإمارات نحو 2.9% + 1 درهم، وأكثر للبطاقات الأجنبية أو بعملة أخرى، مع ضريبة القيمة المضافة إن لم تعطِ Stripe رقمك الضريبي. مثال: على طلب بـ 100 درهم تحتفظ Stripe بنحو 3.90 درهم وRenoxium بدرهمين. نسبة {{.Fee}}% لـ Renoxium من كامل ما يدفعه العميل بالبطاقة، شاملاً التوصيل والضريبة، ومن كل تجديد لاشتراك عميل. إن رددت دفعة من Renoxium تعود نسبتنا {{.Fee}}% بالتناسب، وتحتفظ Stripe برسمها. Renoxium غير مسجّلة في ضريبة القيمة المضافة: لا تُضاف ضريبة على أسعارها.</p>
<div class="scroll" id="limits" data-r><table class="limits"><caption>حدود كل حساب</caption><thead><tr><th scope="col"></th><th scope="col">حساب مجاني</th><th scope="col">حساب عضو</th></tr></thead><tbody>
<tr><th scope="row">رسائل بريد من تطبيقاتك يومياً</th><td>{{.Lim.Emails.Free}}</td><td>{{.Lim.Emails.Member}}</td></tr>
<tr><th scope="row">مساحة الصور</th><td dir="ltr">{{.Lim.Storage.Free}}</td><td dir="ltr">{{.Lim.Storage.Member}}</td></tr>
<tr><th scope="row">زوار صفحة حيّة في الوقت نفسه</th><td>{{.Lim.Live.Free}}</td><td>{{.Lim.Live.Member}}</td></tr>
<tr><th scope="row">اتصالات بخدمات أخرى شهرياً</th><td>{{.Lim.Fetch.Free}}</td><td>{{.Lim.Fetch.Member}}</td></tr>
<tr><th scope="row">رموز الدخول عبر واتساب شهرياً</th><td>{{.Lim.WA.Free}}</td><td>{{.Lim.WA.Member}}</td></tr>
</tbody></table></div>
<p class="note">حساب العضو لديه بطاقة محفوظة (حفظها لا يكلّفك شيئاً) أو تطبيق عمل مدفوع أو متجر تستقبل Stripe مدفوعاته بالبطاقة. الخطة المجانية في Claude تكفي.</p></div></section>

<section class="block" id="agent" aria-labelledby="agent-h"><div class="wrap">
<div data-r>{{if not .AgentOn}}<p class="soon">قريباً</p>{{end}}<h2 id="agent-h">وكيل واتساب بالذكاء الاصطناعي</h2><p class="sub">يجيب عملاءك على رقم واتساب الخاص بك من موقعك المنشور، ويستلم الطلب أو الحجز. سعر شهري واحد يشمل الذكاء الاصطناعي: بلا مقاعد وبلا أرصدة.{{if .AgentOn}} {{.AgentTrialDays}} يوماً مجاناً.{{end}}</p></div>
<div class="prices" style="grid-template-columns:repeat(auto-fit,minmax(min(100%,15em),1fr))">
{{with index .AgentPlans 0}}<div class="plan" data-r><h3 dir="ltr">{{.Name}}</h3><p class="for">نشاط صغير يردّ على واتساب بنفسه اليوم</p><p class="amount">{{.PriceText}} درهماً <span>شهرياً</span></p><ul><li><strong>{{.RepliesText}} رد شهرياً</strong></li><li>يجيب من متجرك أو موقع حجوزاتك المنشور</li><li>يستلم الطلبات والحجوزات بعد تأكيد العميل بكلمة YES</li><li>أسئلة حالة الطلب والمخزون</li><li>تستلم أي محادثة بنفسك</li></ul>{{if $.AgentOn}}<a class="btn line" href="/account/whatsapp/agent">ابدأ {{$.AgentTrialDays}} يوماً مجاناً</a>{{end}}</div>{{end}}
{{with index .AgentPlans 1}}<div class="plan pick" data-r><h3><span dir="ltr">{{.Name}}</span> <span class="pop">الأكثر اختياراً</span></h3><p class="for">متجر أو صالون أو عيادة مزدحمة</p><p class="amount">{{.PriceText}} درهماً <span>شهرياً</span></p><ul><li><strong>{{.RepliesText}} رد شهرياً</strong></li><li>كل ما في Starter</li><li>خمسة أضعاف الردود</li></ul>{{if $.AgentOn}}<a class="btn" href="/account/whatsapp/agent">ابدأ {{$.AgentTrialDays}} يوماً مجاناً</a>{{end}}</div>{{end}}
{{with index .AgentPlans 2}}<div class="plan" data-r><h3 dir="ltr">{{.Name}}</h3><p class="for">عدة فروع أو محادثات كثيرة</p><p class="amount">{{.PriceText}} درهماً <span>شهرياً</span></p><ul><li><strong>{{.RepliesText}} رد شهرياً</strong></li><li>كل ما في Starter</li><li>عشرون ضعف الردود</li></ul>{{if $.AgentOn}}<a class="btn line" href="/account/whatsapp/agent">ابدأ {{$.AgentTrialDays}} يوماً مجاناً</a>{{end}}</div>{{end}}
</div>
<p class="note">تحتسب Meta رسوم رسائل واتساب عليك مباشرة وبسعر التكلفة، وأول 1,000 رد شهرياً مجاني من Meta. عندما تنفد ردود الشهر يتوقف الوكيل وتنتظرك المحادثات الجديدة في صندوقك. يمكننا إعداده لك مقابل {{.AgentSetup}} درهماً مرة واحدة: <a href="/support">راسلنا</a>.</p></div></section>

<section class="block" aria-labelledby="faq-h"><div class="wrap"><h2 id="faq-h" data-r>أسئلة يطرحها أصحاب الأنشطة</h2><div class="faq" data-r>
<details><summary>هل أحتاج إلى معرفة تقنية؟</summary><p>لا. تصف نشاطك بكلماتك، بالعربية أو الإنجليزية. يتولى المساعد البناء والاختبار، وتراجع نسخة خاصة من موقعك قبل إطلاقه.</p></details>
<details><summary>أي مساعد ذكاء اصطناعي أحتاج؟</summary><p>ChatGPT أو Claude، بحسابك الخاص. Renoxium موجود في دليل الإضافات في كلٍّ منهما، فتثبّته من هناك؛ لا حاجة إلى وضع المطوّر. وفي الخطة المجانية في Claude يمكنك أيضًا إضافة Renoxium كموصّلك المخصّص الوحيد. تضيف Renoxium مرة واحدة؛ و<a href="/connect">صفحة الربط</a> تشرح الخطوات.</p></details>
<details><summary>كم تطبيقاً أستطيع أن أملك؟</summary><p>حتى 3 في الحساب المجاني. احفظ بطاقة في صفحة الخطة والفوترة لتصل إلى 50: حفظ البطاقة لا يكلّفك شيئاً، ويبقى كل تطبيق مدفوعاً كما في الأسعار. وإن أزلت البطاقة لاحقاً تبقى تطبيقاتك تعمل، لكن لا يمكنك إضافة تطبيق جديد بعد الثالث.</p></details>
<details><summary>هل هناك أرصدة أو حد للتعديلات؟</summary><p>لا. لا توجد أرصدة في Renoxium. اطلب من مساعدك بناء موقعك وتعديله واختباره بقدر ما تشاء في كل الخطط. ما تدفعه يعتمد على ما يفعله كل تطبيق: انظر الأسعار.</p></details>
<details><summary>أتواصل مع عملائي على واتساب وإنستغرام. أين مكان الموقع؟</summary><p>واصل محادثتهم هناك. شارك رابط موقعك في نبذة حسابك وفي ردودك: الموقع وأدوات المساعد الذكي تستقبل الطلب والدفع والحجز وتضعها في لوحتك وجدولك، فلا يضيع شيء في المحادثات.</p></details>
<details><summary>هل يستطيع عملائي الطلب عبر ChatGPT أو Claude؟</summary><p>يمكنهم إضافة نشاطك إلى ChatGPT أو Claude والسؤال عن منتجاتك وأسعارك وأوقاتك المتاحة. وللحجز أو الدفع يوجّههم المساعد إلى الصفحة المناسبة في موقعك.</p></details>
<details><summary>ماذا لو أخطأ المساعد؟</summary><p>تذهب التغييرات دائماً إلى معاينة خاصة أولاً، ولا ينشر أحد غيرك. وإن فاتك شيء، عُد إلى إصدار سابق من لوحتك؛ فبياناتك تُنسخ احتياطياً قبل كل نشر.</p></details>
<details><summary>هل أحتاج إلى Stripe؟</summary><p>للمتجر نعم، أو Ziina: يُنشر المتجر حين يستطيع أحدهما استقبال مدفوعات البطاقة. تذهب المدفوعات مباشرة إلى حسابك، ويأخذ Renoxium نسبة {{.Fee}}% من كل دفعة. والمتجر الذي يُدفع له نقداً أو بالتحويل فقط لا يحتاج إلى أيٍّ منهما ويُعدّ تطبيق عمل بسعر {{.WorkPrice}} درهماً شهرياً.</p></details>
<details><summary>هل أستطيع استخدام نطاقي الخاص؟</summary><p>نعم، للمتاجر وتطبيقات العمل، مثل <span dir="ltr">www.yourshop.ae</span>. ويكون الموقع البسيط المجاني على <span dir="ltr">yourname.renoxium.app</span>.</p></details>
<details><summary>من يملك بيانات العملاء والطلبات؟</summary><p>أنت. نزّل أي قائمة كملف CSV لـ Excel أو Google Sheets من لوحتك، أو التطبيق كله دفعة واحدة، في أي وقت؛ أو احذف حسابك وكل بياناته.</p></details>
</div></div></section>

{{template "page-end" "ar"}}
</main>
{{template "arfoot" .}}
{{template "landing-js"}}
</body></html>{{end}}



{{define "gallery"}}{{template "lhead" "Templates | Renoxium"}}<style>
.thead{display:flex;flex-wrap:wrap;gap:16px 24px;justify-content:space-between;align-items:flex-end;padding:clamp(28px,4vw,48px) 0 20px}
.thead h1{font-size:clamp(30px,3.6vw,40px);line-height:1.1;letter-spacing:-.03em}.thead .sub{margin:8px 0 0;max-width:46em;color:var(--slate)}
.tcards{--card:var(--paper);--muted:var(--slate);--fg:var(--ink);--bg:var(--mist);--radius:12px;--accent-soft:var(--mist)}
` + galleryCardsCSS + `
.tcard .pic{flex:none;height:auto;aspect-ratio:16/10}.tcard .tx{flex:1}
.tcard h3{font-weight:600}.tcard a{color:var(--ink)}.tcard .tlinks button{font-family:inherit;cursor:pointer}
.yours{margin:56px 0 0;padding:40px 0 64px;border-top:1px solid var(--line)}.yours .cta{margin-top:24px}
.tcard p.use{margin:2px 0 10px}.tcard .usebtn{display:inline-flex;align-items:center;min-height:38px;padding:7px 14px;border-radius:8px;background:var(--ink);color:var(--on-ink);text-decoration:none;font-size:14.5px;font-weight:500}.tcard .usebtn:hover{background:color-mix(in srgb,var(--ink) 86%,var(--paper))}
</style>` + galleryCopyScript + `{{template "og" .Base}}</head><body>
{{template "nav" "templates"}}
<main id="main" class="wrap">
<div class="thead"><div><h1>Templates</h1><p class="sub">Finished websites you can start from. Try a demo like a customer and open its owner's admin panel. Choose Use this template to get your own copy on a private preview at once, then change it with your assistant.</p></div>
<a class="btn line" href="/connect">How to connect</a></div>
<div class="tcards">` + galleryCardsHTML + `</div>
<section class="yours" aria-labelledby="yours-h"><h2 id="yours-h">Make it yours</h2><p class="sub">Connect Renoxium to ChatGPT or Claude and ask for a template by name with your business name, services and prices. Your assistant builds your own copy; you check the preview and publish it. Demos charge and send nothing, and demo data is deleted every hour.</p>
<div class="cta"><a class="btn" href="/signup">Create your account</a><a class="btn line" href="/connect">Connect ChatGPT or Claude</a></div></section>
</main>
{{template "footer" .Legal}}
</body></html>{{end}}

{{define "legaltop"}}<style>.doc{max-width:720px;padding:clamp(24px,5vw,56px) 0 72px}
.doc h1{font-size:clamp(32px,4vw,44px);letter-spacing:-.025em;margin:0 0 8px;line-height:1.1}
.doc h2{font-size:21px;margin:36px 0 8px;letter-spacing:-.01em}.doc .meta{color:var(--slate)}
.draft{background:var(--mist);border-radius:12px;padding:12px 16px;margin:0 0 24px}</style></head><body>
{{template "nav" "legal"}}<div class="wrap"><main class="doc" id="main">
{{if not .Legal.Reviewed}}<p class="draft">Draft. This text has not yet been reviewed by a lawyer and may change.</p>{{end}}{{end}}

{{define "privacy"}}{{template "lhead" "Privacy Policy | Renoxium"}}{{template "legaltop" .}}
<h1>Privacy Policy</h1><p class="meta">{{.Legal.Company}}{{with .Legal.Address}}, {{.}}{{end}}</p>
<p>Renoxium is a platform that hosts online stores and other web apps that store owners build with AI assistants. This policy explains what personal data Renoxium handles, why, and the choices you have. "Store owner" means a person with a Renoxium account; "shopper" means a visitor of a store hosted on Renoxium.</p>
<h2>Data we handle</h2><ul>
<li>Store owners: name, email address or WhatsApp number, password (stored only as a one-way hash), plan and billing status, and the stores you build, including their content and settings.</li>
<li>Shoppers: what a store collects, for example name, email, mobile number, delivery address and orders; sign-in details if a shopper creates an account (password stored only as a one-way hash, or a WhatsApp number used for sign-in codes).</li>
<li>Payments: card payments are made on Stripe's pages. Renoxium never sees full card numbers; it receives the payment's status, amount and the buyer's name and email from Stripe.</li>
<li>Technical data: request logs and error reports from stores, kept to run and secure the service and to help owners fix their stores.</li></ul>
<h2>Why we use it</h2><p>To provide and secure the service, to send account and store emails (such as order confirmations and password resets), to process subscriptions for paid plans, and to meet legal obligations. We do not sell personal data and do not use it for advertising.</p>
<h2>Who processes it for us</h2><p>Stripe (payments and subscriptions), Meta (WhatsApp sign-in codes and notices such as new-order alerts), Resend (email delivery), Cloudflare (network and security), Anthropic (the AI model that answers WhatsApp messages, see below) and our hosting provider. Each processes data only to provide its service.</p>
<h2>AI assistants you connect</h2><p>When you connect an AI assistant (for example ChatGPT or Claude) to your Renoxium account, it uses Renoxium's tools for you. Renoxium sends the assistant what each tool returns, such as your apps' content and settings, their preview data and their logs, which can include details shoppers entered. The assistant's provider handles that data under its own privacy policy. Renoxium keeps the connection's access tokens and a record of which tools were called, without their contents, to run and secure the service. You can disconnect an assistant at any time under Connected assistants on the Account page; its access ends at once.</p>
<h2>WhatsApp messages and our AI agent</h2><p>When you write to a Renoxium WhatsApp number, or to a business that connected its WhatsApp number to Renoxium, Renoxium receives your number, your WhatsApp profile name and your messages through Meta's WhatsApp Business Platform, and stores them to answer you and to show the conversation to the business.</p>
<p>An AI agent may answer you. To do that, Renoxium sends your message, the recent messages of the same conversation and the business's own information (such as its prices and opening hours) to an AI model provider, Anthropic, which processes them to write the answer under its own terms. Renoxium does not use your messages for advertising. Photos, voice notes, documents and locations are not processed by the agent.</p>
<p>The agent may keep short notes about you for later conversations, such as your preferred language or your usual order, and the business can see, add and delete them. The notes never hold ID, passport, card or account numbers, passwords or codes, or health details. They are deleted when you write "stop", when you ask the business to delete your data, and after 12 months without change.</p>
<p>A person from the business can read the conversation and take over from the agent at any time. Write "stop" and the agent will not message you again; a person can still answer you.</p>
<p>Messages are kept while the business's account is active and for at most 12 months. To have them deleted, ask the business, or for Renoxium's own number write to <a href="mailto:developer@renoxium.com">developer@renoxium.com</a>.</p>
<h2>Store owners are responsible for their stores</h2><p>For data collected by a store, the store owner decides what is collected and why, and Renoxium processes it on the owner's behalf. Shoppers should contact the store first about their orders and data.</p>
<h2>How long we keep it</h2><p>As long as an account or store exists. A store's log keeps its most recent 5,000 entries. Store owners can delete stores and their account at any time; backups that contain deleted data are overwritten within 14 days.</p>
<h2>Your choices and rights</h2><p>Store owners can download all data of their stores and delete their account from the Account page. Anyone can ask us to access, correct or delete their personal data{{with .Legal.Email}} by writing to <a href="mailto:{{.}}">{{.}}</a>{{end}}. How to delete your data is on <a href="/data-deletion">Data deletion</a>. Renoxium uses only the cookies needed to keep you signed in and to protect forms.</p>
<h2>Changes</h2><p>We will post changes on this page and tell store owners by email about important ones.</p></main></div></body></html>{{end}}

{{define "data-deletion"}}{{template "lhead" "Data deletion | Renoxium"}}{{template "legaltop" .}}
<h1>Delete your data</h1><p class="meta">How to delete your Renoxium account and the personal data Renoxium holds about you.</p>
<h2>If you have a Renoxium account</h2><ol>
<li>Sign in at <a href="/login">{{.Base}}/login</a> and open <a href="/account">Account</a>.</li>
<li>Optional: choose <b>Download export</b> to keep a copy of your details and your apps.</li>
<li>Under <b>Delete account</b>, type your email address or WhatsApp number (and your password, if your account has one) and press <b>Delete my account</b>.</li></ol>
<p>This deletes your account, every app you made with it and the data those apps hold (their pages, orders, bookings, customers and files), and cancels your subscriptions. Payments already made stay in your own Stripe account, which Renoxium does not change. Backups that contain deleted data are overwritten within 14 days.</p>
<h2>If you used a store or app hosted on Renoxium</h2><p>The owner of that store or app decides what it keeps about you. Ask the owner first, using the contact details on its pages. If the owner does not answer, write to us with the app's address and we will help.</p>
<h2>If you sent a message to Renoxium on WhatsApp</h2><p>We keep the messages you send to Renoxium's WhatsApp number so we can answer them. To have them deleted, write to us from the same number or by email.</p>
<h2>If you wrote to a business that uses Renoxium on WhatsApp</h2><p>Some businesses connect their own WhatsApp number to Renoxium, and an AI agent may answer you for them (see the <a href="/privacy">Privacy Policy</a>). Write "stop" in that chat and the agent stops messaging you and deletes the notes it kept about you. To have your messages deleted too, ask the business, or write to us by email with the business's name and your number.</p>
<h2>Ask us by email</h2><p>{{with .Legal.Email}}Write to <a href="mailto:{{.}}">{{.}}</a>{{else}}Write to us{{end}} with the email address or WhatsApp number your data is under, and what you want deleted. We confirm that it is you, delete the data within 30 days and tell you when it is done.</p>
<h2>More</h2><p><a href="/privacy">Privacy Policy</a> · <a href="/terms">Terms of Service</a> · <a href="/support">Support</a></p></main></div>
{{template "footer" .Legal}}</body></html>{{end}}

{{define "support"}}{{template "lhead" "Support | Renoxium"}}{{template "legaltop" .}}
<h1>Support</h1><p class="meta">Help with your Renoxium account, your apps and the Renoxium connector in ChatGPT and Claude.</p>
{{template "support_body" .}}</main></div>
{{template "footer" .Legal}}</body></html>{{end}}
{{define "support_body"}}<h2>Contact us</h2><p>{{with .Legal.Email}}Write to <a href="mailto:{{.}}">{{.}}</a>{{else}}Sign in and write to us from your account{{end}} with your account email and, if it is about an app, its address. We answer within two working days (UAE time), in English or Arabic.</p>
{{with .Legal.AgentLink}}<p><a href="{{.}}" rel="noopener">Chat with our agent on WhatsApp</a>. Answered by an AI agent. A person can take over at any time.</p>{{end}}
<h2>Connect Renoxium to your AI assistant</h2><p>Install Renoxium from the plugin directory in ChatGPT or Claude, or add it as a custom connector with this address. Then sign in with your Renoxium account when asked:</p>
<p><code>{{.MCP}}</code></p><p>Step-by-step instructions for each assistant are on <a href="/connect">Connect</a>.</p>
<h2>Common questions</h2>
<p><b>My changes are not on my site.</b> Your assistant changes the preview only. Open the confirm link it gives you and choose Publish, signed in to Renoxium, to put the new version live.</p>
<p><b>My assistant cannot see my apps.</b> Disconnect and connect Renoxium again in the assistant's settings, and sign in with the same email you use on Renoxium.</p>
<p><b>Something on my site does not work.</b> Ask your assistant to read the app's log and fix it; it can see errors from your visitors' pages. You can also undo a change by publishing an earlier version in your admin panel.</p>
<p><b>Is there a limit on changes?</b> No. Renoxium has no credits: ask your assistant to build and change your apps as often as you like, on every plan.</p>
<p><b>I want to stop using Renoxium.</b> On the Account page you can download all your data and delete your account. Removing the connector from your assistant ends its access right away.</p>
<h2>More</h2><p><a href="/privacy">Privacy Policy</a> · <a href="/terms">Terms of Service</a> · <a href="/abuse">Report a site</a>{{with .Abuse}} (or <a href="mailto:{{.}}">{{.}}</a>){{end}}</p>{{end}}

{{define "terms"}}{{template "lhead" "Terms of Service | Renoxium"}}{{template "legaltop" .}}
<h1>Terms of Service</h1><p class="meta">{{.Legal.Company}}{{with .Legal.Address}}, {{.}}{{end}}</p>
<p>These terms apply when you create a Renoxium account or use a store hosted on Renoxium. By creating an account you agree to them.</p>
<h2>The service</h2><p>Renoxium lets you build web apps, such as online stores, through AI assistants you use with your own accounts (for example ChatGPT or Claude), and hosts them. AI assistants can make mistakes: check every change in the preview before you publish it.</p>
<h2>Your account</h2><p>Keep your password safe and your email address current. You are responsible for what is done with your account and the agents you connect to it.</p>
<h2>Your store</h2><p>You are the seller in your store. You are responsible for your products, prices, descriptions, taxes and VAT, deliveries, refunds and customer service, and for following the laws that apply to your business, including consumer and data protection law.</p>
<h2>Payments</h2><p>Card payments go to your own Stripe or Ziina account. Stripe and Ziina charge their own fees on each payment, which you pay to them. On top of those fees, Renoxium takes {{.Fee}}% of each card payment as its platform fee, in a shop and in a work app alike; a work app also pays its monthly subscription. The {{.Fee}}% is of the full amount the customer pays by card, delivery and VAT included, and of each renewal of a customer subscription. With Stripe it is taken when the payment is made; with Ziina it is moved from your Ziina wallet to Renoxium's, as you agree when you connect Ziina. Renoxium does not hold shoppers' money.</p>
<h2>Refunds and disputes</h2><p>When you refund a card payment from Renoxium (your panel or your assistant), our {{.Fee}}% is returned in proportion: with Stripe at once, with Ziina as a credit taken off your next fees. Stripe and Ziina do not return their own fees. A refund you make directly in the Stripe Dashboard, and a dispute (chargeback), follow Stripe's rules, and our fee on them is not returned.</p>
<h2>Plans and billing</h2><p>A free account may have 3 apps, drafts included. Saving a card with Renoxium makes the account a member, which may have up to 50; saving a card charges nothing by itself. Work app subscriptions and extra staff seats are billed monthly in advance through Stripe and renew until you cancel; a seat added during the month is charged from the day you add it. You can cancel at any time: a subscription stays active until the end of the paid month, and there are no refunds for part of a month. Deleting an app or your account ends its subscriptions at once, without a refund for the rest of the month. Renoxium is not registered for VAT, so no VAT is added to its prices. We give at least 30 days' notice before we change a price, the {{.Fee}}% fee or the price of a plan.</p>
<h2>Failed payments</h2><p>If Stripe cannot charge your card for a work app, we email you and Stripe tries again over the following days while the app keeps running. If Stripe stops trying, the app keeps running for 7 more days and is then paused: visitors see that it is paused until you subscribe again. We keep a paused app's data for at least 90 days; after that we may delete it, and we email you before we do.</p>
<h2>Staff and editors</h2><p>Each plan includes a number of staff and editors (shown on Pricing). If an app moves to a plan with fewer, the people added most recently lose access until you remove others or choose a larger plan; nobody is deleted.</p>
<h2>Your data</h2><p>You own your apps' data. From your panel you can download any table as a CSV file, and each app as a whole (its data, a CSV file of each table, and its photos and files) at any time. Running an exported app on your own server is possible only under a separate agreement with Renoxium.</p>
<h2>Fair use</h2><p>Free sites, shops and work apps are priced for the traffic of a small business. As a guide, one live app is expected to stay under these page views by people each month (search engines and other bots are not counted): a free site of pages and pictures {{.FairStatic}}, a shop {{.FairShop}}, a work app {{.FairWork}}. A work app is meant for its own team and the customers it serves, not as a public service for very large numbers of users. We review apps that go well past these figures, or that use an unusual amount of server resources, and we will contact you before changing anything: we may ask you to move to a paid plan or agree a price for the extra traffic. We will not pause an app for traffic alone without telling you first, unless it puts the service for others at risk.</p>
<h2>Acceptable use</h2><p>Do not use Renoxium for illegal goods or services, fraud, phishing, malware, content that infringes others' rights, or to send spam. We may suspend a store or account that breaks these rules or that is reported and found to be harmful, and we will tell you why.</p>
<h2>Availability and liability</h2><p>We work to keep the service running and your data safe, but the service is provided as it is, without a guarantee that it will always be available or error-free. To the extent the law allows, Renoxium is not liable for indirect losses or lost profits, and its total liability is limited to the fees you paid in the three months before the claim.</p>
<h2>Ending</h2><p>You can delete your account at any time. We may end the service for an account, or stop offering Renoxium, with at least 30 days' notice, during which you can still download your data; or right away for serious breaches of these terms. If we suspend an app or account for breaking these terms, you can still download its data for 30 days, unless the law or the safety of others does not allow it.</p>
<h2>Law</h2><p>These terms are governed by the laws of the United Arab Emirates.{{with .Legal.Email}} Questions: <a href="mailto:{{.}}">{{.}}</a>.{{end}}</p></main></div></body></html>{{end}}
`))
