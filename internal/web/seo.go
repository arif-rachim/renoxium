package web

import (
	"bytes"
	"html"
	"net/http"
	"regexp"
	"runtime/debug"
	"strings"

	"github.com/arif-rachim/renoxium/internal/seo"
)

// publicPages are the site's pages meant for search engines: the only ones
// in the sitemap, and the ones that get a canonical address.
var publicPages = []string{"/", "/ar", "/features", "/ar/features", "/pricing", "/ar/pricing", "/templates", "/connect", "/support", "/privacy", "/terms", "/data-deletion"}

func isPublicPage(path string) bool {
	for _, p := range publicPages {
		if p == path {
			return true
		}
	}
	return false
}

func (s *Site) registerSEO() {
	s.mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		// Everything else needs an account, so crawlers only see sign-in forms there.
		w.Write([]byte("User-agent: *\nDisallow: /apps/\nDisallow: /oauth/\nDisallow: /login\nDisallow: /signup\n\nSitemap: " + s.base + "/sitemap.xml\n"))
	})
	s.mux.HandleFunc("GET /sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
		lastmod := ""
		if d := buildDate(); d != "" {
			lastmod = "<lastmod>" + d + "</lastmod>"
		}
		for _, p := range publicPages {
			b.WriteString("<url><loc>" + html.EscapeString(s.base+p) + "</loc>" + lastmod + "</url>\n")
		}
		b.WriteString("</urlset>\n")
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Write([]byte(b.String()))
	})
	s.mux.HandleFunc("GET /llms-full.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte(s.llmsFull()))
	})
}

// llmsFull is everything an AI assistant needs to describe Renoxium to
// someone: what it is, the templates, the plans, and how to connect.
func (s *Site) llmsFull() string {
	var b strings.Builder
	b.WriteString("# Renoxium\n\n> " + siteDescription + "\n\n")
	b.WriteString("Owners describe their business to ChatGPT or Claude; the assistant builds the website on Renoxium, tests it on a private preview, and the owner publishes it. Every site is rendered on the server, works in English and Arabic, takes card payments through the owner's Stripe account or cash on delivery, and has an admin panel for orders, bookings and products. Each site can also serve its own tools to customers' AI assistants.\n\n")
	b.WriteString("## Templates\n\nFinished websites that can be tried live at " + s.base + "/templates:\n\n")
	for _, c := range s.galleryCards() {
		b.WriteString("- " + c.Title + " (" + c.Name + "): " + c.Summary + " For " + c.Suits + ". Demo: " + c.DemoURL + "/\n")
	}
	b.WriteString("\n## Plans\n\n")
	for _, p := range sitePlans {
		b.WriteString("- " + p.Name + ": AED " + p.Price + " a month. " + p.Text + "\n")
	}
	b.WriteString("- Larger businesses: a price agreed with Renoxium (" + s.base + "/support).\n")
	b.WriteString("\nUp to 3 apps on a free account; save a card for up to 50. Saving a card charges nothing, and each app is still paid for as above.\n")
	b.WriteString("\nStripe charges its own card fees on every plan. Renoxium has no credits: building and changing a site through the assistant is unlimited on every plan and never charged per request. The owner uses their own ChatGPT or Claude account; Renoxium is installed from the plugin directory in ChatGPT or Claude, without developer mode, and Claude's free plan also allows it as one custom connector.\n\n")
	b.WriteString("## Pages\n\n")
	for _, p := range publicPages {
		b.WriteString("- " + s.base + p + "\n")
	}
	return b.String() + "\n" + s.connectPlain()
}

const siteDescription = "Renoxium builds and hosts websites for UAE small businesses from a chat with ChatGPT or Claude: online stores, bookings, rentals, quotes and listings, with card payments, cash on delivery, English and Arabic."

// sitePlans mirrors the pricing section of the landing page.
var sitePlans = []struct{ Name, Price, Text string }{
	{"Simple site", "0", "Pages and photos at yourname.renoxium.app; no orders, payments or customer sign-in. Unlimited building and changes, no Renoxium branding."},
	{"Shop", "0", "For an app that takes money from its customers: Renoxium takes 2% of card payments and nothing when there are none. Orders, bookings, an admin panel, customer sign-in, your own domain, 2 staff."},
	{"Work app", "99", "For an app that does not charge its customers (a CRM, a queue, staff attendance) or a shop paid only in cash or by transfer: AED 99 an app a month, your own domain, 5 staff included and AED 25 a month for each one more (up to 10). Card payments, if it takes any: 2%, as in a shop."},
}

