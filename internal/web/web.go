// Package web serves the Renoxium site: sign-up and sign-in, a small
// dashboard, the OAuth 2.1 authorization server agents use to act for a user,
// and the builder MCP endpoint.
package web

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/email"
	"github.com/arif-rachim/renoxium/internal/mcpserver"
	"github.com/arif-rachim/renoxium/internal/monitor"
	"github.com/arif-rachim/renoxium/internal/platform"
)

const (
	scope         = "apps"
	sessionCookie = "rx_session"
	csrfCookie    = "rx_csrf"
)

// Site is the http.Handler for the Renoxium main host.
type Site struct {
	base     string // e.g. https://renoxium.com, no trailing slash
	host     string // host name of base, without port
	secure   bool
	accounts *accounts.Store
	platform *platform.Platform
	covers   coverCache // pictures of the apps' home pages for Your apps
	mcp      http.Handler
	mux      *http.ServeMux
	limiter  *limiter
	// apiLimiter caps, per account, pages that call Stripe or Cloudflare with
	// the platform's keys, so one account cannot use up their rate limits.
	apiLimiter *limiter
	bg         sync.WaitGroup // emails sent after the request was answered
	// accountLimiter caps sign-in attempts for one account from everywhere.
	accountLimiter *limiter

	// Monitor, when set, adds server health to /healthz and the operator panel.
	Monitor interface {
		Healthy() error
		Status() monitor.Status
	}
	// Mailer sends account emails. New sets it to email.Log; set a real
	// sender before serving.
	Mailer email.Sender
	// mailLimiter caps emails per address or user.
	mailLimiter *limiter
	// invShares holds invitation links just made, for the Members page to
	// show once after its redirect (see staff.go).
	invShares sync.Map
	// publishNotices caps the owner's "an editor published" emails per app.
	publishNotices *limiter

	// AbuseEmail receives abuse reports from /abuse. Empty only logs them.
	AbuseEmail string

	// Legal fills the company details on /privacy and /terms.
	Legal Legal

	// OpenAIAppsChallenge is the token OpenAI gives to verify the domain of
	// a ChatGPT app; /.well-known/openai-apps-challenge answers it. Empty: 404.
	OpenAIAppsChallenge string
	// MuseChallenge is the token Muse gives to verify the host of the MCP
	// connector; /.well-known/muse-challenge/{token} answers it. Empty: 404.
	MuseChallenge string

	// SingleApp, when set, is the one app this server runs for its owner on
	// their own server (renoxium -self-hosted): the site is only that app's
	// admin panel, with sign-in and account settings. See singleAppAllows.
	SingleApp string

	// Operators are the emails allowed into /operator (confirmed accounts only).
	Operators []string

	// Billing charges accounts for Renoxium plans.
	Billing Billing

	growth  growthCache // operator funnel figures (growth.go)
	resFees resFees     // card fees per app for /operator/resources (resources.go)

	// SignIn configures passwordless sign-in with WhatsApp or email codes.
	SignIn SignIn

	// WhatsApp receives messages sent to Renoxium's own WhatsApp number.
	WhatsApp WhatsAppInbox
	// waForwardLimiter caps operator emails per WhatsApp sender.
	waForwardLimiter *limiter

	// StripeWebhookSecret verifies events posted to /stripe/webhook.
	StripeWebhookSecret string

	// Version is the commit the server was built from, served at /version
	// so a deploy can be checked from outside.
	Version string

	// TrustedIPHeader names the header that carries the visitor's address
	// when the site runs behind a local tunnel, e.g. "CF-Connecting-IP".
	TrustedIPHeader string
}

// New builds the site. base is the public origin of the site.
func New(base string, acc *accounts.Store, p *platform.Platform) *Site {
	base = strings.TrimRight(base, "/")
	host := strings.TrimPrefix(strings.TrimPrefix(base, "https://"), "http://")
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	s := &Site{base: base, host: strings.ToLower(host), secure: strings.HasPrefix(base, "https://"), accounts: acc, platform: p,
		mux: http.NewServeMux(), limiter: newLimiter(10, 15*time.Minute), accountLimiter: newLimiter(100, time.Hour), apiLimiter: newLimiter(30, 10*time.Minute), Mailer: email.Log{}, mailLimiter: newLimiter(3, time.Hour), publishNotices: newLimiter(1, time.Hour), waForwardLimiter: newLimiter(whatsappForwardsPerHour, time.Hour)}
	mcpOpts := mcpserver.Options{ConfirmPublish: s.publishLink, ConfirmRename: s.renameLink, ConfirmDelete: s.deleteLink, UserLabel: s.userLabel}
	full, forMuse := mcpserver.New(p, mcpOpts), mcpserver.New(p, mcpOpts)
	forMuse.RemoveTools(mcpserver.HiddenFromMuse...)
	s.mcp = mcpserver.HandlerFor(func(r *http.Request) *mcp.Server {
		if ti := auth.TokenInfoFromContext(r.Context()); ti != nil && ti.Extra["muse"] == true {
			return forMuse
		}
		return full
	}, s.verify, base+"/.well-known/oauth-protected-resource/mcp")

	s.mux.HandleFunc("GET /{$}", s.home)
	s.mux.HandleFunc("GET /errors", s.errorsPage)
	s.mux.HandleFunc("GET /signup", s.signupForm)
	s.mux.HandleFunc("GET /login", s.loginForm)
	s.mux.HandleFunc("POST /login", s.login)
	s.mux.HandleFunc("POST /logout", s.logout)
	s.registerSignIn()
	s.registerWhatsAppSignIn()
	s.mux.HandleFunc("GET /oauth/authorize", s.authorize)
	s.mux.HandleFunc("POST /oauth/authorize", s.approve)
	s.mux.HandleFunc("POST /oauth/token", cors(s.token))
	s.mux.HandleFunc("POST /oauth/register", cors(s.register))
	s.mux.HandleFunc("GET /.well-known/oauth-authorization-server", cors(s.serverMetadata))
	prm := auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource: base + "/mcp", AuthorizationServers: []string{base}, ScopesSupported: []string{scope},
		BearerMethodsSupported: []string{"header"}, ResourceName: "Renoxium",
	})
	s.mux.Handle("GET /.well-known/oauth-protected-resource", prm)
	s.mux.Handle("GET /.well-known/oauth-protected-resource/mcp", prm)
	s.mux.HandleFunc("/mcp", s.mcpEndpoint)
	s.mux.HandleFunc("GET /connect", s.connectPage)
	s.mux.HandleFunc("GET /connect/tools", s.connectToolsPage)
	s.mux.HandleFunc("GET /llms.txt", s.llmsTxt)
	s.registerAdmin()
	s.registerEmailFlows()
	s.registerPayments()
	s.registerBilling()
	s.registerAgentPlan()
	s.registerAcademy()
	s.registerAccount()
	s.registerOperator()
	s.registerWhatsApp()
	s.registerOwnerWhatsApp()
	s.registerResources()
	s.registerLanding()
	s.registerStaff()
	s.registerActivity()
	s.registerTransfer()
	s.registerDomain()
	s.registerDeleteApp()
	s.registerAppPlan()
	s.registerRenameApp()
	s.registerAlerts()
	s.registerConnections()
	s.registerAPIKeys()
	s.registerAbuse()
	s.registerGallery()
	s.registerBrand()
	s.registerStatic()
	s.registerSEO()
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if s.Monitor != nil {
			if err := s.Monitor.Healthy(); err != nil {
				// The reason (such as how full the disk is) is for the operator:
				// the monitor emails it and the operator panel shows it.
				http.Error(w, "unhealthy", http.StatusServiceUnavailable)
				return
			}
		}
		io.WriteString(w, "ok\n")
	})
	// The running commit tells an attacker which fixes are deployed, so only
	// the operator sees it: signed in, or asking on the server itself.
	s.mux.HandleFunc("GET /version", func(w http.ResponseWriter, r *http.Request) {
		if u, ok := s.currentUser(r); !s.onServer(r) && !(ok && u.EmailConfirmed && s.isOperator(u.Email)) {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, s.Version+"\n")
	})
	return s
}

func (s *Site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// The site, with its sign-in forms and session cookies, answers only on
	// its own host, never on an app domain such as unknown.renoxium.app.
	host := strings.ToLower(r.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host != s.host && r.URL.Path != "/healthz" && r.URL.Path != "/version" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if s.secure {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
	}
	if s.SingleApp != "" {
		w.Header().Set("X-Robots-Tag", "noindex") // an admin panel, not a site to find
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/apps/"+s.SingleApp, http.StatusFound)
			return
		}
		if !s.singleAppAllows(r.URL.Path) {
			render(w, http.StatusNotFound, "notfound", nil)
			return
		}
	}
	// Forms that rely on the session cookie must come from this site's own
	// pages. Bearer-token and anonymous endpoints are meant for other origins.
	if r.Method == http.MethodPost && platform.CrossSite(r) &&
		r.URL.Path != "/oauth/token" && r.URL.Path != "/oauth/register" && r.URL.Path != "/mcp" {
		http.Error(w, "this form must be sent from the Renoxium site", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodOptions {
		// CORS preflight. Everything reachable cross-origin uses bearer tokens or
		// no credentials at all, never cookies.
		cors(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })(w, r)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/mcp") {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
	}
	if _, pattern := s.mux.Handler(r); pattern == "" {
		render(w, http.StatusNotFound, "notfound", nil)
		return
	}
	if r.Method == http.MethodGet && isPublicPage(r.URL.Path) {
		s.servePublic(w, r)
		return
	}
	// The cookie is scoped to one app's pages (/apps/<app>), so only those
	// requests work on that app's preview data.
	if c, err := r.Cookie(previewDataCookie); err == nil && c.Value == "preview" && strings.HasPrefix(r.URL.Path, "/apps/") {
		r = r.WithContext(platform.WithPreviewData(r.Context()))
	}
	if s.waHold(w, r) {
		return
	}
	s.mux.ServeHTTP(w, r)
}

// singleApp pages are what a self-hosted server shows besides its one app's
// admin panel: signing in, password reset, account settings, the Stripe
// webhook and the brand's icons.
var singleAppPages = map[string]bool{"/healthz": true, "/version": true, "/login": true, "/logout": true, "/forgot": true,
	"/reset": true, "/verify": true, "/verify/resend": true, "/account": true, "/account/password": true, "/account/export": true,
	"/stripe/webhook": true, "/site.webmanifest": true}

// singleAppDenied are the app's console pages that need the Renoxium
// service: its domains, Stripe Connect, renaming and deleting.
var singleAppDenied = map[string]bool{"rename": true, "domain": true, "delete": true, "payments/connect": true}

// singleAppAllows reports whether a self-hosted server answers path.
func (s *Site) singleAppAllows(path string) bool {
	if singleAppPages[path] || strings.HasPrefix(path, "/brand/") || strings.HasPrefix(path, "/static/") {
		return true
	}
	if _, isBrand := brandFiles[path]; isBrand {
		return true
	}
	base := "/apps/" + s.SingleApp
	if path == base {
		return true
	}
	rest, ok := strings.CutPrefix(path, base+"/")
	return ok && !singleAppDenied[rest]
}

// cors allows browser-based agents to call token, registration and metadata
// endpoints. None of them use cookies, so any origin is safe.
func cors(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Mcp-Protocol-Version")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Expose-Headers", "WWW-Authenticate, Mcp-Session-Id")
		h(w, r)
	}
}

// userLabel names an account for people, or returns its id.
func (s *Site) userLabel(id string) string {
	if u, err := s.accounts.User(id); err == nil && u.Label() != "" {
		return u.Label()
	}
	return id
}

// verify checks an MCP access token.
func (s *Site) verify(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
	user, expires, err := s.accounts.AccessToken(token)
	if err != nil {
		return nil, auth.ErrInvalidToken
	}
	info := &auth.TokenInfo{UserID: user, Expiration: expires, Scopes: []string{scope}, Extra: map[string]any{"label": s.userLabel(user)}}
	if name, uris, err := s.accounts.TokenClient(token); err == nil {
		info.Extra["client"] = name
		if mcpserver.IsMuseClient(name, uris) {
			info.Extra["muse"] = true
		}
	}
	return info, nil
}

// --- sessions and CSRF ---

func (s *Site) currentUser(r *http.Request) (accounts.User, bool) {
	c, err := r.Cookie(s.cookieName(sessionCookie))
	if err != nil {
		return accounts.User{}, false
	}
	u, err := s.accounts.SessionUser(c.Value)
	return u, err == nil
}

// cookieName adds the __Host- prefix on HTTPS, so no other host (such as
// a subdomain) can set or overwrite the cookie.
func (s *Site) cookieName(name string) string {
	if s.secure {
		return "__Host-" + name
	}
	return name
}

func (s *Site) setCookie(w http.ResponseWriter, name, value string, maxAge time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(name), Value: value, Path: "/", HttpOnly: true, Secure: s.secure,
		SameSite: http.SameSiteLaxMode, MaxAge: int(maxAge.Seconds())})
}

// csrfToken returns the double-submit token for this browser, setting it if needed.
func (s *Site) csrfToken(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(s.cookieName(csrfCookie)); err == nil && len(c.Value) >= 32 {
		return c.Value
	}
	var b [24]byte
	rand.Read(b[:])
	v := base64.RawURLEncoding.EncodeToString(b[:])
	s.setCookie(w, csrfCookie, v, 24*time.Hour)
	return v
}

func (s *Site) checkCSRF(r *http.Request) bool {
	c, err := r.Cookie(s.cookieName(csrfCookie))
	return err == nil && len(c.Value) >= 32 && subtle.ConstantTimeCompare([]byte(c.Value), []byte(r.PostFormValue("csrf"))) == 1
}

// safeNext only allows returning to the authorize endpoint or a page of
// the signed-in site (admin panel, account, billing, operator, templates).
func safeNext(next string) string {
	if strings.ContainsAny(next, "\\\r\n") || strings.Contains(next, "//") {
		return "/"
	}
	if strings.HasPrefix(next, "/oauth/authorize?") || strings.HasPrefix(next, "/apps/") || strings.HasPrefix(next, "/templates/") {
		return next
	}
	for _, page := range []string{"/account", "/billing", "/operator", "/templates"} {
		if next == page || strings.HasPrefix(next, page+"?") {
			return next
		}
	}
	if strings.HasPrefix(next, "/account/whatsapp") {
		return next
	}
	return "/"
}

// onServer reports whether a request was made on the server itself rather
// than through the tunnel, which always adds the visitor's address.
func (s *Site) onServer(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback() && (s.TrustedIPHeader == "" || r.Header.Get(s.TrustedIPHeader) == "")
}

// clientIP is the visitor's address. Behind a local tunnel or proxy (such
// as cloudflared) every connection comes from loopback, so the address is
// then taken from TrustedIPHeader. The header is ignored on connections from
// anywhere else, where a visitor could set it to anything.
func (s *Site) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if s.TrustedIPHeader != "" {
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			if fwd := strings.TrimSpace(r.Header.Get(s.TrustedIPHeader)); net.ParseIP(fwd) != nil {
				return platform.RateKey(fwd)
			}
		}
	}
	return platform.RateKey(host)
}

// --- pages ---

func (s *Site) home(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(r)
	if !ok {
		renderLanding(w, s.landingData(false))
		return
	}
	if s.needsName(u) {
		http.Redirect(w, r, nameURL("/"), http.StatusSeeOther)
		return
	}
	apps, err := s.platform.Apps(u.ID)
	if err != nil {
		http.Error(w, "could not load your apps", http.StatusInternalServerError)
		return
	}
	plan := planName(s.accounts.Plan(u.ID))
	shared, roles, _ := s.platform.SharedApps(callerOf(u))
	var cards, sharedCards []appCard
	for _, a := range apps {
		cards = append(cards, s.appCard(r.Context(), a))
	}
	for i, a := range shared {
		c := s.appCard(r.Context(), a)
		c.Role = "Staff"
		if roles[i] == platform.RoleEditor {
			c.Role = "Editor"
		}
		sharedCards = append(sharedCards, c)
	}
	live, errs, customers, waiting, orders := 0, 0, 0, 0, 0
	for _, c := range cards {
		if c.LiveVersion > 0 {
			live++
		}
		if c.Status != "live" {
			waiting++
		}
		errs += c.Errors
		customers += c.Visitors
		orders += c.SalesCount
	}
	// Each figure on the dashboard opens the apps behind it (?show=).
	show, shown := r.URL.Query().Get("show"), cards
	if keep, ok := dashboardFilters[show]; ok {
		shown = nil
		for _, c := range cards {
			if keep.match(c) {
				shown = append(shown, c)
			}
		}
		if keep.order != nil {
			sort.SliceStable(shown, func(i, j int) bool { return keep.order(shown[i]) > keep.order(shown[j]) })
		}
	} else {
		show = ""
	}
	csrf := s.csrfToken(w, r)
	render(w, http.StatusOK, "dashboard", map[string]any{"User": u, "Apps": shown, "Total": len(cards), "MCP": s.base + "/mcp", "CSRF": csrf, "Plan": plan,
		"Shared": sharedCards, "AppLimit": platform.AppsPerPlan[s.accounts.OwnerPlan(u.ID)], "Live": live, "Errors": errs, "Customers": customers,
		"Waiting": waiting, "Orders": orders, "Show": show, "ShowLabel": dashboardFilters[show].label,
		"Shell": s.ownerShell(u, "Your apps", "/", csrf)})
}

// dashboardFilter is what one figure on the dashboard opens: the apps it counts.
type dashboardFilter struct {
	label string
	match func(appCard) bool
	order func(appCard) int // most first; nil keeps the usual order
}

var dashboardFilters = map[string]dashboardFilter{
	"live":      {label: "live apps", match: func(c appCard) bool { return c.LiveVersion > 0 }},
	"waiting":   {label: "apps waiting for you to check and publish", match: func(c appCard) bool { return c.Status != "live" }},
	"customers": {label: "apps with customers, most first", match: func(c appCard) bool { return c.Visitors > 0 }, order: func(c appCard) int { return c.Visitors }},
	"sales":     {label: "apps with card sales in the last 30 days, most first", match: func(c appCard) bool { return c.SalesCount > 0 }, order: func(c appCard) int { return c.SalesCount }},
	"errors":    {label: "apps with recent errors, most first", match: func(c appCard) bool { return c.Errors > 0 }, order: func(c appCard) int { return c.Errors }},
}

// signupForm sends people to sign-in: the first code creates the account.
func (s *Site) signupForm(w http.ResponseWriter, r *http.Request) {
	target := "/login"
	if next := r.URL.Query().Get("next"); next != "" {
		target += "?next=" + url.QueryEscape(safeNext(next))
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Site) loginForm(w http.ResponseWriter, r *http.Request) {
	s.renderLogin(w, r, http.StatusOK, safeNext(r.URL.Query().Get("next")), nil)
}

// login signs in with an email and password: accounts made before sign-in
// codes, and the admin of a self-hosted server.
func (s *Site) login(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.PostFormValue("next"))
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	email, _ := accounts.NormalizeEmail(r.PostFormValue("email"))
	// Per address, and per account from that address. The per-account limit
	// over all addresses is much higher, so a stranger guessing someone's
	// password cannot lock them out, but a wide guessing attack still stops.
	ip := s.clientIP(r)
	if !s.limiter.allow("login:"+ip) || !s.limiter.allow("login:"+email+":"+ip) || !s.accountLimiter.allow("login:"+email) {
		http.Error(w, "too many attempts; try again in 15 minutes", http.StatusTooManyRequests)
		return
	}
	u, err := s.accounts.Authenticate(r.PostFormValue("email"), r.PostFormValue("password"))
	if err != nil {
		s.renderLogin(w, r, http.StatusUnauthorized, next, map[string]any{"PasswordError": "Wrong email or password.", "Email": r.PostFormValue("email"), "Open": "password"})
		return
	}
	s.startSession(w, r, u, next)
}

func (s *Site) startSession(w http.ResponseWriter, r *http.Request, u accounts.User, next string) {
	secret, err := s.accounts.CreateSession(u.ID)
	if err != nil {
		http.Error(w, "could not sign you in", http.StatusInternalServerError)
		return
	}
	s.setCookie(w, sessionCookie, secret, accounts.SessionTTL)
	if s.needsName(u) {
		next = nameURL(next)
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Site) logout(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	if c, err := r.Cookie(s.cookieName(sessionCookie)); err == nil {
		s.accounts.DeleteSession(c.Value)
	}
	s.setCookie(w, sessionCookie, "", -time.Second)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// --- OAuth 2.1 authorization server ---

type authRequest struct {
	client      accounts.Client
	redirectURI string
	state       string
	challenge   string
}

// parseAuthorize validates an authorization request. If the client or
// redirect URI is bad it returns fatal: the user must not be redirected.
func (s *Site) parseAuthorize(v url.Values) (req authRequest, oauthErr string, fatal error) {
	client, err := s.accounts.Client(v.Get("client_id"))
	if err != nil {
		return req, "", errors.New("This agent is not registered with Renoxium. Remove the Renoxium connector in your agent and add it again.")
	}
	if !client.AllowsRedirect(v.Get("redirect_uri")) {
		return req, "", errors.New("The agent asked to return to an address it did not register. Remove the Renoxium connector in your agent and add it again.")
	}
	req = authRequest{client: client, redirectURI: v.Get("redirect_uri"), state: v.Get("state"), challenge: v.Get("code_challenge")}
	switch {
	case v.Get("response_type") != "code":
		return req, "unsupported_response_type", nil
	case v.Get("code_challenge_method") != "S256" || len(req.challenge) != 43:
		return req, "invalid_request", nil // PKCE with S256 is required
	case v.Get("resource") != "" && v.Get("resource") != s.base+"/mcp":
		return req, "invalid_target", nil
	}
	for _, sc := range strings.Fields(v.Get("scope")) {
		if sc != scope {
			return req, "invalid_scope", nil
		}
	}
	return req, "", nil
}

func (s *Site) redirectError(w http.ResponseWriter, r *http.Request, req authRequest, code string) {
	q := url.Values{"error": {code}, "iss": {s.base}}
	if req.state != "" {
		q.Set("state", req.state)
	}
	http.Redirect(w, r, withQuery(req.redirectURI, q), http.StatusFound)
}

func withQuery(uri string, q url.Values) string {
	sep := "?"
	if strings.Contains(uri, "?") {
		sep = "&"
	}
	return uri + sep + q.Encode()
}

func (s *Site) authorize(w http.ResponseWriter, r *http.Request) {
	req, oauthErr, fatal := s.parseAuthorize(r.URL.Query())
	if fatal != nil {
		render(w, http.StatusBadRequest, "error", map[string]any{"Message": fatal.Error()})
		return
	}
	if oauthErr != "" {
		s.redirectError(w, r, req, oauthErr)
		return
	}
	u, ok := s.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
		return
	}
	redirect, _ := url.Parse(req.redirectURI)
	apps, _ := s.platform.Apps(u.ID)
	render(w, http.StatusOK, "consent", map[string]any{
		"User": u, "Client": req.client.Name, "RedirectHost": redirect.Host, "CSRF": s.csrfToken(w, r),
		"Plan": planName(s.accounts.Plan(u.ID)), "Apps": len(apps),
		"Warning": impersonation(req.client.Name, redirect),
		"Params":  authorizeParams(r.URL.Query()), "Switch": "/login?next=" + url.QueryEscape(r.URL.RequestURI()),
	})
}

// knownAgents maps words in well-known agent names to the domains their
// redirects really use. Anyone can register a client with any name.
var knownAgents = map[string][]string{
	"claude":  {"claude.ai", "claude.com", "anthropic.com"},
	"chatgpt": {"chatgpt.com", "openai.com"},
	"openai":  {"chatgpt.com", "openai.com"},
	"muse":    {"muse.ai"},
}

// onDomain reports whether host is one of domains or below one.
func onDomain(host string, domains []string) bool {
	for _, d := range domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// impersonation returns a warning for the consent page: when a client's
// name claims a well-known agent, or Renoxium itself, but its redirect goes
// to a host that does not belong to it, and a milder one when the redirect
// goes to a site Renoxium does not know. Someone who sends the owner a link
// to this page gets what the owner connects.
func impersonation(name string, redirect *url.URL) string {
	host := strings.ToLower(redirect.Hostname())
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return "" // an assistant on this computer
	}
	if redirect.Scheme != "https" && redirect.Scheme != "http" {
		return "" // an app installed on this device
	}
	lower := strings.ToLower(name)
	if strings.Contains(lower, "renoxium") {
		return "This assistant calls itself \"" + name + "\", but Renoxium has no assistant of its own and never asks you to connect one. " +
			"It returns to " + host + ". Someone may be pretending. Choose Don't connect."
	}
	for word, domains := range knownAgents {
		if !strings.Contains(lower, word) {
			continue
		}
		if onDomain(host, domains) {
			return ""
		}
		return "This agent calls itself \"" + name + "\", but it returns to " + host +
			", which does not belong to it. It may be someone pretending. Choose Cancel unless you are sure."
	}
	for _, domains := range knownAgents {
		if onDomain(host, domains) {
			return ""
		}
	}
	return "Renoxium does not know this assistant. Connect it only if you just added Renoxium to it yourself, " +
		"never because someone sent you this link: it could then change your apps and read their data."
}

// authorizeParams keeps only the OAuth parameters, so a crafted link cannot
// smuggle fields such as decision or csrf into the consent form.
func authorizeParams(q url.Values) url.Values {
	out := url.Values{}
	for _, k := range []string{"response_type", "client_id", "redirect_uri", "state", "scope", "code_challenge", "code_challenge_method", "resource"} {
		if v := q.Get(k); v != "" {
			out.Set(k, v)
		}
	}
	return out
}

func (s *Site) approve(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	req, oauthErr, fatal := s.parseAuthorize(r.PostForm)
	if fatal != nil {
		render(w, http.StatusBadRequest, "error", map[string]any{"Message": fatal.Error()})
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back to your agent and connect again", http.StatusForbidden)
		return
	}
	if oauthErr != "" {
		s.redirectError(w, r, req, oauthErr)
		return
	}
	u, ok := s.currentUser(r)
	if !ok {
		http.Error(w, "you were signed out; go back to your agent and connect again", http.StatusUnauthorized)
		return
	}
	if r.PostFormValue("decision") != "allow" {
		s.redirectError(w, r, req, "access_denied")
		return
	}
	code, err := s.accounts.CreateCode(req.client.ID, u.ID, req.redirectURI, req.challenge, scope)
	if err != nil {
		http.Error(w, "could not complete sign-in", http.StatusInternalServerError)
		return
	}
	q := url.Values{"code": {code}, "iss": {s.base}}
	if req.state != "" {
		q.Set("state", req.state)
	}
	http.Redirect(w, r, withQuery(req.redirectURI, q), http.StatusFound)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func oauthError(w http.ResponseWriter, status int, code, desc string) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": desc})
}

func (s *Site) token(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "form body expected")
		return
	}
	f := r.PostForm
	if f.Get("resource") != "" && f.Get("resource") != s.base+"/mcp" {
		oauthError(w, http.StatusBadRequest, "invalid_target", "unknown resource")
		return
	}
	var t accounts.Tokens
	var err error
	switch f.Get("grant_type") {
	case "authorization_code":
		t, err = s.accounts.ExchangeCode(f.Get("code"), f.Get("client_id"), f.Get("redirect_uri"), f.Get("code_verifier"))
	case "refresh_token":
		t, err = s.accounts.Refresh(f.Get("refresh_token"), f.Get("client_id"))
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "use authorization_code or refresh_token")
		return
	}
	if errors.Is(err, accounts.ErrInvalidGrant) {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the code or token is invalid, expired or already used")
		return
	}
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "try again")
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Site) register(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allow("register:" + s.clientIP(r)) {
		oauthError(w, http.StatusTooManyRequests, "invalid_client_metadata", "too many registrations")
		return
	}
	var in oauthex.ClientRegistrationMetadata
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "JSON body expected")
		return
	}
	if in.TokenEndpointAuthMethod != "" && in.TokenEndpointAuthMethod != "none" {
		in.TokenEndpointAuthMethod = "none" // only public PKCE clients; tell the client so
	}
	c, err := s.accounts.RegisterClient(in.ClientName, in.RedirectURIs)
	if err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id": c.ID, "client_id_issued_at": time.Now().Unix(), "client_name": c.Name,
		"redirect_uris": c.RedirectURIs, "token_endpoint_auth_method": "none",
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"}, "scope": scope,
	})
}

func (s *Site) serverMetadata(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         s.base,
		"authorization_endpoint":                         s.base + "/oauth/authorize",
		"token_endpoint":                                 s.base + "/oauth/token",
		"registration_endpoint":                          s.base + "/oauth/register",
		"scopes_supported":                               []string{scope},
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"code_challenge_methods_supported":               []string{"S256"},
		"authorization_response_iss_parameter_supported": true,
	})
}

// --- rate limiting ---

type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, hits: map[string][]time.Time{}}
}

// count is how many uses of key fall in the current window.
func (l *limiter) count(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, t := range l.hits[key] {
		if time.Since(t) < l.window {
			n++
		}
	}
	return n
}

// WaitBackground waits for emails still being sent for requests that were
// already answered. Tests use it.
func (s *Site) WaitBackground() { s.bg.Wait() }

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.hits) > 100000 {
		// Drop only keys with no recent hits; clearing everything would
		// reset the limits of whoever filled the map.
		for k, hits := range l.hits {
			if len(hits) == 0 || now.Sub(hits[len(hits)-1]) >= l.window {
				delete(l.hits, k)
			}
		}
		if len(l.hits) > 200000 {
			return false
		}
	}
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.max {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}

// --- templates ---

