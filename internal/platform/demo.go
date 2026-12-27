package platform

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/arif-rachim/renoxium/examples"
	"github.com/arif-rachim/renoxium/internal/appdef"
)

// Template demos: every example in the public gallery runs as an app of
// the platform's own, demo-<example>, so business owners can try it before
// they sign up. A demo is an ordinary app with three differences:
//
//   - It is owned by DemoOwner, which is no account: nobody can sign in as
//     it, change it with the builder tools or publish it.
//   - It only has a preview stage, served without the preview lock at the
//     address a live app would have (demo-<example>.<apps domain>). Preview
//     already keeps everything inside the platform: card payments are
//     simulated, emails and WhatsApp codes are not sent, http.fetch makes no
//     real calls and scheduled jobs do not run.
//   - What preview would only write to the log (emails, sign-in links and
//     codes, owner notices) goes to a demo inbox that only the browser whose
//     request caused it can read, so visitors can sign in and see the
//     emails a business would send.
//
// Everyone shares one demo database, so ResetDemos puts it back to the
// template's seed rows every hour (with demo photos and a schedule around
// today, see demodata.go).
const (
	DemoOwner     = "rx_demo"
	DemoPrefix    = "demo-"
	DemoInboxPath = "/_rx/demo/inbox"
	demoCookie    = "rx_demo"
	demoKeyParam  = "rx_dk" // carries the sign-in host's inbox key back on a verified hand-over
	// Each browser keeps its newest demoInboxSize messages; at most
	// demoInboxBoxes browsers per demo get an inbox until the next reset.
	demoInboxSize  = 20
	demoInboxBoxes = 5000
)

// DemoApp is the app name of an example's demo.
func DemoApp(example string) string { return DemoPrefix + example }

// IsDemo reports whether app is a template demo.
func (p *Platform) IsDemo(app string) bool {
	return strings.HasPrefix(app, DemoPrefix) && p.ownerOf(app) == DemoOwner
}

// DemoURL is the public address of an example's demo.
func (p *Platform) DemoURL(example string) string { return p.URL(DemoApp(example), Preview) }

// EnsureDemos creates a demo for each example that has none and applies
// the example's current definition to demos that run an older one. Every
// demo's data is reset: seed rows, then its demo photos and a schedule
// around today (demodata.go). It is called at startup, so a new or changed
// template is in the gallery after a deploy.
func (p *Platform) EnsureDemos(ctx context.Context, list []examples.Example) error {
	var errs []error
	for _, ex := range list {
		if err := p.ensureDemo(ctx, ex); err != nil {
			errs = append(errs, fmt.Errorf("demo of %s: %w", ex.Name, err))
		}
	}
	return errors.Join(errs...)
}

func (p *Platform) ensureDemo(ctx context.Context, ex examples.Example) error {
	name := DemoApp(ex.Name)
	def, problems := appdef.Parse(ex.JSON)
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	var owner string
	err := p.db.QueryRow(`SELECT owner FROM apps WHERE name = ?`, name).Scan(&owner)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if err := p.createDemo(name); err != nil {
			return err
		}
	case err != nil:
		return err
	case owner != DemoOwner:
		return fmt.Errorf("the app name %s belongs to an account", name)
	}
	p.owners.Store(name, DemoOwner)
	info, err := p.Info(name)
	if err != nil {
		return err
	}
	if info.PreviewVersion > 0 {
		if cur, _, err := p.Definition(name, info.PreviewVersion); err == nil {
			a, errA := json.Marshal(cur)
			b, errB := json.Marshal(def)
			if errA == nil && errB == nil && bytes.Equal(a, b) {
				// Unchanged: only its data is renewed, so the schedule
				// is about today again after a restart.
				return p.resetDemo(name)
			}
		}
	}
	res, err := p.ApplyChange(ctx, name, def)
	if err != nil {
		return err
	}
	if !res.OK {
		return errors.New(strings.Join(res.Problems, "; "))
	}
	p.demoBox.clear(name)
	return p.demoData(ctx, name)
}

