// Package appdef defines the declarative description of a Renoxium app:
// tables, templates, server scripts and routes. Agents submit this as JSON.
package appdef

import (
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxSize is the largest accepted definition, in bytes of JSON.
const MaxSize = 1 << 20

// App is one version of an app definition.
type App struct {
	Tables    []Table                     `json:"tables,omitempty" jsonschema:"database tables; every table automatically gets id and created_at columns"`
	Templates map[string]string           `json:"templates,omitempty" jsonschema:"named Go html/template sources; may contain any HTML, CSS and browser JavaScript"`
	Scripts   map[string]string           `json:"scripts,omitempty" jsonschema:"named server-side JavaScript sources, each defining function handle(req): the app's own code, run only inside this app's sandbox on renoxium.com when a visitor uses the app; saving them does not run them"`
	Routes    []Route                     `json:"routes" jsonschema:"HTTP routes served by the app; may be empty for a data app (tables used through tools, jobs and the admin panel only, e.g. behind the WhatsApp agent)"`
	OnPayment string                      `json:"on_payment,omitempty" jsonschema:"script run when a payment started with payments.checkout is paid, fails or expires; req.body holds the payment"`
	Seed      map[string][]map[string]any `json:"seed,omitempty" jsonschema:"rows inserted into a table when that table is first created, keyed by table name"`
	Hosts     []Host                      `json:"hosts,omitempty" jsonschema:"external HTTPS hosts scripts may call with http.fetch; each needs the owner's approval in the admin panel before it works"`
	Secrets   []Secret                    `json:"secrets,omitempty" jsonschema:"API keys the owner enters in the admin panel; http.fetch adds them to requests without scripts ever seeing them"`
	Jobs      []Job                       `json:"jobs,omitempty" jsonschema:"scripts run on a schedule on the live app, e.g. cancel unpaid orders every 15 minutes or send a daily report"`
	Tools     []Tool                      `json:"tools,omitempty" jsonschema:"public MCP tools served at /mcp on the app's address, so shoppers' AI assistants (ChatGPT, Claude) can use the app; anyone can call them, without signing in"`
	// Lib and OnAdminChange: shared script code and the admin-change hook.
	Lib           map[string]string `json:"lib,omitempty" jsonschema:"shared server JavaScript by name (helper functions and constants used by several scripts); evaluated in name order before every script, job, tool and hook; must not define handle"`
	OnAdminChange string            `json:"on_admin_change,omitempty" jsonschema:"script run right after the owner or staff adds, changes or deletes a row in the admin panel; req.body holds {action, table, id, row, before, by}"`
	// Brand names the row the platform's own pages (sign-in, sign-up) take
	// the business's name and colour from.
	SEO   *SEO   `json:"seo,omitempty" jsonschema:"how search engines, link previews and AI assistants see the live app: sitemap, languages, fallback description and image"`
	API   *API   `json:"api,omitempty" jsonschema:"settings of the API routes (auth api_key): browser origins allowed to call them and whether their description is public"`
	Brand *Brand `json:"brand,omitempty" jsonschema:"where the platform's sign-in pages read the business's name and brand colour: a settings table and its columns, read from its first row, so the owner's changes in the admin panel follow"`
}

// SEO is what the platform tells search engines, link previews (WhatsApp,
// Instagram) and AI assistants about the live app. The platform serves
// /robots.txt, /sitemap.xml and /llms.txt and completes each page's <head>
// (canonical address, Open Graph tags, hreflang links) from it.
type SEO struct {
	Description string            `json:"description,omitempty" jsonschema:"one or two sentences about the business, at most 300 characters; used for pages without their own meta description and in /llms.txt"`
	Image       string            `json:"image,omitempty" jsonschema:"picture shown when a link is shared and the page has no og:image of its own: a path on the app or the url returned by upload_file; 1200x630 works best"`
	Languages   []string          `json:"languages,omitempty" jsonschema:"languages the pages come in, default first, e.g. [\"en\",\"ar\"]; the pages must answer to ?lang=<code>"`
	Sitemap     []string          `json:"sitemap,omitempty" jsonschema:"the public pages: each entry is a path such as /about, or a SELECT returning a path column (optional title and updated columns), e.g. SELECT '/p/' || id AS path, name AS title FROM products WHERE active = 1; without it the sitemap lists the public GET routes that have no parameters"`
	AICrawlers  string            `json:"ai_crawlers,omitempty" jsonschema:"allow (default) or block: whether AI companies' crawlers (GPTBot, ClaudeBot, PerplexityBot, Google-Extended and others) may read the site"`
	Verify      map[string]string `json:"verify,omitempty" jsonschema:"site verification codes by service: google, bing, yandex, pinterest or facebook, e.g. {\"google\":\"abc123\"} for Google Search Console"`
}

// VerifyMeta maps the services of SEO.Verify to their meta tag names.
var VerifyMeta = map[string]string{
	"google": "google-site-verification", "bing": "msvalidate.01", "yandex": "yandex-verification",
	"pinterest": "p:domain_verify", "facebook": "facebook-domain-verification",
}

// MaxSitemapEntries is how many entries SEO.Sitemap may have.
const MaxSitemapEntries = 20

var (
	langRE   = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z]{2})?$`)
	verifyRE = regexp.MustCompile(`^[A-Za-z0-9_.=-]{1,120}$`)
)

// SitemapQuery reports whether a sitemap entry is a SELECT, not a path.
func SitemapQuery(entry string) bool {
	return len(entry) >= 6 && strings.EqualFold(entry[:6], "select")
}

func (s *SEO) validate(add func(string, ...any)) {
	if n := len([]rune(s.Description)); n > 300 {
		add("seo.description: %d characters; at most 300", n)
	}
	if s.Image != "" && !strings.HasPrefix(s.Image, "https://") && !(strings.HasPrefix(s.Image, "/") && !strings.HasPrefix(s.Image, "//")) {
		add("seo.image: must be a path starting with / or an https:// address")
	}
	if len(s.Languages) > 10 {
		add("seo.languages: at most 10 languages")
	}
	seen := map[string]bool{}
	for _, l := range s.Languages {
		if !langRE.MatchString(l) {
			add("seo.languages: %q is not a language code such as en, ar or en-AE", l)
		}
		if seen[l] {
			add("seo.languages: %q is listed twice", l)
		}
		seen[l] = true
	}
	if len(s.Sitemap) > MaxSitemapEntries {
		add("seo.sitemap: at most %d entries", MaxSitemapEntries)
	}
	for i, e := range s.Sitemap {
		switch {
		case len(e) > 2000:
			add("seo.sitemap %d: at most 2000 characters", i)
		case SitemapQuery(e):
		case !strings.HasPrefix(e, "/") || strings.HasPrefix(e, "//") || strings.ContainsAny(e, " \t\r\n<>\""):
			add("seo.sitemap %d: must be a path starting with / or a SELECT returning a path column", i)
		}
	}
	if s.AICrawlers != "" && s.AICrawlers != "allow" && s.AICrawlers != "block" {
		add("seo.ai_crawlers: must be allow or block")
	}
	for service, code := range s.Verify {
		if VerifyMeta[service] == "" {
			add("seo.verify: %q is not supported; use google, bing, yandex, pinterest or facebook", service)
		}
		if !verifyRE.MatchString(code) {
			add("seo.verify.%s: must be the code only (letters, digits, - _ . =), not the whole meta tag", service)
		}
	}
}

// Brand points at the columns holding the business's name (and, if set,
// its Arabic name) and its brand colour (#rrggbb).
type Brand struct {
	Table  string `json:"table" jsonschema:"table holding the business's settings, e.g. store"`
	Name   string `json:"name" jsonschema:"text column with the business's name"`
	NameAr string `json:"name_ar,omitempty" jsonschema:"text column with the business's Arabic name"`
	Color  string `json:"color,omitempty" jsonschema:"text column with the brand colour as #rrggbb"`
	// How the sign-in pages look. Each is a column of the same table, read
	// from its first row, so the owner changes them in the admin panel; a
	// missing or invalid value falls back to the default.
	Logo           string `json:"logo,omitempty" jsonschema:"image column with the business's logo (one of the app's own uploaded images); default: the first letter of the name"`
	Background     string `json:"background,omitempty" jsonschema:"text column with the sign-in pages' background: dots (default), plain or gradient"`
	Mode           string `json:"mode,omitempty" jsonschema:"text column with the sign-in pages' mode: auto (default, follows the phone), light or dark"`
	WelcomeTitle   string `json:"welcome_title,omitempty" jsonschema:"text column with the sign-in page's heading in English (at most 80 characters); default: Sign in or create an account"`
	WelcomeTitleAr string `json:"welcome_title_ar,omitempty" jsonschema:"text column with the sign-in page's heading in Arabic (at most 80 characters)"`
	WelcomeText    string `json:"welcome_text,omitempty" jsonschema:"text column with the line under the heading in English (at most 240 characters); plain text, no HTML"`
	WelcomeTextAr  string `json:"welcome_text_ar,omitempty" jsonschema:"text column with the line under the heading in Arabic (at most 240 characters)"`
}

// BrandTextColumns are the brand's text columns, by field, as set.
func (b *Brand) BrandTextColumns() []string {
	var out []string
	for _, c := range []string{b.Name, b.NameAr, b.Color, b.Background, b.Mode, b.WelcomeTitle, b.WelcomeTitleAr, b.WelcomeText, b.WelcomeTextAr} {
		if c != "" {
			out = append(out, c)
		}
	}
	return out
}

// MaxLibs is how many lib entries an app may have.
const MaxLibs = 20

// LibNames returns the names of the app's lib entries in the order they
// are evaluated.
func (a *App) LibNames() []string {
	names := make([]string, 0, len(a.Lib))
	for n := range a.Lib {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Tool is a public MCP tool backed by a script. The script gets req.method
// "TOOL", req.path "/mcp/<name>" and the arguments in req.body, with no
// signed-in visitor; it returns {json: value} or {text: "..."}.
type Tool struct {
	Name        string      `json:"name" jsonschema:"lowercase name, e.g. search_products"`
	Description string      `json:"description" jsonschema:"what the tool does and when to use it, for the AI assistant that calls it"`
	Script      string      `json:"script" jsonschema:"script that handles the call"`
	Params      []ToolParam `json:"params,omitempty" jsonschema:"the arguments the tool takes"`
	ReadOnly    bool        `json:"read_only,omitempty" jsonschema:"true when the tool only reads data (search, details); assistants then call it without asking the user first"`
}

// ToolParam is one argument of a Tool.
type ToolParam struct {
	Name        string `json:"name" jsonschema:"argument name, e.g. query"`
	Type        string `json:"type" jsonschema:"string, number, integer or boolean"`
	Description string `json:"description,omitempty" jsonschema:"what the argument is, for the assistant that calls the tool"`
	Required    bool   `json:"required,omitempty" jsonschema:"the argument must be given"`
}

// Job is a script run on a schedule on the live app, with no visitor. The
// script gets req.method "JOB", req.path "/_rx/jobs/<name>" and req.body
// {job, scheduled_at}. Set Every or DailyAt, not both.
type Job struct {
	Name     string `json:"name" jsonschema:"lowercase name, e.g. cancel_unpaid"`
	Script   string `json:"script" jsonschema:"name of the script the job runs"`
	Every    string `json:"every,omitempty" jsonschema:"run repeatedly, e.g. 15m, 1h or 6h (Go duration; at least 1m, 5m on the Free plan)"`
	DailyAt  string `json:"daily_at,omitempty" jsonschema:"run once a day at this local time, HH:MM, e.g. 08:00"`
	Timezone string `json:"timezone,omitempty" jsonschema:"IANA time zone for daily_at; default Asia/Dubai"`
}

// Host is an external site an app's scripts may call.
type Host struct {
	Host    string `json:"host" jsonschema:"exact host name, e.g. api.example.com (HTTPS on port 443 only)"`
	Purpose string `json:"purpose" jsonschema:"one sentence the owner reads before allowing it, e.g. Calculates Aramex delivery prices"`
}

// Secret is an API key kept by the platform. http.fetch({secret: name})
// sends it to its host in a header (with an optional prefix such as
// "Bearer") or as a query parameter.
type Secret struct {
	Name   string `json:"name" jsonschema:"upper-case name, e.g. ARAMEX_API_KEY"`
	Host   string `json:"host" jsonschema:"the only host it is ever sent to; must be in hosts"`
	Header string `json:"header,omitempty" jsonschema:"header that carries it, e.g. Authorization or X-Api-Key"`
	Prefix string `json:"prefix,omitempty" jsonschema:"text before the key in the header, e.g. Bearer; Basic means the owner enters user:password"`
	Query  string `json:"query,omitempty" jsonschema:"query parameter that carries it instead of a header, e.g. api_key"`
	Help   string `json:"help,omitempty" jsonschema:"where the owner finds the key, e.g. Aramex developer portal, API keys page"`
}

var (
	hostNameRE   = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	secretNameRE = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
	headerNameRE = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
	queryNameRE  = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
)

// MaxJobs is how many jobs an app may have.
const MaxJobs = 10

// JobInterval returns how often an Every job runs.
func (j Job) JobInterval() (time.Duration, error) { return time.ParseDuration(j.Every) }

// ToolParamTypes are the accepted ToolParam types.
var ToolParamTypes = map[string]bool{"string": true, "number": true, "integer": true, "boolean": true}

// MaxTools is how many tools an app may have.
const MaxTools = 20

// Table is a tenant database table.
type Table struct {
	Name    string   `json:"name" jsonschema:"lowercase table name, e.g. orders"`
	Label   string   `json:"label,omitempty" jsonschema:"name shown to the owner in the admin panel, e.g. Orders; defaults to the table name"`
	Columns []Column `json:"columns" jsonschema:"the table's columns besides id and created_at"`
	// Calendar adds a day and week schedule of the table to the admin panel.
	Calendar *Calendar `json:"calendar,omitempty" jsonschema:"show this table to the owner as a day and week schedule too, e.g. bookings by staff"`
}

// Column is a table column. Type is one of text, integer, real, boolean,
// datetime, json or image; an image column holds the URL of an uploaded file.
type Column struct {
	Name     string `json:"name" jsonschema:"lowercase column name, e.g. customer_name"`
	Type     string `json:"type" jsonschema:"one of: text, integer, real, boolean, datetime, json, image (holds the url returned by upload_file), file (holds the id of a visitor's private upload from /_rx/upload)"`
	Required bool   `json:"required,omitempty" jsonschema:"the column may not be empty (NOT NULL), set when the table is created"`
	Unique   bool   `json:"unique,omitempty" jsonschema:"no two rows may have the same value, set when the table is created"`
	// Admin panel only; they do not change the database.
	Label   string   `json:"label,omitempty" jsonschema:"name shown to the owner in the admin panel, e.g. Customer name; defaults to the column name"`
	Help    string   `json:"help,omitempty" jsonschema:"one short sentence shown under the field in the admin panel"`
	Options []string `json:"options,omitempty" jsonschema:"text columns only: the allowed values, shown as a drop-down in the admin panel, e.g. [\"pending\",\"paid\",\"shipped\"]"`
	// Ref makes an integer column hold the id of a row of another table.
	Ref      string `json:"ref,omitempty" jsonschema:"integer columns only: the table whose row id this column holds, e.g. salesmen; the admin panel shows a drop-down of that table's rows by name and shows the name in lists"`
	RefLabel string `json:"ref_label,omitempty" jsonschema:"with ref: the column of the other table shown as the row's name; default its first text column"`
	// Input, Unit, Min, Max and MaxLength choose and shape the admin panel's field; most columns need none,
	// as the panel guesses from the type and the name (price -> money, email, barcode, latitude/longitude ...).
	Input     string   `json:"input,omitempty" jsonschema:"admin panel field, only when the guess from the name is wrong: integer: stepper, slider, rating (1-5 stars), percent, duration (minutes), money; real: money, percent, slider; text: chips (options as buttons), tags (several options, kept as 'a, b'), email, url, instagram, barcode (scan with the camera), color, secret (hidden, with a show button), textarea, text; image: photo, signature; datetime: datetime, date"`
	Unit      string   `json:"unit,omitempty" jsonschema:"admin panel: the unit shown beside a number, e.g. AED, kg, %; money defaults to AED"`
	Min       *float64 `json:"min,omitempty" jsonschema:"admin panel: the smallest number allowed (stepper, slider, money, percent)"`
	Max       *float64 `json:"max,omitempty" jsonschema:"admin panel: the largest number allowed; a slider needs it (default 100)"`
	MaxLength int      `json:"max_length,omitempty" jsonschema:"admin panel: the most characters a text may have; a counter shows what is left"`
}

// ColumnInputs lists the admin panel fields each column type may ask for with input.
var ColumnInputs = map[string][]string{
	"integer":  {"stepper", "slider", "rating", "percent", "duration", "money", "number"},
	"real":     {"money", "percent", "slider", "number"},
	"text":     {"chips", "tags", "email", "url", "instagram", "barcode", "color", "secret", "textarea", "text", "select", "phone"},
	"image":    {"photo", "signature"},
	"datetime": {"datetime", "date"},
}

// Route maps a method and path to a template or a script.
type Route struct {
	Method   string    `json:"method" jsonschema:"GET or POST; PUT, PATCH and DELETE too on routes with auth api_key"`
	Path     string    `json:"path" jsonschema:"URL path; segments starting with ':' are parameters, e.g. /products/:id"`
	Template string    `json:"template,omitempty" jsonschema:"render this template directly (set this or script, not both)"`
	Script   string    `json:"script,omitempty" jsonschema:"run this script (set this or template, not both)"`
	Auth     string    `json:"auth,omitempty" jsonschema:"user: only signed-in visitors reach the route; others are sent to the sign-in page. api_key: an API route for the business's other software (its mobile app, POS, Zapier): the caller sends Authorization: Bearer <key> made by the owner on the app's API page, the platform answers 401 JSON without a valid key, and the script reads req.api_key {id, name} and req.body; no visitor is signed in (req.user is null)"`
	Doc      *RouteDoc `json:"doc,omitempty" jsonschema:"for an API route (auth api_key): what it does and example JSON, shown in the API description for the people who call it"`
	Access   string    `json:"access,omitempty" jsonschema:"set to token on a GET page without sign-in that is reached only by its unguessable link (e.g. /orders/:token) and whose script looks rows up by that path parameter (WHERE token = ? with req.params.token); it is then listed as reached by link only instead of as public data"`
}

// PathParams lists a path's parameter names (/orders/:token -> token).
func PathParams(path string) []string {
	var out []string
	for _, seg := range splitPath(path) {
		if strings.HasPrefix(seg, ":") && len(seg) > 1 {
			out = append(out, seg[1:])
		}
	}
	return out
}

// Static reports whether the app is only pages and pictures: no tables, no
// server code, no signed-in routes and no forms. A static app is free and
// keeps its Renoxium address.
func (a *App) Static() bool {
	if len(a.Tables) > 0 || len(a.Scripts) > 0 || len(a.Lib) > 0 || len(a.Jobs) > 0 || len(a.Tools) > 0 ||
		len(a.Hosts) > 0 || len(a.Secrets) > 0 || a.OnPayment != "" || a.OnAdminChange != "" || a.Brand != nil {
		return false
	}
	for _, r := range a.Routes {
		if r.Script != "" || r.Auth != "" || r.Method != "GET" {
			return false
		}
	}
	return true
}

var identRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

var toolNameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// ColumnTypes maps definition types to SQLite column types.
var ColumnTypes = map[string]string{
	"text": "TEXT", "integer": "INTEGER", "real": "REAL",
	"boolean": "INTEGER", "datetime": "TEXT", "json": "TEXT", "image": "TEXT",
	"file": "TEXT", // the id of a visitor's private upload (/_rx/upload)
}

// ValidIdent reports whether s is usable as a table or column name.
func ValidIdent(s string) bool {
	return identRE.MatchString(s) && !strings.HasPrefix(s, "rx_") && !strings.HasPrefix(s, "sqlite_")
}

// Parse decodes and validates a definition. Problems are returned as a list
// of human-readable messages meant for the building agent.
func Parse(data []byte) (*App, []string) {
	if len(data) > MaxSize {
		return nil, []string{fmt.Sprintf("definition is %d bytes; the limit is %d", len(data), MaxSize)}
	}
	var a App
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, []string{"definition is not valid JSON: " + err.Error()}
	}
	return &a, a.Validate()
}

// Validate checks structure, names, references and template syntax.
func (a *App) Validate() []string {
	var p []string
	add := func(format string, args ...any) { p = append(p, fmt.Sprintf(format, args...)) }

	tables := map[string]bool{}
	for _, t := range a.Tables {
		if !ValidIdent(t.Name) {
			add("table %q: name must match [a-z][a-z0-9_]* and not start with rx_ or sqlite_", t.Name)
		}
		if tables[t.Name] {
			add("table %q is defined twice", t.Name)
		}
		tables[t.Name] = true
		cols := map[string]bool{}
		if len(t.Columns) == 0 {
			add("table %q has no columns", t.Name)
		}
		for _, c := range t.Columns {
			switch {
			case c.Name == "id" || c.Name == "created_at":
				add("table %q: column %q is added automatically; remove it", t.Name, c.Name)
			case !ValidIdent(c.Name):
				add("table %q: column %q: name must match [a-z][a-z0-9_]*", t.Name, c.Name)
			case cols[c.Name]:
				add("table %q: column %q is defined twice", t.Name, c.Name)
			}
			cols[c.Name] = true
			if _, ok := ColumnTypes[c.Type]; !ok {
				add("table %q: column %q: unknown type %q (use text, integer, real, boolean, datetime, json, image or file)", t.Name, c.Name, c.Type)
			}
			if len(c.Options) > 0 && c.Type != "text" {
				add("table %q: column %q: options are only for text columns", t.Name, c.Name)
			}
			if c.Input != "" && !slices.Contains(ColumnInputs[c.Type], c.Input) {
				add("table %q: column %q: input %q does not fit a %s column (use one of: %s)", t.Name, c.Name, c.Input, c.Type, strings.Join(ColumnInputs[c.Type], ", "))
			}
			if (c.Input == "chips" || c.Input == "tags") && len(c.Options) == 0 {
				add("table %q: column %q: input %s needs options", t.Name, c.Name, c.Input)
			}
			if c.Min != nil && c.Max != nil && *c.Min > *c.Max {
				add("table %q: column %q: min is above max", t.Name, c.Name)
			}
			if len(c.Options) > 100 || len(c.Label) > 80 || len(c.Help) > 300 {
				add("table %q: column %q: keep label under 80 characters, help under 300 and at most 100 options", t.Name, c.Name)
			}
		}
	}
	p = append(p, a.validateRefs()...)
	p = append(p, a.validateCalendars()...)
	for name, rows := range a.Seed {
		if !tables[name] {
			add("seed: table %q is not defined", name)
		}
		for i, row := range rows {
			for col := range row {
				if !ValidIdent(col) {
					add("seed %q row %d: invalid column name %q", name, i, col)
				}
			}
		}
	}

	if _, err := a.ParseTemplates(); err != nil {
		add("templates: %v", err)
	}

	hosts := map[string]bool{}
	if len(a.Hosts) > 20 {
		add("hosts: at most 20")
	}
	for _, h := range a.Hosts {
		switch {
		case !hostNameRE.MatchString(h.Host) || len(h.Host) > 253:
			add("host %q: give the exact lowercase host name, e.g. api.example.com (no scheme, path, port or IP address)", h.Host)
		case hosts[h.Host]:
			add("host %q is listed twice", h.Host)
		case strings.TrimSpace(h.Purpose) == "" || len(h.Purpose) > 300:
			add("host %q: purpose is required (at most 300 characters); the owner reads it before allowing the host", h.Host)
		}
		hosts[h.Host] = true
	}
	secretNames := map[string]bool{}
	for _, s := range a.Secrets {
		switch {
		case !secretNameRE.MatchString(s.Name) || secretNames[s.Name]:
			add("secret %q: name must be unique and match [A-Z][A-Z0-9_]*", s.Name)
		case !hosts[s.Host]:
			add("secret %q: host %q must be listed in hosts", s.Name, s.Host)
		case (s.Header == "") == (s.Query == ""):
			add("secret %q: set either header or query", s.Name)
		case s.Header != "" && !headerNameRE.MatchString(s.Header):
			add("secret %q: header %q is not a valid header name", s.Name, s.Header)
		case s.Query != "" && (!queryNameRE.MatchString(s.Query) || s.Prefix != ""):
			add("secret %q: query must be a plain parameter name, without prefix", s.Name)
		case len(s.Prefix) > 20 || strings.ContainsAny(s.Prefix, "\r\n:"):
			add("secret %q: prefix must be a short word such as Bearer", s.Name)
		case len(s.Help) > 300:
			add("secret %q: help is at most 300 characters", s.Name)
		}
		secretNames[s.Name] = true
	}

	jobNames := map[string]bool{}
	if len(a.Jobs) > MaxJobs {
		add("jobs: at most %d jobs", MaxJobs)
	}
	for _, j := range a.Jobs {
		switch {
		case !toolNameRE.MatchString(j.Name):
			add("job %q: name must match [a-z][a-z0-9_]{0,63}", j.Name)
		case jobNames[j.Name]:
			add("job %q is defined twice", j.Name)
		}
		jobNames[j.Name] = true
		if _, ok := a.Scripts[j.Script]; !ok {
			add("job %q: script %q is not defined", j.Name, j.Script)
		}
		switch {
		case (j.Every == "") == (j.DailyAt == ""):
			add("job %q: set either every (e.g. 15m) or daily_at (e.g. 08:00)", j.Name)
		case j.Every != "":
			if d, err := j.JobInterval(); err != nil || d < time.Minute || d > 7*24*time.Hour {
				add("job %q: every must be a duration from 1m to 168h, e.g. 15m or 2h", j.Name)
			}
		default:
			if _, err := time.Parse("15:04", j.DailyAt); err != nil || len(j.DailyAt) != 5 {
				add("job %q: daily_at must be HH:MM, e.g. 08:00", j.Name)
			}
		}
		if j.Timezone != "" {
			if _, err := time.LoadLocation(j.Timezone); err != nil {
				add("job %q: unknown timezone %q (use an IANA name such as Asia/Dubai)", j.Name, j.Timezone)
			}
		}
	}

	toolNames := map[string]bool{}
	if len(a.Tools) > MaxTools {
		add("tools: at most %d tools", MaxTools)
	}
	for _, t := range a.Tools {
		switch {
		case !toolNameRE.MatchString(t.Name):
			add("tool %q: name must match [a-z][a-z0-9_]{0,63}", t.Name)
		case toolNames[t.Name]:
			add("tool %q is defined twice", t.Name)
		}
		toolNames[t.Name] = true
		if strings.TrimSpace(t.Description) == "" || len(t.Description) > 2000 {
			add("tool %q: description is required (at most 2000 characters)", t.Name)
		}
		if _, ok := a.Scripts[t.Script]; !ok {
			add("tool %q: script %q is not defined", t.Name, t.Script)
		}
		if len(t.Params) > 20 {
			add("tool %q: at most 20 params", t.Name)
		}
		params := map[string]bool{}
		for _, prm := range t.Params {
			if !ValidIdent(prm.Name) || params[prm.Name] {
				add("tool %q: param %q: name must match [a-z][a-z0-9_]* and be unique", t.Name, prm.Name)
			}
			params[prm.Name] = true
			if !ToolParamTypes[prm.Type] {
				add("tool %q: param %q: type must be string, number, integer or boolean", t.Name, prm.Name)
			}
		}
	}

	if a.OnPayment != "" {
		if _, ok := a.Scripts[a.OnPayment]; !ok {
			add("on_payment: script %q is not defined", a.OnPayment)
		}
	}
	if b := a.Brand; b != nil {
		var bt *Table
		for i := range a.Tables {
			if a.Tables[i].Name == b.Table {
				bt = &a.Tables[i]
			}
		}
		if bt == nil {
			add("brand: table %q is not defined", b.Table)
		} else {
			for _, c := range b.BrandTextColumns() {
				found := false
				for _, col := range bt.Columns {
					found = found || (col.Name == c && col.Type == "text")
				}
				if !found {
					add("brand: table %q has no text column %q", b.Table, c)
				}
			}
			if b.Logo != "" {
				found := false
				for _, col := range bt.Columns {
					found = found || (col.Name == b.Logo && col.Type == "image")
				}
				if !found {
					add("brand: table %q has no image column %q for the logo", b.Table, b.Logo)
				}
			}
			if b.Name == "" {
				add("brand: name is required")
			}
		}
	}
	if a.OnAdminChange != "" {
		if _, ok := a.Scripts[a.OnAdminChange]; !ok {
			add("on_admin_change: script %q is not defined", a.OnAdminChange)
		}
	}
	if len(a.Lib) > MaxLibs {
		add("lib: at most %d entries; put related helpers together", MaxLibs)
	}
	for _, n := range a.LibNames() {
		if !toolNameRE.MatchString(n) {
			add("lib %q: name must match [a-z][a-z0-9_]{0,63}", n)
		}
	}
	if a.SEO != nil {
		a.SEO.validate(add)
	}
	if a.API != nil {
		a.API.validate(add)
	}
	if len(a.Routes) == 0 && len(a.Tables) == 0 {
		add("routes: at least one route is required (an app with tables and no routes is a data app: its data is kept in the admin panel and used through its tools and jobs)")
	}
	seen := map[string]bool{}
	for i, r := range a.Routes {
		where := fmt.Sprintf("route %d (%s %s)", i, r.Method, r.Path)
		switch r.Method {
		case "GET", "POST":
		case "PUT", "PATCH", "DELETE":
			if r.Auth != "api_key" {
				add("%s: method %s is only for API routes (auth \"api_key\"); pages and forms use GET or POST", where, r.Method)
			}
		default:
			add("%s: method must be GET or POST (PUT, PATCH or DELETE on routes with auth \"api_key\")", where)
		}
		switch {
		case !strings.HasPrefix(r.Path, "/"):
			add("%s: path must start with /", where)
		case strings.HasPrefix(r.Path, "/_rx/") || r.Path == "/mcp":
			add("%s: paths under /_rx/ and /mcp are reserved for the platform", where)
		}
		if r.Auth != "" && r.Auth != "user" && r.Auth != "api_key" {
			add("%s: auth must be empty, \"user\" or \"api_key\"", where)
		}
		if r.Auth == "api_key" && r.Script == "" {
			add("%s: an API route (auth \"api_key\") needs a script that answers {json: ...}", where)
		}
		if r.Doc != nil {
			if r.Auth != "api_key" {
				add("%s: doc is for API routes (auth \"api_key\")", where)
			}
			r.Doc.validate(where, add)
		}
		switch {
		case r.Access == "":
		case r.Access != "token":
			add("%s: access must be empty or \"token\"", where)
		case r.Method != "GET" || len(PathParams(r.Path)) == 0:
			add("%s: access \"token\" is for GET routes with a path parameter (e.g. /orders/:token)", where)
		case r.Auth != "":
			add("%s: access \"token\" is for pages without sign-in; with auth \"user\" leave access out", where)
		case r.Script == "":
			add("%s: access \"token\" needs a script that looks rows up by the path parameter", where)
		}
		key := r.Method + " " + r.Path
		if seen[key] {
			add("%s: defined twice", where)
		}
		seen[key] = true
		switch {
		case (r.Template == "") == (r.Script == ""):
			add("%s: set exactly one of template or script", where)
		case r.Template != "":
			if _, ok := a.Templates[r.Template]; !ok {
				add("%s: template %q is not defined", where, r.Template)
			}
		default:
			if _, ok := a.Scripts[r.Script]; !ok {
				add("%s: script %q is not defined", where, r.Script)
			}
		}
	}
	return p
}

// ParseTemplates builds one template set containing every named template,
// so templates can include each other with {{template "name" .}}.
func (a *App) ParseTemplates() (*template.Template, error) {
	root := template.New("").Funcs(Funcs)
	names := make([]string, 0, len(a.Templates))
	for n := range a.Templates {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if n == "" {
			return nil, fmt.Errorf("a template has an empty name")
		}
		if _, err := root.New(n).Parse(a.Templates[n]); err != nil {
			return nil, fmt.Errorf("%q: %v", n, err)
		}
	}
	return root, nil
}

// ParseTemplatesWithSource is ParseTemplates for the owner's preview: every
// element carries a data-rx="<template>:<line>:<column>" attribute (see
// AnnotateSource).
func (a *App) ParseTemplatesWithSource() (*template.Template, error) {
	root := template.New("").Funcs(Funcs)
	names := make([]string, 0, len(a.Templates))
	for n := range a.Templates {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if n == "" {
			return nil, fmt.Errorf("a template has an empty name")
		}
		if _, err := root.New(n).Parse(AnnotateSource(n, a.Templates[n])); err != nil {
			return nil, fmt.Errorf("%q: %v", n, err)
		}
	}
	return root, nil
}

// noMarkTags are elements that never show on the page or cannot carry an
// attribute the picker could use.
var noMarkTags = map[string]bool{"html": true, "head": true, "meta": true, "link": true, "base": true,
	"script": true, "style": true, "title": true, "noscript": true, "template": true}

// rawTextTags hold text, not markup, so a "<" inside them is not a tag.
var rawTextTags = map[string]bool{"script": true, "style": true, "textarea": true, "title": true}

// AnnotateSource copies a template source and adds
// data-rx="<name>:<line>:<column>" to every HTML start tag, so a picked
// element points to its template and the place of its "<" there (both
// 1-based, the column in characters). The column matters because assistants
// often write a whole template on one line. Template actions, comments and the text of script, style, textarea
// and title elements are left alone. It works on the text, not on a parsed
// page, so a tag it cannot read safely (a name made by an action, say) is
// left without a mark.
func AnnotateSource(name, src string) string {
	var out strings.Builder
	out.Grow(len(src) + len(src)/4)
	attr := ` data-rx="` + html.EscapeString(name) + `:`
	line := 1
	lineStart, seen := 0, 0 // where the line of src[seen] starts
	col := func(at int) int {
		if k := strings.LastIndexByte(src[seen:at], '\n'); k >= 0 {
			lineStart = seen + k + 1
		}
		seen = at
		return utf8.RuneCountInString(src[lineStart:at]) + 1
	}
	last := 0 // src[last:] is not yet copied
	i := 0
	// skipTo moves past the first end after from (or to the end of src) and
	// counts the lines it passes.
	skipTo := func(from int, end string) int {
		j := strings.Index(src[from:], end)
		if j < 0 {
			j = len(src)
		} else {
			j += from + len(end)
		}
		line += strings.Count(src[from:j], "\n")
		return j
	}
	for i < len(src) {
		switch {
		case src[i] == '\n':
			line++
			i++
		case strings.HasPrefix(src[i:], "{{"):
			i = skipTo(i+2, "}}")
		case strings.HasPrefix(src[i:], "<!--"):
			i = skipTo(i+4, "-->")
		case src[i] == '<' && i+1 < len(src) && isLetter(src[i+1]):
			j := i + 1
			for j < len(src) && (isLetter(src[j]) || src[j] >= '0' && src[j] <= '9' || src[j] == '-') {
				j++
			}
			tag := strings.ToLower(src[i+1 : j])
			if j < len(src) && src[j] != ' ' && src[j] != '\t' && src[j] != '\n' && src[j] != '\r' && src[j] != '>' && src[j] != '/' {
				i = j // a name continued by an action or odd text
				continue
			}
			end, hasMark, lines := scanTag(src, j)
			if !noMarkTags[tag] && !hasMark {
				out.WriteString(src[last:j])
				out.WriteString(attr + strconv.Itoa(line) + ":" + strconv.Itoa(col(i)) + `"`)
				last = j
			}
			line += lines
			i = end
			if rawTextTags[tag] && !strings.HasSuffix(src[:end], "/>") {
				closing := "</" + tag
				k := strings.Index(strings.ToLower(src[end:]), closing)
				if k < 0 {
					k = len(src) - end
				}
				line += strings.Count(src[end:end+k], "\n")
				i = end + k
			}
		default:
			i++
		}
	}
	out.WriteString(src[last:])
	return out.String()
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// scanTag reads a start tag from just after its name. It returns where the
// tag ends, whether it already has a data-rx attribute, and how many line
// breaks it spans. Quoted values and actions may hold a ">".
func scanTag(src string, from int) (end int, hasMark bool, lines int) {
	i := from
	for i < len(src) {
		switch c := src[i]; {
		case strings.HasPrefix(src[i:], "{{"):
			j := strings.Index(src[i+2:], "}}")
			if j < 0 {
				return len(src), hasMark, lines + strings.Count(src[from:], "\n")
			}
			lines += strings.Count(src[i:i+2+j+2], "\n")
			i += 2 + j + 2
		case c == '"' || c == '\'':
			j := strings.IndexByte(src[i+1:], c)
			if j < 0 {
				return len(src), hasMark, lines + strings.Count(src[i:], "\n")
			}
			lines += strings.Count(src[i:i+1+j+1], "\n")
			i += 1 + j + 1
		case c == '>':
			return i + 1, hasMark, lines
		default:
			if c == '\n' {
				lines++
			}
			if (c == ' ' || c == '\t' || c == '\n' || c == '\r') && len(src)-i > 8 && strings.EqualFold(src[i+1:i+8], "data-rx") {
				hasMark = true
			}
			i++
		}
	}
	return len(src), hasMark, lines
}