var pages = template.Must(template.New("").Parse(brandDefines + themeDefines + uikitDefines + uifieldsDefines + `
{{define "top"}}{{template "head" .}}<body>{{template "pubnav" false}}<main>{{end}}
{{define "wide"}}{{template "head" .}}<body>{{template "pubnav" false}}<main class="wide">{{end}}
{{define "auth"}}{{template "head" .}}<body class="auth">{{template "pubnav" true}}<div class="authwrap"><main>{{end}}
{{define "authbottom"}}</main><aside class="authside" aria-label="About Renoxium"><h2>Orders, bookings and payments in one place.</h2>
<p class="ar" lang="ar" dir="rtl">الطلبات والحجوزات والمدفوعات في مكان واحد</p>
<p>Describe your business to ChatGPT or Claude. Renoxium builds the website, you check the preview, and nothing goes live until you publish.</p>
<ul><li>Card payments to your own Stripe account, or cash on delivery</li><li>English and Arabic, with AED prices and 5% VAT</li><li>No credits: change your site as often as you like</li><li>Free to start: up to 3 apps, no card needed</li></ul></aside></div></body></html>{{end}}
{{define "apptop"}}{{template "head" .Shell.Title}}<body class="app">{{if .Shell.SingleApp}}{{template "nav" "single"}}{{else}}{{template "nav"}}{{end}}{{template "bnav" .Shell.Bottom}}<div class="shell">{{template "sidenav" .Shell}}<main class="appmain">{{if .Shell.Demo}}{{template "demo_note"}}{{end}}{{with .Shell.Throttle}}<p class="note throttle" role="status" style="border-color:var(--sun);background:var(--sun-soft)"><strong>Limited by Renoxium.</strong> {{.}}</p>{{end}}{{if .Shell.PreviewData}}<p class="note previewdata" role="status" style="border-color:var(--sun);background:var(--sun-soft)"><strong>Preview data.</strong> You are seeing and editing the preview's test data, not your live site. It is kept when your assistant changes the app (before the first publish, starting rows a change edits take their new values; the first change after a publish starts again from a copy of the live data), and it never goes live. Photos you upload keep working: to keep one in the app, tell your assistant where it belongs, as it can see the photos you uploaded. <a href="/apps/{{.Shell.App}}/data-stage?back={{.Shell.Here}}">Back to live data</a></p>{{end}}{{end}}
{{define "appbottom"}}</main></div>
</body></html>{{end}}
{{/* bnav is the bar at the foot of a phone's screen: a few pages owners open every day, and Menu for the rest. It also turns on page transitions, which only the signed-in pages use, and lets Chrome and Edge prepare a page in the background when a finger lands on, or the mouse rests on, a link to it (Speculation Rules, moderate). Only pages that just show something are listed (the publish and delete pages only ask first): never sign-out, export, transfer, the data switch, Stripe or WhatsApp connect, or the preview, which act when opened. A prepared page is thrown away unless it is opened within moments, so it never shows old data after a save. */}}{{define "bnav"}}<style>@view-transition{navigation:auto}</style><script type="speculationrules">{"prerender":[{"where":{"and":[{"or":[{"href_matches":{"pathname":"/"}},{"href_matches":{"pathname":"/account"}},{"href_matches":{"pathname":"/billing"}},{"href_matches":{"pathname":"/templates"}},{"href_matches":{"pathname":"/templates/:example"}},{"href_matches":{"pathname":"/academy"}},{"href_matches":{"pathname":"/academy/:lesson"}},{"href_matches":{"pathname":"/connect"}},{"href_matches":{"pathname":"/account/whatsapp"}},{"href_matches":{"pathname":"/account/whatsapp/:id"}},{"href_matches":{"pathname":"/apps/:app"}},{"href_matches":{"pathname":"/apps/:app/:page"}},{"href_matches":{"pathname":"/apps/:app/t/:table"}},{"href_matches":{"pathname":"/apps/:app/t/:table/:id"}},{"href_matches":{"pathname":"/operator"}},{"href_matches":{"pathname":"/operator/:page"}}]},{"not":{"or":[{"href_matches":{"pathname":"/apps/:app/transfer"}},{"href_matches":{"pathname":"/apps/:app/export"}},{"href_matches":{"pathname":"/apps/:app/data-stage"}},{"href_matches":{"pathname":"/apps/:app/preview"}},{"href_matches":{"pathname":"/account/whatsapp/connect"}},{"href_matches":{"pathname":"/operator/growth.csv"}}]}},{"not":{"selector_matches":"[download],[target],[data-no-prerender],[href^=http],[href^=\\/\\/]"}}]},"eagerness":"moderate"}]}</script>{{template "rxconfirm"}}{{if .}}<nav class="bnav" aria-label="Quick links">{{range .}}<a href="{{.Href}}"{{if .Current}} aria-current="page"{{end}}>{{template "bicon" .Icon}}<span>{{.Label}}</span></a>{{end}}<button type="button" class="bmore" aria-controls="sidemenu" aria-expanded="false">{{template "bicon" "menu"}}<span>Menu</span></button></nav>{{end}}{{end}}
{{/* rxconfirm asks before a form that changes or removes something is sent: a form with data-confirm="Delete Oud Gift Set?" gets a dialog that says what happens (data-confirm-detail), with a button that names the action (data-confirm-ok) and Cancel, which has the focus. data-confirm-safe makes the button a normal one instead of red. Without script the form is sent as before. */}}{{define "rxconfirm"}}<dialog class="rxdlg" id="rxdlg" aria-labelledby="rxdlg-t" aria-describedby="rxdlg-d"><form method="dialog"><h2 id="rxdlg-t"></h2><p id="rxdlg-d"></p><div class="actions"><button value="ok" id="rxdlg-ok" class="danger solid"></button><button value="cancel" class="secondary" autofocus>Cancel</button></div></form></dialog>
<script>(function(){if(window.rxConfirm)return;var d=document.getElementById("rxdlg");
window.rxConfirm=function(o,done){if(!d||!d.showModal){done(window.confirm(o.title));return}d.querySelector("h2").textContent=o.title;var p=d.querySelector("p");p.textContent=o.detail||"";p.hidden=!o.detail;var ok=document.getElementById("rxdlg-ok");ok.textContent=o.ok||"Continue";ok.className=o.safe?"":"danger solid";d.returnValue="";d.onclose=function(){done(d.returnValue==="ok")};d.showModal()};
document.addEventListener("submit",function(e){var f=e.target;if(!f.dataset||!f.dataset.confirm||f.dataset.confirmed)return;e.preventDefault();e.stopImmediatePropagation();var sub=e.submitter;
rxConfirm({title:f.dataset.confirm,detail:f.dataset.confirmDetail,ok:f.dataset.confirmOk,safe:f.hasAttribute("data-confirm-safe")},function(yes){if(!yes)return;f.dataset.confirmed="1";if(f.requestSubmit)f.requestSubmit(sub&&sub.form===f?sub:undefined);else f.submit();setTimeout(function(){delete f.dataset.confirmed},0)})},true)})()</script>{{end}}
{{define "bicon"}}<svg viewBox="0 0 24 24" aria-hidden="true" focusable="false">{{if eq . "home"}}<path d="M3 11l9-7 9 7v9a1 1 0 0 1-1 1h-5v-6H9v6H4a1 1 0 0 1-1-1z"/>{{else if eq . "bag"}}<path d="M5 8h14l-1 12H6z"/><path d="M9 8V6a3 3 0 0 1 6 0v2"/>{{else if eq . "box"}}<path d="M3 7l9-4 9 4-9 4z"/><path d="M3 7v10l9 4 9-4V7"/><path d="M12 11v10"/>{{else if eq . "chat"}}<path d="M4 5h16v11H9l-5 4z"/>{{else if eq . "card"}}<rect x="2" y="5" width="20" height="14" rx="3"/><path d="M2 10h20"/>{{else if eq . "user"}}<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>{{else if eq . "grid"}}<rect x="3" y="3" width="7" height="7" rx="2"/><rect x="14" y="3" width="7" height="7" rx="2"/><rect x="3" y="14" width="7" height="7" rx="2"/><rect x="14" y="14" width="7" height="7" rx="2"/>{{else if eq . "menu"}}<path d="M4 7h16"/><path d="M4 12h16"/><path d="M4 17h16"/>{{end}}</svg>{{end}}
{{define "sidenav"}}<aside class="sidenav" id="sidemenu" aria-label="{{.App}}">{{if .Demo}}<a class="back" href="/templates">← Templates</a>{{else if not .SingleApp}}<a class="back" href="/">← Your apps</a>{{end}}<div class="who"><strong>{{.App}}</strong>{{with .StatusText}}<span class="pill {{$.Status}}">{{.}}</span>{{end}}{{with .SiteURL}}<a class="site" href="{{.}}/">Open site</a>{{end}}</div>
<nav>{{template "navlist" .Main}}{{with .Data}}<h3>Data{{if $.PreviewData}} <span class="pill plain">preview</span>{{end}}</h3>{{template "navlist" .}}{{end}}{{if .CanPreviewData}}<p class="datastage">{{if .PreviewData}}<a href="/apps/{{.App}}/data-stage?back={{.Here}}">Back to live data</a>{{else}}<a href="/apps/{{.App}}/data-stage?stage=preview&amp;back={{.Here}}">Edit preview data</a>{{end}}</p>{{end}}{{with .Business}}<h3>Business</h3>{{template "navlist" .}}{{end}}{{with .Settings}}<h3>Settings</h3>{{template "navlist" .}}{{end}}</nav></aside>{{end}}
{{define "tabs"}}<nav class="tabs" aria-label="Sections">{{range .}}<a href="{{.Href}}"{{if .Current}} aria-current="page"{{end}}>{{.Label}}</a>{{end}}</nav>{{end}}
{{define "navlist"}}<ul>{{range .}}<li><a href="{{.Href}}"{{if .Current}} aria-current="page"{{end}}>{{.Label}}{{if .Badge}} <span class="navbadge" aria-label="{{.Badge}} new">{{.Badge}}</span>{{end}}</a></li>{{end}}</ul>{{end}}
{{define "pager"}}{{if .Total}}<nav class="pager" aria-label="Pages"><span class="muted">{{.From}}–{{.To}} of {{.Of}}</span>{{if gt .Pages 1}}<span class="pages">{{if .Prev}}<a href="{{.Prev}}" rel="prev" aria-label="Previous page">‹</a>{{end}}{{range .Links}}{{if .Ellip}}<span>…</span>{{else}}<a href="{{.Href}}"{{if .Current}} aria-current="page"{{end}}>{{.Label}}</a>{{end}}{{end}}{{if .Next}}<a href="{{.Next}}" rel="next" aria-label="Next page">›</a>{{end}}</span>{{end}}</nav>{{end}}{{end}}
{{define "chart"}}<div class="chart">{{if .Bars}}<span class="top" aria-hidden="true">{{.Max}}</span><div class="plot" role="img" aria-label="{{.Title}}, total {{.Total}}">{{range .Bars}}<span class="b{{if .Today}} today{{end}}" tabindex="0"><i style="height:{{.Height}}%"></i><span class="tip">{{.Tip}}</span></span>{{end}}</div>
<div class="ticks" aria-hidden="true">{{range .Ticks}}<span>{{.}}</span>{{end}}</div>
{{if .Rows}}<details class="astable"><summary>Show the days as a list</summary><table class="days"><thead><tr><th>Day</th><th>Figures</th></tr></thead><tbody>{{range .Rows}}<tr><td>{{index . 0}}</td><td>{{index . 1}}</td></tr>{{end}}</tbody></table></details>{{end}}
{{else}}<p class="empty">{{.Empty}}</p>{{end}}</div>{{end}}
{{define "nav"}}<header class="bar-top"><div class="in"><a class="logo" href="/" aria-label="Renoxium: your apps">{{template "brandlogo"}}</a>{{if ne (printf "%v" .) "single"}}<nav aria-label="Site"><a href="/support">Support</a></nav>{{end}}
<button type="button" class="menubtn" aria-expanded="false" aria-controls="sidemenu" aria-label="Menu"><span></span><span></span><span></span></button></div></header>
<script>document.addEventListener("click",function(e){var b=e.target.closest(".menubtn,.bmore");if(!b)return;var o=document.body.classList.toggle("menu-open");document.querySelectorAll(".menubtn,.bmore").forEach(function(x){x.setAttribute("aria-expanded",o?"true":"false")})});
document.addEventListener("DOMContentLoaded",function(){
// Side-scrolling tab and period rows open scrolled to the chosen item, so a tap does not lose the place.
[].forEach.call(document.querySelectorAll(".tabs,.seg,.sidenav nav"),function(row){if(row.scrollWidth<=row.clientWidth+1)return;
var cur=row.querySelector("[aria-current]");if(!cur)return;var r=row.getBoundingClientRect(),c=cur.getBoundingClientRect();
row.scrollLeft+=c.left-r.left-(r.width-c.width)/2})});
document.addEventListener("keydown",function(e){if(e.key==="Escape"&&document.body.classList.contains("menu-open")){document.body.classList.remove("menu-open");var b=document.querySelector(".menubtn");if(b){b.setAttribute("aria-expanded","false");b.focus()}}})</script>{{end}}
{{define "authsigned"}}{{template "head" .}}<body class="auth"><header class="bar-top"><div class="in"><a class="logo" href="/" aria-label="Renoxium home">{{template "brandlogo"}}</a><nav aria-label="Main"><a href="/support">Support</a></nav></div></header><div class="authwrap"><main>{{end}}
{{/* pubnav is the public header; true leaves out the sign-in links (on the sign-in pages themselves). */}}{{define "pubnav"}}<header class="bar-top"><div class="in"><a class="logo" href="/" aria-label="Renoxium home">{{template "brandlogo"}}</a><nav aria-label="Main"><a href="/templates">Templates</a><a class="wide" href="/#pricing">Pricing</a><a class="wide" href="/connect">Connect</a>{{if not .}}<a href="/login">Sign in</a><a class="button sm" href="/signup">Start free</a>{{end}}</nav></div></header>{{end}}
{{define "head"}}<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.}} · Renoxium</title>{{template "icons"}}{{template "fonts"}}<style>
:root{color-scheme:light dark;--series:#2b4a85;--brand:#13203a;--fg:#13203a;--muted:#4b5870;--bg:#eef1f5;--card:#fff;--line:#d6dce5;--accent:#13203a;--accent-ink:#fff;--accent-soft:#e6ebf3;--gold:#b8892e;--sun:#b8892e;--sun-soft:#f5ecd9;--live:#1a7a47;--bad:#b3261e;--radius:12px;--gold-text:#85650f;--info-bg:#eef3fb;--info-line:#c7d5ee;--info-ink:#2b4a85;--ok-bg:#ebf6ef;--ok-line:#bcdfc8;--ok-ink:#1a7a47;--warn-bg:#fdf4e3;--warn-line:#eed49b;--warn-ink:#8a5a00;--bad-bg:#fdeeed;--bad-line:#f1c2bd;--bad-ink:#b3261e}
@media (prefers-color-scheme:dark){:root{--series:#8fb0ea;--brand:#e7ecf4;--fg:#e7ecf4;--muted:#a3afc4;--bg:#0b1424;--card:#121d33;--line:#263552;--accent:#e7ecf4;--accent-ink:#0b1424;--accent-soft:#1b2a47;--gold:#d2a955;--sun:#d2a955;--sun-soft:#3a2f17;--live:#5fd394;--bad:#ff8a80;--gold-text:#e0bb6a;--info-bg:#15223b;--info-line:#2b3d62;--info-ink:#9db3e0;--ok-bg:#11271c;--ok-line:#24523a;--ok-ink:#5fd394;--warn-bg:#2c2312;--warn-line:#5c4718;--warn-ink:#e7bf63;--bad-bg:#2f1616;--bad-line:#6a2b27;--bad-ink:#ff8a80}}
*{box-sizing:border-box}html{-webkit-text-size-adjust:100%}
body{margin:0;font:16px/1.55 "Readex Pro",system-ui,sans-serif;color:var(--fg);background:var(--bg)}
a{color:var(--accent);text-decoration-color:var(--muted);text-underline-offset:3px}a:hover{text-decoration-color:var(--gold);text-decoration-thickness:2px}a:focus-visible,button:focus-visible,input:focus-visible,select:focus-visible,textarea:focus-visible,summary:focus-visible{outline:3px solid var(--accent);outline-offset:2px}
.bar-top{background:var(--card);border-bottom:1px solid var(--line)}.bar-top .in{max-width:1200px;margin:0 auto;padding:14px 20px;min-height:68px;display:flex;align-items:center;gap:8px 20px;flex-wrap:wrap}
.logo{display:inline-flex;align-items:center;gap:9px;font-weight:600;font-size:22px;color:var(--brand);text-decoration:none;letter-spacing:-.02em;margin-inline-end:auto}.logo .mark{height:30px;width:auto;flex:none}
.bar-top nav{display:flex;align-items:center;gap:4px 22px;flex-wrap:wrap;font-size:15px}.bar-top nav a{color:var(--muted);text-decoration:none}.bar-top nav a:hover{color:var(--fg)}
.bar-top nav a.button{color:var(--accent-ink);margin:0}.button.sm{min-height:40px;padding:8px 16px;font-size:15px}
@media(max-width:600px){.bar-top nav .wide{display:none}.bar-top nav{gap:4px 16px}}
.sidenav a.back{display:inline-block;font-size:14px;color:var(--muted);text-decoration:none;margin:0 0 14px}.sidenav a.back:hover{color:var(--fg)}
main{max-width:600px;margin:32px auto 64px;padding:0 20px}main.wide{max-width:1120px}body.auth{background:var(--card)}.authwrap{display:grid;min-height:calc(100vh - 69px)}
body.auth main{max-width:none;margin:0;padding:clamp(32px,9vh,104px) 24px 56px;display:flex;justify-content:center;align-items:flex-start}
body.auth main>.card{width:100%;max-width:400px;border:0;border-radius:0;padding:0;background:none}
body.auth h1{font-size:30px;line-height:1.15;margin-bottom:10px}body.auth main button{width:100%}body.auth main .row button{flex:1;width:auto}body.auth code{display:block;padding:10px 12px}
.authside{display:none}
@media(min-width:960px){.authwrap{grid-template-columns:minmax(0,1fr) minmax(0,1fr)}
.authside{display:flex;flex-direction:column;justify-content:center;position:relative;isolation:isolate;overflow:hidden;background:#101b33;color:#e7ecf4;padding:64px clamp(40px,6vw,104px);border-inline-start:1px solid var(--line)}
.authside::before{content:"";position:absolute;inset:0;z-index:-1;opacity:.3;background:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='72' height='72'%3E%3Cpath d='M18 18H54V54H18ZM36 10.5L61.5 36L36 61.5L10.5 36ZM36 0V10.5M36 61.5V72M0 36H10.5M61.5 36H72' fill='none' stroke='%23d2a955' stroke-width='1'/%3E%3C/svg%3E");-webkit-mask-image:radial-gradient(ellipse 80% 70% at 100% 0,#000 0,transparent 72%);mask-image:radial-gradient(ellipse 80% 70% at 100% 0,#000 0,transparent 72%)}
.authside h2{font-size:clamp(28px,2.7vw,40px);line-height:1.1;letter-spacing:-.03em;color:#fff;margin:0;max-width:13em}
.authside .ar{font-size:clamp(20px,1.8vw,26px);font-weight:600;line-height:1.5;color:#d2a955;margin:18px 0 0;padding-top:18px;border-top:1px solid rgb(210 169 85 / .5);max-width:20em;text-align:start}
.authside p{font-size:17px;line-height:1.6;color:#b9c4d8;max-width:30em;margin:24px 0 0}
.authside ul{list-style:none;padding:0;margin:28px 0 0;display:grid;gap:12px;max-width:30em}.authside li{padding-inline-start:22px;position:relative}
.authside li::before{content:"";position:absolute;inset-inline-start:0;top:.62em;width:8px;height:8px;border-radius:50%;background:#d2a955}}
.crumbs{font-size:14px;margin:0 0 14px;color:var(--muted)}.crumbs a{color:var(--muted)}
.card{background:var(--card);border:1px solid var(--line);border-radius:var(--radius);padding:24px}.card+.card{margin-top:16px}
h1{font-size:24px;line-height:1.25;margin:0 0 14px;font-weight:600;letter-spacing:-.02em}h2{font-size:18px;margin:0 0 10px;font-weight:600}
p{margin:0 0 12px}.muted{color:var(--muted);font-size:14px}ul{padding-inline-start:20px}
label{display:block;font-size:14px;font-weight:500;margin:14px 0 6px}
input,select,textarea{width:100%;padding:11px 12px;border:1px solid var(--line);border-radius:10px;background:var(--bg);color:var(--fg);font:inherit}
.idtabs{display:grid;grid-template-columns:1fr 1fr;gap:4px;padding:4px;border:1px solid var(--line);border-radius:12px;background:var(--bg);margin:14px 0 2px}
.idtabs input{position:absolute;opacity:0;width:1px;height:1px;pointer-events:none}
.idtabs label{margin:0;text-align:center;padding:9px 10px;border-radius:9px;cursor:pointer;color:var(--muted);font-weight:500}
.idtabs input:checked+label{background:var(--card);color:var(--fg);box-shadow:0 1px 3px rgb(0 0 0 / .12)}
.idtabs input:focus-visible+label{outline:2px solid var(--accent);outline-offset:1px}
.idf:has(input[value=email]:checked) .idwa,.idf:has(input[value=whatsapp]:checked) .idem{display:none}
.phone{position:relative;display:flex;gap:8px}.phone input[type=tel]{flex:1;min-width:0}
.phone select.cc{width:auto;max-width:45%}
.phone .ccbtn{flex:none;width:auto;margin:0;min-height:0;gap:6px;padding:11px 12px;border:1px solid var(--line);border-radius:10px;background:var(--bg);color:var(--fg);font-weight:500}
.ccbtn::after{content:"";width:7px;height:7px;border:solid var(--muted);border-width:0 1.5px 1.5px 0;transform:translateY(-2px) rotate(45deg);margin-inline-start:2px}
.ccpop{position:absolute;z-index:30;top:calc(100% + 6px);inset-inline:0;background:var(--card);border:1px solid var(--line);border-radius:12px;box-shadow:0 12px 32px rgb(0 0 0 / .16);padding:8px}
.ccpop input{margin:0 0 6px}.ccpop ul{list-style:none;margin:0;padding:0;max-height:260px;overflow-y:auto}
.ccpop li{display:flex;gap:10px;align-items:center;padding:9px 10px;border-radius:8px;cursor:pointer}.ccpop li.on,.ccpop li:hover{background:var(--accent-soft)}
.ccpop .nm{flex:1;min-width:0}.ccpop li[hidden]{display:none}.ccpop .cd{color:var(--muted);font-variant-numeric:tabular-nums}
h3.sub{font-size:15px;margin:16px 0 0;font-weight:600}
textarea{min-height:96px}textarea.json{font-family:ui-monospace,monospace;font-size:14px}
button,.button{display:inline-flex;align-items:center;justify-content:center;min-height:44px;margin-top:18px;padding:10px 18px;border:1px solid var(--accent);border-radius:8px;background:var(--accent);color:var(--accent-ink);font:inherit;font-weight:500;cursor:pointer;text-decoration:none;line-height:1.3}
button.secondary,.button.secondary{background:transparent;color:var(--fg);border-color:var(--line)}button.danger{background:transparent;color:var(--bad);border-color:var(--bad)}
.scroll{overflow-x:auto;margin:0 -4px}table{border-collapse:collapse;width:100%;font-size:14px}
th{text-align:start;font-weight:500;color:var(--muted);font-size:13px;padding:8px 10px;border-bottom:1px solid var(--line);white-space:nowrap}
td{text-align:start;padding:10px;border-bottom:1px solid var(--line);white-space:nowrap}tbody tr:hover{background:var(--accent-soft)}td a{font-weight:600}
.help{margin:4px 0 0;font-size:13px}.check{display:flex;gap:8px;align-items:center;margin-top:12px;font-weight:400}.check input{width:auto}.check>span{flex:1;min-width:0}
.ok{color:var(--live)}.error{color:var(--bad);overflow-wrap:anywhere}.field-error{color:var(--bad);font-size:14px;margin-top:4px}
.note{border:1px solid var(--line);border-radius:10px;padding:12px 14px;margin:12px 0;background:var(--card)}.note ul{margin:0 0 8px;padding-inline-start:20px}
/* Messages: one look everywhere. Info (default), .ok, .warn and .bad differ by colour AND by icon, so they read apart without colour too. Text never touches the edges. */
.flash{--f-bg:var(--info-bg);--f-line:var(--info-line);--f-ink:var(--info-ink);--f-icon:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='%23000' stroke-width='2.2' stroke-linecap='round' stroke-linejoin='round'%3E%3Ccircle cx='12' cy='12' r='9.5'/%3E%3Cpath d='M12 11v6M12 7.5v.01'/%3E%3C/svg%3E");position:relative;display:flex;flex-wrap:wrap;gap:6px 12px;align-items:baseline;border:1px solid var(--f-line);border-inline-start-width:4px;border-inline-start-color:var(--f-ink);background:var(--f-bg);color:var(--fg);border-radius:12px;padding:14px 18px;padding-inline-start:48px;margin:0 0 16px;line-height:1.5;overflow-wrap:anywhere}
.flash::before{content:"";position:absolute;inset-inline-start:16px;top:15px;width:20px;height:20px;background:var(--f-ink);-webkit-mask:var(--f-icon) center/contain no-repeat;mask:var(--f-icon) center/contain no-repeat}
div.flash,form.flash:has(>p){display:block}.flash>:last-child{margin-bottom:0}.flash p{margin:0 0 8px}.flash ul{margin:4px 0 8px;padding-inline-start:20px}.flash li{margin:2px 0}.flash fieldset{border:0;padding:0;margin:8px 0}.flash legend{font-weight:600;padding:0}
.flash.ok{--f-bg:var(--ok-bg);--f-line:var(--ok-line);--f-ink:var(--ok-ink);--f-icon:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='%23000' stroke-width='2.2' stroke-linecap='round' stroke-linejoin='round'%3E%3Ccircle cx='12' cy='12' r='9.5'/%3E%3Cpath d='M7.5 12.5l3 3 6-6.5'/%3E%3C/svg%3E")}
.flash.warn{--f-bg:var(--warn-bg);--f-line:var(--warn-line);--f-ink:var(--warn-ink);--f-icon:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='%23000' stroke-width='2.2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M12 3.5l9.5 16.5h-19z'/%3E%3Cpath d='M12 10v4.5M12 17.5v.01'/%3E%3C/svg%3E")}
.flash.bad{--f-bg:var(--bad-bg);--f-line:var(--bad-line);--f-ink:var(--bad-ink);--f-icon:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='%23000' stroke-width='2.2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M8.2 2.8h7.6l5.4 5.4v7.6l-5.4 5.4H8.2l-5.4-5.4V8.2z'/%3E%3Cpath d='M12 7.5v5.5M12 16.5v.01'/%3E%3C/svg%3E");color:var(--fg)}
.flash .flash-title,.flash>strong:first-child{color:var(--fg)}
.flash details{margin:6px 0 0;font-size:14px}.flash summary{cursor:pointer;color:var(--f-ink);font-weight:500}.flash details ul{margin-top:6px}
/* Confirmation screens: what changes as label/value rows, then one main action beside a safe way out. */
.facts{list-style:none;margin:14px 0 16px;padding:0;border:1px solid var(--line);border-radius:12px}.facts li{display:flex;flex-wrap:wrap;justify-content:space-between;gap:4px 16px;padding:10px 16px;border-top:1px solid var(--line)}.facts li:first-child{border-top:0}.facts span{color:var(--muted);font-size:14px}.facts strong{font-weight:500;text-align:end}
.actions{display:flex;flex-wrap:wrap;gap:10px;align-items:center;margin-top:20px}.actions>*{margin:0}
.rxdlg{border:0;border-radius:16px;padding:22px 24px;width:min(440px,calc(100vw - 32px));background:var(--card);color:var(--fg);box-shadow:0 24px 64px rgb(8 14 28 / .35)}.rxdlg::backdrop{background:rgb(8 14 28 / .5)}
.rxdlg h2{font-size:19px;line-height:1.3;margin:0 0 8px}.rxdlg p{margin:0;color:var(--muted);overflow-wrap:anywhere}.rxdlg .actions{margin-top:22px}
button.danger.solid,html:root body.app button.danger.solid{background:var(--bad);border-color:var(--bad);color:var(--card)}button.danger.solid:hover{filter:brightness(.92)}

.bar{display:flex;gap:10px;flex-wrap:wrap;align-items:center;justify-content:space-between;margin-bottom:14px}
.bar form{display:flex;gap:8px}.bar input{width:220px}.bar button,.bar .button{margin-top:0}
.pager{display:flex;gap:14px;margin-top:14px;font-size:14px;align-items:center}
.connect h2{font-size:18px;margin:28px 0 8px}.connect li{margin:4px 0;overflow-wrap:anywhere}.connect p{overflow-wrap:anywhere}
.plans{display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:12px;margin:12px 0}.plan{border:1px solid var(--line);border-radius:12px;padding:16px}
.plan h2{margin:0 0 4px;font-size:18px}.plan .price{font-size:20px;font-weight:600;margin:0}.plan ul{padding-inline-start:18px;font-size:14px}
.tiles{display:grid;grid-template-columns:repeat(auto-fit,minmax(160px,1fr));gap:12px;margin:8px 0 12px}.tile{border:1px solid var(--line);border-radius:12px;padding:14px;background:var(--card)}
.tile .big{font-size:22px;font-weight:600;margin:2px 0;letter-spacing:-.01em;font-variant-numeric:tabular-nums}
form.inline{display:flex;gap:6px;align-items:center}form.inline button{margin:0;padding:6px 10px}form.inline select,form.inline input{width:auto;padding:6px 8px}
.report{border-top:1px solid var(--line);padding-top:8px;margin-top:8px}.report.done{opacity:.6}
fieldset.plain{border:0;padding:0;margin:14px 0 0;min-width:0}fieldset.plain legend{font-size:14px;font-weight:500;padding:0;margin:0 0 4px}fieldset.plain label{display:flex;gap:10px;align-items:flex-start;margin:8px 0;font-weight:400}fieldset.plain input{width:auto;flex:none;margin:3px 0 0}
ul.plain{list-style:none;padding:0}ul.plain li{display:flex;justify-content:space-between;align-items:center;gap:8px;padding:8px 0;border-bottom:1px solid var(--line)}
ul.plain li.mem{flex-wrap:wrap;padding:12px 0}.mem .who{flex:1 1 240px;min-width:0;overflow-wrap:anywhere}.mem .macts{display:flex;flex-wrap:wrap;gap:6px}.mem .macts form.inline{margin:0}.mem .macts button{white-space:nowrap}
.thumb{display:block;max-width:160px;max-height:160px;border-radius:8px;border:1px solid var(--line);margin:4px 0}
.row{display:flex;gap:8px;flex-wrap:wrap}
code{font-size:13.5px;background:var(--bg);border:1px solid var(--line);border-radius:6px;padding:2px 6px;word-break:break-all}
.pill{display:inline-flex;align-items:center;gap:6px;font-size:13px;font-weight:500;padding:3px 10px;border-radius:999px;background:var(--bg);border:1px solid var(--line);color:var(--fg);white-space:nowrap}
.pill::before{content:"";width:8px;height:8px;border-radius:50%;background:var(--muted)}.pill.live::before{background:var(--live)}.pill.wait{background:var(--sun-soft);border-color:transparent}.pill.wait::before{background:var(--sun)}
.pill.plain::before{display:none}
.formcard{max-width:720px}.fields{columns:300px;column-gap:32px}.fld{break-inside:avoid;padding-bottom:14px}.fld>label:first-child{margin-top:0}.fld .check{margin-top:4px}.fld textarea{min-height:72px}.fld .thumb{max-height:96px}
.welcome{display:flex;flex-wrap:wrap;gap:12px 24px;align-items:center;justify-content:space-between;background:var(--fg);color:var(--bg);border-radius:var(--radius);padding:16px 20px;margin:0 0 16px;font-size:15px;line-height:1.55}.welcome strong{color:var(--bg)}.welcome>div:first-child{flex:1 1 420px}.welcome .acts{display:flex;gap:8px;flex-wrap:wrap}.welcome .button{margin:0;background:var(--bg);color:var(--fg);border-color:var(--bg)}.welcome .button.secondary{background:transparent;color:var(--bg);border-color:color-mix(in srgb,var(--bg) 55%,transparent)}
.howto{margin:0;padding-inline-start:20px;display:grid;gap:10px}.pagehead .acts form.inline button{margin:0}.settings{max-width:720px}.settings .card{margin-bottom:16px}@media(min-width:760px){.formcard{padding:28px 32px}}
.tables{display:grid;grid-template-columns:repeat(auto-fill,minmax(180px,1fr));gap:10px}
.tables a{display:block;background:var(--card);border:1px solid var(--line);border-radius:12px;padding:14px 16px;text-decoration:none;color:var(--fg)}
.tables a:hover{border-color:var(--accent)}.tables strong{display:block;font-weight:500}.tables span{font-size:14px;color:var(--muted);font-variant-numeric:tabular-nums}
.shell{max-width:1320px;margin:0 auto;padding:0 20px;display:grid;grid-template-columns:minmax(0,1fr);gap:24px}.sidenav{min-width:0}
@media(min-width:1000px){.shell{grid-template-columns:232px minmax(0,1fr);gap:32px}}
.appmain{min-width:0;max-width:none;margin:0;padding:24px 0 40px}body.app .bar-top .in{max-width:1320px}.grid2>.panel,.grid2>.panel+.panel{margin-top:0}.cur{text-transform:uppercase}
.sidenav{padding-top:24px}
@media(min-width:1000px){.sidenav{position:sticky;top:0;align-self:start;max-height:100vh;overflow:auto;padding-bottom:24px}}
.sidenav .who{margin:0 0 18px}.sidenav .who strong{display:block;font-size:17px;font-weight:600;overflow-wrap:anywhere}.sidenav .who .pill{margin-top:6px}
.sidenav .who a.site{display:inline-block;margin-top:8px;font-size:14px}
.sidenav h3{font-size:12px;font-weight:500;color:var(--muted);margin:18px 0 6px;letter-spacing:.02em}
.sidenav ul{list-style:none;margin:0;padding:0}.sidenav li a{display:block;padding:7px 10px;border-radius:8px;color:var(--fg);text-decoration:none;font-size:15px;border-inline-start:3px solid transparent}
.sidenav li a:hover{background:var(--accent-soft)}
.navbadge{display:inline-block;min-width:20px;margin-inline-start:6px;padding:0 6px;border-radius:999px;background:var(--live);color:#fff;font-size:12px;font-weight:600;line-height:20px;text-align:center;vertical-align:1px}.sidenav li a[aria-current]{background:var(--card);border-inline-start-color:var(--gold);font-weight:500;box-shadow:0 1px 2px rgb(19 32 58 / .06)}
@media(max-width:999px){.sidenav{padding-top:16px}.sidenav .who{display:flex;flex-wrap:wrap;align-items:center;gap:6px 12px;margin:0 0 10px}.sidenav .who .pill{margin:0}.sidenav .who a.site{margin:0}
.sidenav nav{display:flex;gap:6px;overflow-x:auto;padding-bottom:6px;scrollbar-width:thin}.sidenav h3{display:none}.sidenav ul{display:contents}
.sidenav li a{white-space:nowrap;border:1px solid var(--line);border-radius:999px;padding:6px 12px;background:var(--card);font-size:14px}.sidenav li a[aria-current]{border-color:var(--fg);background:var(--fg);color:var(--bg)}
.appmain{padding-top:8px}.kpi{padding:14px}.kpi .v{font-size:22px}.pagehead h1{font-size:24px}}
.pagehead{display:flex;flex-wrap:wrap;gap:12px 20px;align-items:flex-end;justify-content:space-between;margin-bottom:16px}.pagehead h1{margin:0;font-size:30px;line-height:1.15}
.tabs{display:flex;gap:4px 24px;flex-wrap:wrap;border-bottom:1px solid var(--line);margin:-4px 0 18px}
.tabs a{padding:8px 0 10px;margin-bottom:-1px;font-size:15px;color:var(--muted);text-decoration:none;border-bottom:2px solid transparent}.tabs a:hover{color:var(--fg)}
.tabs a[aria-current]{color:var(--fg);font-weight:500;border-bottom-color:var(--gold)}
.pagehead .sub{color:var(--muted);font-size:16px;margin:6px 0 0;max-width:46em}.pagehead .acts{display:flex;gap:8px;flex-wrap:wrap}.pagehead .acts .button{margin:0}
.seg{display:inline-flex;border:1px solid var(--line);border-radius:10px;overflow:hidden;background:var(--card)}.seg a{padding:7px 12px;font-size:14px;color:var(--fg);text-decoration:none}.seg a+a{border-inline-start:1px solid var(--line)}
.seg a[aria-current]{background:var(--fg);color:var(--bg)}
.kpis{display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:12px;margin-bottom:16px}
.kpi{background:var(--card);border:1px solid var(--line);border-radius:var(--radius);padding:16px 18px}a.kpi{display:block;color:var(--fg);text-decoration:none;transition:border-color .15s,box-shadow .15s}a.kpi:hover{border-color:color-mix(in srgb,var(--fg) 35%,var(--line));box-shadow:0 10px 28px -20px rgb(19 32 58 / .5)}.kpi .l{font-size:13px;color:var(--muted)}
.kpi .v{font-size:28px;font-weight:600;letter-spacing:-.02em;line-height:1.2;margin:4px 0 2px;font-variant-numeric:tabular-nums;overflow-wrap:anywhere}.kpi .n{font-size:13px;color:var(--muted)}
.delta{font-size:12.5px;font-weight:500;padding:1px 7px;border-radius:999px;background:var(--bg);margin-inline-start:6px;white-space:nowrap}.delta.up{color:var(--live)}.delta.down{color:var(--bad)}
.grid2{display:grid;gap:16px}@media(min-width:900px){.grid2{grid-template-columns:1fr 1fr}}
.panel{background:var(--card);border:1px solid var(--line);border-radius:var(--radius);padding:18px 20px;min-width:0}.panel+.panel,.grid2+.panel,.panel+.grid2,.grid2+.grid2{margin-top:16px}
.panel h2{font-size:16px;margin:0}.panel .ph{display:flex;justify-content:space-between;align-items:baseline;gap:12px;margin-bottom:14px;flex-wrap:wrap}.panel .ph .muted{font-size:13px}
.chart{position:relative}.chart .plot{display:flex;align-items:flex-end;gap:2px;height:168px;border-bottom:1px solid var(--line);background:linear-gradient(var(--line),var(--line)) top/100% 1px no-repeat}
.chart .b{flex:1;position:relative;height:100%;display:flex;align-items:flex-end;outline:none}
.chart .b i{display:block;width:100%;background:var(--series);border-radius:4px 4px 0 0;min-height:0}.chart .b.today i{background:var(--gold)}
.chart .b:hover i,.chart .b:focus i{filter:brightness(1.25)}
.chart .b .tip{display:none;position:absolute;bottom:calc(100% + 6px);left:50%;transform:translateX(-50%);background:var(--fg);color:var(--bg);font-size:12.5px;line-height:1.35;padding:6px 9px;border-radius:7px;white-space:nowrap;z-index:5;pointer-events:none}
.chart .b:hover .tip,.chart .b:focus .tip{display:block}.chart .b:first-child .tip{left:0;transform:none}.chart .b:last-child .tip{left:auto;right:0;transform:none}
.chart .top{position:absolute;top:-9px;inset-inline-end:0;font-size:12px;color:var(--muted);background:var(--card);padding-inline-start:6px}
.chart .ticks{display:flex;justify-content:space-between;font-size:12px;color:var(--muted);margin-top:6px}
.chart .empty{height:168px;display:flex;align-items:center;justify-content:center;text-align:center;color:var(--muted);font-size:14px;border:1px dashed var(--line);border-radius:10px;padding:16px}
details.astable{margin-top:10px;font-size:13px}details.astable summary{cursor:pointer;color:var(--muted)}details.astable table{margin-top:8px}
.bars{list-style:none;margin:0;padding:0;display:grid;gap:8px}.bars li{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:4px 12px;font-size:14px}
.bars .nm{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.bars .ct{font-variant-numeric:tabular-nums;color:var(--muted)}
.bars .tr{grid-column:1/-1;height:6px;border-radius:3px;background:var(--bg)}.bars .tr i{display:block;height:100%;border-radius:3px;background:var(--series)}
.toolbar{display:flex;flex-wrap:wrap;gap:8px;align-items:center;margin-bottom:12px}.toolbar form.search{display:flex;gap:6px;flex:1;min-width:220px;max-width:420px}.toolbar form.search input{margin:0;min-width:0}.toolbar form.search button{white-space:nowrap}
.toolbar .button,.toolbar button{margin:0}.toolbar .sp{flex:1}
details.pick{position:relative}details.pick summary{list-style:none;cursor:pointer;padding:10px 14px;border:1px solid var(--line);border-radius:8px;background:var(--card);font-size:15px}details.pick summary::-webkit-details-marker{display:none}
details.pick .menu{position:absolute;z-index:20;inset-inline-end:0;top:calc(100% + 6px);background:var(--card);border:1px solid var(--line);border-radius:12px;padding:12px 14px;min-width:240px;max-height:60vh;overflow:auto;box-shadow:0 12px 32px -12px rgb(0 0 0 / .3)}
details.pick .menu label{display:flex;gap:8px;align-items:center;margin:6px 0;font-weight:400}details.pick .menu input{width:auto}details.pick .menu button{width:100%;margin-top:10px}
table.rx{border-collapse:separate;border-spacing:0;width:100%;font-size:14.5px}
table.rx th{position:sticky;top:0;background:var(--card);z-index:1;text-align:start;font-weight:500;font-size:13px;color:var(--muted);padding:10px 12px;border-bottom:1px solid var(--line);white-space:nowrap}
table.rx th a{color:inherit;text-decoration:none}table.rx th a:hover{color:var(--fg)}table.rx th .dir{color:var(--gold-text);margin-inline-start:4px}
table.rx td{padding:11px 12px;border-bottom:1px solid var(--line);vertical-align:middle;max-width:280px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
table.rx tbody tr:hover td{background:var(--accent-soft)}
.perr{margin:6px 0 0;white-space:normal;text-align:start}.perr .ptext{margin:0;color:var(--bad);font-weight:500;overflow-wrap:anywhere}.perr .pwhere{margin:2px 0 0;font-size:13px;color:var(--muted)}
.perr details{margin-top:4px;font-size:13px}.perr summary{cursor:pointer;color:var(--muted)}.perr pre{margin:6px 0 0;padding:10px;border-radius:8px;background:var(--bg);font:12.5px/1.45 ui-monospace,SFMono-Regular,Menlo,monospace;white-space:pre-wrap;overflow-wrap:anywhere;max-height:240px;overflow:auto}
table.rx td.stack{white-space:normal;max-width:420px}table.rx td.stack .when{white-space:nowrap}table.rx td.stack .jres{display:block;font-size:13.5px;overflow-wrap:anywhere;margin-top:2px}table.rx td.id a{font-weight:600;font-variant-numeric:tabular-nums}
table.rx td.num{font-variant-numeric:tabular-nums}table.rx img{width:40px;height:40px;object-fit:cover;border-radius:8px;display:block}
.tablebox{background:var(--card);border:1px solid var(--line);border-radius:var(--radius);overflow:auto;max-height:72vh}
.tag{display:inline-block;font-size:12.5px;font-weight:500;padding:2px 9px;border-radius:999px;background:var(--bg);border:1px solid var(--line);white-space:nowrap}
.pager{display:flex;flex-wrap:wrap;gap:6px 14px;align-items:center;justify-content:space-between;margin-top:14px;font-size:14px}
.pager .pages{display:flex;gap:4px;flex-wrap:wrap}.pager .pages a,.pager .pages span{min-width:36px;height:36px;display:inline-flex;align-items:center;justify-content:center;border-radius:8px;border:1px solid var(--line);background:var(--card);color:var(--fg);text-decoration:none;padding:0 8px}
.pager .pages a[aria-current]{background:var(--fg);color:var(--bg);border-color:var(--fg)}.pager .pages span{border:0;background:none}
.pager form{display:flex;gap:6px;align-items:center}.pager form label{white-space:nowrap}.pager select{width:auto;padding:6px 8px;margin:0}
@media(max-width:760px){.tablebox{background:none;border:0;max-height:none;overflow:visible}
table.rx,table.rx tbody{display:block}table.rx thead{display:none}
table.rx tr{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:2px 12px;background:var(--card);border:1px solid var(--line);border-radius:14px;padding:12px 14px;margin-bottom:10px}
table.rx tbody tr:hover td{background:none}
table.rx td{grid-column:1/-1;display:flex;justify-content:space-between;align-items:center;gap:12px;border:0;padding:4px 0;max-width:none;white-space:normal;text-align:end}
table.rx td::before{content:attr(data-label);color:var(--muted);font-size:13px;text-align:start;flex:none}
table.rx td.t{grid-column:1;grid-row:1;font-weight:600;font-size:16px;text-align:start;display:block}table.rx td.t::before,table.rx td.id::before{display:none}
table.rx td.stack{display:block;text-align:start}table.rx td.stack::before{display:block;margin-bottom:2px}table.rx td.stack .when{white-space:normal}
table.rx td.id{grid-column:2;grid-row:1;justify-content:flex-end}table.rx td.act{justify-content:flex-end}table.rx td.act::before{display:none}}
@media (max-width:640px){main{margin-top:20px}.card{padding:18px}.bar input{width:100%}.bar form{flex:1}}
/* fit: from tablet width the console fills the screen exactly; blocks stretch into a bento and scroll inside themselves only when their data is longer */
@media(min-width:1000px) and (min-height:600px){
html{height:100%}body.app{height:100%;display:flex;flex-direction:column;overflow:hidden}
body.app .bar-top{flex:none}body.app .bar-top .in{max-width:none;padding:8px 28px;min-height:56px}
body.app .shell{flex:1 1 0;min-height:0;width:100%;max-width:none;padding:0 28px;grid-template-rows:minmax(0,1fr)}
body.app .sidenav{position:static;height:100%;max-height:none;overflow:auto;scrollbar-width:none;padding:20px 0}
.appmain{display:flex;flex-direction:column;height:100%;padding:20px 0;overflow:auto;scrollbar-width:thin}
.appmain>*{flex:none}.appmain>.fill{flex:1 1 0;min-height:0;margin-bottom:0}
.appmain>:last-child:not(.fill):not(.pager):not(script):not(style):not(.pagehead):not(.tabs){flex:1 0 auto;margin-bottom:0}
.appmain>.bento.bill,.appmain>.settings-grid.bento{flex:none}.bento.bill{grid-template-rows:none;grid-auto-rows:auto;align-content:start}.bill details.usage>summary{list-style:none;cursor:pointer;display:flex;justify-content:space-between;align-items:center;gap:10px;min-height:44px}.bill details.usage>summary::-webkit-details-marker{display:none}.bill .compare>summary{cursor:pointer;min-height:44px;display:flex;align-items:center}.bill .tiers{flex:none;overflow:visible}@media(min-width:1200px){.bill .tiers{grid-template-columns:repeat(4,minmax(0,1fr))}}
.settings-grid.bento{align-content:start;align-items:stretch;grid-template-columns:repeat(3,minmax(0,1fr));grid-template-rows:auto auto}
.settings-grid.bento>:nth-child(1){grid-area:1/1}.settings-grid.bento>:nth-child(3){grid-area:2/1}.settings-grid.bento>:nth-child(2){grid-area:1/2}.settings-grid.bento>:nth-child(4){grid-area:2/2}.settings-grid.bento>:nth-child(5){grid-area:1/3/3/4}
.settings-grid .panel,.bill .panel{font-size:15.5px}.settings-grid .panel h2,.bill .panel h2{font-size:19px}.settings-grid .muted,.bill .muted,.settings-grid .kv,.bill table{font-size:15px}.settings-grid .fine,.bill .fine{font-size:14px}.settings-grid label,.bill .meter{font-size:15px}.bill .tier ul{font-size:14.5px}.bill .tier .tag{font-size:14.5px}.bill .tier .price{font-size:22px;line-height:1.25}.bill .tier{padding:16px}
.connect.fill{font-size:15px}.formcard,.settings{max-width:none}
.bcell{overflow:auto;scrollbar-width:thin}
.bento{display:grid;gap:14px;grid-auto-rows:minmax(0,1fr)}.ovw{grid-template-columns:minmax(0,1.6fr) minmax(0,1fr);grid-template-rows:minmax(0,1fr) minmax(0,1fr)}.ovw .tables{grid-template-columns:repeat(auto-fill,minmax(150px,1fr))}@media(max-width:999px){.ovw{grid-template-columns:1fr}.ovw>*{grid-area:auto!important}}.bento>*{min-height:0;min-width:0;margin:0!important}
.col{display:flex;flex-direction:column}.col>*{flex:none}.col>.grow{flex:1 1 0;min-height:0;overflow:auto;scrollbar-width:thin}
.fill .tablebox,.tablebox.fill{max-height:none}
body.app:not(.own) .sidenav li a{padding:5px 10px}body.app:not(.own) .sidenav h3{margin:12px 0 4px}body.app:not(.own) .sidenav .who{margin-bottom:12px}
.grow thead th{position:sticky;top:0;background:var(--card);z-index:1}
.fitchart{display:flex;flex-direction:column}.fitchart>.chart{flex:1 1 0;min-height:0;display:flex;flex-direction:column;margin:0}
.fitchart>.chart>.plot,.fitchart>.chart>.empty{flex:1 1 0;min-height:48px;height:auto}
.tiles.grow,.kpis.grow{grid-auto-rows:minmax(0,1fr);align-content:stretch;overflow:hidden}
/* no zoom: text keeps its size, so each block takes the height its content needs and the page scrolls (Arif, 31 Dec) */
.appmain>.fill{flex:none!important;min-height:auto!important}.bento.fill{grid-template-rows:none!important;grid-auto-rows:auto!important;align-content:start}
.col>.grow,.bcell{flex:none;min-height:auto;overflow:visible}.tiles.grow,.kpis.grow{grid-auto-rows:auto;overflow:visible}
.fitchart>.chart{flex:none}.fitchart>.chart>.plot,.fitchart>.chart>.empty{flex:none;height:200px}
}
@media(min-width:1000px) and (max-width:1180px) and (min-height:600px){body.app .shell{grid-template-columns:200px minmax(0,1fr);gap:22px;padding:0 20px}}
@media(max-width:999px){.bento{display:grid;gap:14px;grid-template-columns:minmax(0,1fr)!important;grid-template-rows:none!important;grid-auto-rows:auto!important}
.bento>*{grid-area:auto!important;grid-column:auto!important;min-height:0}.bento>.fitchart{min-height:240px}.fitchart>.chart>.plot{height:168px}
.grid2{grid-template-columns:minmax(0,1fr)!important}.panel,.card{min-width:0}.appmain{overflow-wrap:anywhere}
.pagehead .acts{width:100%}.pagehead h1{font-size:26px}.sub{font-size:15px}
.tabs{flex-wrap:nowrap;overflow-x:auto;scrollbar-width:none}.tabs::-webkit-scrollbar{display:none}.tabs a{white-space:nowrap}
.seg{max-width:100%;overflow-x:auto;flex-wrap:nowrap}.seg a{white-space:nowrap}
.welcome .acts{width:100%}.welcome .button{flex:1}}

.menubtn{display:none}
@media(max-width:999px){
body.app .menubtn{display:inline-flex;flex-direction:column;justify-content:center;align-items:center;gap:5px;width:44px;height:44px;min-height:44px;margin:0;padding:0;border:1px solid var(--line);border-radius:10px;background:var(--card);color:var(--fg);order:3}
.menubtn span{display:block;width:20px;height:2px;flex:none;border-radius:2px;background:currentColor;transition:transform .2s,opacity .2s}
body.menu-open .menubtn span:nth-child(1){transform:translateY(7px) rotate(45deg)}body.menu-open .menubtn span:nth-child(2){opacity:0}body.menu-open .menubtn span:nth-child(3){transform:translateY(-7px) rotate(-45deg)}
body.app .bar-top .in{flex-wrap:nowrap}body.app .bar-top nav{margin-inline-start:auto}
body.app .sidenav nav,body.app .sidenav .signout{display:none}body.app .sidenav{padding-bottom:4px}
body.menu-open{overflow:hidden}
body.menu-open .sidenav{position:fixed;inset:var(--barh,69px) 0 0 0;z-index:40;background:var(--bg);overflow:auto;padding:20px 20px 40px}
body.menu-open .sidenav nav{display:block;overflow:visible;padding:0}body.menu-open .sidenav .signout{display:block}
body.menu-open .sidenav h3{display:block;font-size:13px;margin:22px 0 6px}body.menu-open .sidenav ul{display:block}
body.menu-open .sidenav li a{display:block;white-space:normal;border:0;border-inline-start:3px solid transparent;border-radius:10px;padding:12px 14px;background:none;font-size:17px;color:var(--fg)}
body.menu-open .sidenav li a[aria-current]{background:var(--card);color:var(--fg);border-inline-start-color:var(--gold);font-weight:600}
body.menu-open .sidenav .signout button{width:100%;margin-top:24px;padding:12px}}
@media (prefers-reduced-motion:reduce){*{transition:none!important;animation:none!important}}
/* Phones: the owner pages drop their boxes and use the whole width; sections are split by a line. */.dashk .kpi{position:relative;display:block;color:var(--fg);text-decoration:none;transition:border-color .15s,box-shadow .15s,transform .15s}.dashk .kpi:hover{border-color:color-mix(in srgb,var(--fg) 35%,var(--line));box-shadow:0 10px 24px -18px rgb(19 32 58 / .6);transform:translateY(-1px)}.dashk .kpi:focus-visible{outline:2px solid var(--gold);outline-offset:2px}.dashk .kpi[aria-current]{border-color:var(--fg);box-shadow:inset 0 0 0 1px var(--fg)}.golink{cursor:pointer;transition:border-color .15s,box-shadow .15s}.golink:hover{border-color:color-mix(in srgb,var(--fg) 35%,var(--line));box-shadow:0 10px 24px -18px rgb(19 32 58 / .6)}.golink h2 a{color:inherit;text-decoration:none}.golink h2 a::after{content:" →";color:var(--muted);font-weight:400}.golink h2 a:hover{color:var(--accent)}@media(max-width:760px){body.app{background:var(--card)}body.app :is(.panel,.card,.kpi,.tcard,.tier,.appcard,.empty,.tablebox){background:none;border:0;border-radius:0;box-shadow:none;padding-inline:0}body.app :is(.panel,.card,.tcard,.tier){border-top:1px solid var(--line);padding-top:18px;padding-bottom:4px}body.app .toolbar form.search{flex-basis:100%;max-width:none}body.app .bento{gap:6px}body.app .bento>:first-child{border-top:0;padding-top:4px}body.app .kpis{grid-template-columns:repeat(2,minmax(0,1fr));gap:4px 16px}body.app .dashk a.kpi .l::after{content:" →";color:var(--muted)}body.app .dashk a.kpi:hover{box-shadow:none;transform:none}body.app .kpi{padding-block:8px}body.app table.rx tr{background:none;border:0;border-radius:0;border-bottom:1px solid var(--line);padding:12px 0;margin:0}body.app table.rx tr:last-child{border-bottom:0}body.app .tables{grid-template-columns:minmax(0,1fr);gap:0}body.app .tables a{background:none;border:0;border-bottom:1px solid var(--line);border-radius:0;padding:12px 0}body.app .apps{gap:0}body.app .appcard{display:grid;grid-template-columns:64px minmax(0,1fr);gap:0 14px;align-items:start;border-top:1px solid var(--line);padding-block:16px}body.app .appcard .cover{aspect-ratio:1;border:1px solid var(--line);border-radius:12px}body.app .appcard .cover span{font-size:30px}body.app .appcard .cbadge{display:none}body.app .appcard .body{padding:0}body.app .appcard .figs{background:none;padding:0}body.app .dashk .kpi[aria-current]{box-shadow:inset 3px 0 0 var(--fg);padding-inline-start:12px}}
/* The overview: each block says in one line what it is for; daily work first, then the agent, then the site's content. */
.help{color:var(--muted);font-size:13.5px;line-height:1.5;margin:-6px 0 14px;max-width:52em}:is(input,select,textarea,.phone,.rxcolor,.rxaff,.rxstep,.rxphoto)+.help,.phone+script+.help{margin-top:6px}.panel .ph+.help{margin-top:-8px}
.kpi .v .delta{font-size:12px;vertical-align:4px}.kpi .n{line-height:1.4;margin-top:2px}
.dash .tables b{color:var(--live);font-weight:500}.dash .data h3{font-size:13px;font-weight:600;letter-spacing:.04em;text-transform:uppercase;color:var(--fg);margin:4px 0 8px}.dash .data .tables+h3{margin-top:22px}.dash .data .help{margin:0 0 6px}.dash .tables{display:block}.dash .tables a{display:flex;justify-content:space-between;align-items:baseline;gap:12px;background:none;border:0;border-bottom:1px solid var(--line);border-radius:0;padding:9px 2px}.dash .tables a:last-child{border-bottom:0}.dash .tables a:hover{background:var(--accent-soft)}.dash .tables a strong{font-weight:500}.dash .tables a strong::after{content:" ›";color:var(--muted)}.dash .tables span{flex:none;text-align:end;font-size:13.5px}
.dash .agent{background:linear-gradient(160deg,color-mix(in srgb,#25d366 9%,var(--card)),var(--card) 70%);border-color:color-mix(in srgb,#25d366 30%,var(--line))}
.dash .agent h2{display:flex;align-items:center;gap:8px}.dash .agent .wa{width:22px;height:22px;flex:none;border-radius:50%;background:#25d366 url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='white' stroke-width='2.2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M20 11.5a8 8 0 0 1-11.8 7L4 20l1.5-4.1A8 8 0 1 1 20 11.5z'/%3E%3C/svg%3E") center/14px no-repeat}
.dash .agent .big{font-size:26px;font-weight:600;margin:0 0 6px;font-variant-numeric:tabular-nums}.dash .agent .big span{font-size:14px;font-weight:400;color:var(--muted)}
.dash .agent>a{display:inline-flex;align-items:center;min-height:40px;font-weight:500;text-decoration:none;color:var(--fg)}.dash .agent>a::after{content:"→";margin-inline-start:6px;color:var(--muted)}.dash .agent>a:hover{color:var(--accent)}
.dash .agent .help{margin-bottom:6px}
table.days{width:100%;border-collapse:collapse;margin-top:8px;font-size:13.5px}table.days th{text-align:start;font-weight:500;color:var(--muted);padding:6px 0;border-bottom:1px solid var(--line)}table.days td{padding:7px 0;border-bottom:1px solid var(--line);white-space:normal;overflow-wrap:anywhere}table.days td+td,table.days th+th{text-align:end;padding-inline-start:12px}
@media(min-width:1000px) and (min-height:600px){.ovw.dash{grid-template-rows:minmax(0,1fr) minmax(0,1fr) auto}.dash .data{grid-area:1/2/4/3;overflow:auto;scrollbar-width:thin}.dash .vis{grid-area:1/1}.dash .sal{grid-area:2/1}.dash .agent{grid-area:3/1;display:grid;grid-template-columns:auto minmax(0,1fr) auto;align-items:center;gap:4px 18px;padding-block:14px}.dash .agent .ph{margin:0}.dash .agent .help{margin:0}.dash .agent .big{margin:0}.dash .agent .ph .pill{display:none}.dash .fitchart>.chart>.empty{min-height:72px}}


@media(max-width:999px){.dash.bento>.fitchart{min-height:0}.dash .chart .empty{height:auto;min-height:96px}}
@media(min-width:640px) and (max-width:999px){.dash.bento{grid-template-columns:repeat(2,minmax(0,1fr))!important}.dash.bento>.data,.dash.bento>.agent{grid-column:1/-1!important}}
/* Phones: the overview keeps its cards, on a grey page, so each block reads as one thing. */
@media(max-width:760px){body.app:has(.dash){background:var(--bg)}body.app:has(.dash) .kpis{grid-template-columns:repeat(2,minmax(0,1fr));gap:10px}
body.app:has(.dash) .kpi{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:12px 14px}body.app:has(.dash) .kpi .v{font-size:21px}body.app:has(.dash) .kpi .n{font-size:12.5px}
body.app .dash.bento{gap:12px}body.app .dash :is(.panel){background:var(--card);border:1px solid var(--line);border-radius:14px;padding:16px;margin:0}body.app .dash .agent{background:linear-gradient(160deg,color-mix(in srgb,#25d366 9%,var(--card)),var(--card) 70%);border-color:color-mix(in srgb,#25d366 30%,var(--line))}
body.app .dash .tables a{padding:12px 0}body.app .dash .tables a:last-child{border-bottom:0;padding-bottom:2px}body.app .dash .tables a{display:flex;justify-content:space-between;align-items:baseline;gap:12px}body.app .dash .tables a strong{font-weight:500}body.app .dash .tables span{text-align:end;flex:none}
body.app .dash.bento>:first-child{border-top:1px solid var(--line);padding-top:16px}body.app .dash .fitchart{min-height:0}body.app .dash .chart .empty{height:auto;min-height:96px}
body.app:has(.dash) .note{border-radius:12px;font-size:14px}}
{{template "apptheme"}}</style>{{template "uikit"}}</head>{{end}}
{{define "fonts"}}<link rel="preconnect" href="https://fonts.googleapis.com"><link rel="preconnect" href="https://fonts.gstatic.com" crossorigin><link href="https://fonts.googleapis.com/css2?family=Readex+Pro:wght@300;400;500;600;700&display=swap" rel="stylesheet">{{end}}
{{define "bottom"}}</main></body></html>{{end}}

{{define "welcome"}}{{template "auth" "Welcome"}}<div class="card"><h1>Renoxium</h1>
<p>Build and run your online store by chatting with ChatGPT or Claude.</p>
<p class="muted">Add this connector address to your agent:</p><p><code>{{.MCP}}</code></p>
<p><a href="/connect">How to connect ChatGPT or Claude</a></p>
<div class="row"><a href="/signup">Create an account</a> · <a href="/login">Sign in</a></div>
<p class="muted" style="margin-top:16px"><a href="/abuse">Report an app</a></p></div>{{template "authbottom"}}{{end}}

{{define "abuse"}}{{template "top" "Report an app"}}<form class="card" method="post" action="/abuse"><h1>Report an app</h1>
<p class="muted">Tell us about an app on Renoxium that is used for phishing, scams, malware or anything illegal.</p>
{{with .Error}}<p class="error">{{.}}</p>{{end}}<input type="hidden" name="csrf" value="{{.CSRF}}">
<label for="address">App address</label><input id="address" name="address" required placeholder="https://name.renoxium.app" value="{{.Address}}">
<label for="details">What is wrong?</label><textarea id="details" name="details" required>{{.Details}}</textarea>
<label for="contact">Your email (optional, if you want an answer)</label><input id="contact" name="contact" type="email" value="{{.Contact}}">
<div style="position:absolute;left:-9999px" aria-hidden="true"><label for="website">Leave this empty</label><input id="website" name="website" tabindex="-1" autocomplete="off"></div>
<button>Send report</button></form>{{template "bottom"}}{{end}}

{{define "dashboard"}}{{template "owntop" .}}{{template "owncss"}}<style>
.dash{display:grid;gap:20px}@media(min-width:1100px){.dash{grid-template-columns:minmax(0,1fr) 320px;align-items:start}}
.apps{display:grid;gap:16px}@media(min-width:640px){.apps{grid-template-columns:repeat(auto-fill,minmax(260px,1fr))}}
.appcard{background:var(--card);border:1px solid var(--line);border-radius:var(--radius);display:flex;flex-direction:column;overflow:hidden;transition:border-color .15s,box-shadow .15s}
.appcard .body{padding:16px 20px 18px;display:flex;flex-direction:column;gap:12px}
.appcard .cover{flex:none;aspect-ratio:16/10;position:relative;display:flex;align-items:center;justify-content:center;background:var(--accent-soft);border-bottom:1px solid var(--line);text-decoration:none;overflow:hidden}
.appcard .cover span{font-size:72px;font-weight:600;line-height:1;text-transform:uppercase;color:var(--muted);opacity:.35}
.appcard .cover img{position:absolute;inset:0;width:100%;height:100%;object-fit:cover;object-position:top;display:block}

.appcard:hover{border-color:color-mix(in srgb,var(--fg) 35%,var(--line));box-shadow:0 10px 28px -20px rgb(19 32 58 / .5)}
.appcard h2{font-size:18px;margin:0}.appcard h2 a{color:var(--fg);text-decoration:none}.appcard h2 a:hover{color:var(--accent)}
.appcard .top{display:flex;justify-content:space-between;gap:8px;align-items:flex-start;flex-wrap:wrap}.appcard .host{font-size:13.5px;color:var(--muted);overflow-wrap:anywhere;margin:2px 0 0}
.figs{display:grid;grid-template-columns:repeat(auto-fit,minmax(88px,1fr));gap:10px 8px;background:var(--bg);border-radius:10px;padding:12px 14px;margin:0}
.figs div{min-width:0}.figs dt{font-size:12.5px;color:var(--muted)}.figs dd{margin:0;font-weight:600;font-size:16px;font-variant-numeric:tabular-nums;overflow-wrap:anywhere}.figs dd.bad{color:var(--bad)}
.appcard .acts{display:flex;gap:6px 16px;flex-wrap:wrap;align-items:center;font-size:14.5px;margin-top:auto}.appcard .acts .button{margin:0;padding:8px 14px}
.draft{font-size:14px;color:var(--muted);margin:0;background:var(--bg);border-radius:10px;padding:12px 14px}
.empty{background:var(--card);border:1px dashed var(--line);border-radius:var(--radius);padding:28px}.empty h2{font-size:20px}
.say{background:var(--accent-soft);border-radius:12px;padding:10px 14px;font-size:15px;margin:8px 0 0}
.steps{list-style:none;counter-reset:s;padding:0;margin:0 0 12px;display:grid;gap:12px;font-size:14.5px}.steps li{counter-increment:s;display:grid;grid-template-columns:26px 1fr;gap:10px;align-items:start}
.steps li::before{content:counter(s);width:26px;height:26px;border-radius:50%;background:var(--accent-soft);display:inline-flex;align-items:center;justify-content:center;font-size:13px;font-weight:600}
.copy{display:flex;flex-wrap:wrap;gap:6px;margin-top:8px}.copy input{flex:1 1 220px;min-width:0;font-size:13px;font-family:ui-monospace,monospace;padding:8px 10px;margin:0}.copy button{flex:none;white-space:nowrap;margin:0;padding:8px 12px;font-size:13px}
.side{display:grid;gap:16px}.side .panel+.panel{margin-top:0}
.dashk .kpi.bad{border-color:color-mix(in srgb,var(--bad) 45%,var(--line))}.dashk .kpi.bad .v{color:var(--bad)}.dashk .kpi.warn .v{color:var(--gold-text)}
.dashk .flag{margin-top:8px;display:inline-flex;align-items:center;gap:5px;font-size:11.5px;font-weight:600;padding:2px 8px;border-radius:999px;background:var(--sun-soft);color:var(--fg)}
.dashk .flag::before{content:"";width:7px;height:7px;border-radius:50%;background:var(--sun)}.dashk .kpi.bad .flag{background:color-mix(in srgb,var(--bad) 14%,var(--card));color:var(--bad)}.dashk .kpi.bad .flag::before{background:var(--bad);animation:pulse 1.6s ease-in-out infinite}
@keyframes pulse{50%{opacity:.35}}@media(prefers-reduced-motion:reduce){.dashk .kpi.bad .flag::before{animation:none}.dashk .kpi{transition:none}}
.showing{margin:0 0 12px;font-size:15px}@media(min-width:700px) and (max-width:1099px){body.app .kpis.dashk{grid-template-columns:repeat(3,minmax(0,1fr))}}@media(min-width:1100px){body.app .kpis.dashk{grid-template-columns:repeat(6,minmax(0,1fr))}}
.appcard.has-errors{border-color:color-mix(in srgb,var(--bad) 45%,var(--line))}.appcard.has-wait{border-color:color-mix(in srgb,var(--sun) 55%,var(--line))}
.cbadge{position:absolute;top:10px;inset-inline-end:10px;z-index:1;font-size:12.5px;font-weight:600;padding:4px 10px;border-radius:999px;box-shadow:0 4px 12px rgb(0 0 0 / .18)}
.cbadge.bad{background:var(--bad);color:#fff}.cbadge.wait{background:var(--sun);color:#13203a}
.appcard .alert{display:block;font-size:14px;border-radius:10px;padding:10px 12px;text-decoration:none;color:var(--fg)}.appcard .alert strong{font-weight:600}
.appcard .alert.bad{background:color-mix(in srgb,var(--bad) 10%,var(--card));border:1px solid color-mix(in srgb,var(--bad) 35%,transparent)}.appcard .alert.bad strong{color:var(--bad)}
.appcard .alert.wait{background:var(--sun-soft)}.appcard .alert::after{content:" →"}.appcard .alert:hover{text-decoration:underline}
@media(min-width:1100px) and (min-height:600px){.dash{grid-template-rows:minmax(0,1fr)}.dash>.bcell{display:flex;flex-direction:column;height:100%}.dash .apps{flex:none;align-content:start}.dash .empty{flex:none}.dash>.bcell:has(>.empty){height:auto;align-self:start}.dash:has(.empty)>.side{height:auto;grid-template-rows:none;align-self:start}
.side{height:100%;grid-template-rows:minmax(0,1.4fr) minmax(0,1fr);overflow:hidden}.side .panel{overflow:auto;scrollbar-width:thin}}
</style>
<div class="pagehead"><div><h1>Your apps</h1><p class="sub"><a href="/billing">{{.Plan}} plan</a> · {{.Total}} of {{.AppLimit}} app{{if ne .AppLimit 1}}s{{end}} used</p></div>
<div class="acts"><a class="button secondary" href="/templates">Browse templates</a>{{if .Total}}<a class="button" href="/connect">New app</a>{{end}}</div></div>
{{if not .User.Verified}}<form class="flash warn" method="post" action="/verify/resend" style="justify-content:space-between;align-items:center;flex-wrap:wrap"><span><strong>Confirm your email.</strong> You need it to publish apps and to reset your password if you forget it.</span><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="secondary" style="margin:0">Send the link again</button></form>{{end}}
{{if .Total}}<nav class="kpis dashk" aria-label="Your apps at a glance">
<a class="kpi" href="/#apps"{{if not .Show}} aria-current="true"{{end}}><div class="l">Apps</div><div class="v">{{.Total}}</div><div class="n">of {{.AppLimit}} on your plan</div></a>
<a class="kpi" href="/?show=live#apps"{{if eq .Show "live"}} aria-current="true"{{end}}><div class="l">Live</div><div class="v">{{.Live}}</div><div class="n">published sites</div></a>
<a class="kpi{{if .Waiting}} warn{{end}}" href="/?show=waiting#apps"{{if eq .Show "waiting"}} aria-current="true"{{end}}><div class="l">Waiting for you</div><div class="v">{{.Waiting}}</div><div class="n">to check and publish</div>{{if .Waiting}}<span class="flag">Check</span>{{end}}</a>
<a class="kpi" href="/?show=customers#apps"{{if eq .Show "customers"}} aria-current="true"{{end}}><div class="l">Customers</div><div class="v">{{.Customers}}</div><div class="n">accounts across your apps</div></a>
<a class="kpi" href="/?show=sales#apps"{{if eq .Show "sales"}} aria-current="true"{{end}}><div class="l">Card sales</div><div class="v">{{.Orders}}</div><div class="n">payments, last 30 days</div></a>
<a class="kpi{{if .Errors}} bad{{end}}" href="/errors"><div class="l">Recent errors</div><div class="v">{{.Errors}}</div><div class="n">on live sites</div>{{if .Errors}}<span class="flag">Needs attention</span>{{end}}</a></nav>{{end}}
<div class="dash fill"><div class="bcell" data-long id="apps">
{{if .Show}}<p class="showing">Showing {{len .Apps}} {{.ShowLabel}}. <a href="/#apps">Show all apps</a></p>{{end}}
{{if .Apps}}<div class="apps">{{range .Apps}}{{template "app_card" .}}{{end}}</div>
{{else if .Total}}<p class="muted">None right now.</p>
{{else}}<div class="empty"><h2>No apps yet</h2><p>Connect Renoxium to ChatGPT or Claude, then ask for what you need. Your assistant starts from a finished template and shows you a preview before anything goes live.</p>
<p class="say">"Build me an online store for my perfume shop in Dubai."</p><p class="say">"Make a booking site for my salon with three stylists."</p>
<div class="acts" style="margin-top:18px;display:flex;gap:10px 18px;flex-wrap:wrap;align-items:center"><a class="button" href="/connect" style="margin:0">Connect ChatGPT or Claude</a><a href="/templates">See the templates you can start from</a></div></div>{{end}}
{{if .Shared}}<h2 style="margin:28px 0 12px;font-size:18px">Shared with you</h2><div class="apps">{{range .Shared}}{{template "app_card" .}}{{end}}</div>{{end}}
</div><aside class="side"><section class="panel"><div class="ph"><h2>Build or change an app</h2></div>
<ol class="steps"><li><div>Add Renoxium to your AI assistant once: install it from the plugin directory in ChatGPT or Claude (<a href="/connect">steps</a>), or add this address as a custom connector:<div class="copy"><input id="mcp" readonly value="{{.MCP}}" aria-label="Connector address" onfocus="this.select()"><button type="button" class="secondary" onclick="var i=document.getElementById('mcp');i.select();navigator.clipboard&&navigator.clipboard.writeText(i.value);this.textContent='Copied'">Copy</button></div></div></li>
<li><div>Ask for a new app or a change.</div></li><li><div>Check the preview, then publish.</div></li></ol>
<p class="muted"><strong style="color:var(--fg)">No credits.</strong> Ask for changes as often as you like; nothing is counted per request.</p>
<p class="muted"><a href="/connect">Step-by-step for ChatGPT and Claude</a></p></section>
<section class="panel"><div class="ph"><h2>Start from a template</h2></div><p class="muted">Online store, appointments, home services, tours and rentals, quotes, property listings. Try each one live.</p><a href="/templates">Browse templates →</a></section></aside></div>{{template "appbottom"}}{{end}}

{{define "plainerr"}}<div class="perr"><p class="ptext">{{.Text}}</p>{{with .Where}}<p class="pwhere">In {{.}}</p>{{end}}{{if ne .Raw .Text}}<details><summary>Technical details</summary><pre>{{.Raw}}</pre></details>{{end}}</div>{{end}}

{{define "errors"}}{{template "owntop" .}}{{template "owncss"}}<style>
.errlist{list-style:none;padding:0;margin:0}.errlist li{padding:14px 0;border-top:1px solid var(--line);display:grid;gap:4px}.errlist li:first-child{border-top:0}
.errlist .meta{display:flex;flex-wrap:wrap;gap:4px 12px;font-size:13.5px;color:var(--muted)}.errlist .meta a{font-weight:600;color:var(--fg)}
.errlist .msg{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:13.5px;overflow-wrap:anywhere;white-space:pre-wrap;margin:0}
.errlist details summary{cursor:pointer;font-size:13.5px;color:var(--muted)}.fix{background:var(--accent-soft);border-radius:12px;padding:12px 14px;font-size:15px;margin:0 0 16px}
.chips{display:flex;flex-wrap:wrap;gap:8px;margin:0 0 16px}.chips a{padding:6px 12px;border:1px solid var(--line);border-radius:999px;background:var(--card);color:var(--fg);text-decoration:none;font-size:14px}
.chips a[aria-current]{background:var(--fg);color:var(--bg);border-color:var(--fg)}.chips b{font-weight:600;color:var(--bad);margin-inline-start:4px}.chips a[aria-current] b{color:inherit}
</style>
<div class="pagehead"><div><h1>Errors</h1><p class="sub">The latest errors on your live sites, newest first. {{if .Total}}{{.Total}} in all.{{end}}</p></div><div class="acts"><a class="button secondary" href="/">← Your apps</a></div></div>
{{if .Apps}}<nav class="chips" aria-label="Filter by app"><a href="/errors"{{if not .Only}} aria-current="true"{{end}}>All apps<b>{{.Total}}</b></a>{{range .Apps}}<a href="{{.Href}}"{{if .Current}} aria-current="true"{{end}}>{{.App}}<b>{{.Count}}</b></a>{{end}}</nav>
<p class="fix"><strong>To fix them,</strong> ask your AI assistant: "Check the Renoxium logs for {{if .Only}}{{.Only}}{{else}}my app{{end}} and fix the errors."</p>
<section class="panel"><ul class="errlist">{{range .Rows}}<li><div class="meta"><a href="/apps/{{.App}}/status">{{.App}}</a><span>{{.Time}}</span><span>version {{.Version}}</span><span>{{if eq .Source "browser"}}in the visitor's browser{{else}}on the server{{end}}</span></div>
{{template "plainerr" .Plain}}</li>{{end}}</ul></section>
{{else}}<section class="panel"><h2>No errors</h2><p class="muted">Your live sites have no recent errors.</p></section>{{end}}{{template "appbottom"}}{{end}}

{{define "app_card"}}<article class="appcard{{if .Errors}} has-errors{{else if eq .Status "wait"}} has-wait{{end}}"><a class="cover" href="/apps/{{.App}}" tabindex="-1" aria-hidden="true"><span>{{slice .App 0 1}}</span>{{with .Cover}}<img src="{{.}}" alt="" loading="lazy" onerror="this.remove()">{{end}}{{if .Errors}}<b class="cbadge bad">{{.Errors}} error{{if ne .Errors 1}}s{{end}}</b>{{else if eq .Status "wait"}}<b class="cbadge wait">To publish</b>{{end}}</a><div class="body"><div class="top"><div><h2><a href="/apps/{{.App}}">{{.App}}</a></h2>{{with .Role}}<p class="host">{{.}}</p>{{end}}{{if .LiveVersion}}<p class="host">{{.Host}}</p>{{end}}</div>
<span class="pill {{.Status}}">{{.StatusText}}</span></div>
{{if .Errors}}<a class="alert bad" href="/apps/{{.App}}/status"><strong>{{.Errors}} recent error{{if ne .Errors 1}}s{{end}}</strong> on the live site. See them</a>{{end}}
{{if eq .Status "wait"}}<a class="alert wait" href="/apps/{{.App}}/preview"><strong>Version {{.PreviewVersion}} is ready.</strong> Check it, then publish</a>{{end}}
{{if .LiveVersion}}<dl class="figs"><div><dt>Sales, 30 days</dt><dd>{{if .SalesCount}}{{.Sales}}{{else}}None{{end}}</dd></div><div><dt>Customers</dt><dd>{{.Visitors}}</dd></div>
<div><dt>Recent errors</dt><dd{{if .Errors}} class="bad"{{end}}>{{if .Errors}}<a href="/apps/{{.App}}/status">{{.Errors}}</a>{{else}}0{{end}}</dd></div></dl>
{{else}}<p class="draft">Preview version {{.PreviewVersion}} is ready to check. Publish it when you are happy and it goes live at {{.Host}}.</p>{{end}}
<div class="acts"><a class="button" href="/apps/{{.App}}">Manage</a>{{if .LiveVersion}}<a href="{{.LiveURL}}/">Open site</a>{{end}}<a href="/apps/{{.App}}/preview">Preview</a></div></div></article>{{end}}

{{define "turnstile"}}{{if .Turnstile}}<script src="https://challenges.cloudflare.com/turnstile/v0/api.js" async defer></script>
<div class="cf-turnstile" data-sitekey="{{.Turnstile}}" style="margin:12px 0 4px"></div>{{end}}{{end}}

{{define "identfield"}}<div class="idf">{{if .WhatsApp}}<div class="idtabs" role="radiogroup" aria-label="{{if .Group}}{{.Group}}{{else}}Send the code by{{end}}">
<input type="radio" name="method" value="whatsapp" id="{{.ID}}-wa"{{if ne .Method "email"}} checked{{end}}><label for="{{.ID}}-wa">WhatsApp</label>
<input type="radio" name="method" value="email" id="{{.ID}}-em"{{if eq .Method "email"}} checked{{end}}><label for="{{.ID}}-em">Email</label></div>
<div class="idwa"><label for="{{.ID}}-phone">WhatsApp number</label>{{template "phonefield" .PhoneField}}
<p class="help muted">Without the 0 at the start.{{if .PhoneHelp}} {{.PhoneHelp}}{{else if .Limited}} Number from another country? Use your email.{{end}}</p></div>
<div class="idem"><label for="{{.ID}}-email">Email</label><input id="{{.ID}}-email" name="email" type="email" autocomplete="email" value="{{.Email}}" placeholder="you@example.com">{{with .EmailHelp}}<p class="help muted">{{.}}</p>{{end}}</div>
{{else}}<input type="hidden" name="method" value="email"><label for="{{.ID}}-email">Email</label><input id="{{.ID}}-email" name="email" type="email" autocomplete="email" required value="{{.Email}}" placeholder="you@example.com">{{end}}</div>
{{end}}

{{define "login"}}{{template "auth" "Sign in"}}<div class="card"><h1>Sign in or create an account</h1>
<p class="muted" style="margin-top:0">{{if .WASignIn}}Send us one WhatsApp message, or get a 6-digit code.{{else}}We send you a 6-digit code.{{end}} No password needed; a new number or address gets an account straight away.</p>
{{if .WASignIn}}<form method="post" action="/login/whatsapp" class="wastart"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="next" value="{{.Next}}">
<button class="wabtn" style="width:100%;background:#25d366;border-color:#25d366;color:#fff">{{template "waglyph"}}Continue with WhatsApp</button></form>
<p class="muted" style="text-align:center;margin:14px 0 6px">or get a code</p>{{end}}
<form method="post" action="/login/code">{{with .Error}}<p class="error">{{.}}</p>{{end}}
<input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="next" value="{{.Next}}">
{{template "identfield" .Field}}
{{template "turnstile" .}}<button>Send code</button></form>
<details style="margin-top:8px"{{if eq .Open "password"}} open{{end}}><summary class="muted">Sign in with email and password</summary>
<form method="post" action="/login">{{with .PasswordError}}<p class="error">{{.}}</p>{{end}}<input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="next" value="{{.Next}}">
<label for="email">Email</label><input id="email" name="email" type="email" autocomplete="email" required value="{{.Email}}">
<label for="password">Password</label><input id="password" name="password" type="password" autocomplete="current-password" required>
<button class="secondary">Sign in</button></form></details></div>{{template "authbottom"}}{{end}}

{{define "login_code"}}{{template "auth" "Enter your code"}}<form class="card" method="post" action="/login/code/check"><h1>Enter your code</h1>
<p class="muted" style="margin-top:0">We sent a 6-digit code {{if eq .Kind "whatsapp"}}on WhatsApp to{{else}}by email to{{end}} <strong>{{.Ident}}</strong>. It works for 10 minutes.</p>
{{with .Error}}<p class="error">{{.}}</p>{{end}}
<input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="next" value="{{.Next}}"><input type="hidden" name="ident" value="{{.Ident}}">
<label for="code">Code</label><input id="code" name="code" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9 ]{6,7}" maxlength="7" required autofocus value="{{.Code}}" style="font-size:22px;letter-spacing:4px">
<button>Sign in</button><p class="muted" style="margin-top:16px">No code? <a href="/login?next={{.Next}}">Send a new one</a> or use {{if eq .Kind "whatsapp"}}your email{{else}}your WhatsApp number{{end}} instead.</p></form>{{template "authbottom"}}{{end}}

{{define "name"}}{{template "authsigned" "Your name"}}<form class="card" method="post" action="/account/name"><h1>{{if .New}}What is your name?{{else}}Your name{{end}}</h1>
<p class="muted" style="margin-top:0">{{if .New}}You are signed in as <strong>{{.Label}}</strong>. One last step: tell us your name, so we know how to greet you.{{else}}As it appears on your account and in messages from Renoxium.{{end}}</p>
{{with .Error}}<p class="error">{{.}}</p>{{end}}
<input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="next" value="{{.Next}}">
<label for="first_name">First name</label><input id="first_name" name="first_name" autocomplete="given-name" maxlength="50" required autofocus value="{{.First}}">
<label for="last_name">Last name <span class="muted">(if you have one)</span></label><input id="last_name" name="last_name" autocomplete="family-name" maxlength="50" value="{{.Last}}">
<button>{{if .New}}Continue{{else}}Save{{end}}</button>{{if not .New}}<p class="muted" style="margin-top:16px"><a href="{{.Next}}">Cancel</a></p>{{end}}</form>{{template "authbottom"}}{{end}}

{{define "login_password"}}{{template "auth" "Sign in"}}<form class="card" method="post" action="/login"><h1>Sign in</h1>
{{with .PasswordError}}<p class="error">{{.}}</p>{{end}}
<input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="next" value="{{.Next}}">
<label for="email">Email</label><input id="email" name="email" type="email" autocomplete="email" required value="{{.Email}}">
<label for="password">Password</label><input id="password" name="password" type="password" autocomplete="current-password" required>
<button>Sign in</button><p class="muted" style="margin-top:16px"><a href="/forgot">Forgot your password?</a></p></form>{{template "authbottom"}}{{end}}

{{define "consent"}}{{template "authsigned" "Connect an AI assistant"}}<form class="card consent" method="post" action="/oauth/authorize">
<style>
.consent h1{font-size:26px;margin-bottom:8px}.consent .lead{color:var(--muted);margin:0 0 18px}
.consent .acct{display:flex;gap:12px;align-items:center;border:1px solid var(--line);border-radius:14px;padding:14px 16px;margin:0 0 20px;background:var(--bg)}
.consent .acct .av{flex:none;width:40px;height:40px;border-radius:50%;display:inline-flex;align-items:center;justify-content:center;background:var(--fg);color:var(--bg);font-weight:600;text-transform:uppercase}
.consent .acct .who{min-width:0;flex:1}.consent .acct strong{display:block;overflow-wrap:anywhere}.consent .acct .meta{font-size:13px;color:var(--muted)}
.consent .acct .meta,.consent .acct .switch{display:block}.consent .acct .switch{font-size:13px;margin-top:4px}
.consent h2{font-size:15px;margin:0 0 6px}.consent ul.can,.consent ul.cannot{list-style:none;padding:0;margin:0 0 16px;display:grid;gap:6px;font-size:15px}
.consent ul li{display:flex;gap:8px;align-items:flex-start}.consent ul li::before{flex:none;width:18px;font-weight:700;text-align:center}
.consent ul.can li::before{content:"✓";color:var(--live)}.consent ul.cannot li::before{content:"✕";color:var(--muted)}
.consent .info{border-inline-start:3px solid var(--gold);background:var(--sun-soft);border-radius:8px;padding:10px 12px;font-size:14px;margin:4px 0 18px}
.consent .warn{border-inline-start:3px solid var(--bad);background:color-mix(in srgb,var(--bad) 10%,transparent);border-radius:8px;padding:10px 12px;font-size:14px;margin:0 0 16px}
.consent button.link{background:none;border:0;color:var(--muted);margin-top:8px;text-decoration:underline;text-underline-offset:3px;font-weight:400}
.consent .fine{font-size:13px;color:var(--muted);margin-top:14px;text-align:center}
</style>
<h1>Connect {{.Client}} to your Renoxium account</h1>
<p class="lead">{{.Client}} is the AI assistant you are adding Renoxium to. Once connected, it builds and changes your apps for you, as this account:</p>
{{with .Warning}}<p class="warn" role="alert"><strong>Warning:</strong> {{.}}</p>{{end}}
<div class="acct"><span class="av" aria-hidden="true">{{slice .User.Label 0 1}}</span><div class="who"><strong>{{.User.Label}}</strong>
<span class="meta">Renoxium account · {{.Plan}} plan · {{.Apps}} app{{if ne .Apps 1}}s{{end}}</span>
<a class="switch" href="{{.Switch}}">Not you? Switch account</a></div></div>
<h2>{{.Client}} will be able to</h2>
<ul class="can"><li>See your apps and read their logs</li><li>Create apps and change their private preview</li><li>Try pages and forms on the preview</li></ul>
<h2>{{.Client}} cannot</h2>
<ul class="cannot"><li>Put a change live, rename or delete an app: it only sends you a link, and you confirm</li><li>See your password or your customers' card details</li></ul>
<p class="info">After you connect, you go back to <strong>{{.RedirectHost}}</strong>. Continue only if you just added Renoxium in {{.Client}} and recognise this address.</p>
<input type="hidden" name="csrf" value="{{.CSRF}}">
{{range $k, $v := .Params}}<input type="hidden" name="{{$k}}" value="{{index $v 0}}">{{end}}
<button name="decision" value="allow">Connect {{.Client}} to this account</button>
<button class="link" name="decision" value="deny">Don't connect</button>
<p class="fine">You can disconnect {{.Client}} at any time in Account settings.</p></form>{{template "authbottom"}}{{end}}

{{define "demo_note"}}<p class="note" style="border:0;background:var(--accent-soft);margin-bottom:20px">
This is the owner's admin panel of a template demo, shown read-only. In your own app you add, change and delete here, on your phone or computer. The data is public and deleted every hour.</p>{{end}}

{{define "admin_app"}}{{template "apptop" .}}
<div class="pagehead"><div><h1>Overview</h1><p class="sub">{{if .Shell.Demo}}What the owner of this template sees every day.{{else if .Shell.IsEditor}}You are an editor of this app.{{else if not .Shell.IsOwner}}You have staff access to this app.{{else}}How {{.Info.App}} is doing, in UAE time.{{end}}</p></div>
<div class="acts"><nav class="seg" aria-label="Period">{{range .Periods}}<a href="{{.Href}}"{{if .Current}} aria-current="true"{{end}}>{{.Label}}</a>{{end}}</nav>
{{if and .Shell.CanPublish (gt .Info.PreviewVersion .Info.LiveVersion)}}<a class="button" href="/apps/{{.Info.App}}/publish?version={{.Info.PreviewVersion}}">Publish version {{.Info.PreviewVersion}}</a>{{end}}
{{if not .Shell.Demo}}<a class="button secondary" href="/apps/{{.Info.App}}/preview">Open preview</a>{{end}}</div></div>
{{if .Welcome}}<div class="welcome"><div><strong>{{.Info.App}} is ready on its private preview.</strong> It is the {{.Welcome}} template with your business name; its sample texts, prices and photos stay until you change them, and nothing is live yet.
Next: connect your AI assistant and ask it to change the names, prices and photos to yours. Claude's free plan is enough, and there are no credits: change it as often as you like.</div>
<div class="acts"><a class="button" href="/apps/{{.Info.App}}/preview" target="_blank" rel="noopener">Open the preview</a><a class="button secondary" href="/connect">Connect your assistant</a></div></div>{{end}}
{{template "tabs" .Tabs}}
{{if and .Problems (ne .Tab "status")}}<p class="flash bad"><span><strong>Recent errors:</strong> {{len .Problems}} on your site. <a href="/apps/{{.Info.App}}/status">See them</a>, then ask your assistant to check the Renoxium logs and fix them.</span></p>{{end}}
{{if eq .Tab "sales"}}<div class="bento fill" style="grid-template-columns:repeat(auto-fit,minmax(300px,1fr))"><section class="panel bcell"><div class="ph"><h2>Most viewed pages</h2><span class="muted">page views</span></div><p class="help">The pages people open most. Put your best offers on these.</p>{{if .Pages}}<ul class="bars">{{range .Pages}}<li><span class="nm">{{.Name}}</span><span class="ct">{{.Count}}</span><span class="tr"><i style="width:{{.Width}}%"></i></span></li>{{end}}</ul>{{else}}<p class="muted">No visits yet.</p>{{end}}</section><section class="panel bcell"><div class="ph"><h2>Where visitors come from</h2><span class="muted">page views</span></div><p class="help">The site or app that sent each visitor, so you know which posts and ads bring people in.</p>{{if .Sources}}<ul class="bars">{{range .Sources}}<li><span class="nm">{{.Name}}</span><span class="ct">{{.Count}}</span><span class="tr"><i style="width:{{.Width}}%"></i></span></li>{{end}}</ul><p class="muted" style="margin:12px 0 0">Add <code>?utm_source=instagram</code> to links you share to see each channel here.</p>{{else}}<p class="muted">No visits yet.</p>{{end}}</section>{{if .Shell.IsOwner}}<section class="panel bcell"><div class="ph"><h2>Latest payments</h2><a href="/apps/{{.Info.App}}/payments">All payments</a></div><p class="help">The last card payments, with who paid and their status. Refunds are on the payments page.</p>{{if .Recent}}<div class="tablebox" style="border:0;max-height:none"><table class="rx"><thead><tr><th>Order</th><th>Status</th><th>Amount</th><th>Customer</th><th>Date</th></tr></thead><tbody>
{{range .Recent}}<tr><td class="t" data-label="Order">{{.Reference}}</td><td data-label="Status"><span class="tag">{{.Status}}</span></td><td class="num" data-label="Amount"><span>{{printf "%.2f" .Amount}} <span class="cur">{{.Currency}}</span></span></td><td data-label="Customer">{{.CustomerEmail}}</td><td data-label="Date">{{.CreatedAt}}</td></tr>{{end}}</tbody></table></div>{{else}}<p class="muted" style="margin:0">No card payments yet. <a href="/apps/{{.Info.App}}/payments">Connect Stripe</a> to take cards; cash orders are in your tables.</p>{{end}}</section>{{end}}
{{if not .Shell.IsOwner}}<section class="panel bcell"><p class="muted">Payments are shown to the owner.</p></section>{{end}}</div>
{{else if eq .Tab "status"}}<div class="bento fill" style="grid-template-columns:repeat(auto-fit,minmax(340px,1fr))"><section class="panel bcell"><div class="ph"><h2>Recent errors</h2></div><p class="help">Things that went wrong on your site for a customer. To fix them, ask your assistant to "check the Renoxium logs and fix the errors".</p>{{if .Problems}}<ul class="errs" style="list-style:none;padding:0;margin:0">{{range .Problems}}<li style="padding:10px 0;border-top:1px solid var(--line);font-size:14px;overflow-wrap:anywhere"><span class="muted">{{if .LocalTime}}{{.LocalTime}}{{else}}{{.Time}}{{end}}</span>{{template "plainerr" .Plain}}</li>{{end}}</ul>{{else}}<p class="muted">No errors on your site.</p>{{end}}</section>{{if and .Shell.Builds .Jobs}}<section class="panel bcell"><div class="ph"><h2>Scheduled jobs</h2></div><p class="help">Work your site does by itself at set times, such as reminders and daily reports.</p>{{if (index .Jobs 0).NotLive}}<p class="muted">Jobs run only on the live app: these start once the app is published.</p>{{end}}<table class="rx"><thead><tr><th>Job</th><th>Runs</th><th>Next run</th><th>Last run</th></tr></thead><tbody>
{{range .Jobs}}<tr><td class="t" data-label="Job">{{.Name}}</td><td data-label="Runs">{{.Schedule}}</td><td data-label="Next run">{{if .NotLive}}after publishing{{else if .NextLocal}}{{.NextLocal}} <span class="muted">({{.Zone}})</span>{{else}}—{{end}}</td><td data-label="Last run" class="stack">{{if .Status}}<span class="when">{{.LastLocal}} <span class="muted">({{.Zone}})</span></span>{{if eq .Status "ok"}} <span class="ok">ok</span>{{with .Result}}<span class="jres muted">{{.}}</span>{{end}}{{else}}{{template "plainerr" .Plain}}{{end}}{{else}}not yet{{end}}</td></tr>{{end}}</tbody></table></section>{{end}}
<section class="panel bcell"><div class="ph"><h2>Addresses</h2></div><p class="help">Where people find your site. Share it on Instagram, WhatsApp and Google Business.</p><dl class="addr" style="margin:0">{{with .Shell.SiteURL}}<dt class="muted" style="font-size:13px">Your site</dt><dd style="margin:0 0 10px;overflow-wrap:anywhere"><a href="{{.}}/">{{.}}</a></dd>{{end}}
{{with .MCPURL}}<dt class="muted" style="font-size:13px">For customers' AI assistants</dt><dd style="margin:0"><input readonly value="{{.}}" aria-label="Address for AI assistants" onfocus="this.select()" style="font:13px ui-monospace,monospace;padding:8px 10px;margin-top:4px"></dd>{{end}}</dl>
{{if .Shell.Demo}}<p style="margin:14px 0 0"><a class="button" href="/signup" style="margin:0">Create your account</a></p>{{end}}</section></div>
{{else}}<nav class="kpis dashk" aria-label="Figures">{{range .KPIs}}{{if .Href}}<a class="kpi" href="{{.Href}}">{{else}}<div class="kpi">{{end}}<div class="l">{{.Label}}</div><div class="v">{{.Value}}{{if .Change}} <span class="delta{{if .Up}} up{{end}}{{if .Down}} down{{end}}" title="against the {{$.Days}} days before">{{.Change}}</span>{{end}}</div><div class="n">{{.Note}}</div>{{if .Href}}</a>{{else}}</div>{{end}}{{end}}</nav>
<div class="bento fill ovw dash">
{{if or .Work .Content}}<section class="panel data"><div class="ph"><h2>Your data</h2><span class="muted">tap a table to see, search and change it</span></div>
{{with .Work}}<h3>Daily work</h3><p class="help">What customers send you: orders, bookings and requests. Check these every day.</p><div class="tables">{{range .}}<a href="{{.Href}}"><strong>{{.Label}}</strong><span>{{.Rows}}{{with .Week}} · <b>{{.}}</b>{{end}}</span></a>{{end}}</div>{{end}}
{{with .Content}}<h3>Your site's content</h3><p class="help">What customers see on your site: products, prices, photos and texts. Change these when your business changes.</p><div class="tables">{{range .}}<a href="{{.Href}}"><strong>{{.Label}}</strong><span>{{.Rows}}</span></a>{{end}}</div>{{end}}</section>{{end}}
{{with .Agent}}<section class="panel agent {{.State}}"><div class="ph"><h2><span class="wa" aria-hidden="true"></span>WhatsApp agent</h2>{{if eq .State "on"}}<span class="pill live">On</span>{{else if eq .State "off"}}<span class="pill plain">Paused</span>{{else if eq .State "soon"}}<span class="pill plain">Coming soon</span>{{end}}</div>
{{if eq .State "on"}}<p class="help">Answers your customers on WhatsApp{{with .Number}} at <span dir="ltr">{{.}}</span>{{end}}, from this site's products, prices and opening hours. You can take over any chat.</p><p class="big">{{.Replies}} <span>{{if eq .Replies 1}}reply{{else}}replies{{end}} today</span></p><a href="{{.Href}}">Open WhatsApp chats</a>
{{else if eq .State "off"}}<p class="help">Your number{{with .Number}} <span dir="ltr">{{.}}</span>{{end}} is connected, but the agent is not answering. Customers wait for you to reply.</p><a href="{{.Href}}">Switch it on</a>
{{else if eq .State "demo"}}<p class="help">In your own app, an AI agent answers customers on WhatsApp day and night from this site's products, prices and orders. You see every chat and can take over.</p><a href="{{.Href}}">See the plans</a>
{{else}}<p class="help">Let an AI agent answer customers on WhatsApp day and night, from this site's products and prices. You see every chat and can take over.</p><a href="{{.Href}}">{{if eq .State "none"}}Set up the agent{{else}}Learn more{{end}}</a>{{end}}</section>{{end}}
<section class="panel bcell fitchart golink vis" data-href="{{.TrafficHref}}"><div class="ph"><h2><a href="{{.TrafficHref}}">{{.VisitorsChart.Title}}</a></h2><span class="muted">last {{.Days}} days · gold is today</span></div><p class="help">How many people opened your site each day. A jump usually means a post, ad or message worked.</p>{{template "chart" .VisitorsChart}}</section>
<section class="panel bcell fitchart golink sal" data-href="{{.SalesHref}}"><div class="ph"><h2><a href="{{.SalesHref}}">{{.SalesChart.Title}}</a></h2><span class="muted">total {{.SalesChart.Total}}</span></div><p class="help">Money paid by card each day, before Stripe's fee. Cash on delivery is not counted here.</p>{{template "chart" .SalesChart}}</section></div><script>document.querySelectorAll(".golink[data-href]").forEach(function(p){p.addEventListener("click",function(e){if(!e.target.closest("a,button,input,select,summary"))location.href=p.dataset.href})})</script>{{end}}
{{template "appbottom"}}{{end}}

{{define "publish"}}{{template "apptop" .}}{{$verb := "Publish"}}{{if .Rollback}}{{$verb = "Roll back to"}}{{end}}<form class="card formcard confirmcard" method="post" action="/apps/{{.Info.App}}/publish"><h1>{{$verb}} version {{.Version}}?</h1>
<p>Your agent asked to make version {{.Version}} of <strong>{{.Info.App}}</strong> live at <a href="{{.Info.LiveURL}}">{{.Info.LiveURL}}</a>.</p>
<ul class="facts"><li><span>Live now</span><strong>{{if .Info.LiveVersion}}Version {{.Info.LiveVersion}}{{else}}Nothing yet{{end}}</strong></li>
<li><span>After this</span><strong>Version {{.Version}}</strong></li>
<li><span>Live data</span><strong>Backed up before the change</strong></li>
{{if .Info.LiveVersion}}<li><span>Undo</span><strong>You can go back to version {{.Info.LiveVersion}} later</strong></li>{{end}}</ul>
<p class="muted"><a href="/apps/{{.Info.App}}/preview">Check the preview</a> first if you have not.</p>
{{if .PublicTables}}<div class="flash warn" role="note"><p class="flash-title"><strong>Anyone can see this without signing in:</strong> {{.PublicTables}}.</p><p>If some of it should stay private (stock, customers, staff, orders), ask your assistant to put that page behind sign-in before you publish.</p>
<details><summary>Which pages show it</summary><ul>{{range .Public}}<li>{{.}}</li>{{end}}</ul></details></div>{{end}}
{{if .LinkTables}}<div class="flash warn" role="note"><p class="flash-title"><strong>Open to anyone with the page's link:</strong> {{.LinkTables}}. No sign-in is needed, so share those links only with the right person.</p>
<details><summary>Which pages</summary><ul>{{range .Link}}<li>{{.}}</li>{{end}}</ul></details></div>{{end}}
{{with .GoLive}}<div class="flash warn" role="note"><p class="flash-title"><strong>On the live site:</strong></p><ul>{{range .}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
{{with .Seeds}}<div class="flash warn" role="note"><p class="flash-title"><strong>The live site starts with these rows:</strong></p><ul>{{range .}}<li>{{.Label}}: {{.Rows}} {{if eq .Rows 1}}row{{else}}rows{{end}}</li>{{end}}</ul><p>Made-up examples (test orders, visits) would go live too. Ask your assistant to remove them first, or leave their table out here.</p>
<fieldset><legend>Publish without the starting rows of:</legend>{{range .}}<label class="check"><input type="checkbox" name="skip_seed" value="{{.Table}}"><span>{{.Label}}</span></label>{{end}}</fieldset>
<p class="muted">A table left out starts empty on the live site; the preview keeps its rows. Rows already on the live site are never removed.</p></div>{{end}}
{{with .Unsaved}}<p class="flash warn" role="note"><span><strong>Not in this version:</strong> these rows were changed only in the preview's test data and will not go live: {{.}}. Ask your assistant to save them in the app first.</span></p>{{end}}
{{if .Plan.Ready}}<input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="version" value="{{.Version}}">
<div class="actions"><button>{{$verb}} version {{.Version}}</button><a class="button secondary" href="/apps/{{.Info.App}}">Not now</a></div>{{else if eq .Plan.Kind "shop"}}<p class="flash" role="status"><span>Before this shop goes live, connect Stripe or Ziina so it can take card payments. An app paid only in cash or by transfer is a work app instead.</span></p>
<div class="actions"><a class="button" href="/apps/{{.Info.App}}/payments">Connect card payments</a><a class="button secondary" href="/apps/{{.Info.App}}/plan">Choose a plan</a></div>{{else}}<p class="flash" role="status"><span>Before it goes live, choose how this app is paid for.</span></p>
<div class="actions"><a class="button" href="/apps/{{.Info.App}}/plan">Choose a plan</a><a class="button secondary" href="/apps/{{.Info.App}}">Not now</a></div>{{end}}</form>{{template "appbottom"}}{{end}}

{{define "admin_list"}}{{template "apptop" .}}
<div class="pagehead"><div><h1>{{.Label}}</h1><p class="sub">{{.Pager.Of}} {{if eq .Total 1}}row{{else}}rows{{end}}{{if .Query}} matching "{{.Query}}"{{end}}</p></div>
<div class="acts">{{if .HasCalendar}}<nav class="seg" aria-label="View"><a href="/apps/{{.App}}/t/{{.Table}}" aria-current="true">List</a><a href="/apps/{{.App}}/t/{{.Table}}/calendar">Calendar</a></nav>{{end}}
{{if not .Demo}}<a class="button" href="/apps/{{.App}}/t/{{.Table}}/new">Add</a>{{end}}</div></div>
{{with .Notice}}<p class="flash bad" role="alert">{{.}}</p>{{end}}
<div class="toolbar"><form class="search" method="get" role="search">{{range $k, $v := .Keep}}{{if ne $k "q"}}<input type="hidden" name="{{$k}}" value="{{index $v 0}}">{{end}}{{end}}{{with .ColsParam}}<input type="hidden" name="cols" value="{{.}}">{{end}}
<input name="q" value="{{.Query}}" placeholder="Search {{.Label}}" aria-label="Search"><button class="secondary">Search</button></form><span class="sp"></span>
<details class="pick"><summary>Columns</summary><form class="menu" method="get">{{range $k, $v := .Keep}}<input type="hidden" name="{{$k}}" value="{{index $v 0}}">{{end}}
<p class="muted" style="margin:0 0 4px">Show these columns</p>{{range .Choices}}<label><input type="checkbox" name="c" value="{{.Name}}"{{if .Shown}} checked{{end}}> {{.Label}}</label>{{end}}<button>Apply</button></form></details></div>
{{if .Rows}}<div class="tablebox fill"><table class="rx"{{if and .CSRF (not .Demo)}} data-swipe data-csrf="{{.CSRF}}"{{end}}><thead><tr>{{range .Columns}}<th scope="col"{{with .SortDir}} aria-sort="{{if eq . "asc"}}ascending{{else}}descending{{end}}"{{end}}><a href="{{.SortHref}}">{{.Label}}{{with .SortDir}}<span class="dir" aria-hidden="true">{{if eq . "asc"}}↑{{else}}↓{{end}}</span>{{end}}</a></th>{{end}}</tr></thead><tbody>
{{range .Rows}}{{$id := .ID}}<tr data-edit="/apps/{{$.App}}/t/{{$.Table}}/{{$id}}" data-del="/apps/{{$.App}}/t/{{$.Table}}/{{$id}}/delete" data-name="{{.Name}}"><td class="id" data-label="#"><a href="/apps/{{$.App}}/t/{{$.Table}}/{{$id}}" aria-label="Open row {{$id}}">#{{$id}}</a>{{if .Test}} <span class="pill plain" title="Added by your assistant's tests">test</span>{{end}}</td>{{range .Cells}}<td{{if .Title}} class="t"{{end}} data-label="{{.Label}}"{{with .Full}} title="{{.}}"{{else}}{{with .Text}} title="{{.}}"{{end}}{{end}}>{{if .Image}}<img src="{{.Image}}" alt="" loading="lazy">{{else if .Pill}}<span class="tag">{{.Pill}}</span>{{else if .Title}}<a href="/apps/{{$.App}}/t/{{$.Table}}/{{$id}}" style="color:inherit;text-decoration:none">{{if .Text}}{{.Text}}{{else}}—{{end}}</a>{{else}}{{.Text}}{{end}}</td>{{end}}</tr>{{end}}
</tbody></table></div>
<div class="pager">{{template "pager" .Pager}}<form method="get">{{range $k, $v := .Keep}}{{if ne $k "size"}}<input type="hidden" name="{{$k}}" value="{{index $v 0}}">{{end}}{{end}}{{with .ColsParam}}<input type="hidden" name="cols" value="{{.}}">{{end}}
<label for="size" class="muted" style="margin:0;font-weight:400">Rows per page</label><select id="size" name="size" onchange="this.form.submit()">{{range .Sizes}}<option{{if eq . $.Size}} selected{{end}}>{{.}}</option>{{end}}</select><noscript><button class="secondary">Go</button></noscript></form></div>
{{else}}<div class="panel"><p style="margin:0">{{if .Query}}Nothing matches "{{.Query}}". <a href="?">Clear the search</a>{{else}}No rows yet.{{if not .Demo}} <a href="/apps/{{.App}}/t/{{.Table}}/new">Add the first one</a>.{{end}}{{end}}</p></div>{{end}}
{{template "appbottom"}}{{end}}

{{define "operator"}}{{template "owntop" .}}{{template "owncss"}}<style>
.optable td{white-space:nowrap}.optable form.inline{display:flex;gap:6px;align-items:center;flex-wrap:nowrap;margin:0}.optable form.inline :is(input,select){width:auto;margin:0}.optable form.inline input[name=reason]{width:10em;min-width:0}.optable form.inline button{margin:0;flex:none;white-space:nowrap;padding:7px 16px;min-height:38px}.optable .em{max-width:220px;overflow:hidden;text-overflow:ellipsis}
.optable td.wrap{white-space:normal;min-width:110px}
/* Suspending needs a reason: the button stays quiet until one is typed, so a stray click does nothing. */
.optable input[name=reason]{width:150px;min-height:38px;padding:6px 10px;font-size:14px}.optable form:has(input[name=reason]:placeholder-shown) button.danger{opacity:.5}
.toolbar .search button{flex:none;white-space:nowrap}
/* Figures: even rows on every screen, the last tile widened rather than left alone. */
@media(max-width:699px){html body.app .kpis.opkpis{grid-template-columns:repeat(2,minmax(0,1fr))}html body.app .kpis.opkpis>:last-child:nth-child(odd){grid-column:span 2}}
@media(min-width:700px) and (max-width:1099px){html body.app .kpis.opkpis{grid-template-columns:repeat(3,minmax(0,1fr))}html body.app .kpis.opkpis>:nth-child(5):last-child{grid-column:span 2}html body.app .kpis.opkpis:has(>:nth-child(4):last-child){grid-template-columns:repeat(2,minmax(0,1fr))}}
.alerts{margin:0 0 16px}.alerts li{margin:4px 0}
.report{padding:12px 0;border-bottom:1px solid var(--line)}.report:last-child{border-bottom:0}.report p{margin:0 0 6px;overflow-wrap:anywhere}.report.done{opacity:.75}
.handled>summary{cursor:pointer;min-height:44px;display:flex;align-items:center;font-weight:500}
/* Phones and tablets: each row of an operator table is a card with labels, so every column and action stays in view. */
@media(max-width:1099px){.optable.cards,.optable.cards tbody{display:block}.optable.cards thead{display:none}
.optable.cards tr{display:grid;grid-template-columns:minmax(0,1fr);gap:0;background:var(--card);border:1px solid var(--line);border-radius:14px;padding:10px 14px;margin:0 0 10px}
.optable.cards td{display:flex;justify-content:space-between;align-items:center;gap:12px;border:0;padding:6px 0;white-space:normal;text-align:end;max-width:none;overflow:visible;overflow-wrap:anywhere;min-width:0}
.optable.cards td::before{content:attr(data-label);color:var(--muted);font-size:13px;flex:none;text-align:start}
.optable.cards td.t{display:block;text-align:start;font-weight:600;font-size:16px}.optable.cards td.t::before{display:none}
.optable.cards td.act{display:block;text-align:start;border-top:1px solid var(--line);margin-top:6px;padding-top:10px}.optable.cards td.act::before{display:none}
.optable.cards form.inline{flex-wrap:wrap}.optable.cards form.inline :is(input,select){flex:1 1 160px;min-height:44px}.optable.cards form.inline button{min-height:44px}
.scroll:has(>.optable.cards){overflow:visible}}
@media(max-width:760px){.optable.cards tr{border-radius:14px;border:1px solid var(--line)!important;padding:10px 14px!important}}
</style>{{template "wacss"}}
<div class="pagehead"><div>{{if eq .Tab "overview"}}<h1>Platform</h1><p class="sub">Accounts, apps and abuse reports across Renoxium.</p>{{else if eq .Tab "accounts"}}<h1>Accounts</h1><p class="sub">Every Renoxium account and its plan.</p>{{else if eq .Tab "apps"}}<h1>Apps</h1><p class="sub">Every app on Renoxium: live versions, payments and suspensions.</p>{{else if eq .Tab "whatsapp-account"}}<h1>WhatsApp account</h1><p class="sub">Numbers, message templates and webhook of Renoxium's WhatsApp Business Account.</p>{{else}}<h1>WhatsApp</h1><p class="sub">Messages people send to Renoxium's own number.</p>{{end}}</div></div>
{{if eq .Tab "overview"}}{{with .Health}}{{range .Problems}}<p class="flash bad error">{{.}}</p>{{end}}{{end}}
<div class="kpis opkpis">
<div class="kpi"><div class="l">Accounts</div><div class="v">{{.Accounts}}</div><div class="n">Free {{index .PerPlan "free"}} · Members {{index .PerPlan "member"}} ({{.Granted}} granted)</div></div>
<div class="kpi"><div class="l">Subscription revenue</div><div class="v">AED {{.MRR}}</div><div class="n">per month · {{.WorkApps}} work app subscription{{if ne .WorkApps 1}}s{{end}}</div></div>
<div class="kpi"><div class="l">Apps</div><div class="v">{{.Stats.Apps}}</div><div class="n">{{.Stats.LiveApps}} live · {{.Stats.SuspendedApps}} suspended · {{.Stats.StripeReady}} take cards</div></div>
<div class="kpi"><div class="l">WhatsApp codes</div><div class="v">{{.Stats.WhatsAppCodes}}</div><div class="n">this month, all accounts</div></div>
{{with .Health}}<div class="kpi"><div class="l">Server</div><div class="v">{{.DiskFreeGB}} GB</div><div class="n">free of {{.DiskTotalGB}} GB · backup {{.BackupAge}} · off-site {{.OffsiteAge}}{{if not .NewestReplica.IsZero}} · continuous {{.ReplicaAge}}{{end}}</div></div>{{end}}
</div>
<div class="bento fill" style="grid-template-columns:repeat(auto-fit,minmax(320px,1fr))">
<section class="panel col"><div class="ph"><h2>Abuse reports <span class="muted">({{.OpenReports}} open)</span></h2></div><div class="grow" data-long>{{if .Reports}}{{range .Reports}}{{if not .Resolved}}<div class="report"><p><strong>{{.Address}}</strong> <span class="muted">{{.CreatedAt}}{{with .Contact}} · {{.}}{{end}}</span></p><p>{{.Details}}</p>
<form method="post" action="/operator/abuse/{{.ID}}/resolve"><input type="hidden" name="csrf" value="{{$.CSRF}}"><button class="secondary" style="margin-top:0">Mark handled</button></form></div>{{end}}{{end}}{{if not .OpenReports}}<p class="muted">No open reports.</p>{{end}}
{{if .HandledReports}}<details class="handled" id="handled"{{if .ShowHandled}} open{{end}}><summary>Handled ({{.HandledReports}})</summary>{{range .Reports}}{{if .Resolved}}<div class="report done"><p><strong>{{.Address}}</strong> <span class="muted">{{.CreatedAt}}{{with .Contact}} · {{.}}{{end}}</span></p><p>{{.Details}}</p></div>{{end}}{{end}}</details>{{end}}{{else}}<p class="muted">No abuse reports.</p>{{end}}</div></section>
<section class="panel col"><div class="ph"><h2>Recent alerts</h2><span class="muted">disk, backups and error spikes, checked every 5 minutes</span></div><div class="grow" data-long>{{with .Health}}{{if .Alerts}}<ul class="alerts" style="padding-inline-start:18px">{{range .Alerts}}<li>{{.}}</li>{{end}}</ul>{{else}}<p class="muted">No alerts.</p>{{end}}{{else}}<p class="muted">Monitoring is off on this server.</p>{{end}}
<p class="muted" style="margin-top:14px">Card fees and subscription payments are in the Stripe Dashboard.</p></div></section></div>
{{else if eq .Tab "accounts"}}<form method="get" class="toolbar"><div class="search" style="display:flex;gap:6px;flex:1 1 300px;min-width:260px;max-width:460px"><input name="q" value="{{.Q}}" placeholder="{{.SearchHint}}" aria-label="Search" style="margin:0"><button class="secondary" style="margin:0">Search</button></div>{{if .Q}}<a href="{{.Here}}">Clear</a>{{end}}</form>
<section class="panel col fill"><div class="ph"><h2>Accounts</h2><span class="muted">An account is a member when it has a card saved. Granting membership here makes it a member by agreement: its apps pay no shop fee and need no work app subscription.</span></div><div class="scroll grow" data-long><table class="optable cards"><thead><tr><th>Name</th><th>Email</th><th>WhatsApp</th><th>Plan</th><th>Joined</th><th>Grant</th></tr></thead><tbody>
{{range .Users}}<tr><td class="em t">{{with .Name}}{{.}}{{else}}<span class="muted">no name</span>{{end}}</td><td class="em" data-label="Email">{{with .Email}}<a href="/operator/apps?q={{.}}">{{.}}</a>{{else}}<span class="muted">no email</span>{{end}}{{if not .Verified}} <span class="muted">unconfirmed</span>{{end}}</td><td data-label="WhatsApp">{{with .Phone}}{{.}}{{else}}<span class="muted">none</span>{{end}}</td><td class="wrap" data-label="Plan"><span class="tag">{{.Plan}}{{with .Status}} <span class="muted">{{.}}</span>{{end}}</span></td><td class="muted" data-label="Joined">{{.CreatedAt}}</td>
<td class="act"><form method="post" action="/operator/plan" class="inline"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="user" value="{{.ID}}"><input type="hidden" name="q" value="{{$.Q}}">
<select name="plan" aria-label="Plan"><option value="free">no grant</option><option value="member">member by agreement</option></select><button class="secondary">Set plan</button></form></td></tr>{{end}}
</tbody></table></div></section>

{{else if eq .Tab "whatsapp"}}<div class="watop">{{with .Flash}}<p class="flash" style="margin:0">{{.}}</p>{{end}}{{if not .Webhook}}<p class="flash bad error" style="margin:0">Incoming messages are off: set WHATSAPP_APP_SECRET and WHATSAPP_VERIFY_TOKEN, then add {{.WebhookURL}} as the callback URL in the Meta app (field: messages).</p>{{end}}
<a class="button secondary" href="/operator/whatsapp/account" style="margin:0 0 0 auto">Numbers, templates and webhook</a></div>
<section class="panel fill wabox{{if .Picked}} picked{{end}}" data-long><div class="walist"><div class="wahead"><h2>WhatsApp messages</h2><span class="muted">To Renoxium's own number</span></div>
<ul>{{range .Threads}}<li><a href="/operator/whatsapp?t={{.Anchor}}"{{if and $.Selected (eq .Phone $.Selected.Phone)}} aria-current="true"{{end}}>
<span class="r1"><strong>{{with .Name}}{{.}}{{else}}{{.Phone}}{{end}}</strong><span class="muted">{{.When}}</span></span>{{if .Name}}<span class="ph1">{{.Phone}}</span>{{end}}
<span class="r2"><span class="snip">{{if .LastOut}}You: {{end}}{{.Preview}}</span>{{if .Open}}<span class="pill">{{.Open}} new</span>{{end}}</span></a></li>
{{else}}<li class="muted" style="padding:14px">No WhatsApp messages yet.</li>{{end}}</ul></div>
<div class="wachat">{{with .Selected}}<div class="wahead"><a class="waback" href="/operator/whatsapp">&larr;</a><div><strong>{{with .Name}}{{.}} · {{end}}{{.Phone}}</strong>
<div class="muted">{{if .CanAnswer}}Free answer possible until {{.Closes}}{{else}}More than 24 hours since their last message: WhatsApp allows no free answer{{end}}</div></div>
{{if .Open}}<form method="post" action="/operator/whatsapp/handled"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="phone" value="{{.Phone}}"><button class="secondary">Mark handled</button></form>{{end}}</div>
<ul class="wa" id="wamsgs">{{range .Messages}}<li class="{{if .Outgoing}}out{{else}}in{{end}}"><span class="meta">{{.At.Format "2 Jan 15:04"}}{{if .Outgoing}} · {{if .AutoReply}}automatic answer{{else}}answer{{end}}{{end}}</span>{{.Text}}</li>{{end}}</ul>
{{if and $.CanSend .CanAnswer}}<form class="wacompose" method="post" action="/operator/whatsapp/reply"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="phone" value="{{.Phone}}">
<textarea name="text" rows="2" maxlength="4000" aria-label="Answer to {{.Phone}}" placeholder="Write an answer… (Ctrl+Enter sends)" required autofocus></textarea><button>Send on WhatsApp</button></form>
{{else}}<p class="wacompose muted">{{if $.CanSend}}Answer them another way: WhatsApp only allows templates after 24 hours.{{else}}WhatsApp sending is not configured.{{end}}</p>{{end}}
{{else}}<p class="muted" style="margin:auto">Choose a conversation.</p>{{end}}</div></section>
<script>(function(){var m=document.getElementById("wamsgs");if(m)m.scrollTop=m.scrollHeight;var f=document.querySelector(".wacompose textarea");
if(f)f.addEventListener("keydown",function(e){if(e.key==="Enter"&&(e.ctrlKey||e.metaKey)){e.preventDefault();f.form.requestSubmit()}})})()</script>{{template "walive"}}
{{else if eq .Tab "whatsapp-account"}}<p data-scrollpage><a href="/operator/whatsapp">&larr; WhatsApp messages</a></p>
{{with .Flash}}<p class="flash ok">{{.}}</p>{{end}}
{{with .AgentNumbers}}<section class="panel" id="agent-numbers" style="margin-bottom:16px"><div class="ph"><h2>Numbers connected to the agent</h2><span class="muted">health as Meta's warnings and send errors left it</span></div>
<div class="scroll"><table class="optable"><thead><tr><th>Number</th><th>Account</th><th>Agent</th><th>Health</th><th></th></tr></thead><tbody>
{{range .}}<tr><td>{{with .DisplayNumber}}{{.}}{{else}}{{.PhoneNumberID}}{{end}}</td><td class="muted">{{.TenantID}}</td><td>{{if .AgentEnabled}}on{{else}}off{{end}}</td>
<td>{{if or (eq .Health "ok") (eq .Health "")}}<span class="pill live">ok</span>{{else}}<span class="pill error">{{.Health}}</span> <span class="muted">{{.HealthReason}} · {{.HealthAt.Format "2 Jan 15:04"}} UTC</span>{{end}}</td>
<td>{{if and (ne .Health "ok") (ne .Health "")}}<form method="post" action="/operator/whatsapp/health" class="inline"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="phone_number_id" value="{{.PhoneNumberID}}"><button class="secondary">Mark as OK</button></form>{{end}}</td></tr>{{end}}
</tbody></table></div></section>{{end}}
{{if .Off}}<p class="flash bad error">The WhatsApp Business Account is not configured: set WHATSAPP_TOKEN, WHATSAPP_PHONE_NUMBER_ID, WHATSAPP_OTP_TEMPLATE and WHATSAPP_WABA_ID. The token needs the whatsapp_business_management permission.</p>{{else}}
<section class="panel" id="numbers" style="margin-bottom:16px"><div class="ph"><h2>Phone numbers</h2><span class="muted">GET /{WABA_ID}/phone_numbers</span></div>
{{with .NumbersError}}<p class="flash bad error">Meta answered with an error: {{.}}</p>{{else}}<div class="scroll"><table class="optable"><thead><tr><th>Number</th><th>Verified name</th><th>Quality</th><th>Messaging limit</th><th>Status</th></tr></thead><tbody>
{{range .Numbers}}<tr><td>{{.DisplayPhoneNumber}}</td><td>{{.VerifiedName}}</td><td>{{template "wastate" .QualityRating}}</td><td>{{with .MessagingLimitTier}}{{.}}{{else}}<span class="muted">none</span>{{end}}</td><td>{{template "wastate" .Status}}</td></tr>
{{else}}<tr><td colspan="5" class="muted">The account has no phone numbers.</td></tr>{{end}}</tbody></table></div>{{end}}</section>
<section class="panel" id="webhook" style="margin-bottom:16px"><div class="ph"><h2>Webhook</h2><span class="muted">GET /{WABA_ID}/subscribed_apps</span></div>
{{with .AppsError}}<p class="flash bad error">Meta answered with an error: {{.}}</p>{{else}}
{{if .AppID}}{{if .Ours}}<p class="flash ok">Our Meta app ({{.AppID}}) is subscribed: messages to our number reach the webhook.</p>{{else}}<p class="flash bad error">Our Meta app ({{.AppID}}) is not subscribed to this account: incoming messages do not reach the webhook.</p>{{end}}
{{else}}<p class="muted">{{if .Apps}}{{len .Apps}} app(s) subscribed.{{else}}No app is subscribed: incoming messages do not reach any webhook.{{end}} Set WHATSAPP_APP_ID to check that ours is one of them.</p>{{end}}
{{if .Apps}}<table class="optable"><thead><tr><th>App</th><th>ID</th><th></th></tr></thead><tbody>{{range .Apps}}<tr><td>{{.Name}}</td><td class="muted">{{.ID}}</td><td>{{if .Ours}}<span class="pill live">ours</span>{{end}}</td></tr>{{end}}</tbody></table>{{end}}{{end}}</section>
<section class="panel" id="templates"><div class="ph"><h2>Message templates</h2><span class="muted">GET /{WABA_ID}/message_templates</span></div>
{{with .Error}}<p class="flash bad error">{{.}}</p>{{end}}
{{with .TemplatesError}}<p class="flash bad error">Meta answered with an error: {{.}}</p>{{else}}<div class="scroll"><table class="optable"><thead><tr><th>Name</th><th>Language</th><th>Category</th><th>Status</th></tr></thead><tbody>
{{range .Templates}}<tr{{if eq .Name $.Created}} style="background:var(--sun-soft)"{{end}}><td>{{.Name}}</td><td>{{.Language}}</td><td>{{.Category}}</td><td>{{template "wastate" .Status}}{{with .RejectedReason}}{{if ne . "NONE"}} <span class="muted">{{.}}</span>{{end}}{{end}}</td></tr>
{{else}}<tr><td colspan="4" class="muted">The account has no message templates.</td></tr>{{end}}</tbody></table></div>{{end}}
<details{{if or .Error .Name}} open{{end}} style="margin-top:14px"><summary class="button secondary" style="display:inline-block">Create template</summary>
<form method="post" action="/operator/whatsapp/templates" style="max-width:560px;margin-top:10px"><input type="hidden" name="csrf" value="{{.CSRF}}">
<label for="tname">Name</label><input id="tname" name="name" value="{{.Name}}" pattern="[a-z0-9_]+" maxlength="512" placeholder="order_update" required>
<p class="fine">Lowercase letters, digits and underscores.</p>
<label for="tlang">Language</label><select id="tlang" name="language">{{range .Languages}}<option value="{{.Code}}"{{if eq .Code $.Language}} selected{{end}}>{{.Name}} ({{.Code}})</option>{{end}}</select>
<label for="tcat">Category</label><select id="tcat" name="category" disabled><option>UTILITY</option></select>
<label for="tbody">Body text</label><textarea id="tbody" name="body" rows="4" maxlength="1024" required placeholder="Your order {{"{{"}}1{{"}}"}} is on its way.">{{.Body}}</textarea>
<label for="texamples">Example values, one per line, for {{"{{"}}1{{"}}"}}, {{"{{"}}2{{"}}"}}...</label><textarea id="texamples" name="examples" rows="2">{{.Examples}}</textarea>
<button>Submit to Meta</button><p class="fine">POST /{WABA_ID}/message_templates. Meta reviews it; the status shows in the list above.</p></form></details></section>
{{end}}
{{else}}<form method="get" class="toolbar"><div class="search" style="display:flex;gap:6px;flex:1 1 300px;min-width:260px;max-width:460px"><input name="q" value="{{.Q}}" placeholder="{{.SearchHint}}" aria-label="Search" style="margin:0"><button class="secondary" style="margin:0">Search</button></div>{{if .Q}}<a href="{{.Here}}">Clear</a>{{end}}</form>
<section class="panel col fill"><div class="ph"><h2>Apps</h2></div><div class="scroll grow" data-long><table class="optable cards"><thead><tr><th>App</th><th>Owner</th><th>Live</th><th>Stripe</th><th>Suspend</th></tr></thead><tbody>
{{range .Apps}}<tr><td class="t"><a href="{{.LiveURL}}" target="_blank" rel="noopener">{{.Name}}</a>{{with .Suspended}} <span class="error">suspended: {{.}}</span>{{end}}</td><td class="em" data-label="Owner"{{with .OwnerEmail}} title="{{.}}"{{end}}>{{with .OwnerEmail}}{{.}}{{else}}<span class="muted">none</span>{{end}}</td>
<td data-label="Live">{{if .LiveVersion}}<span class="pill live">v{{.LiveVersion}}</span>{{else}}<span class="muted">not published</span>{{end}}</td><td data-label="Stripe">{{if .ChargesEnabled}}<span class="ok">ready</span>{{else if .StripeAccount}}setting up{{else}}<span class="muted">none</span>{{end}}</td>
<td class="act"><form method="post" action="/operator/suspend" class="inline"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="app" value="{{.Name}}"><input type="hidden" name="q" value="{{$.Q}}">
{{if .Suspended}}<button class="secondary" name="action" value="unsuspend">Bring back</button>{{else}}<input name="reason" placeholder="Reason" aria-label="Reason to suspend" required><button class="danger" name="action" value="suspend" style="margin:0">Suspend</button>{{end}}</form></td></tr>{{end}}
</tbody></table></div></section>
{{end}}{{template "appbottom"}}{{end}}

{{define "wastate"}}{{if or (eq . "APPROVED") (eq . "GREEN") (eq . "CONNECTED")}}<span class="pill live">{{.}}</span>{{else if or (eq . "PENDING") (eq . "YELLOW") (eq . "IN_APPEAL")}}<span class="pill wait">{{.}}</span>{{else if or (eq . "REJECTED") (eq . "RED") (eq . "DISABLED") (eq . "PAUSED") (eq . "FLAGGED")}}<span class="pill error">{{.}}</span>{{else}}<span class="pill">{{with .}}{{.}}{{else}}unknown{{end}}</span>{{end}}{{end}}

{{define "operator_growth"}}{{template "owntop" .}}{{template "owncss"}}{{with .Growth}}{{template "growth" .}}{{else}}<div class="card fill"><h1>Growth</h1><p class="error">The growth figures could not be read; see the server log.</p></div>{{end}}{{template "appbottom"}}{{end}}

{{define "account"}}{{template "owntop" .}}{{template "owncss"}}
<div class="pagehead"><div><h1>Account settings</h1><p class="sub">Sign-in, your data and your account.</p></div></div>
<div class="settings-grid bento fill">
<section class="panel bcell" id="signin"><div class="ph"><h2>Sign-in</h2></div>
{{with .Linked}}<p class="flash ok">{{.}} is {{if $.Replaced}}now yours instead of {{$.Replaced}}, which no longer signs in{{else}}added. You can sign in with it now{{end}}.</p>{{end}}{{with .LinkError}}<p class="flash bad error">{{.}}</p>{{end}}
{{with .Merged}}<p class="flash ok">The account of {{.}} is merged into this one. Both now sign in here.</p>{{end}}{{if .MergedHere}}<p class="flash ok">Your accounts are merged: this is the account you sign in to now, with either of them.</p>{{end}}
<dl class="kv">{{if not .Shell.SingleApp}}<dt>Name</dt><dd>{{with .User.Name}}{{.}}{{else}}<span class="muted">not given yet</span>{{end}} · <a href="/account/name?next=%2Faccount">{{if .User.FirstName}}Change{{else}}Add{{end}}</a></dd>{{end}}
<dt>Email</dt><dd>{{if .User.Email}}{{.User.Email}} {{if .User.EmailConfirmed}}<span class="pill live">confirmed</span>{{else}}<span class="pill wait">not confirmed</span>{{end}}{{if not .Shell.SingleApp}} · <a href="/account?change=email#link">Change</a>{{end}}{{else}}<span class="muted">none yet: needed for receipts, payouts and email notices</span>{{end}}</dd>
<dt>WhatsApp</dt><dd>{{if .User.Phone}}{{.User.Phone}} <span class="pill live">confirmed</span>{{if not .Shell.SingleApp}} · <a href="/account?change=whatsapp#link">Change</a>{{end}}{{else}}<span class="muted">none yet</span>{{end}}</dd>
<dt>Plan</dt><dd>{{.PlanName}}{{if not .Shell.SingleApp}} · <a href="/billing">Plan and billing</a>{{end}}</dd><dt>Apps</dt><dd>{{len .Apps}}</dd></dl>
{{if not .Shell.SingleApp}}{{with .MergeOffer}}<form method="post" action="/account/link" id="link" class="merge"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="ident" value="{{.Ident}}"><input type="hidden" name="merge" value="1">
<h3 class="sub">{{.Ident}} already has a Renoxium account</h3>
{{if .KeepCurrent}}<p>That account is empty: no apps, no plan. You can merge it into this one: {{.Ident}} then signs in here, and the empty account is deleted.</p>
{{else}}<p>That account{{if .OtherApps}} has {{.OtherApps}} app{{if ne .OtherApps 1}}s{{end}}{{else}} is the older one{{end}}. You can merge this account into it: your {{if eq .Kind "email"}}WhatsApp number{{else}}email{{end}}{{if and $.User.Name (not .OtherNamed)}} and name{{end}} move there, you are signed in to it, and this account, which has no apps, is deleted.</p>{{end}}
<p class="fine">We send a code to {{.Ident}} to make sure it is yours. Connected AI assistants of the deleted account have to connect again.</p>
<button>Send code to merge</button> <a class="button secondary" href="/account" style="margin-inline-start:8px">Cancel</a></form>
{{else}}{{if .LinkPending}}<form method="post" action="/account/link/check" id="link"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="ident" value="{{.LinkPending}}">{{if .Merging}}<input type="hidden" name="merge" value="1">{{end}}
<label for="lcode">{{if .Merging}}Code to merge, sent{{else}}Code sent{{end}} {{if eq .LinkKind "whatsapp"}}on WhatsApp{{else}}by email{{end}} to {{.LinkPending}}</label><input id="lcode" name="code" inputmode="numeric" autocomplete="one-time-code" maxlength="7" required autofocus>
<button>{{if .Merging}}Merge accounts{{else}}Confirm{{end}}</button></form>
{{else}}<form method="post" action="/account/link" id="link"><input type="hidden" name="csrf" value="{{.CSRF}}">
<h3 class="sub">{{if eq .Change "email"}}{{if .User.Email}}Change your email{{else}}Add an email address{{end}}{{else if eq .Change "whatsapp"}}{{if .User.Phone}}Change your WhatsApp number{{else}}Add a WhatsApp number{{end}}{{else if and .User.Email .User.Phone}}Change your email or WhatsApp number{{else if .User.Phone}}Add an email address{{else}}Add a WhatsApp number{{end}}</h3>
{{template "identfield" .LinkField}}<button class="secondary">Send code</button>
<p class="fine">We send a code to confirm it. A new one replaces the old one{{if .User.EmailConfirmed}}, and we tell your current email{{end}}.</p></form>{{end}}{{end}}{{end}}</section>
{{if .User.HasPassword}}<form class="panel bcell" method="post" action="/account/password"><div class="ph"><h2>Change password</h2></div>
{{if .Changed}}<p class="flash ok">Password changed. Other devices and connected agents were signed out.</p>{{end}}{{with .PasswordError}}<p class="flash bad error">{{.}}</p>{{end}}
<input type="hidden" name="csrf" value="{{.CSRF}}"><label for="current">Current password</label><input id="current" name="current" type="password" autocomplete="current-password" required>
<label for="password">New password (at least 10 characters)</label><input id="password" name="password" type="password" autocomplete="new-password" minlength="10" required>
<button>Change password</button><p class="fine">Connected agents (ChatGPT, Claude) will need to connect again.</p></form>{{end}}
<section class="panel bcell" id="assistants"><div class="ph"><h2>Connected AI assistants</h2></div>
{{with .Disconnected}}<p class="flash ok">{{.}} was disconnected. It can no longer reach your account.</p>{{end}}
{{if .Connections}}<ul class="plain conns">{{range .Connections}}<li><div><strong>{{.Name}}</strong><span class="muted"> · {{.Host}}</span>
<div class="fine">{{if not .ConnectedAt.IsZero}}Connected {{.ConnectedAt.UTC.Format "2 Jan 2006"}}{{end}}{{if not .LastUsedAt.IsZero}} · last active {{.LastUsedAt.UTC.Format "2 Jan 2006"}}{{end}}</div></div>
<form method="post" action="/account/assistants/disconnect"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="client" value="{{.ClientID}}"><button class="secondary" style="margin:0;white-space:nowrap">Disconnect</button></form></li>{{end}}</ul>
<p class="fine">An assistant you disconnect must be connected again, and approved by you, before it can work on your apps.</p>
{{else}}<p class="muted">No AI assistant is connected. Add Renoxium to ChatGPT or Claude: <a href="/connect">how to connect</a>.</p>{{end}}</section>
<section class="panel bcell" id="sessions"><div class="ph"><h2>Signed-in browsers</h2></div>
{{if .SignedOutDone}}<p class="flash ok">Signed out of {{.SignedOut}} other {{if eq .SignedOut 1}}browser{{else}}browsers{{end}}{{if .SignedOutAssistants}}, and every AI assistant was disconnected{{end}}. This browser stays signed in.</p>{{end}}
<p class="muted">Your account is signed in on {{.Sessions}} {{if eq .Sessions 1}}browser{{else}}browsers{{end}}, this one included. Lost a phone, or see something you did not do? Sign out everywhere else.</p>
<form method="post" action="/account/sessions/end"><input type="hidden" name="csrf" value="{{.CSRF}}">
<label style="display:flex;gap:8px;align-items:center;font-weight:normal"><input type="checkbox" name="assistants" value="1"> Also disconnect every AI assistant</label>
<button class="secondary">Sign out of other browsers</button></form></section>
<section class="panel bcell"><div class="ph"><h2>Export your data</h2></div><p class="muted">A zip file with your account details and, for each app, its definition, its live data and its uploaded photos and files.</p>
<a class="button secondary" href="/account/export" style="margin-top:4px">Download export</a></section>
{{if .Undeletable}}<section class="panel danger-zone bcell"><div class="ph"><h2>Delete account</h2></div><p>This is the Renoxium operator account. It runs the platform, so it cannot be deleted.</p>{{with .DeleteError}}<p class="flash bad error">{{.}}</p>{{end}}</section>{{else}}<form class="panel danger-zone bcell" method="post" action="/account/delete"><div class="ph"><h2>Delete account</h2></div>
<p>This deletes your account and {{len .Apps}} app(s) with all their data, for good. Export first if you want a copy.{{if .WorkApps}} Your work app subscriptions are cancelled at once, without a refund for the rest of the period.{{end}}</p>{{with .DeleteError}}<p class="flash bad error">{{.}}</p>{{end}}
<input type="hidden" name="csrf" value="{{.CSRF}}"><label for="confirm">Type {{if .User.Email}}your email address{{else}}your WhatsApp number{{end}} ({{.User.Label}}) to confirm</label><input id="confirm" name="confirm" autocomplete="off" required>
{{if .User.HasPassword}}<label for="dpassword">Password</label><input id="dpassword" name="password" type="password" autocomplete="current-password" required>{{end}}
<button class="danger">Delete my account</button></form>{{end}}</div>{{template "appbottom"}}{{end}}

{{define "billing"}}{{template "owntop" .}}{{template "owncss"}}
<div class="pagehead"><div><h1>Plan and billing</h1><p class="sub">How your apps are paid for, what you have used this month, and payments.</p></div></div>
{{with .Notice}}<p class="flash" role="status">{{.}}</p>{{end}}
<div class="billstack bill"><section class="panel planstat"><div class="hero"><div><p class="muted" style="margin:0">Your account: <strong>{{if .Granted}}Member by agreement{{else if .Member}}Member{{else}}Free{{end}}</strong></p>
<p class="name">{{if .Member}}Up to {{.MaxApps}} apps{{else}}Up to {{.FreeApps}} apps{{end}} <span class="per">{{.AppCount}} used</span></p>
{{if .Granted}}<p><span class="pill plain">granted</span> <span class="muted">Given by Renoxium: your apps pay no shop fee and need no work app subscription.</span></p>
{{else if .HasCard}}<p><span class="pill live">card saved</span> <span class="muted">{{.Card}}</span></p>
<p class="muted">Saving a card charges nothing. Each app is still paid for on its own: simple sites are free, shops pay {{.Fee}}% of their card payments, work apps AED {{.WorkPrice}} a month each, plus {{.Fee}}% of any card payments.</p>
{{else}}{{if .CardExpired}}<p><span class="pill wait">card expired</span> <span class="muted">{{.Card}}</span></p>{{end}}
<p class="muted">A free account may have {{.FreeApps}} apps. Save a card to create up to {{.MaxApps}}: saving a card charges nothing, and your apps keep running if you remove it later.</p>
<p class="muted">Each app is paid for on its own: simple sites are free, shops pay {{.Fee}}% of their card payments, work apps AED {{.WorkPrice}} a month each, plus {{.Fee}}% of any card payments.</p>{{end}}</div>
{{if not .Granted}}<div class="hero-acts"><div class="acts">{{if and .Ready (not .HasCard)}}<form method="post" action="/billing/card"><input type="hidden" name="csrf" value="{{.CSRF}}"><button>Save a card</button></form>{{end}}
{{if .CanManage}}<form method="post" action="/billing/portal"><input type="hidden" name="csrf" value="{{.CSRF}}"><button{{if not .HasCard}} class="secondary"{{end}}>Manage billing</button></form>{{end}}</div>
{{if .CanManage}}<p class="fine" style="margin-top:8px">Replace or remove your card, manage work app subscriptions and download invoices.</p>{{end}}</div>{{end}}</div></section>
<section class="panel usage"><div class="ph"><h2>Usage this month</h2><span class="muted">{{if .UsageWarn}}nearly used up{{else}}all within limits{{end}}</span></div><p class="help">Resets on the 1st of each month.</p><div class="meters">{{range .Meters}}<div class="meter{{if .Warn}} warn{{end}}"><div class="top"><span>{{.Label}}</span><span><b>{{.Used}}{{.Unit}}</b> of {{.Quota}}{{.Unit}}</span></div><div class="tr" role="progressbar" aria-label="{{.Label}}" aria-valuenow="{{.Pct}}" aria-valuemin="0" aria-valuemax="100"><i style="width:{{.Pct}}%"></i></div></div>{{end}}
</div></section>
{{if .AgentOK}}<section class="panel" id="agent-plan"><div class="ph"><h2>WhatsApp agent</h2>{{if or (eq .Agent.Kind "paid") (eq .Agent.Kind "included")}}<span class="pill live">{{if eq .Agent.Kind "included"}}included{{else if eq .Agent.Status "past_due"}}payment due{{else}}active{{end}}</span>{{else if eq .Agent.Kind "trial"}}<span class="pill plain">trial</span>{{end}}</div>
<p class="name" style="margin:0">{{.Agent.Name}}{{if .Agent.Price}} <span class="per">AED {{.Agent.Price}} a month</span>{{end}}</p>
{{if .Agent.Quota}}<div class="meters"><div class="meter{{if .Agent.Warn}} warn{{end}}"><div class="top"><span>Replies {{if eq .Agent.Kind "trial"}}in the trial{{else}}this month{{end}}</span><span><b>{{.Agent.Used}}</b> of {{.Agent.Quota}}</span></div><div class="tr" role="progressbar" aria-label="Agent replies" aria-valuenow="{{.Agent.Pct}}" aria-valuemin="0" aria-valuemax="100"><i style="width:{{.Agent.Pct}}%"></i></div></div></div>
<p class="muted" style="margin:6px 0 0">{{if .Agent.Exhausted}}Used up: the agent is paused until {{.Agent.Resets}}.{{else if eq .Agent.Kind "trial"}}The trial ends on {{.Agent.Resets}}.{{else}}Resets on {{.Agent.Resets}}.{{end}}</p>{{else if eq .Agent.Kind "none"}}<p class="muted">Switching the agent on starts a 14-day free trial.</p>{{else if eq .Agent.Kind "ended"}}<p class="muted">The trial or plan has ended: the agent does not answer until you choose a plan.</p>{{end}}
<div class="acts" style="margin-top:10px"><a class="button" href="/account/whatsapp/agent#plan">{{if eq .Agent.Kind "paid"}}Change plan{{else}}Choose a plan{{end}}</a></div></section>{{end}}
<section class="panel"><div class="ph"><h2>Your apps</h2><span class="muted">Choose each app's plan on its Plan page.</span></div>
{{if .AppPlans}}<div class="scroll"><table><thead><tr><th>App</th><th>Plan</th><th>Status</th><th></th></tr></thead><tbody>
{{range .AppPlans}}<tr><td><strong>{{.App}}</strong></td><td>{{.Label}}</td><td>{{if .Ready}}<span class="ok">{{.Status}}</span>{{else}}{{.Status}}{{end}}</td><td><a href="/apps/{{.App}}/plan">Plan</a></td></tr>{{end}}
</tbody></table></div>{{else}}<p class="muted">No apps yet.</p>{{end}}
</section>
<section class="panel prices"><details class="compare"{{if not .AppPlans}} open{{end}}><summary><strong>Compare app prices</strong></summary><div class="tiers" style="margin-top:10px;padding-top:12px">{{range .Plans}}<div class="tier">
<h3>{{.Name}}</h3><span class="tag">{{.Tagline}}</span><p class="price">{{.Price}}</p>
<ul>{{range .Features}}<li>{{.}}</li>{{end}}</ul>{{if eq .ID "enterprise"}}<a class="button secondary" href="/support">Contact Renoxium</a>{{end}}</div>{{end}}</div></details>
<p class="fine">Cards are kept by Stripe. Work app subscriptions are paid by card through Stripe; cancel any time.</p></section></div>{{template "appbottom"}}{{end}}

{{define "admin_connections"}}{{template "apptop" .}}
<div class="pagehead"><div><h1>Connections</h1><p class="sub">Your app can call other services, such as a courier or SMS service, only with your permission. Allow a site only if you trust it: your app can send it data, including your customers' details.</p></div></div>
{{with .Error}}<p class="flash bad error">{{.}}</p>{{end}}
<div class="bento fill" style="grid-template-columns:repeat(auto-fit,minmax(340px,1fr))">
<section class="panel bcell"><div class="ph"><h2>Sites your app calls</h2></div>{{if not .Hosts}}<p class="muted">This app does not use other sites.</p>{{else}}
<div class="scroll"><table><thead><tr><th>Site</th><th>Used for</th><th></th></tr></thead><tbody>
{{range .Hosts}}<tr><td><strong>{{.Host}}</strong></td><td>{{.Purpose}}</td><td>{{if .Allowed}}<span class="ok">allowed</span> <span class="muted">by {{.AllowedBy}}</span>
<form method="post" class="inline"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="action" value="revoke"><input type="hidden" name="host" value="{{.Host}}"><button class="danger">Stop</button></form>
{{else}}<form method="post" class="inline"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="action" value="allow"><input type="hidden" name="host" value="{{.Host}}"><button>Allow</button></form>{{end}}</td></tr>{{end}}
</tbody></table></div>{{end}}
{{if .Hosts}}<h2 style="margin:22px 0 8px">Test calls from the preview</h2>
<p class="muted">The preview holds a copy of your live data, and your AI agent can change the preview without asking you. So the preview only calls these sites while you turn test calls on. Turn it on when you and your agent are testing a connection.</p>
{{if .PreviewUntil}}<p><span class="ok">On until {{.PreviewUntil}} UTC.</span></p>
<form method="post" class="inline"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="action" value="preview-off"><button class="danger">Turn off now</button></form>
{{else}}<form method="post" class="inline"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="action" value="preview-on"><button>Turn on for 2 hours</button></form>{{end}}{{end}}
<p class="muted" style="margin-top:16px">External calls from your apps this month, preview included: {{.Used}} of {{.Quota}}.</p>
</section>
<section class="panel bcell"><div class="ph"><h2>API keys</h2></div><p class="muted">Keys are stored encrypted. Your app's scripts and the AI agent never see them: Renoxium adds a key only to requests to its own site.</p>
{{if .Secrets}}{{range .Secrets}}<div class="card" style="margin:10px 0"><p><strong>{{.Name}}</strong> <span class="muted">for {{.Host}}</span>{{if .Set}}{{if .Mismatch}} · <span class="error">entered for {{.SavedHost}}; enter it again</span>{{else}} · <span class="ok">saved</span>{{with .Hint}} <span class="muted">(ends in {{.}})</span>{{end}}{{end}}{{end}}</p>
{{with .Help}}<p class="muted">{{.}}</p>{{end}}
<form method="post"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="action" value="secret"><input type="hidden" name="name" value="{{.Name}}">
<label for="v-{{.Name}}">{{if .Set}}Replace the key{{else}}Key{{end}}</label><input id="v-{{.Name}}" name="value" type="password" autocomplete="off" required{{if eq .Prefix "Basic"}} placeholder="user:password"{{end}}><button>Save</button></form>
{{if .Set}}<form method="post" style="margin-top:8px"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="action" value="delete-secret"><input type="hidden" name="name" value="{{.Name}}"><button class="danger">Remove key</button></form>{{end}}</div>{{end}}{{else}}<p class="muted">This app needs no keys.</p>{{end}}</section></div>{{template "appbottom"}}{{end}}

{{define "admin_api"}}{{template "apptop" .}}
<div class="pagehead"><div><h1>API</h1><p class="sub">Let your other software, such as your mobile app, POS or Zapier, read and change this app's data through its API routes. Each system gets its own key; revoke a key and it stops within a minute.</p></div></div>
{{with .Error}}<p class="flash bad error">{{.}}</p>{{end}}
{{with .Made}}<section class="panel"><div class="ph"><h2>New key: {{.Name}}</h2></div><p><strong>Copy it now.</strong> Renoxium keeps only a fingerprint of it, so it cannot be shown again.</p>
<p><input readonly value="{{$.Secret}}" onclick="this.select()" style="width:100%;font-family:monospace" aria-label="The new API key"></p>
<p class="muted">{{if .Test}}A test key works only on the preview.{{else}}A live key works on {{$.LiveURL}}.{{end}} Send it as <code>Authorization: Bearer &lt;key&gt;</code>.</p></section>{{end}}
<div class="bento fill" style="grid-template-columns:repeat(auto-fit,minmax(340px,1fr))">
<section class="panel bcell"><div class="ph"><h2>Keys</h2></div>{{if not .Keys}}<p class="muted">No keys yet.</p>{{else}}
<div class="scroll"><table><thead><tr><th>Name</th><th>Works on</th><th>Last used</th><th></th></tr></thead><tbody>
{{range .Keys}}<tr><td><strong>{{.Name}}</strong> <span class="muted">{{.Prefix}}…</span></td><td>{{if .Test}}preview (test){{else}}live{{end}}</td>
<td>{{if .LastUsed.IsZero}}<span class="muted">never</span>{{else}}{{.LastUsed.Format "2 Jan 15:04 MST"}}{{end}}</td>
<td><form method="post" class="inline"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="action" value="revoke"><input type="hidden" name="id" value="{{.ID}}"><button class="danger">Revoke</button></form></td></tr>{{end}}
</tbody></table></div>{{end}}
<h2 style="margin:22px 0 8px">Make a key</h2>
<form method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="action" value="create">
<label for="key-name">Name</label><input id="key-name" name="name" maxlength="60" placeholder="e.g. Mobile app" required>
<label for="key-kind">Works on</label><select id="key-kind" name="kind"><option value="live">The live app</option><option value="test">The preview, for testing</option></select>
<button>Make key</button></form>
<p class="muted" style="margin-top:12px">Up to {{.Max}} keys. Each key may make {{.PerMinute}} requests a minute.</p></section>
<section class="panel bcell"><div class="ph"><h2>API routes</h2></div>{{if .Routes}}<ul>{{range .Routes}}<li><code>{{.}}</code></li>{{end}}</ul>
<p class="muted">On {{.LiveURL}} with a live key, or on the preview with a test key.</p>
<p><a href="{{.Docs}}">API description for developers</a> <span class="muted">({{if .PublicDocs}}public: share the link with whoever connects your systems{{else}}private: only you see it{{end}}, after you publish)</span></p>
<p class="muted">{{if .Origins}}Web pages on {{range $i, $o := .Origins}}{{if $i}}, {{end}}{{$o}}{{end}} may call these routes from a browser.{{else}}Only servers and apps call these routes; no web page on another site may call them from a browser.{{end}}</p>
{{else}}<p class="muted">This app has no API routes yet. Ask your AI assistant to add them, for example: "add an API route that lists today's orders as JSON, with auth api_key".</p>{{end}}</section></div>{{template "appbottom"}}{{end}}

{{define "pick"}}{{template "apptop" .}}<meta name="robots" content="noindex">
{{with .Pick}}<div class="pagehead"><div><h1>Pick {{.Code}}</h1><p class="sub">What was picked on the preview of {{.App}}, version {{.Version}}.</p></div>
{{if $.Open}}<div class="acts"><a class="button" href="{{$.Open}}">Open on preview</a></div>{{end}}</div>
{{if not $.IsOwner}}<p class="note">Only the AI assistant of the app's owner or an editor can read picks. Send this link to the owner.</p>{{end}}
{{if .NeedsVisitor}}<p class="note">This page needs a signed-in visitor on the preview.</p>{{end}}
<section class="panel"><dl>
<dt>App</dt><dd>{{.App}}</dd>
<dt>Page</dt><dd>{{.URL}}</dd>
{{if .Route}}<dt>Route</dt><dd>{{.Route}}</dd>{{end}}
<dt>Element</dt><dd>&lt;{{.Element.Tag}}&gt;{{if .Element.Text}} {{.Element.Text}}{{end}}</dd>
<dt>Source</dt><dd>{{if .Element.Src}}{{.Element.Src}}{{else}}drawn in the browser{{end}}</dd>
{{with .State.Overlay}}<dt>Inside</dt><dd>&lt;{{.Tag}}&gt;{{if .Label}} {{.Label}}{{end}}</dd>{{end}}
{{if .Trail}}<dt>Trail</dt><dd><ol>{{range .Trail}}<li>{{.URL}}{{if .Text}}: {{.Text}}{{end}}</li>{{end}}</ol></dd>{{end}}
{{if .Note}}<dt>Note</dt><dd>{{.Note}}</dd>{{end}}
<dt>Picked</dt><dd>{{.CreatedAt.Format "2 Jan 2006, 15:04 MST"}}</dd>
</dl></section>
<p class="muted">Paste this link in ChatGPT or Claude and say what to change; Renoxium's tools read it with get_pick.</p>{{end}}
{{template "appbottom"}}{{end}}
{{define "admin_alerts"}}{{template "apptop" .}}
<div class="pagehead"><div><h1>Notifications</h1><p class="sub">Where Renoxium tells you about new orders, bookings and problems on your site.</p></div></div>
{{with .Error}}<p class="flash bad error">{{.}}</p>{{end}}
<div class="bento fill" style="grid-template-columns:repeat(auto-fit,minmax(340px,1fr))">
<section class="panel bcell"><div class="ph"><h2>Email</h2><span class="pill live">on</span></div><p>Notices from your app, such as new orders, are emailed to <strong>{{.Email}}</strong>.</p><p class="muted">This is the address of your Renoxium account. Change it in <a href="/account">Account settings</a>.</p></section>
<section class="panel bcell"><div class="ph"><h2>WhatsApp</h2></div>{{if not .Available}}<p class="muted">WhatsApp notices are not available on this Renoxium server yet.</p>
{{else if not .Phone}}<p>Get them on WhatsApp too. We send a code to confirm the number.</p>
<form method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="action" value="send">
<label for="phone">WhatsApp number</label>{{template "phonefield" .PhoneField}}<p class="help muted">Without the 0 at the start.</p><button>Send code</button></form>
{{else if not .Phone.Confirmed}}<p>We sent a code to <strong>{{.Phone.Phone}}</strong> on WhatsApp.</p>
<form method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="action" value="confirm">
<label for="code">Code</label><input id="code" name="code" inputmode="numeric" autocomplete="one-time-code" required><button>Confirm</button></form>
<form method="post" style="margin-top:12px"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="action" value="remove"><button>Use another number</button></form>
{{else}}<p>WhatsApp notices go to <strong>{{.Phone.Phone}}</strong> <span class="ok">on</span></p>
<form method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="action" value="remove"><button class="danger">Turn off WhatsApp notices</button></form>{{end}}
{{if .Available}}<p class="muted">Each WhatsApp notice counts as one of your plan's WhatsApp messages: {{.Used}} of {{.Quota}} used this month.</p>{{end}}
</section></div>{{template "appbottom"}}{{end}}

{{define "admin_plan"}}{{template "apptop" .}}
<div class="pagehead"><div><h1>Plan</h1><p class="sub">How {{.App}} is paid for. Building and changing it stay free and unlimited.</p></div></div>
{{with .Error}}<p class="flash bad error">{{.}}</p>{{end}}
{{if .Plan.Included}}<section class="panel"><p>Your agreement with Renoxium covers this app: no fee on card payments and no subscription.</p></section>
{{else}}<div class="bento fill" style="grid-template-columns:repeat(auto-fit,minmax(300px,1fr))">
<section class="panel bcell{{if .Plan.Static}} current{{end}}"><div class="ph"><h2>Simple site</h2>{{if .Plan.Static}}<span class="pill live">this app now</span>{{end}}</div>
<p class="price">Free</p><p>Pages and photos only: no database, no server code, no sign-in. It stays at its Renoxium address.</p>
<p class="muted">Renoxium decides this from the app itself. As soon as it has tables, scripts or sign-in, it needs one of the two plans beside.</p></section>
<section class="panel bcell"><div class="ph"><h2>Shop</h2>{{if eq .Plan.Kind "shop"}}<span class="pill live">chosen</span>{{end}}</div>
<p class="price">AED 0 <small>+ {{.Fee}}% of card payments</small></p>
<ul><li>For an app that takes money from its customers by card (Stripe or Ziina connected before it goes live)</li><li>Nothing to pay when nobody pays you</li><li>Your own domain, {{.ShopStaff}} staff</li></ul>
{{if eq .Plan.Kind "shop"}}{{if .Plan.Ready}}<p class="ok">Card payments are connected: the shop can go live.</p>{{else}}<p>Connect Stripe or Ziina first: a shop goes live only once it can take card payments.</p><p><a class="button" href="/apps/{{.App}}/payments" style="margin:0">Connect card payments</a></p>{{end}}
{{else}}<form method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="action" value="shop"><button class="secondary">Make it a shop</button></form>{{end}}</section>
<section class="panel bcell"><div class="ph"><h2>Work app</h2>{{if eq .Plan.Kind "work"}}<span class="pill {{if .Plan.WorkPaid}}live{{else}}wait{{end}}">{{if .Plan.WorkPaid}}{{.Plan.WorkStatus}}{{else}}chosen{{end}}</span>{{end}}</div>
<p class="price">AED {{.Price}} <small>/ month</small></p>
<ul><li>For an app that does not charge its customers: a CRM, a queue, staff attendance, a members' portal</li><li>Also for a shop paid only in cash or by bank transfer</li><li>Card payments, if it takes any: {{.Fee}}%, as in a shop</li><li>Your own domain, {{.Users}} staff included{{if .Seats}}; each one more AED {{.SeatPrice}} a month, up to {{.MaxUsers}}{{end}}</li></ul>
{{if .Plan.WorkPaid}}<p class="muted">{{if .Plan.WorkSeats}}AED {{.Monthly}} a month: AED {{.Price}} with {{.Users}} staff, plus {{.Plan.WorkSeats}} more at AED {{.SeatPrice}}. {{end}}{{with .PeriodEnd}}Renews {{.}}. {{end}}Paid by card through Stripe.</p>
<form method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="action" value="manage"><button class="secondary">Manage subscription</button></form>
{{else if not .Ready}}<p class="muted">Work app subscriptions are not available on this server yet.</p>
{{else}}<form method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="action" value="subscribe"><button>{{if eq .Plan.Kind "work"}}Subscribe, AED {{.Price}} a month{{else}}Make it a work app, AED {{.Price}} a month{{end}}</button></form>{{end}}</section>
</div>
{{if not .Plan.Ready}}<p class="flash warn" role="status">{{.Plan.Problem}}</p>{{end}}
<p class="fine">Larger businesses can ask Renoxium for an agreed price: <a href="/support">contact us</a>.</p>{{end}}
{{template "appbottom"}}{{end}}

{{define "admin_domain"}}{{template "apptop" .}}
<div class="pagehead"><div><h1>Your own domain</h1><p class="sub">Serve this app on a domain you own instead of its Renoxium address.</p></div></div>
{{with .Error}}<p class="flash bad error">{{.}}</p>{{end}}
<div class="bento fill" style="grid-template-columns:repeat(auto-fit,minmax(340px,1fr))">
<section class="panel bcell"><div class="ph"><h2>Domain</h2></div>{{if not .Available}}<p>Custom domains are not available on this Renoxium server yet.</p>
{{else if not .Allowed}}<p>Your own domain comes with a shop or a work app. A simple site keeps its Renoxium address: see <a href="/apps/{{.App}}/plan">Plan</a>.</p>
{{else if not .Domain}}<p>Serve this app on a domain you own, such as <strong>www.yourshop.com</strong>. A subdomain like www works with every domain provider.</p>
<form method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="action" value="add">
<label for="host">Domain</label><input id="host" name="host" placeholder="www.yourshop.com" required autocomplete="off"><button>Add domain</button></form>
{{else}}{{with .Domain}}<p><strong>{{.Host}}</strong> · {{if eq .Status "active"}}<span class="ok">active</span>{{else if eq .Status "verify"}}prove it is yours{{else}}waiting for DNS{{end}}</p>
{{if eq .Status "verify"}}<p>First show that this domain is yours. At the company where you bought it, add this DNS record, then choose Check now. Changes can take from minutes to a few hours.</p>
<div class="scroll"><table><thead><tr><th>Type</th><th>Name</th><th>Value</th></tr></thead><tbody>
<tr><td>TXT</td><td>{{.Verify.Name}}</td><td><code>{{.Verify.Value}}</code></td></tr></tbody></table></div>
<p class="muted">This record belongs to your Renoxium account. Keep it for as long as you use the domain here.</p>
<form method="post" style="display:inline"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="action" value="check"><button>Check now</button></form>
{{else if eq .Status "active"}}<p>Your app is live at <a href="https://{{.Host}}">https://{{.Host}}</a>, and links in emails and payments use it.</p>
{{else}}<p>At the company where you bought the domain, add these DNS records. Changes can take from minutes to a few hours.</p>
<div class="scroll"><table><thead><tr><th>Type</th><th>Name</th><th>Value</th></tr></thead><tbody>
<tr><td>CNAME</td><td>{{.Host}}</td><td><code>{{.CNAME}}</code></td></tr>
{{if .Ownership.Name}}<tr><td>TXT</td><td>{{.Ownership.Name}}</td><td><code>{{.Ownership.Value}}</code></td></tr>{{end}}
{{range .SSLRecords}}<tr><td>TXT</td><td>{{.Name}}</td><td><code>{{.Value}}</code></td></tr>{{end}}
</tbody></table></div>{{with .Problems}}<p class="muted">Not ready yet: {{range $i, $p := .}}{{if $i}}; {{end}}{{$p}}{{end}}</p>{{end}}
<form method="post" style="display:inline"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="action" value="check"><button>Check now</button></form>{{end}}
<form method="post" style="margin-top:16px"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="action" value="remove"><button class="danger">Remove domain</button></form>{{end}}{{end}}
</section>
<section class="panel bcell"><div class="ph"><h2>How it works</h2></div><ol class="howto"><li>Add the domain here. A subdomain like www works with every domain provider.</li><li>At the company where you bought the domain, add the DNS records this page shows.</li><li>Choose Check now. DNS changes can take from minutes to a few hours.</li><li>Once it is active, your app answers on the domain over HTTPS, and links in emails and payments use it.</li></ol>
<p class="muted">The app's Renoxium address keeps working.</p></section></div>{{template "appbottom"}}{{end}}

{{define "admin_delete"}}{{template "apptop" .}}<style>button.danger[disabled]{opacity:.45;cursor:not-allowed}</style>

<div class="pagehead"><div><h1>Delete app</h1><p class="sub">Export the app first, then delete it for good.</p></div></div>
<div class="bento fill" style="grid-template-columns:minmax(260px,1fr) minmax(0,2fr)">
<section class="panel bcell"><div class="ph"><h2>Export this app first</h2></div><p class="muted">A zip file with the app's definition, its live data and its uploaded photos and files. Keep it before you delete anything.</p>
<a class="button secondary" href="/apps/{{.App}}/export" style="margin-top:4px">Download export</a></section>
<form class="panel danger-zone bcell" method="post" action="/apps/{{.App}}/delete"{{if .NeverPublished}} data-confirm="Delete {{.App}} for good?" data-confirm-detail="Renoxium cannot bring it back. This cannot be undone." data-confirm-ok="Delete {{.App}}"{{end}}><div class="ph"><h2>Delete app for good</h2></div>
<div class="flash bad" role="note"><p><strong>This cannot be undone.</strong> Renoxium cannot bring this app back, not even on request.</p>
<p>Deleting <strong>{{.App}}</strong> removes at once:</p><ul>
{{if not .NeverPublished}}<li>the website{{with .Info.LiveURL}} at <strong>{{.}}</strong>{{end}}; your customers will get "not found"</li>{{end}}
{{range .Losses}}<li><strong>{{.Count}}</strong> {{.Label}}</li>{{end}}
<li>every version, uploaded file, staff member, notification and custom domain</li></ul>
<p>Customers who signed in lose their accounts and order history. The address stays reserved for your account for 90 days. Your Stripe account and the money in it are not changed.</p></div>
{{with .Error}}<p class="flash bad" role="alert">{{.}}</p>{{end}}
{{if .Running}}<p class="flash bad">{{.Running}} customer subscription(s) are still running. Cancel them in <a href="/apps/{{.App}}/payments">Payments</a> first, so nobody keeps being charged.</p>
{{else if .NeverPublished}}<input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="confirm" value="{{.App}}">
<p>{{.App}} was never published: no customer has used it and it has no live data, so your password is not needed.</p>
<div class="actions"><button class="danger" id="delete-btn">Delete {{.App}} for good</button><a class="button secondary" href="/apps/{{.App}}">Cancel</a></div>
{{else}}<input type="hidden" name="csrf" value="{{.CSRF}}"><label for="confirm">To confirm, type the app's name: <strong>{{.App}}</strong></label>
<input id="confirm" name="confirm" autocomplete="off" autocapitalize="off" spellcheck="false" required pattern="{{.App}}" data-name="{{.App}}">
{{if .HasPassword}}<input type="text" name="username" value="{{.Email}}" autocomplete="username" hidden><label for="dpassword">Your Renoxium password</label><input id="dpassword" name="password" type="password" autocomplete="current-password" required>{{end}}
<div class="actions"><button class="danger" id="delete-btn" disabled>Delete {{.App}} for good</button><a class="button secondary" href="/apps/{{.App}}">Cancel</a></div>
<script>(function(){var i=document.getElementById("confirm"),b=document.getElementById("delete-btn");function f(){b.disabled=i.value.trim()!==i.dataset.name}i.addEventListener("input",f);f()})()</script>{{end}}</form>
</div>{{template "appbottom"}}{{end}}

{{define "admin_rename"}}{{template "apptop" .}}
<div class="pagehead"><div><h1>Rename app</h1><p class="sub">The app's name is its address: <strong>{{.Info.LiveURL}}</strong>. A new name gives it a new address.</p></div></div>
<div class="bento fill" style="grid-template-columns:repeat(auto-fit,minmax(340px,1fr))">
<form class="panel bcell" method="post" action="/apps/{{.App}}/rename"><div class="ph"><h2>New name</h2></div>
<input type="hidden" name="csrf" value="{{.CSRF}}">
<label for="to">New name</label><input id="to" name="to" value="{{.To}}" autocomplete="off" autocapitalize="off" spellcheck="false" required pattern="[a-z][a-z0-9-]{1,38}[a-z0-9]">
<p class="help muted">3-40 lowercase letters, digits and hyphens. The address becomes <strong>{{if .To}}{{.To}}{{else}}new-name{{end}}.{{.Domain}}</strong>.</p>
{{with .Error}}<p class="error">{{.}}</p>{{end}}
{{if .HasPassword}}<input type="text" name="username" value="{{.Email}}" autocomplete="username" hidden><label for="rpassword">Your Renoxium password</label><input id="rpassword" name="password" type="password" autocomplete="current-password" required>{{end}}
<button>Rename {{.App}}{{if .Ready}} to {{.To}}{{end}}</button></form>
<section class="panel bcell"><div class="ph"><h2>What changes</h2></div><ul class="howto">
<li>The old addresses send visitors to the same page on the new ones for {{.RedirectDays}} days, and nobody else can take the old name in that time.</li>
<li>Signed-in customers sign in again once.</li>
<li>Data, versions, files, staff, payments and your own domain stay as they are.</li>
<li>You can rename an app once every 30 days.</li></ul></section></div>{{template "appbottom"}}{{end}}

{{define "admin_members"}}{{template "apptop" .}}
<div class="pagehead"><div><h1>Members</h1><p class="sub">Staff edit your data (products, orders, discount codes), upload photos and see visitors. Editors also change and test the app, with their own AI assistant too, and publish it when you allow them. Only you connect Stripe, choose the plan, set the domain, manage members, rename or delete the app.</p></div></div>
{{with .Error}}<p class="flash bad error">{{.}}</p>{{end}}{{with .Notice}}<p class="flash ok" role="status">{{.}}</p>{{end}}
<div class="bento fill" style="grid-template-columns:repeat(auto-fit,minmax(340px,1fr))">
<section class="panel bcell"><div class="ph"><h2>Members</h2><span class="muted">{{.Used}} of {{.Limit}} on your plan{{if eq .Limit 0}}. Staff and editors come with a shop or a work app: see <a href="/apps/{{.App}}/plan">Plan</a>{{end}}.</span></div>
{{with .SeatNote}}<p class="muted">{{.}}</p>{{end}}
{{if .Members}}<ul class="plain">{{range .Members}}<li class="mem"><span class="who">{{.Email}} <span class="muted">· {{if eq .Role "editor"}}Editor{{else}}Staff{{end}}{{if eq .Status "pending"}} · invited, not accepted yet{{else if and (eq .Role "staff") (not .Joined)}} · has not opened the link yet{{end}}</span></span><span class="macts">
{{if or (eq .Status "pending") (and (eq .Role "staff") (not .Joined))}}<form method="post" action="/apps/{{$.App}}/members/link" class="inline"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="email" value="{{.Email}}"><button class="secondary">Invitation link</button></form>{{end}}
{{if eq .Role "editor"}}<form method="post" action="/apps/{{$.App}}/members/publish" class="inline"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="email" value="{{.Email}}">{{if .MayPublish}}<input type="hidden" name="may_publish" value="0"><button class="secondary">Stop publishing</button>{{else}}<input type="hidden" name="may_publish" value="1"><button class="secondary">Allow publishing</button>{{end}}</form>{{end}}
<form method="post" action="/apps/{{$.App}}/members/remove" class="inline"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="email" value="{{.Email}}"><button class="secondary">{{if eq .Status "pending"}}Cancel invitation{{else}}Remove{{end}}</button></form></span></li>{{end}}</ul>
{{else}}<p>No staff or editors yet.</p>{{end}}</section>
{{with .Share}}<section class="panel bcell invshare" id="invite-share"><div class="ph"><h2>Send the invitation</h2></div>
<p>{{if .Emailed}}We emailed the invitation to <strong>{{.Contact}}</strong>. You can also send the link yourself.{{else if .IsPhone}}Send this link to <strong>{{.Contact}}</strong> on WhatsApp. They open it, sign in with this number and land in the app.{{else}}Send this link to <strong>{{.Contact}}</strong>. They open it and sign in with this email address.{{end}}</p>
<label for="invite-link">Invitation link</label><input id="invite-link" value="{{.Link}}" readonly onfocus="this.select()">
<div class="acts" style="display:flex;flex-wrap:wrap;gap:8px;margin-top:10px"><a class="button" href="{{.WhatsApp}}" target="_blank" rel="noopener">{{if .IsPhone}}Send on WhatsApp{{else}}Share on WhatsApp{{end}}</a>
<button type="button" class="secondary" id="invite-copy">Copy link</button></div>
<p class="muted" style="margin-top:10px">The link works for 7 days. A new link replaces this one.</p>
<script>(function(){var b=document.getElementById("invite-copy"),i=document.getElementById("invite-link");b.addEventListener("click",function(){i.select();(navigator.clipboard?navigator.clipboard.writeText(i.value):Promise.reject()).catch(function(){document.execCommand("copy")}).finally(function(){b.textContent="Copied"})})})()</script></section>{{end}}
<section class="panel bcell"><div class="ph"><h2>Add someone</h2></div>
{{if lt .Used .Limit}}<form method="post" action="/apps/{{.App}}/members"><input type="hidden" name="csrf" value="{{.CSRF}}">
{{template "identfield" .Field}}
<fieldset class="plain"><legend>Role</legend><label><input type="radio" name="role" value="staff" checked> Staff: data only</label>
<label><input type="radio" name="role" value="editor"> Editor: changes and tests the app, and sees all its data</label>
<label><input type="checkbox" name="may_publish" value="1" checked> Editors may publish</label></fieldset>
<button>Add and get the link</button></form>
<p class="muted" style="margin-top:12px">Everyone gets an invitation link that works for 7 days. They open it and sign in with the email or WhatsApp number you entered. Staff can use the app's data right away; editors join when they accept.</p>
{{else if eq .Limit 0}}<p class="muted">Staff and editors come with a shop or a work app: choose one on the app's <a href="/apps/{{.App}}/plan">Plan page</a>.</p>{{else}}<p class="muted">Your plan's seats are all in use. Remove someone to add another.</p>{{end}}</section></div>{{template "appbottom"}}{{end}}

{{define "admin_transfer"}}{{template "apptop" .}}
<div class="pagehead"><div><h1>Transfer app</h1><p class="sub">Hand {{.App}} to one of its editors. They become the owner, with its payments, plan, domain and members; you stay on as an editor who may publish.</p></div></div>
{{with .Error}}<p class="flash bad error">{{.}}</p>{{end}}{{with .Notice}}<p class="flash ok" role="status">{{.}}</p>{{end}}
<div class="bento fill" style="grid-template-columns:repeat(auto-fit,minmax(340px,1fr))">
<section class="panel bcell"><div class="ph"><h2>Offer the app</h2></div>
{{with .Pending}}<p>Offered to <strong>{{.ToEmail}}</strong>{{if .Expired}}, but the offer expired{{else}}, waiting for them to accept{{end}}.</p>
<form method="post" action="/apps/{{$.App}}/transfer"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="action" value="cancel"><button class="secondary">Cancel the offer</button></form>{{end}}
{{if .Editors}}<form method="post" action="/apps/{{.App}}/transfer"><input type="hidden" name="csrf" value="{{.CSRF}}">
<label for="to">New owner</label><select id="to" name="to">{{range .Editors}}<option>{{.}}</option>{{end}}</select>
<label for="confirm">Type <strong>{{.App}}</strong> to confirm</label><input id="confirm" name="confirm" autocomplete="off" autocapitalize="off" spellcheck="false" required>
<button>Offer {{.App}}</button></form>
{{else}}<p class="muted">Only an editor can take over an app. Invite them on the <a href="/apps/{{.App}}/members">Members</a> page first.</p>{{end}}</section>
<section class="panel bcell"><div class="ph"><h2>Good to know</h2></div><ul class="howto">
<li>A work app with an active plan cannot move, because its subscription is billed to you. End the plan first.</li>
<li>Payments keep going to the Stripe account connected to the app until the new owner connects their own.</li>
<li>A custom domain keeps working; its verification code on the Domain page changes.</li>
<li>The offer works for 7 days.</li></ul></section></div>{{template "appbottom"}}{{end}}

{{define "admin_activity"}}{{template "apptop" .}}
<div class="pagehead"><div><h1>Activity</h1><p class="sub">Who changed, published and managed {{.App}}, newest first. Kept for a year.</p></div></div>
<section class="panel bcell" data-long>{{if .Entries}}<div class="tablebox" style="border:0;max-height:none"><table class="rx"><thead><tr><th>When</th><th>Who</th><th>Where</th><th>What</th><th>Detail</th></tr></thead><tbody>
{{range .Entries}}<tr><td class="t">{{.Time}}</td><td data-label="Who">{{.ActorLabel}}</td><td data-label="Where">{{.Channel}}</td><td data-label="What">{{.Action}}</td><td data-label="Detail">{{.Detail}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nothing yet.</p>{{end}}</section>{{template "appbottom"}}{{end}}

{{define "admin_payments"}}{{template "apptop" .}}<div class="pagehead"><div><h1>Payments</h1><p class="sub">Card payments through your Stripe or Ziina account.</p></div></div>
<div class="bento fill" style="grid-template-columns:minmax(280px,1fr) minmax(0,2.4fr)">
<section class="panel bcell"><div class="ph"><h2>Stripe</h2></div>
{{if .StripeError}}<p class="error" role="alert">{{.Error}}</p>{{end}}
{{if not .Account.StripeConfigured}}<p>Card payments are not available on this Renoxium server yet.</p>
{{else if not .Account.StripeAccount}}<p>Connect a Stripe account to take card payments. Shoppers pay you directly; Stripe's fees are charged to your Stripe account{{if .Fee}}, and Renoxium takes {{.Fee}}% of each card payment (<a href="/apps/{{.App}}/plan">see Plan</a>){{else}}, and Renoxium takes no fee{{end}}.</p>
<div class="note"><p><strong>Before you start, have these ready.</strong> Stripe checks every business by law, and its form takes 15–30 minutes. In the UAE it usually asks for:</p>
<ul><li>the trade licence and the memorandum of association (for a company)</li><li>the passport and Emirates ID or visa of the owner and of each person owning 25% or more</li>
<li>the business address and phone number</li><li>a UAE bank account in the business's name (IBAN), for payouts</li></ul>
<p class="muted">Stripe may show a CAPTCHA and ask for more. You can stop and continue later from this page; payments open once Stripe has checked your details, often within minutes.</p></div>
<form method="post" action="/apps/{{.App}}/payments/connect"><input type="hidden" name="csrf" value="{{.CSRF}}"><button>Connect Stripe</button></form>
{{else if .Account.ChargesEnabled}}<p class="ok">Stripe is connected and ready to take payments.</p><p class="muted">Account {{.Account.StripeAccount}}. Refund payments and take card holds below; manage payouts and disputes in your Stripe Dashboard.</p>
{{else}}<p>Your Stripe account is connected but not ready to take payments yet{{if .Account.DetailsSubmitted}}: Stripe is reviewing your details{{end}}.</p>
<form method="post" action="/apps/{{.App}}/payments/connect"><input type="hidden" name="csrf" value="{{.CSRF}}"><button>Continue Stripe setup</button></form>{{end}}
<div class="ph" style="margin-top:24px"><h2>Ziina</h2></div>
{{if .Ziina.Connected}}<p class="ok">Ziina is connected{{with .Ziina.DisplayName}} ({{.}}{{with $.Ziina.Ziiname}}, @{{.}}{{end}}){{end}}.</p>
<p class="muted">One-off card payments on your live app go to your Ziina account. Card holds and subscriptions still use Stripe. Key {{.Ziina.KeyHint}}.{{if not .Ziina.WebhookOK}} Payments are confirmed when the shopper returns to your site.{{end}}{{if gt .Ziina.FeesOwed 0.0}} Renoxium fee waiting to be moved: AED {{printf "%.2f" .Ziina.FeesOwed}}.{{end}}</p>
<form method="post" action="/apps/{{.App}}/payments/ziina/disconnect" data-confirm="Disconnect Ziina?" data-confirm-detail="New card payments on the live site go back to Stripe. Payments already made stay in your Ziina account." data-confirm-ok="Disconnect Ziina"><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="secondary">Disconnect Ziina</button></form>
{{else}}<p>No trade licence? Take one-off card payments with your <a href="https://ziina.com" target="_blank" rel="noopener noreferrer">Ziina</a> account instead. Subscriptions and card holds still need Stripe.</p>
<ol class="muted"><li>Finish the sign-up in the Ziina app (Emirates ID, about 4 minutes).</li><li>Open <a href="https://ziina.com/business/connect" target="_blank" rel="noopener noreferrer">ziina.com/business/connect</a>, choose <strong>Other builder or custom</strong> and copy the API key. Ziina shows it only once.</li><li>Paste it here.</li></ol>
<form method="post" action="/apps/{{.App}}/payments/ziina"><input type="hidden" name="csrf" value="{{.CSRF}}">
<label for="ziina-key">Ziina API key</label><input id="ziina-key" name="key" type="text" autocomplete="off" spellcheck="false" required>
{{if .Fee}}<label class="check"><input type="checkbox" name="agree_fee" value="1" required> <span>I agree that Renoxium moves its {{.Fee}}% fee on each Ziina payment from my Ziina account to Renoxium's. The fee is not returned when I refund a shopper. (<a href="/apps/{{.App}}/plan">see Plan</a>)</span></label>{{end}}
<p class="muted">The key is stored encrypted. Renoxium uses it only to create payments and refunds for this app{{if .Fee}} and to move its fee{{end}}.</p>
<button>Connect Ziina</button></form>{{end}}
{{with .Notice}}<p class="ok" role="status">{{.}}</p>{{end}}{{if and .Error (not .StripeError)}}<p class="error" role="alert">{{.Error}}</p>{{end}}
</section>
<section class="panel bcell" data-long><div class="ph" style="align-items:center"><h2 style="margin:0">All payments <span class="muted" style="font-weight:400">({{.Total}})</span></h2><nav class="seg" aria-label="Status">{{range .Filters}}<a href="{{.Href}}"{{if .Current}} aria-current="true"{{end}}>{{.Label}}</a>{{end}}</nav></div>
{{if .Payments}}<div class="tablebox" style="border:0"><table class="rx"><thead><tr><th>Date</th><th>Order</th><th>Paid for</th><th>Status</th><th>Amount</th><th>Customer</th><th></th></tr></thead><tbody>
{{range .Payments}}<tr><td data-label="Date">{{.CreatedAt}}</td><td class="t" data-label="Order">{{.Reference}}</td><td data-label="Paid for">{{with index $.PaidFor .ID}}{{if .Table}}<a href="/apps/{{$.App}}/t/{{.Table}}/{{.RowID}}">{{.Table}} #{{.RowID}}</a>{{end}}{{if and .Table .Items}}<br>{{end}}{{with .Items}}<span class="muted">{{.}}</span>{{end}}{{end}}</td><td data-label="Status"><span class="tag">{{if eq .Status "authorized"}}card hold{{with .HoldExpiresAt}}, take by {{.}} UTC{{end}}{{else}}{{.Status}}{{end}}</span></td>
<td class="num" data-label="Amount"><span>{{printf "%.2f" .Amount}} <span class="cur">{{.Currency}}</span></span>{{if gt .Refunded 0.0}}<br><span class="muted">{{printf "%.2f" .Refunded}} refunded</span>{{end}}</td><td data-label="Customer">{{.CustomerEmail}}</td>
<td class="act">{{if $.Shell.PreviewData}}{{else if gt .Refundable 0.0}}<form method="post" action="/apps/{{$.App}}/payments/{{.ID}}/refund" class="inline" data-confirm="Refund this payment?" data-confirm-detail="The amount you typed, or all {{printf "%.2f" .Refundable}} {{.Currency}} left when the box is empty, goes back to the customer's card. This cannot be undone." data-confirm-ok="Refund to the card"><input type="hidden" name="csrf" value="{{$.CSRF}}">
<input name="amount" data-mask="dec" placeholder="{{printf "%.2f" .Refundable}}" aria-label="Amount to refund (empty = {{printf "%.2f" .Refundable}})" style="width:7em;margin:0"> <button class="secondary" style="margin:0;padding:4px 10px">Refund</button></form>
{{else if eq .Status "authorized"}}<form method="post" action="/apps/{{$.App}}/payments/{{.ID}}/capture" class="inline"><input type="hidden" name="csrf" value="{{$.CSRF}}">
<input name="amount" data-mask="dec" placeholder="{{printf "%.2f" .Authorized}}" aria-label="Amount to take (empty = all {{printf "%.2f" .Authorized}})" style="width:7em;margin:0"> <button style="margin:0;padding:4px 10px">Capture</button></form>
<form method="post" action="/apps/{{$.App}}/payments/{{.ID}}/release" class="inline" data-confirm="Release the card hold?" data-confirm-detail="Nothing is charged and the hold on {{printf "%.2f" .Authorized}} {{.Currency}} ends. You cannot take the money later." data-confirm-ok="Release the hold"><input type="hidden" name="csrf" value="{{$.CSRF}}"><button class="secondary" style="margin:0;padding:4px 10px">Release</button></form>{{end}}</td></tr>{{end}}
</tbody></table></div>{{template "pager" .Pager}}{{if .Shell.PreviewData}}<p class="muted" style="margin-top:12px">Simulated payments from tests of the preview: no money moved, and there is nothing to refund.</p>{{else}}<p class="muted" style="margin-top:12px">Refund: leave the amount empty to refund everything that is left, or type part of it. In a shop Renoxium's fee is refunded with it. Card holds: capture all or part (e.g. a damage charge) before the date shown, or release them; most cards drop a hold after about 7 days.</p>{{end}}
{{else}}<p class="muted" style="margin:0">{{if .Filter}}No payments with this status.{{else}}No payments yet.{{end}}</p>{{with .PreviewPayments}}<p class="muted">{{.}} simulated payment(s) from tests of the preview are in the preview's data. <a href="/apps/{{$.App}}/data-stage?stage=preview&amp;back=/apps/{{$.App}}/payments">Show the preview's payments</a></p>{{end}}{{end}}
{{if .Subscriptions}}<h2 style="margin:28px 0 12px;font-size:20px">Subscriptions</h2><div class="tablebox"><table class="rx"><thead><tr><th>Reference</th><th>Status</th><th>Amount</th><th>Next payment</th><th>Customer</th><th></th></tr></thead><tbody>
{{range .Subscriptions}}<tr><td class="t" data-label="Reference">{{.Reference}}</td><td data-label="Status">{{.Status}}{{if .CancelAtPeriodEnd}}{{if ne .Status "canceled"}}, ends at period end{{end}}{{end}}</td>
<td data-label="Amount"><span>{{printf "%.2f" .Amount}} <span class="cur">{{.Currency}}</span></span> every {{if gt .IntervalCount 1}}{{.IntervalCount}} {{.Interval}}s{{else}}{{.Interval}}{{end}}<br><span class="muted">{{.PaymentsMade}} paid</span></td>
<td data-label="Next payment">{{if and (ne .Status "canceled") (not .CancelAtPeriodEnd)}}{{.CurrentPeriodEnd}}{{else}}—{{end}}</td><td data-label="Customer">{{.CustomerEmail}}</td>
<td class="act">{{if ne .Status "canceled"}}<form method="post" action="/apps/{{$.App}}/subscriptions/{{.ID}}/cancel" class="inline" data-confirm="Cancel this subscription?" data-confirm-detail="{{with .CustomerEmail}}{{.}} is{{else}}The customer is{{end}} not charged again, now or at the end of the period, as you chose. Payments already made are not refunded." data-confirm-ok="Cancel subscription"><input type="hidden" name="csrf" value="{{$.CSRF}}">
<select name="when" aria-label="When" style="margin:0;width:auto"><option value="period_end">At period end</option><option value="now">Now</option></select> <button class="danger" style="margin:0;padding:4px 10px">Cancel</button></form>{{end}}</td></tr>{{end}}
</tbody></table></div><p class="muted" style="margin-top:12px">Cancelling never refunds a payment already made; refund it above if needed.</p>{{end}}</section></div>{{template "appbottom"}}{{end}}

{{define "admin_visitors"}}{{template "apptop" .}}
<div class="pagehead"><div><h1>Customer accounts</h1><p class="sub">People who signed up on your site. Passwords are never shown to anyone.</p></div></div>
<div class="toolbar"><form class="search" method="get" role="search"><input name="q" value="{{.Query}}" placeholder="Search customers" aria-label="Search"><button class="secondary">Search</button></form></div>
{{if .Visitors}}<div class="tablebox fill"><table class="rx"><thead><tr><th>Name</th><th>#</th><th>Email</th><th>WhatsApp</th><th>Confirmed</th><th>Files</th><th>Joined</th><th></th></tr></thead><tbody>
{{range .Visitors}}<tr><td class="t" data-label="Name">{{if .Name}}{{.Name}}{{else}}—{{end}}</td><td class="id" data-label="#">#{{.ID}}</td><td data-label="Email">{{.Email}}</td><td data-label="WhatsApp">{{.Phone}}</td><td data-label="Confirmed"><span class="tag">{{if .Verified}}Yes{{else}}No{{end}}</span></td><td class="num" data-label="Files">{{.Files}}</td><td data-label="Joined">{{.CreatedAt}}</td>
<td class="act"><form method="post" action="/apps/{{$.App}}/visitors/{{.ID}}/delete" data-confirm="Delete {{if .Name}}{{.Name}}{{else}}account #{{.ID}}{{end}}'s account?" data-confirm-detail="Their sign-in and the files they uploaded are deleted and they are signed out. This cannot be undone." data-confirm-ok="Delete account"><input type="hidden" name="csrf" value="{{$.CSRF}}"><button class="danger" style="margin:0;padding:5px 12px">Delete</button></form></td></tr>{{end}}
</tbody></table></div>{{template "pager" .Pager}}
{{else}}<div class="panel"><p style="margin:0">{{if .Query}}Nobody matches "{{.Query}}".{{else}}No customer accounts yet. They appear when people sign up on your site.{{end}}</p></div>{{end}}
{{template "appbottom"}}{{end}}

{{define "admin_form"}}{{template "apptop" .}}<p class="crumbs"><a href="/apps/{{.App}}/t/{{.Table}}">← {{.Label}}</a>{{with .Back}} / <a href="{{.}}">Back to calendar</a>{{end}}</p>
{{$row := printf "%s #%d" .Label .ID}}{{with .Name}}{{$row = .}}{{end}}<div class="pagehead"><div><h1>{{if .ID}}{{$row}}{{else}}Add to {{.Label}}{{end}}</h1><p class="sub">{{if .ID}}{{if .Name}}{{.Label}} · #{{.ID}}{{with .Created}} · {{end}}{{end}}{{with .Created}}Created {{.}}{{end}}{{else}}A new row in {{.Label}}. Fields marked * are required.{{end}}</p></div>
<div class="acts">{{if and .ID (not .Demo)}}<form method="post" action="/apps/{{.App}}/t/{{.Table}}/{{.ID}}/delete" class="inline" data-confirm="Delete {{$row}}?" data-confirm-detail="It is removed from {{.Label}} for good. This cannot be undone." data-confirm-ok="Delete {{$row}}"><input type="hidden" name="csrf" value="{{.CSRF}}">{{with .Back}}<input type="hidden" name="back" value="{{.}}">{{end}}<button class="danger" style="padding:10px 18px">Delete</button></form>{{end}}
{{if not .Demo}}<button form="rowform" style="margin:0">Save</button>{{end}}</div></div>
{{if .Saved}}<p class="flash ok">Saved.</p>{{end}}{{with .Notice}}<p class="flash bad error">{{.}}</p>{{end}}{{if .HasErrors}}<p class="flash bad error">Check the highlighted fields.{{with .Error}} {{.}}{{end}}</p>{{end}}
<form id="rowform" class="card formcard fill bcell" method="post" data-rxform{{if .HasImage}} enctype="multipart/form-data"{{end}}>{{if .Demo}}<fieldset disabled style="border:0;padding:0;margin:0">{{end}}
<input type="hidden" name="csrf" value="{{.CSRF}}">{{with .Back}}<input type="hidden" name="back" value="{{.}}">{{end}}
<div class="fields">{{range .Fields}}<div class="fld{{if .Error}} bad{{end}}" data-w="{{.Input}}">{{if eq .Input "checkbox"}}<label class="check rxswitch"><span class="tx"><span class="nm">{{.Label}}</span>{{with .Help}}<span class="muted hp">{{.}}</span>{{end}}</span><input type="checkbox" name="{{.Name}}" value="1"{{if .Checked}} checked{{end}}></label>
{{else}}<label for="f-{{.Name}}">{{.Label}}{{if .Required}} *{{end}}</label>
{{if or (eq .Input "image") (eq .Input "signature")}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">
<div class="rxphoto" data-kind="{{.Input}}">{{if .Value}}<img class="thumb" src="{{$.LiveURL}}{{.Value}}?w=320" alt=""><label class="check"><input type="checkbox" name="{{.Name}}__remove" value="1"> Remove {{if eq .Input "signature"}}signature{{else}}image{{end}}</label>{{end}}
<input id="f-{{.Name}}" name="{{.Name}}__upload" type="file" accept="image/jpeg,image/png,image/gif,image/webp,image/avif"></div>
{{else if eq .Input "file"}}{{if .OwnerOnly}}<p id="f-{{.Name}}" class="muted">{{if .FileName}}A document is attached. Only the app's owner can open it.{{else if .Value}}The file was deleted.{{else}}No file.{{end}}</p>
{{else}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{if .Value}}{{if .FileName}}<p id="f-{{.Name}}"><a href="/apps/{{$.App}}/files/{{.Value}}" target="_blank" rel="noopener noreferrer">{{.FileName}}</a></p>
<label class="check"><input type="checkbox" name="{{.Name}}__delete" value="1"> Delete this file</label>{{else}}<p id="f-{{.Name}}" class="muted">The file was deleted.</p>{{end}}{{else}}<p id="f-{{.Name}}" class="muted">No file. Visitors upload files on the app.</p>{{end}}{{end}}
{{else if eq .Input "refselect"}}<select id="f-{{.Name}}" name="{{.Name}}"{{if .Required}} required{{end}}>{{if not .Required}}<option value=""></option>{{end}}{{$v := .Value}}{{range .Choices}}<option value="{{.ID}}"{{if eq (printf "%d" .ID) $v}} selected{{end}}>{{.Label}}</option>{{end}}</select>
{{else if eq .Input "select"}}<select id="f-{{.Name}}" name="{{.Name}}"{{if .Required}} required{{end}}>{{if not .Required}}<option value=""></option>{{end}}{{$v := .Value}}{{range .Options}}<option{{if eq . $v}} selected{{end}}>{{.}}</option>{{end}}</select>
{{else if eq .Input "textarea"}}<textarea id="f-{{.Name}}" name="{{.Name}}" dir="{{if eq .Type "json"}}ltr{{else}}{{.Dir}}{{end}}"{{if eq .Dir "rtl"}} lang="ar"{{end}} data-grow{{if eq .Type "json"}} class="json"{{end}}{{with .MaxLen}} maxlength="{{.}}" data-count{{end}}{{if .Required}} required{{end}}>{{.Value}}</textarea>
{{else if eq .Input "number"}}{{if .Unit}}<div class="rxaff">{{end}}<input id="f-{{.Name}}" name="{{.Name}}" type="text" data-mask="{{.Mask}}" placeholder="{{if eq .Mask "dec"}}0.0{{else}}0{{end}}"{{with .Min}} data-min="{{.}}"{{end}}{{with .Max}} data-max="{{.}}"{{end}} value="{{.Value}}"{{if .Required}} required{{end}}>{{with .Unit}}<span class="suf">{{.}}</span></div>{{end}}
{{else if eq .Input "stepper"}}<div class="rxstep"><button type="button" data-step="-1" aria-label="Less">&minus;</button><input id="f-{{.Name}}" name="{{.Name}}" type="text" data-mask="int" placeholder="0"{{with .Min}} data-min="{{.}}"{{end}}{{with .Max}} data-max="{{.}}"{{end}} value="{{.Value}}"{{if .Required}} required{{end}}><button type="button" data-step="1" aria-label="More">+</button>{{with .Unit}}<span class="suf">{{.}}</span>{{end}}</div>
{{else if eq .Input "money"}}<div class="rxaff"><span class="pre">{{.Unit}}</span><input id="f-{{.Name}}" name="{{.Name}}" type="text" data-mask="{{.Mask}}"{{if eq .Mask "dec"}} data-fixed="2" placeholder="0.00"{{else}} placeholder="0"{{end}}{{with .Min}} data-min="{{.}}"{{end}}{{with .Max}} data-max="{{.}}"{{end}} value="{{.Value}}"{{if .Required}} required{{end}}></div>
{{else if eq .Input "percent"}}<div class="rxaff"><input id="f-{{.Name}}" name="{{.Name}}" type="text" data-mask="{{.Mask}}" placeholder="0" data-min="{{.Min}}" data-max="{{.Max}}" value="{{.Value}}"{{if .Required}} required{{end}}><span class="suf">{{.Unit}}</span></div>
{{else if eq .Input "slider"}}<div class="rxslide"><input id="f-{{.Name}}" name="{{.Name}}" type="range" min="{{.Min}}" max="{{.Max}}" step="{{.Step}}" value="{{if .Value}}{{.Value}}{{else}}{{.Min}}{{end}}"><output for="f-{{.Name}}">{{if .Value}}{{.Value}}{{else}}{{.Min}}{{end}}</output>{{with .Unit}}<span class="suf">{{.}}</span>{{end}}</div>
{{else if eq .Input "rating"}}<div class="rxstars" role="radiogroup" aria-label="{{.Label}}">{{$f := .}}{{range .Stars}}<input type="radio" name="{{$f.Name}}" value="{{.}}" id="f-{{$f.Name}}{{if ne . 1}}-{{.}}{{end}}"{{if eq (printf "%d" .) $f.Value}} checked{{end}}><label for="f-{{$f.Name}}{{if ne . 1}}-{{.}}{{end}}" aria-label="{{.}} of 5"></label>{{end}}{{if not .Required}}<input type="radio" name="{{.Name}}" value="" id="f-{{.Name}}-0"{{if not .Value}} checked{{end}}><label for="f-{{.Name}}-0" class="clr">Clear</label>{{end}}</div>
{{else if eq .Input "duration"}}<div class="rxdur" id="f-{{.Name}}"><div class="rxstep"><button type="button" data-step="-1" aria-label="Fewer hours">&minus;</button><input name="{{.Name}}__h" type="text" data-mask="int" data-min="0" placeholder="0" aria-label="{{.Label}}: hours" value="{{.Hours}}"><button type="button" data-step="1" aria-label="More hours">+</button><span class="suf">h</span></div><div class="rxstep"><button type="button" data-step="-5" aria-label="Fewer minutes">&minus;</button><input name="{{.Name}}__m" type="text" data-mask="int" data-min="0" data-max="59" placeholder="0" aria-label="{{.Label}}: minutes" value="{{.Minutes}}"><button type="button" data-step="5" aria-label="More minutes">+</button><span class="suf">min</span></div></div>
{{else if eq .Input "chips"}}<div class="rxchips" role="radiogroup" aria-label="{{.Label}}">{{$f := .}}{{range $i, $o := .Options}}<label><input type="radio" name="{{$f.Name}}" value="{{$o}}"{{if eq $i 0}} id="f-{{$f.Name}}"{{end}}{{if eq $o $f.Value}} checked{{end}}{{if $f.Required}} required{{end}}><span>{{$o}}</span></label>{{end}}{{if not .Required}}<label class="none"><input type="radio" name="{{.Name}}" value=""{{if not .Value}} checked{{end}}><span>None</span></label>{{end}}</div>
{{else if eq .Input "tags"}}<div class="rxchips multi" role="group" aria-label="{{.Label}}"><input type="hidden" name="{{.Name}}__tags" value="1">{{$f := .}}{{range $i, $o := .Options}}<label><input type="checkbox" name="{{$f.Name}}" value="{{$o}}"{{if eq $i 0}} id="f-{{$f.Name}}"{{end}}{{if index $f.Picked $o}} checked{{end}}><span>{{$o}}</span></label>{{end}}</div>
{{else if eq .Input "email"}}<input id="f-{{.Name}}" name="{{.Name}}" type="email" inputmode="email" autocapitalize="off" spellcheck="false" autocomplete="off" data-suggest="email" placeholder="name@example.com" value="{{.Value}}"{{with .MaxLen}} maxlength="{{.}}"{{end}}{{if .Required}} required{{end}}>
{{else if eq .Input "url"}}<div class="rxaff"><span class="pre">https://</span><input id="f-{{.Name}}" name="{{.Name}}" type="text" inputmode="url" autocapitalize="off" spellcheck="false" autocomplete="off" data-url placeholder="example.com" value="{{.Value}}"{{if .Required}} required{{end}}></div>
{{else if eq .Input "instagram"}}<div class="rxaff"><span class="pre">@</span><input id="f-{{.Name}}" name="{{.Name}}" type="text" autocapitalize="off" spellcheck="false" autocomplete="off" data-ig placeholder="yourshop" value="{{.Value}}"{{if .Required}} required{{end}}></div>
{{else if eq .Input "barcode"}}<div class="rxaff"><input id="f-{{.Name}}" name="{{.Name}}" type="text" autocapitalize="characters" spellcheck="false" autocomplete="off" data-scan value="{{.Value}}"{{if .Required}} required{{end}}></div>
{{else if eq .Input "color"}}<div class="rxcolor"><input type="color" value="{{if .Value}}{{.Value}}{{else}}#1b2f5b{{end}}" aria-label="{{.Label}}: pick" data-hex="f-{{.Name}}"><input id="f-{{.Name}}" name="{{.Name}}" type="text" spellcheck="false" autocomplete="off" placeholder="#1B2F5B" maxlength="7" value="{{.Value}}"{{if .Required}} required{{end}}></div>
{{else if eq .Input "secret"}}<div class="rxaff"><input id="f-{{.Name}}" name="{{.Name}}" type="password" autocomplete="new-password" spellcheck="false" value="{{.Value}}"{{if .Required}} required{{end}}><button type="button" class="rxeye" aria-pressed="false">Show</button></div>
{{else if eq .Input "location"}}<div class="rxloc"><div class="two"><input id="f-{{.Name}}" name="{{.Name}}" type="text" data-mask="dec" data-min="-90" data-max="90" placeholder="25.2048" aria-label="{{.Label}}" value="{{.Value}}"{{if .Required}} required{{end}}><input id="f-{{.Pair.Name}}" name="{{.Pair.Name}}" type="text" data-mask="dec" data-min="-180" data-max="180" placeholder="55.2708" aria-label="{{.Pair.Label}}" value="{{.Pair.Value}}"></div>
<p class="muted help">{{.Label}}, {{.Pair.Label}}</p><button type="button" class="secondary rxhere">Use my location</button><div class="rxmap" data-lat="f-{{.Name}}" data-lng="f-{{.Pair.Name}}"></div></div>
{{else if eq .Input "datetime"}}<div class="dtf{{if .DateOnly}} one{{end}}"><input id="f-{{.Name}}" name="{{.Name}}__date" type="text" data-mask="date" placeholder="dd-mmm-yyyy" aria-label="{{.Label}}: date"{{with .RangeEnd}} data-range-end="{{.}}"{{end}}{{with .RangeStart}} data-range-start="{{.}}"{{end}} value="{{.Date}}"{{if .Required}} required{{end}}>{{if not .DateOnly}}<input id="f-{{.Name}}-time" name="{{.Name}}__time" type="text" data-mask="time" placeholder="hh:mm" aria-label="{{.Label}}: time" value="{{.Time}}">{{end}}</div>
{{else if eq .Input "phone"}}{{template "phonefield" .Phone}}
{{else}}<input id="f-{{.Name}}" name="{{.Name}}" type="text" dir="{{.Dir}}"{{if eq .Dir "rtl"}} lang="ar"{{end}} value="{{.Value}}"{{with .MaxLen}} maxlength="{{.}}" data-count{{end}}{{if .Required}} required{{end}}>{{end}}{{end}}
{{if ne .Input "checkbox"}}{{with .Help}}<p class="muted help">{{.}}</p>{{end}}{{end}}{{with .Error}}<p class="field-error">{{.}}</p>{{end}}</div>{{end}}</div>
{{if .Demo}}</fieldset>{{end}}</form>
{{if not .Demo}}<div class="savebar"><div class="rxprog" hidden><i></i></div><button form="rowform">Save</button></div>{{end}}
{{template "appbottom"}}{{end}}

{{define "use_template"}}{{template "owntop" .}}{{template "owncss"}}<style>
.usepage{display:grid;gap:16px;grid-template-columns:minmax(0,1.25fr) minmax(0,1fr);grid-template-rows:minmax(0,1fr)}
.usepage .shot{margin:0;display:flex;flex-direction:column;overflow:hidden;padding:0}
.usepage .shot .img{flex:1 1 0;min-height:160px;background:var(--bg);overflow:hidden;border-bottom:1px solid var(--line)}
.usepage .shot img{display:block;width:100%;height:100%;object-fit:cover;object-position:top}
.usepage .shot .tx{padding:16px 20px}.usepage .shot h2{font-size:20px;margin:0 0 6px}.usepage .shot p{margin:0;color:var(--muted);font-size:14.5px}
.usepage .right{display:flex;flex-direction:column;gap:16px;min-height:0}
.usepage .right>*{margin:0!important}
.usepage label{margin-top:12px}.usepage label:first-of-type{margin-top:0}
.usepage .addr input{border:0;border-radius:0;background:none;flex:1;min-width:0;margin:0}.usepage .addr span{display:flex;align-items:center;padding:0 12px;color:var(--muted);font-size:14px;white-space:nowrap;border-inline-start:1px solid var(--line)}
.usepage form button{width:100%;margin-top:16px}
.usepage ol.next{margin:0;padding:0;list-style:none;counter-reset:n;display:grid;gap:12px}
.usepage ol.next>li{counter-increment:n;display:grid;grid-template-columns:28px 1fr;gap:10px;font-size:14.5px;line-height:1.5}
.usepage ol.next>li::before{content:counter(n);width:28px;height:28px;border-radius:50%;background:var(--accent-soft);display:flex;align-items:center;justify-content:center;font-weight:600;font-size:13px}
.usepage ol.next strong{display:block}.usepage ol.next span{color:var(--muted)}
.usepage ul.change{margin:6px 0 0;padding:0;list-style:none;display:flex;flex-wrap:wrap;gap:6px}.usepage ul.change li{font-size:13px;padding:3px 10px;border-radius:999px;background:var(--bg);border:1px solid var(--line);color:var(--fg)}
@media(max-width:999px){.usepage{grid-template-columns:minmax(0,1fr);grid-template-rows:none}.usepage .right{order:-1}.usepage .shot .img{flex:none;aspect-ratio:16/10}}
</style>
<p class="crumbs"><a href="/templates">← Templates</a></p>
<div class="pagehead"><div><h1>Use the {{.Card.Title}} template</h1><p class="sub">Your own copy, ready on a private preview in a few seconds. Nothing is live until you publish.</p></div></div>
<div class="usepage fill">
<section class="card shot"><a class="img" href="{{.Card.DemoURL}}/" target="_blank" rel="noopener" title="Open the demo">{{if .Card.Wide.File}}<img src="{{.Card.Wide.Src}}" width="{{.Card.Wide.W}}" height="{{.Card.Wide.H}}" alt="{{.Card.Wide.Alt}}">{{end}}</a>
<div class="tx"><h2>{{.Card.Title}}</h2><p>{{.Card.Summary}} <a href="{{.Card.DemoURL}}/" target="_blank" rel="noopener">Try the demo</a></p></div></section>
<div class="right bcell">
<form class="panel" method="post" action="/templates/{{.Card.Name}}/use"><div class="ph"><h2>Your business</h2></div>
{{with .Error}}<p class="flash bad error" role="alert">{{.}}</p>{{end}}
<input type="hidden" name="csrf" value="{{.CSRF}}">
<label for="business">Business name</label><input id="business" name="business" value="{{.Business}}" required maxlength="80" placeholder="e.g. Lamsa Beauty Lounge" autocomplete="organization" autofocus>
<button>Create my app</button></form>
<section class="panel"><div class="ph"><h2>What happens next</h2></div><ol class="next">
<li><div><strong>Your copy is made</strong><span>With your business name; its address on Renoxium is made from the name. The template's sample texts, prices and photos stay until you change them.</span></div></li>
<li><div><strong>Connect ChatGPT or Claude</strong><span>Once, from the plugin directory; see the <a href="/connect">connect page</a>. Claude's free plan is enough.</span></div></li>
<li><div><strong>Tell it what to change, in your own words</strong><span>For example:</span><ul class="change"><li>your products or services</li><li>prices</li><li>photos and logo</li><li>opening hours</li><li>address and WhatsApp</li><li>delivery fee</li><li>colours</li><li>Arabic texts</li></ul><span>No credits: change it as often as you like.</span></div></li>
<li><div><strong>Check the preview, then publish</strong><span>Your site goes live at your address only when you press Publish.</span></div></li></ol></section>
</div></div>

{{template "appbottom"}}{{end}}

{{define "templates_app"}}{{template "owntop" .}}{{template "owncss"}}<style>
` + galleryCardsCSS + `
.tcard p.use{margin:2px 0 10px}.tcard .usebtn{display:inline-flex;align-items:center;min-height:38px;padding:7px 14px;border-radius:8px;background:var(--accent);color:var(--accent-ink);text-decoration:none;font-size:14px;font-weight:500}
</style>
` + galleryCopyScript + `
<div class="pagehead"><div><h1>Templates</h1><p class="sub">Finished websites you can start from. Try a demo, then choose Use this template to get your own copy on a private preview at once.</p></div>
<div class="acts"><a class="button secondary" href="/connect">How to connect</a></div></div>
<div class="tcards" data-scrollpage>` + galleryCardsHTML + `</div>
{{template "appbottom"}}{{end}}

{{define "connect_body"}}<style>.connect .shot{margin:4px 0 16px}.connect .shot img{display:block;max-width:100%;height:auto;border:1px solid #e3e3e8;border-radius:10px}
.connect .lead{font-size:17px;color:var(--muted);margin:0 0 18px}.connect .open{display:flex;flex-wrap:wrap;gap:10px;margin:0 0 24px}.connect .open .button{margin:0}
.quick{list-style:none;padding:0;margin:0 0 20px;display:grid;gap:18px}@media(min-width:900px){.quick{grid-template-columns:repeat(3,minmax(0,1fr))}}
.quick li{display:flex;flex-direction:column;gap:10px}.quick .n{display:inline-grid;place-items:center;width:28px;height:28px;border-radius:50%;background:var(--fg);color:var(--card);font-weight:600;font-size:14px;flex:none}
.quick h3{display:flex;gap:10px;align-items:center;font-size:16px;margin:0}.quick p{margin:0;color:var(--muted);font-size:14px}.quick img{display:block;width:100%;height:auto;border:1px solid var(--line);border-radius:10px}
.connect .free{border-inline-start:3px solid var(--sun,#d2a955);padding:10px 14px;background:var(--bg);border-radius:8px;font-size:14px;margin:0 0 24px}
.connect details.more{border-top:1px solid var(--line);padding:12px 0}.connect details.more:last-child{border-bottom:1px solid var(--line)}.connect details.more>summary{cursor:pointer;font-weight:600;font-size:16px}.connect details.more>:not(summary){margin-top:10px}
.connect details.more li,.connect details.more p{overflow-wrap:anywhere}.cwrap{max-width:1000px}</style>
<div class="card connect fill bcell"><div class="cwrap"><h1>Connect Renoxium to ChatGPT or Claude</h1>
<p class="lead">Do it once. Then ask your assistant for a website, and Renoxium builds it.</p>
<p class="open"><a class="button" href="{{.ChatGPT}}" rel="noopener">Open in ChatGPT</a><a class="button secondary" href="{{.Claude}}" rel="noopener">Open in Claude</a></p>
<ol class="quick">
<li><h3><span class="n">1</span>Open Renoxium</h3><p>Use a button above, or search for Renoxium in Plugins.</p><img src="{{.Shots.search}}" alt="ChatGPT Plugins page with Renoxium found by search" loading="lazy" width="330" height="130"></li>
<li><h3><span class="n">2</span>Press Connect</h3><p>Sign in to Renoxium, or create an account, then choose Allow.</p><img src="{{.Shots.plugin}}" alt="Renoxium's page in ChatGPT: Connect before you connect, then Settings and Try in chat" loading="lazy" width="650" height="380"></li>
<li><h3><span class="n">3</span>Ask for your site</h3><p>In a new chat, pick Renoxium and say what you sell. For example: "Build me an online store for my products."</p><img src="{{.Shots.chat}}" alt="A new ChatGPT chat with Renoxium picked in the message box" loading="lazy" width="680" height="135"></li>
</ol>
<p class="free">Free plans work: ChatGPT's or Claude's. Renoxium has no credits, so changes are never counted.</p>
<h2>More help</h2>
{{range .Sections}}<details class="more"><summary>{{.Title}}</summary>{{range .Blocks}}{{if eq .Kind "ul"}}<ul>{{range .Items}}<li>{{.}}</li>{{end}}</ul>
{{else if eq .Kind "ol"}}<ol{{if gt .Start 1}} start="{{.Start}}"{{end}}>{{range .Items}}<li>{{.}}</li>{{end}}</ol>
{{else if eq .Kind "img"}}<figure class="shot"><a href="{{.Src}}" target="_blank" rel="noopener"><img src="{{.Src}}" alt="{{.Text}}" loading="lazy"></a></figure>{{else}}<p>{{.Text}}</p>{{end}}{{end}}</details>
{{end}}</div></div>{{end}}
{{define "support_console"}}{{template "owntop" .}}{{template "owncss"}}<style>.supportdoc{max-width:820px;font-size:15.5px;line-height:1.6}.supportdoc h2{font-size:18px;margin:22px 0 8px}.supportdoc h2:first-child{margin-top:0}.supportdoc p{margin:0 0 10px}.supportdoc code{overflow-wrap:anywhere}</style>
<div class="pagehead"><div><h1>Support</h1><p class="sub">Help with your Renoxium account, your apps and the Renoxium connector in ChatGPT and Claude.</p></div></div>
<section class="panel supportdoc">{{.Body}}</section>{{template "appbottom"}}{{end}}
{{define "connect"}}{{if .Shell}}{{template "owntop" .}}{{template "owncss"}}<style>.connect>h1:first-child{display:none}.connect{font-size:15px}</style>
<div class="pagehead"><div><h1>Connect and help</h1><p class="sub">Add Renoxium to ChatGPT or Claude once, then ask for a new app or a change. No credits: changes are never counted.</p></div><div class="acts"><a class="button secondary" href="/support">Support</a></div></div>{{template "connect_body" .}}{{template "appbottom"}}{{else}}{{template "wide" "Connect"}}{{template "connect_body" .}}{{template "bottom"}}{{end}}{{end}}

{{define "forgot"}}{{template "auth" "Forgot password"}}<form class="card" method="post" action="/forgot"><h1>Forgot your password?</h1>
<p class="muted">Enter your email and we will send you a link to choose a new password.</p>
<input type="hidden" name="csrf" value="{{.CSRF}}"><label for="email">Email</label><input id="email" name="email" type="email" autocomplete="email" required>
<button>Send the link</button></form>{{template "authbottom"}}{{end}}

{{define "reset"}}{{template "auth" "New password"}}<form class="card" method="post" action="/reset"><h1>Choose a new password</h1>
{{with .Email}}<p class="muted">For {{.}}</p>{{end}}{{with .Error}}<p class="error">{{.}}</p>{{end}}
<input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="token" value="{{.Token}}">
<label for="password">New password (at least 10 characters)</label><input id="password" name="password" type="password" autocomplete="new-password" minlength="10" required>
<button>Save and sign in</button><p class="muted" style="margin-top:16px">You will be signed out on every other device, and agents will need to connect again.</p></form>{{template "authbottom"}}{{end}}

{{define "notice"}}{{if .Signed}}{{template "signedtop" .Title}}{{else}}{{template "top" .Title}}{{end}}<div class="card"><h1>{{.Title}}</h1><p>{{.Message}}</p>{{with .Link}}<p><a href="{{.}}">{{if $.LinkText}}{{$.LinkText}}{{else}}Continue{{end}}</a></p>{{end}}{{with .Back}}<p><a href="{{.}}">Back to the app</a></p>{{end}}</div>{{template "bottom"}}{{end}}
{{define "signedtop"}}{{template "head" .}}<body><header class="bar-top"><div class="in"><a class="logo" href="/" aria-label="Renoxium: your apps">{{template "brandlogo"}}</a><nav aria-label="Site"><a href="/">Your apps</a><a href="/support">Support</a></nav></div></header><main>{{end}}

{{define "invite"}}{{template "signedtop" "Invitation"}}<div class="card">{{if eq .Invite.Role "staff"}}<h1>Help run {{.Invite.App}}</h1>
<p>{{.Inviter}} added {{.Invite.Email}} as staff of <strong>{{.Invite.App}}</strong> on Renoxium.</p>
<ul><li>Staff manage the app's data: products, orders, discount codes, photos and customers.</li>
<li>Changing the app, payments, the plan, the domain and members stay with the owner.</li></ul>
{{with .Error}}<p class="flash bad" role="alert">{{.}}</p>{{else}}<form method="post" action="/invite/{{.Token}}"><input type="hidden" name="csrf" value="{{.CSRF}}"><div class="actions"><button>Open {{.Invite.App}}</button><a class="button secondary" href="/">Not now</a></div></form>{{end}}
{{else}}<h1>Help build {{.Invite.App}}</h1>
<p>{{.Inviter}} invited {{.Invite.Email}} to be an editor of <strong>{{.Invite.App}}</strong> on Renoxium.</p>
<ul><li>Editors change and test the app, in the browser or with their own AI assistant connected to Renoxium.</li>
<li>{{if .Invite.MayPublish}}You may publish new versions.{{else}}The owner publishes new versions.{{end}}</li>
<li><strong>Editors can see and change all of this app's data.</strong></li>
<li>Payments, the plan, the domain, members, renaming and deleting stay with the owner.</li></ul>
{{with .Error}}<p class="flash bad" role="alert">{{.}}</p>{{else}}<form method="post" action="/invite/{{.Token}}"><input type="hidden" name="csrf" value="{{.CSRF}}"><div class="actions"><button>Accept and open {{.Invite.App}}</button><a class="button secondary" href="/">Not now</a></div></form>{{end}}{{end}}</div>{{template "bottom"}}{{end}}

{{define "transfer_offer"}}{{template "signedtop" "Take over an app"}}<div class="card"><h1>Take over {{.Transfer.App}}</h1>
<p>{{.From}} offers you <strong>{{.Transfer.App}}</strong> on Renoxium. You would become its owner, with its payments, plan, domain and members, and {{.From}} would stay on as an editor who may publish.</p>
<ul>{{if .HasPayments}}<li>Payments keep going to the Stripe account connected to this app until you connect your own.</li>{{end}}
{{if .HasDomain}}<li>Your custom domain keeps working; its verification code changes on the Domain page.</li>{{end}}
<li>The app counts toward your account's apps.</li></ul>
{{with .Error}}<p class="flash bad" role="alert">{{.}}</p>{{else}}<form method="post" action="/transfer/{{.Token}}"><input type="hidden" name="csrf" value="{{.CSRF}}"><div class="actions"><button>Become the owner of {{.Transfer.App}}</button><a class="button secondary" href="/">Not now</a></div></form>{{end}}</div>{{template "bottom"}}{{end}}

{{define "notfound"}}{{template "top" "Page not found"}}<div class="card"><h1>This page does not exist</h1><p>The address may be mistyped, or the page was moved.</p><p><a class="button" href="/">Go to Renoxium</a></p></div>{{template "bottom"}}{{end}}

{{define "error"}}{{if .Signed}}{{template "signedtop" "Error"}}{{else}}{{template "top" "Error"}}{{end}}<div class="card"><h1>Something is wrong</h1><p style="overflow-wrap:anywhere">{{.Message}}</p></div>{{template "bottom"}}{{end}}
`))

func render(w http.ResponseWriter, status int, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	pages.ExecuteTemplate(w, name, data)
}