// createDemo registers a demo app. Unlike CreateApp it takes a reserved
// name, counts against no account and has a single host, which serves the
// preview stage.
func (p *Platform) createDemo(name string) error {
	if !appNameRE.MatchString(name) || strings.Contains(name, "--") {
		return fmt.Errorf("%q is not a valid app name", name)
	}
	if err := os.MkdirAll(p.appDir(name), 0o755); err != nil {
		return err
	}
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO apps (name, created_at, owner) VALUES (?, ?, ?)`, name, now(), DemoOwner); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO domains (host, app, stage) VALUES (?, ?, ?)`, name+"."+p.cfg.AppsDomain, name, Preview); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	p.hosts.Delete(name + "." + p.cfg.AppsDomain)
	return nil
}

// ResetDemos puts every demo's data back to its template's seed rows, plus
// its demo photos and a fresh schedule around today: visitors' bookings,
// orders, accounts, sessions and uploads are removed, and so are the demo
// inboxes.
func (p *Platform) ResetDemos(ctx context.Context) error {
	rows, err := p.db.QueryContext(ctx, `SELECT name FROM apps WHERE owner = ? ORDER BY name`, DemoOwner)
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		names = append(names, n)
	}
	rows.Close()
	var errs []error
	for _, name := range names {
		if err := p.resetDemo(name); err != nil {
			errs = append(errs, fmt.Errorf("reset %s: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

func (p *Platform) resetDemo(name string) error {
	info, err := p.Info(name)
	if err != nil || info.PreviewVersion == 0 {
		return err
	}
	def, _, err := p.Definition(name, info.PreviewVersion)
	if err != nil {
		return err
	}
	defer p.change.lock(name)()
	if _, _, problem, err := p.rebuildPreview(name, def); err != nil {
		return err
	} else if problem != "" {
		return errors.New(problem)
	}
	if err := p.demoData(context.Background(), name); err != nil {
		return err
	}
	p.demoBox.clear(name)
	p.forgetLive(name)
	return nil
}

// --- demo inbox ---

type demoKey struct{}

// withDemoKey gives a request to a demo the browser's inbox key, from a
// cookie set on first visit. The key is never taken from the address: a
// link carrying someone else's key would make this browser's messages
// (sign-in links, codes, the email typed) land in their inbox. The app host
// and the sign-in host are separate origins with a key each; the sign-in
// host's messages show on its own pages and move to the app host's inbox
// when a sign-in hands over (moveDemoMessages).
func (p *Platform) withDemoKey(w http.ResponseWriter, r *http.Request) *http.Request {
	name := p.cookieName(demoCookie)
	key := ""
	if c, err := r.Cookie(name); err == nil && validDemoKey(c.Value) {
		key = c.Value
	}
	if key == "" {
		b := make([]byte, 16)
		rand.Read(b)
		key = hex.EncodeToString(b)
		http.SetCookie(w, &http.Cookie{Name: name, Value: key, Path: "/", HttpOnly: true,
			Secure: p.cfg.PublicScheme == "https", SameSite: http.SameSiteLaxMode, MaxAge: 7 * 24 * 3600})
	}
	return r.WithContext(context.WithValue(r.Context(), demoKey{}, key))
}

func validDemoKey(v string) bool {
	if len(v) != 32 {
		return false
	}
	_, err := hex.DecodeString(v)
	return err == nil
}

// demoOwner is the To of the notices the business owner would get.
const demoOwner = "the business owner"

// DemoMessage is an email or WhatsApp message a demo would have sent.
type DemoMessage struct {
	At      time.Time
	Kind    string // "email" or "whatsapp"
	To      string
	Subject string
	Text    string
}

type demoInbox struct {
	mu    sync.Mutex
	boxes map[string]map[string][]DemoMessage // app -> browser key -> newest last
}

func (b *demoInbox) add(app, key string, m DemoMessage) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.boxes == nil {
		b.boxes = map[string]map[string][]DemoMessage{}
	}
	app_ := b.boxes[app]
	if app_ == nil {
		app_ = map[string][]DemoMessage{}
		b.boxes[app] = app_
	}
	list, ok := app_[key]
	if !ok && len(app_) >= demoInboxBoxes {
		return
	}
	list = append(list, m)
	if len(list) > demoInboxSize {
		list = list[len(list)-demoInboxSize:]
	}
	app_[key] = list
}

func (b *demoInbox) list(app, key string) []DemoMessage {
	b.mu.Lock()
	defer b.mu.Unlock()
	src := b.boxes[app][key]
	out := make([]DemoMessage, len(src))
	for i, m := range src {
		out[len(src)-1-i] = m // newest first
	}
	return out
}

// move appends from's messages to to's and removes from's box.
func (b *demoInbox) move(app, from, to string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	boxes := b.boxes[app]
	if boxes == nil || from == to {
		return
	}
	list, ok := boxes[from]
	if !ok {
		return
	}
	delete(boxes, from)
	merged := append(boxes[to], list...)
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].At.Before(merged[j].At) })
	if len(merged) > demoInboxSize {
		merged = merged[len(merged)-demoInboxSize:]
	}
	boxes[to] = merged
}

