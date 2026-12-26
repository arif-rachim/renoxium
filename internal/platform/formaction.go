package platform

import (
	"html/template"
	"net/http"
	"net/url"
	"strings"
)

// Where the forms on an app's pages may send what visitors type. A page
// that posts a form straight to another site is how a fake sign-in or card
// page on <name>.renoxium.app collects what it asks for, and a real app has
// no reason to: its forms post to its own routes, the platform's sign-in
// host and the payment and chat pages the platform sends visitors to.

// formActionHosts are the other sites a form submission may end on: the
// pages payments.checkout, subscriptions and WhatsApp links open.
var formActionHosts = []string{"checkout.stripe.com", "billing.stripe.com", "wa.me", "api.whatsapp.com"}

// formActionPolicy is the Content-Security-Policy of an app stage's pages.
func (p *Platform) formActionPolicy(app, stageName string) string {
	sources := []string{"'self'", p.IDURL(app, stageName)}
	for _, h := range formActionHosts {
		sources = append(sources, "https://"+h)
	}
	return "form-action " + strings.Join(sources, " ")
}

// formTargetAllowed reports whether a redirect answering a form may go to
// location: browsers apply form-action to the redirects that follow a
// submission too, so anything else would be blocked.
func (p *Platform) formTargetAllowed(app, stageName string, r *http.Request, location string) bool {
	u, err := url.Parse(location)
	if err != nil || u.Host == "" {
		return true // a path on this host, or nothing a browser follows
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return true // browsers do not follow such redirects at all
	}
	host := strings.ToLower(u.Host)
	if host == strings.ToLower(r.Host) || host == strings.ToLower(p.idHost(app, stageName)+p.cfg.PublicPort) {
		return true
	}
	for _, h := range formActionHosts {
		if host == h {
			return true
		}
	}
	return false
}

// submittedByBrowser reports whether r is a form a person sent from a page,
// rather than a program's call that reads the redirect itself.
func submittedByBrowser(r *http.Request) bool {
	return r.Header.Get("Sec-Fetch-Mode") == "navigate" || strings.Contains(r.Header.Get("Accept"), "text/html")
}

// leavePage replaces a redirect to another site after a form (such as a
// Stripe Checkout page on a merchant's own domain, the only outside
// address a script may redirect to besides checkout.stripe.com): it opens
// target from a page of the app's own, which form-action does not limit.
func leavePage(target string) result {
	t := template.HTMLEscapeString(target)
	body := `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">` +
		`<meta name="referrer" content="no-referrer"><meta http-equiv="refresh" content="0;url=` + t + `"><title>Opening…</title></head>` +
		`<body style="font-family:system-ui,sans-serif;padding:2rem"><p>Opening <a href="` + t + `">` + t + `</a>…</p></body></html>`
	return result{status: http.StatusOK, contentType: "text/html; charset=utf-8", body: []byte(body)}
}