var (
	faqRE     = regexp.MustCompile(`(?s)<details[^>]*><summary>(.*?)</summary>(.*?)</details>`)
	stripTags = regexp.MustCompile(`<[^>]*>`)
)

// siteJSONLD is the home page's structured data: the organization, the
// product with its plans, and the questions answered on the page itself.
func (s *Site) siteJSONLD(page []byte) any {
	offers := []any{}
	for _, p := range sitePlans {
		offers = append(offers, map[string]any{"@type": "Offer", "name": p.Name, "price": p.Price, "priceCurrency": "AED", "description": p.Text})
	}
	graph := []any{
		s.organization(),
		map[string]any{"@type": "WebSite", "@id": s.base + "/#site", "name": "Renoxium", "url": s.base + "/", "inLanguage": []string{"en", "ar"}, "publisher": map[string]any{"@id": s.base + "/#org"}},
		map[string]any{"@type": "SoftwareApplication", "name": "Renoxium", "url": s.base + "/", "applicationCategory": "BusinessApplication",
			"operatingSystem": "Web", "description": siteDescription, "offers": offers, "publisher": map[string]any{"@id": s.base + "/#org"}},
	}
	text := func(b []byte) string {
		return strings.Join(strings.Fields(html.UnescapeString(string(stripTags.ReplaceAll(b, []byte(" "))))), " ")
	}
	var questions []any
	for _, m := range faqRE.FindAllSubmatch(page, -1) {
		if q, a := text(m[1]), text(m[2]); q != "" && a != "" {
			questions = append(questions, map[string]any{"@type": "Question", "name": q,
				"acceptedAnswer": map[string]any{"@type": "Answer", "text": a}})
		}
	}
	if len(questions) > 0 {
		graph = append(graph, map[string]any{"@type": "FAQPage", "mainEntity": questions})
	}
	return map[string]any{"@context": "https://schema.org", "@graph": graph}
}

// organization is the company as structured data, with the contact details
// and profile pages that are configured.
func (s *Site) organization() map[string]any {
	l := s.legalOrDefaults()
	org := map[string]any{"@type": "Organization", "@id": s.base + "/#org", "name": "Renoxium", "url": s.base + "/", "logo": s.base + "/og-image.png"}
	if l.Company != "" && l.Company != "Renoxium" {
		org["legalName"] = l.Company
	}
	if l.Email != "" {
		org["email"] = l.Email
	}
	if l.Address != "" {
		org["address"] = l.Address
	}
	contact := map[string]any{"@type": "ContactPoint", "contactType": "customer support", "availableLanguage": []string{"en", "ar"}}
	if l.Email != "" {
		contact["email"] = l.Email
	}
	if wa := l.WA(); wa != "" {
		contact["telephone"] = "+" + wa
	}
	if len(contact) > 3 {
		org["contactPoint"] = contact
	}
	var same []string
	for _, x := range l.Socials() {
		same = append(same, x.URL)
	}
	if len(same) > 0 {
		org["sameAs"] = same
	}
	return org
}

// buildDate is the day this binary's source was committed (YYYY-MM-DD), the
// sitemap's lastmod; empty when the build carries no version control stamp.
func buildDate() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, kv := range info.Settings {
		if kv.Key == "vcs.time" && len(kv.Value) >= 10 {
			return kv.Value[:10]
		}
	}
	return ""
}

// pageBuffer holds a public page until its <head> is completed.
type pageBuffer struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (b *pageBuffer) WriteHeader(status int) { b.status = status }
func (b *pageBuffer) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	return b.body.Write(p)
}

// servePublic serves one of publicPages with its canonical address and,
// on the home page, structured data.
func (s *Site) servePublic(w http.ResponseWriter, r *http.Request) {
	buf := &pageBuffer{ResponseWriter: w}
	s.mux.ServeHTTP(buf, r)
	page := buf.body.Bytes()
	if buf.status == 0 {
		buf.status = http.StatusOK
	}
	if buf.status == http.StatusOK && strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		h := seo.Head{Canonical: s.base + r.URL.Path, SiteName: "Renoxium"}
		// Signed-in visitors get their dashboard at /, which has no landing copy.
		// The FAQ's structured data goes with the FAQ itself, on the pricing pages.
		if (r.URL.Path == "/" || r.URL.Path == "/ar" || r.URL.Path == "/pricing" || r.URL.Path == "/ar/pricing") && bytes.Contains(page, []byte(`property="og:title"`)) {
			h.JSONLD = s.siteJSONLD(page)
		}
		page = seo.Inject(page, h)
	}
	w.WriteHeader(buf.status)
	w.Write(page)
}