// moveDemoMessages moves what the sign-in host showed one browser into that
// browser's inbox on the app host. Called only after a hand-over code bound
// to this browser's own sign-in state was accepted, so the key it names
// came from this browser's sign-in, not from a link.
func (p *Platform) moveDemoMessages(r *http.Request, app string) {
	to, _ := r.Context().Value(demoKey{}).(string)
	if from := r.URL.Query().Get(demoKeyParam); to != "" && validDemoKey(from) {
		p.demoBox.move(app, from, to)
	}
}

func (b *demoInbox) clear(app string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.boxes, app)
}

// demoDeliver puts a message preview did not send into the inbox of the
// browser whose request caused it. Messages caused by no browser (jobs,
// background work) are only logged, as on any preview.
func (p *Platform) demoDeliver(ctx context.Context, st *stage, m DemoMessage) {
	if st.name != Preview || !p.IsDemo(st.app) {
		return
	}
	key, _ := ctx.Value(demoKey{}).(string)
	if key == "" {
		return
	}
	m.At = time.Now()
	p.demoBox.add(st.app, key, m)
}

// DemoInbox returns the messages for one browser of a demo, newest first.
// Tests use it; visitors read DemoInboxPath.
func (p *Platform) DemoInbox(app, key string) []DemoMessage { return p.demoBox.list(app, key) }

func (p *Platform) demoMessages(r *http.Request, app string) []DemoMessage {
	key, _ := r.Context().Value(demoKey{}).(string)
	if key == "" {
		return nil
	}
	return p.demoBox.list(app, key)
}

var linkRE = regexp.MustCompile(`https?://[^\s<>"]+`)

// linkify escapes text and turns addresses into links, so a visitor can
// follow a confirmation or password link straight from the demo inbox.
func linkify(text string) template.HTML {
	var b strings.Builder
	last := 0
	for _, m := range linkRE.FindAllStringIndex(text, -1) {
		b.WriteString(template.HTMLEscapeString(text[last:m[0]]))
		u := template.HTMLEscapeString(text[m[0]:m[1]])
		b.WriteString(`<a href="` + u + `">` + u + `</a>`)
		last = m[1]
	}
	b.WriteString(template.HTMLEscapeString(text[last:]))
	return template.HTML(b.String())
}

type demoMessageView struct {
	DemoMessage
	Body template.HTML
	When string
}

func demoViews(list []DemoMessage) []demoMessageView {
	out := make([]demoMessageView, 0, len(list))
	for _, m := range list {
		out = append(out, demoMessageView{DemoMessage: m, Body: linkify(m.Text), When: humanAgo(time.Since(m.At))})
	}
	return out
}

func humanAgo(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	default:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
}