// Match finds the route for a method and path and returns its path parameters.
func (a *App) Match(method, path string) (*Route, map[string]string) {
	want := splitPath(path)
	for i := range a.Routes {
		r := &a.Routes[i]
		if r.Method != method {
			continue
		}
		have := splitPath(r.Path)
		if len(have) != len(want) {
			continue
		}
		params := map[string]string{}
		ok := true
		for j, seg := range have {
			if strings.HasPrefix(seg, ":") {
				params[seg[1:]] = want[j]
			} else if seg != want[j] {
				ok = false
				break
			}
		}
		if ok {
			return r, params
		}
	}
	return nil, nil
}

// HasParams reports whether the route path contains parameters.
func (r *Route) HasParams() bool { return strings.Contains(r.Path, "/:") }

func splitPath(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// validateRefs checks ref columns: integer, pointing at a table that
// exists, with a ref_label that is one of its columns.
func (a *App) validateRefs() []string {
	var p []string
	tables := map[string]Table{}
	for _, t := range a.Tables {
		tables[t.Name] = t
	}
	for _, t := range a.Tables {
		for _, c := range t.Columns {
			if c.Ref == "" {
				if c.RefLabel != "" {
					p = append(p, fmt.Sprintf("table %q: column %q: ref_label needs ref", t.Name, c.Name))
				}
				continue
			}
			target, ok := tables[c.Ref]
			switch {
			case c.Type != "integer":
				p = append(p, fmt.Sprintf("table %q: column %q: ref is only for integer columns (they hold the row id)", t.Name, c.Name))
			case !ok:
				p = append(p, fmt.Sprintf("table %q: column %q: ref names table %q, which is not defined", t.Name, c.Name, c.Ref))
			case c.RefLabel != "" && !target.HasColumn(c.RefLabel):
				p = append(p, fmt.Sprintf("table %q: column %q: ref_label %q is not a column of %s", t.Name, c.Name, c.RefLabel, c.Ref))
			}
		}
	}
	return p
}

// HasColumn reports whether the table has a column of that name.
func (t Table) HasColumn(name string) bool {
	for _, c := range t.Columns {
		if c.Name == name {
			return true
		}
	}
	return false
}

// RefLabelColumn is the column of the referenced table shown as a row's
// name: ref_label, else its first text column, else "" (the id is shown).
func (a *App) RefLabelColumn(c Column) string {
	if c.RefLabel != "" {
		return c.RefLabel
	}
	for _, t := range a.Tables {
		if t.Name != c.Ref {
			continue
		}
		for _, tc := range t.Columns {
			if tc.Type == "text" {
				return tc.Name
			}
		}
	}
	return ""
}