var demoPages = template.Must(template.New("").Parse(`
{{define "messages"}}{{range .}}<article class="rx-demo-msg"><p class="rx-demo-meta">{{if eq .Kind "whatsapp"}}WhatsApp{{else}}Email{{end}} to <strong>{{.To}}</strong> · {{.When}}</p>
<h2>{{.Subject}}</h2><pre>{{.Body}}</pre></article>{{end}}{{end}}
{{define "card"}}<article class="msg {{.Kind}}"><p class="top"><span class="chip">{{if eq .Kind "whatsapp"}}WhatsApp{{else}}Email{{end}}</span><span class="when">{{.When}}</span></p>
<p class="to">To <strong>{{.To}}</strong></p><h3>{{.Subject}}</h3><pre>{{.Body}}</pre></article>{{end}}
{{define "inbox"}}<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="robots" content="noindex"><meta http-equiv="refresh" content="30">
<title>Demo inbox</title><style>:root{color-scheme:light dark;--fg:#13203a;--muted:#5b6474;--bg:#eef1f6;--card:#fff;--line:#dde2ea;--accent:#2f5bea;--wa:#1faa59;--wa-soft:#e7f8ee;--mail-soft:#e9eefc}
@media (prefers-color-scheme:dark){:root{--fg:#eef0f4;--muted:#a3abb9;--bg:#0f1218;--card:#181c24;--line:#2c3240;--accent:#8ea8ff;--wa:#3ddc84;--wa-soft:#15261c;--mail-soft:#1a2238}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.55 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
.wrap{max-width:1080px;margin:0 auto;padding:20px 16px 48px}a{color:var(--fg)}
.back{display:inline-flex;align-items:center;gap:6px;padding:8px 14px;border:1px solid var(--line);border-radius:999px;background:var(--card);text-decoration:none;font-size:14px}
header{margin:18px 0 22px}h1{font-size:28px;line-height:1.2;margin:0 0 8px;letter-spacing:-.01em}.lead{color:var(--muted);margin:0;max-width:40em}
.facts{display:flex;flex-wrap:wrap;gap:8px;margin:14px 0 0;padding:0;list-style:none}.facts li{font-size:13px;padding:4px 10px;border-radius:999px;background:var(--card);border:1px solid var(--line);color:var(--muted)}
.cols{display:grid;gap:18px}@media(min-width:820px){.cols{grid-template-columns:1fr 1fr;align-items:start}}
.col h2{font-size:17px;margin:0;display:flex;align-items:center;gap:8px}.col h2 .n{font-size:12.5px;font-weight:600;min-width:22px;padding:1px 8px;border-radius:999px;background:var(--card);border:1px solid var(--line);text-align:center}
.col .help{color:var(--muted);font-size:14px;margin:4px 0 12px}
.msg{background:var(--card);border:1px solid var(--line);border-radius:16px;padding:14px 16px;margin:0 0 12px;box-shadow:0 1px 2px rgb(19 32 58 / .05)}
.msg .top{display:flex;justify-content:space-between;align-items:center;margin:0 0 8px}.chip{font-size:12px;font-weight:600;padding:2px 10px;border-radius:999px;background:var(--mail-soft);color:var(--accent)}.when{font-size:13px;color:var(--muted)}
.msg.whatsapp{border-color:color-mix(in srgb,var(--wa) 35%,var(--line))}.msg.whatsapp .chip{background:var(--wa-soft);color:var(--wa)}.msg.whatsapp pre{background:var(--wa-soft);border-radius:4px 14px 14px 14px;padding:10px 12px}
.to{font-size:13.5px;color:var(--muted);margin:0}.to strong{color:var(--fg);font-weight:500;overflow-wrap:anywhere}
.msg h3{font-size:16.5px;line-height:1.35;margin:4px 0 0}pre{white-space:pre-wrap;word-break:break-word;font:inherit;font-size:15px;margin:10px 0 0}pre a{color:var(--accent);overflow-wrap:anywhere}
.none{border:1px dashed var(--line);border-radius:16px;padding:18px 16px;color:var(--muted);font-size:14.5px;margin:0}
.empty{background:var(--card);border:1px solid var(--line);border-radius:16px;padding:20px}.empty h2{font-size:18px;margin:0 0 6px}.empty ol{margin:8px 0 0;padding-inline-start:22px;color:var(--muted)}.empty li{margin:4px 0}
footer{margin-top:20px;font-size:14px;color:var(--muted)}</style></head><body><!--email_off-->
<div class="wrap"><a class="back" href="/">&larr; Back to the demo</a>
<header><h1>Demo inbox</h1><p class="lead">The emails and WhatsApp messages this demo would have sent because of what you did in this browser.</p>
<ul class="facts"><li>Nothing is really sent</li><li>Only you see these</li><li>Deleted every hour</li></ul></header>
{{if .Messages}}<div class="cols"><section class="col"><h2>To the customer <span class="n">{{len .Customer}}</span></h2><p class="help">What your customers get: sign-in codes, confirmation links, order and booking emails.</p>
{{range .Customer}}{{template "card" .}}{{else}}<p class="none">Nothing for the customer yet.</p>{{end}}</section>
<section class="col"><h2>To the business owner <span class="n">{{len .Owner}}</span></h2><p class="help">What the owner gets when a customer orders, books or pays.</p>
{{range .Owner}}{{template "card" .}}{{else}}<p class="none">Nothing for the owner yet. Place an order or a booking on the demo.</p>{{end}}</section></div>
{{else}}<div class="empty"><h2>Nothing yet</h2><p class="lead">Try the demo like a customer, then come back:</p><ol><li>Sign in, or create an account</li><li>Place an order or make a booking</li><li>Open this inbox again to see what was sent</li></ol></div>{{end}}
<footer>This page updates by itself every 30 seconds. <a href="` + DemoInboxPath + `">Refresh now</a></footer></div><!--/email_off--></body></html>{{end}}
{{define "box"}}<section style="border:2px dashed #2f5bea;border-radius:10px;padding:8px 16px;margin:24px 0"><p style="margin:8px 0"><strong>Demo inbox</strong> — nothing is really sent. Messages for this browser:</p>
<style>.rx-demo-msg{border-top:1px solid #8884;padding:8px 0}.rx-demo-msg h2{font-size:16px;margin:4px 0}.rx-demo-meta{color:#777;font-size:13px;margin:0}.rx-demo-msg pre{white-space:pre-wrap;word-break:break-word;font:inherit;font-size:14px;margin:4px 0 0}</style>
{{template "messages" .}}</section>{{end}}
{{define "banner"}}<div id="rx-demo" style="display:flex;flex-wrap:wrap;gap:2px 14px;align-items:center;justify-content:center;padding:6px 12px;background:#1b1f3b;color:#fff;font:13px/1.4 system-ui,sans-serif;text-align:center" dir="ltr" lang="en">
<span style="display:inline-flex;align-items:center;gap:6px">{{.Mark}}<strong>Template demo</strong></span><span>Public data, deleted every hour. Don't enter real personal details.</span>
<span><a href="` + DemoInboxPath + `" style="color:#9db4ff">Demo inbox</a> · <a href="{{.Admin}}" style="color:#9db4ff">Owner's admin panel</a> · <a href="{{.Gallery}}" style="color:#9db4ff">All templates</a></span></div>{{end}}
`))

// serveDemoInbox shows one browser's demo messages, on the app host or the
// sign-in host. The page is the platform's own: nothing of the app runs here.
func (p *Platform) serveDemoInbox(w http.ResponseWriter, r *http.Request, app string) {
	var buf bytes.Buffer
	views := demoViews(p.demoMessages(r, app))
	var customer, owner []demoMessageView
	for _, m := range views {
		if m.To == demoOwner {
			owner = append(owner, m)
		} else {
			customer = append(customer, m)
		}
	}
	if err := demoPages.ExecuteTemplate(&buf, "inbox", map[string]any{"Messages": views, "Customer": customer, "Owner": owner}); err != nil {
		http.Error(w, "page unavailable", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	w.Write(buf.Bytes())
}

// demoBox renders the inbox inside the platform's sign-in pages of a demo.
func (p *Platform) demoInboxBox(r *http.Request, app string) []byte {
	list := p.demoMessages(r, app)
	if len(list) == 0 {
		return nil
	}
	var buf bytes.Buffer
	if demoPages.ExecuteTemplate(&buf, "box", demoViews(list)) != nil {
		return nil
	}
	return buf.Bytes()
}

// injectDemoBanner adds the demo bar at the top of the page.
func (p *Platform) injectDemoBanner(app string, page []byte) []byte {
	var buf bytes.Buffer
	example := strings.TrimPrefix(app, DemoPrefix)
	if demoPages.ExecuteTemplate(&buf, "banner", map[string]any{
		"Gallery": p.cfg.SiteURL + "/templates",
		"Admin":   p.cfg.SiteURL + "/templates/" + example + "/admin",
		"Mark":    template.HTML(brandMark("15px", "#fff")),
	}) != nil {
		return page
	}
	lower := bytes.ToLower(page)
	at := bytes.Index(lower, []byte("<body"))
	if at < 0 {
		return insertBeforeBody(page, buf.Bytes())
	}
	end := bytes.IndexByte(lower[at:], '>')
	if end < 0 {
		return page
	}
	at += end + 1
	out := make([]byte, 0, len(page)+buf.Len())
	out = append(out, page[:at]...)
	out = append(out, buf.Bytes()...)
	return append(out, page[at:]...)
}

func insertBeforeBody(page, snippet []byte) []byte {
	at := bytes.LastIndex(bytes.ToLower(page), []byte("</body>"))
	if at < 0 {
		return append(page, snippet...)
	}
	out := make([]byte, 0, len(page)+len(snippet))
	out = append(out, page[:at]...)
	out = append(out, snippet...)
	return append(out, page[at:]...)
}
