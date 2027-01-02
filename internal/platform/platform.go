// Package platform is the Renoxium engine: it stores apps and their versions,
// builds the preview and live stages, and knows which app a host belongs to.
package platform

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/applog"
	"github.com/arif-rachim/renoxium/internal/cloudflare"
	"github.com/arif-rachim/renoxium/internal/email"
	"github.com/arif-rachim/renoxium/internal/files"
	"github.com/arif-rachim/renoxium/internal/llm"
	"github.com/arif-rachim/renoxium/internal/sandbox"
	"github.com/arif-rachim/renoxium/internal/stripe"
	"github.com/arif-rachim/renoxium/internal/tenantdb"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// Stage names.
const (
	Live    = "live"
	Preview = "preview"
)

// Config locates data and describes how apps are reached from outside.
type Config struct {
	DataDir      string // where platform.db and per-app files live
	AppsDomain   string // apps are served on <name>.<AppsDomain>
	PublicScheme string // "https" in production
	PublicPort   string // e.g. ":8080" in development, "" in production
	// ScriptsPerApp caps how many scripts of one app run at the same time,
	// so one app cannot occupy every script worker. Default 2.
	ScriptsPerApp int
	// ScriptsPerOwner caps the scripts of all apps of one account. Default
	// ScriptsPerApp. Keep it below the number of script workers.
	ScriptsPerOwner int
	// Mailer sends visitor emails (confirmation, password reset) from live.
	Mailer email.Sender
	// TrustedIPHeader carries the visitor address behind a local tunnel.
	TrustedIPHeader string
	// Cloudflare sets up custom domains (Cloudflare for SaaS) on the apps
	// zone; CustomDomainTarget is the fallback origin owners point a CNAME at.
	Cloudflare         *cloudflare.Client
	CustomDomainTarget string
	// LookupTXT finds a name's TXT records, to check that a custom domain
	// belongs to the account adding it. Nil uses LookupTXT("").
	LookupTXT func(ctx context.Context, name string) ([]string, error)
	// Stripe takes payments for live apps on their owners' Stripe
	// accounts. Nil turns live checkout off; previews always simulate it.
	Stripe *stripe.Client
	// ZiinaFeeAccount is Renoxium's own Ziina account, where the fee on
	// Ziina payments of shops is moved: its ziiname or account id. Empty:
	// fees are recorded, not moved.
	ZiinaFeeAccount string
	// ZiinaBaseURL replaces Ziina's API address. Tests only.
	ZiinaBaseURL string
	// WhatsApp sends sign-in codes from live. Nil turns phone sign-in off
	// on live; preview always offers it, with codes in the app log.
	WhatsApp whatsapp.Sender
	// WhatsAppNotices sends notify.owner notices to owners who confirmed a
	// number. Nil turns that off.
	WhatsAppNotices whatsapp.Notifier
	// FetchTransport replaces http.fetch's own transport, which refuses
	// private addresses. Tests only.
	FetchTransport http.RoundTripper
	// SelfHosted is set when one app runs on its owner's own server: payments
	// go to the Stripe key's own account (stripe.DirectAccount), without
	// Connect and without a platform fee.
	SelfHosted bool
	// WorkSeats is set when extra staff members of a work app can be paid
	// for (WorkSeatPriceAED each); without it a work app has WorkAppUsers.
	WorkSeats bool
	// LicenceKey signs the licence an export from a paid account carries,
	// which lets it run on its owner's server (internal/licence). Nil: exports
	// carry none.
	LicenceKey ed25519.PrivateKey

	// OwnerPlan returns an account's plan: "free", "member" (a card saved)
	// or "granted" (a member by agreement with Renoxium). On free and member
	// accounts each app is a static site, a shop (a cut of card payments) or
	// a work app (a subscription); a free account may have AppsPerPlan
	// "free" apps, a member MaxAppsPerOwner. Nil means no plans: nothing is
	// limited.
	OwnerPlan func(ownerID string) string
	// OwnerEmail returns an app owner's verified email address, used as the
	// reply-to address of visitor emails. ok is false when there is none.
	OwnerEmail func(ownerID string) (address string, ok bool)
	// OwnerConfirmed reports whether an owner's account is confirmed (by
	// email or WhatsApp), which publishing needs. Nil: OwnerEmail decides.
	OwnerConfirmed func(ownerID string) bool
	// Daily caps messages that cost money or sender reputation. Each send
	// is also limited per visitor address and per recipient. Zero fields
	// take the defaults in DefaultDaily.
	Daily DailyLimits
	// SiteURL is the public origin of the Renoxium site, e.g.
	// https://renoxium.com, where owners open their private previews.
	SiteURL string
	// PreviewKey signs preview access. When set, previews are private:
	// only a browser that opened a link from the owner's dashboard sees
	// them. Empty leaves previews open (development and tests).
	PreviewKey []byte
	// Chromium is the path of a Chromium or Chrome binary for screenshots
	// of previews (screenshot_preview). Empty turns screenshots off.
	Chromium string
	// ChromiumNoSandbox allows a Chromium started by this process to run
	// without its own sandbox (always needed as root). Only for tests and
	// development machines: the browser renders pages written by app
	// owners, in a process that holds every app's data.
	ChromiumNoSandbox bool
	// Agent answers customers on WhatsApp numbers connected to the agent.
	// Nil: the agent stays silent (messages are still stored).
	Agent llm.Model
	// AgentBilling turns on the agent's plans (waplan.go): each account's
	// replies are limited by its trial or plan. False (no Stripe prices for
	// the plans): the agent is not limited by plan.
	AgentBilling bool
	// AgentDailyCap caps one tenant's agent replies a day (Dubai time);
	// zero means DefaultAgentDailyCap.
	AgentDailyCap int
	// ContactPerHour and ContactPerDay cap the agent replies one customer
	// can trigger (WA_CONTACT_PER_HOUR, WA_CONTACT_PER_DAY); zero means 20
	// and 60. Past them messages are stored and nothing is sent.
	ContactPerHour, ContactPerDay int
	// AgentGlobalDailyCap caps agent replies a day over all tenants
	// (WA_AGENT_GLOBAL_DAILY_CAP); zero means DefaultAgentGlobalDailyCap.
	AgentGlobalDailyCap int
	// WhatsAppAgentTenant is Renoxium's own account (tenant zero), whose
	// operator is told about messages the agent does not answer.
	WhatsAppAgentTenant string
	// WhatsAppBaseURL replaces Meta's Graph API address for the WhatsApp
	// agent's messages (WHATSAPP_API_BASE, or a test server). Empty:
	// https://graph.facebook.com.
	WhatsAppBaseURL string
	// WhatsAppSignInNumberID is the phone number ID that sends sign-in codes
	// (WHATSAPP_PHONE_NUMBER_ID). When Meta flags it, its agent is paused.
	WhatsAppSignInNumberID string
	// HumanIdle is how long a conversation the owner took over stays with
	// them without owner activity before the agent answers again
	// (WA_HUMAN_IDLE). Zero: DefaultHumanIdle.
	HumanIdle time.Duration
	// WhatsAppRetention is how long WhatsApp messages are kept
	// (WA_RETENTION). Zero: DefaultWhatsAppRetention (12 months).
	WhatsAppRetention time.Duration
	// OwnerNotify tells a tenant (an account) that a WhatsApp conversation
	// needs them, by email. Nil: nobody is told.
	OwnerNotify func(ctx context.Context, tenantID, subject, text string)
	// WhatsAppOnboarding finishes Embedded Signup when a merchant connects
	// their own number (WHATSAPP_APP_ID, WHATSAPP_APP_SECRET and
	// WHATSAPP_ES_CONFIG_ID). Nil: merchants cannot connect numbers.
	WhatsAppOnboarding *whatsapp.Onboarding
	// ChromiumSocket is the unix socket of the screenshot helper
	// (renoxium shot-helper), which runs Chromium as a user of its own.
	// When set, Chromium is never started in this process.
	ChromiumSocket string
}

// DailyLimits caps messages sent per day, per app and over all apps.
type DailyLimits struct {
	EmailsPerApp, Emails, WhatsAppPerApp, WhatsApp int
}

// DefaultDaily are the limits used for zero fields of Config.Daily.
var DefaultDaily = DailyLimits{EmailsPerApp: 300, Emails: 3000, WhatsAppPerApp: 100, WhatsApp: 1000}

// Platform is safe for concurrent use.
type Platform struct {
	cfg Config
	db  *sql.DB
	// rdb reads platform.db on several connections (WAL lets readers run
	// beside the one writer), for the lookups on every request path: Info,
	// Definition and Resolve. It never writes, so nothing waits on it.
	rdb   *sql.DB
	sb    sandbox.Sandbox
	files *files.Store

	change appLocks // serialises ApplyChange, Publish, rename and delete per app

	mu     sync.Mutex
	stages map[string]*stage
	logs   map[string]*applog.Log
	bg     sync.WaitGroup // work that continues after a request is answered
	hosts  sync.Map       // host -> hostEntry
	owners sync.Map       // app -> owner
	lapsed sync.Map       // app -> lapsedState (see planLapsed)
	// liveHosts maps an app to its active custom domain.
	liveHosts sync.Map
	errors    errorCounter
	jobs      jobCache
	live      liveHub
	intake    map[string]*window
	slots     map[string]chan struct{} // per-app script concurrency
	limits    map[string]*window       // visitor sign-in rate limits
	rids      map[string]*ridEntry     // request IDs of served pages

	suspendedAt time.Time       // when suspended was last read
	suspended   map[string]bool // apps taken offline

	adminNotices sync.Map // app + "\x00" + email -> failed on_admin_change notice

	sitemaps sitemapCache  // public pages per stage (seo.go)
	demoBox  demoInbox     // messages template demos would have sent (demo.go)
	traffic  trafficBuffer // visits counted in memory until the next write (traffic.go)
	demoURLs sync.Map      // "app/file" -> address of a demo photo already uploaded (demodata.go)

	funnelSeen sync.Map // owner + "\x00" + kind -> first event already recorded (growth.go)

	apiKeys apiKeyState // checked API keys (apikeys.go)

	waVisitorNumber atomic.Value // string: Renoxium's number for "Continue with WhatsApp" (wavisitor.go)

	waQueue      waQueue          // WhatsApp agent job handlers (waqueue.go)
	waBreaker    agentBreaker     // pauses model calls after failures (wareply.go)
	waCount      waCounters       // recent webhook events for the monitor (wahealth.go)
	waAgentOffMu sync.Mutex       // guards waAgentOff
	waAgentOff   WhatsAppAgentOff // what a connected number does with its agent off

	shots    chan struct{} // browsers running for screenshots (screenshot.go)
	testJars sync.Map      // app + "\x00" + session -> *testJar, test_request cookie jars (testsession.go)

	meter           meter                       // resources used per app stage and hour (meter.go)
	throttles       atomic.Pointer[throttleSet] // operator throttles (throttle.go)
	throttleLoading atomic.Bool
}

type stage struct {
	app     string
	name    string
	version int
	def     *appdef.App
	tmpl    *template.Template
	// srcTmpl is tmpl with a data-rx source mark on every element. Only the
	// preview of an app has it, and only the owner's browser is served from
	// it (see markSource).
	srcTmpl *template.Template
	db      *tenantdb.DB
	admin   *sql.DB // platform access to rx_ tables; never given to scripts
	// used is when loadStage last handed the stage out (unix seconds),
	// written under Platform.mu; EvictIdleStages closes stages unused for long.
	used int64
}

type hostEntry struct{ app, stage string }

// AppInfo describes an app to the building agent.
type AppInfo struct {
	App            string `json:"app"`
	LiveVersion    int    `json:"live_version" jsonschema:"version currently served on live_url; 0 means not published yet"`
	PreviewVersion int    `json:"preview_version" jsonschema:"version currently served on preview_url; 0 means nothing applied yet"`
	LiveURL        string `json:"live_url"`
	PreviewURL     string `json:"preview_url" jsonschema:"the link to give the user: it opens the private preview for the owner signed in to Renoxium; add a page path to open that page, e.g. <preview_url>/queue. Never give the preview's own address (<app>--preview...): it answers 403 to a browser that did not come through this link"`
}

// Check is the result of rendering one route during ApplyChange.
type Check struct {
	Route    string   `json:"route"`
	Path     string   `json:"path,omitempty" jsonschema:"the path rendered, with its parameters filled from the first row of the matching table"`
	As       string   `json:"as,omitempty" jsonschema:"who the page was rendered for, for routes that need a signed-in visitor"`
	Status   int      `json:"status"`
	Error    string   `json:"error,omitempty" jsonschema:"template or script error, with the template name and line"`
	Warnings []string `json:"warnings,omitempty" jsonschema:"problems in a page that rendered, such as <no value> from a missing template key"`
	Note     string   `json:"note,omitempty"`
}

// ApplyResult reports what ApplyChange did.
type ApplyResult struct {
	OK         bool     `json:"ok" jsonschema:"false when the definition was rejected; see problems"`
	Problems   []string `json:"problems,omitempty" jsonschema:"why the definition was rejected; fix these and call apply_change again"`
	Version    int      `json:"version,omitempty"`
	PreviewURL string   `json:"preview_url,omitempty"`
	Migrations []string `json:"migrations,omitempty" jsonschema:"schema changes applied to the preview database"`
	Fixed      []string `json:"fixed,omitempty" jsonschema:"mistakes in the definition the platform repaired as it saved it"`
	Warnings   []string `json:"warnings,omitempty" jsonschema:"parts of the definition saved as written that will not work for visitors, although the checks pass; fix them before telling the user the feature works"`
	Removed    []string `json:"removed,omitempty" jsonschema:"what the version before had and this one does not (routes, templates, scripts, element ids, form targets, script functions); lines starting with \"behaviour changed:\" come first and mean a script lost logic it had (helpers it no longer defines or calls, tables it no longer reads); if the user did not ask for that, put it back, else tell them"`
	Note       string   `json:"note,omitempty"`
	SignInNote string   `json:"sign_in_note,omitempty" jsonschema:"set by the change that turns on visitor sign-in: how the owner tests it on the preview"`
	// PublicData lists what a signed-out visitor can see.
	PublicData     []PublicRead `json:"public_data,omitempty" jsonschema:"pages anyone can open without signing in that show rows of these tables; tell the owner what a stranger will see before publishing"`
	PublicDataNote string       `json:"public_data_note,omitempty"`
	// LinkPages lists the pages marked access token that look rows up by their link.
	LinkPages     []PublicRead `json:"link_pages,omitempty" jsonschema:"pages without sign-in marked access token whose script looks rows up by the link's path parameter (by): reached by link only, not listed in public_data"`
	LinkPagesNote string       `json:"link_pages_note,omitempty"`
	// PreviewData says what the rebuild did to data people added on the preview.
	PreviewData   string         `json:"preview_data,omitempty" jsonschema:"what this change did to the preview's data: which rows were kept, took new seed values or are gone; nothing beyond what it says was kept"`
	PreviewTables []PreviewTable `json:"preview_tables,omitempty" jsonschema:"per table of the preview's data: rows kept, reset to seed values and dropped by this change"`
	Checks        []Check        `json:"checks,omitempty" jsonschema:"result of rendering every GET route on preview: parameters filled from preview rows, signed-in routes as a visitor"`
	// OwnerActions are steps only the owner can take before http.fetch works.
	OwnerActions []string `json:"owner_actions,omitempty" jsonschema:"steps only the owner can take, signed in to Renoxium (allow hosts, enter API keys, turn on test calls for the preview). Tell the user all of them now, in this reply, each with its full link, before testing or saying the feature works"`
}

// PublishResult reports what Publish did.
type PublishResult struct {
	LiveVersion int      `json:"live_version"`
	LiveURL     string   `json:"live_url"`
	Migrations  []string `json:"migrations,omitempty" jsonschema:"schema changes applied to the live database"`
	Notes       []string `json:"notes,omitempty" jsonschema:"what the publish changed on the live site beyond the version: staff rows for trying the app out removed, card payments switched off until the owner can charge; tell the owner"`
}

var (
	appNameRE = regexp.MustCompile(`^[a-z][a-z0-9-]{1,38}[a-z0-9]$`)
	reserved  = map[string]bool{}
	// ErrNotFound is returned for an unknown app or version.
	ErrNotFound = errors.New("not found")
)

// Names nobody may use for an app: platform words, and words that make a
// phishing page on <name>.renoxium.app look official. "customers" is the
// Cloudflare for SaaS fallback origin (customers.renoxium.app) that every
// custom domain's CNAME points to: an app with that name would receive them.
func init() {
	for _, n := range strings.Fields(`www api mcp admin app apps preview renoxium mail email smtp imap pop ftp ns ns1 ns2 dns cdn static assets
		files status help support docs blog billing pay payment payments invoice account accounts login signin signup auth oauth sso
		secure security verify verification password reset update wallet bank banking dashboard console root system official
		google gmail apple icloud microsoft outlook office paypal stripe facebook meta instagram whatsapp telegram amazon netflix
		chatgpt openai claude anthropic cloudflare github customers`) {
		reserved[n] = true
	}
}

// NameHold is how long a deleted app's name can only be taken again by the
// account that had it.
const NameHold = 90 * 24 * time.Hour

// Quotas per account and per app. There is no billing yet, so these keep
// one account from filling the server's disk.
const (
	MaxAppsPerOwner = 50
	keepVersions    = 50 // older versions are deleted, except the live one
	keepBackups     = 3  // publish backups kept per app
	MaxFilesPerApp  = 2000
)

// New opens (or creates) the platform under cfg.DataDir.
func New(cfg Config, sb sandbox.Sandbox) (*Platform, error) {
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "apps"), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(cfg.DataDir, "platform.db")+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS apps (name TEXT PRIMARY KEY, created_at TEXT NOT NULL,
			live_version INTEGER NOT NULL DEFAULT 0, preview_version INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE IF NOT EXISTS versions (app TEXT NOT NULL, n INTEGER NOT NULL, definition TEXT NOT NULL,
			created_at TEXT NOT NULL, PRIMARY KEY (app, n))`,
		`CREATE TABLE IF NOT EXISTS domains (host TEXT PRIMARY KEY, app TEXT NOT NULL, stage TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS blobs (hash TEXT PRIMARY KEY, size INTEGER NOT NULL, content_type TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS app_files (app TEXT NOT NULL, hash TEXT NOT NULL REFERENCES blobs(hash), created_at TEXT NOT NULL,
			PRIMARY KEY (app, hash))`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, err
		}
	}
	// Apps created before accounts existed have no owner and are reachable by nobody.
	if _, err := db.Exec(`ALTER TABLE apps ADD COLUMN owner TEXT NOT NULL DEFAULT ''`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, err
	}
	// 1 once a stored photo has been made to fit (see FitStoredPhotos).
	if _, err := db.Exec(`ALTER TABLE blobs ADD COLUMN fitted INTEGER NOT NULL DEFAULT 0`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, err
	}
	// Until this time preview makes real http.fetch calls (see fetch.go).
	if _, err := db.Exec(`ALTER TABLE apps ADD COLUMN preview_fetch_until INTEGER NOT NULL DEFAULT 0`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, err
	}
	// How an app is paid for (see appplan.go).
	for _, col := range []string{`plan_kind TEXT NOT NULL DEFAULT ''`, `work_sub TEXT NOT NULL DEFAULT ''`,
		`work_status TEXT NOT NULL DEFAULT ''`, `work_period_end INTEGER NOT NULL DEFAULT 0`, `work_seats INTEGER NOT NULL DEFAULT 0`,
		`work_grace_until INTEGER NOT NULL DEFAULT 0`} {
		if _, err := db.Exec(`ALTER TABLE apps ADD COLUMN ` + col); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			db.Close()
			return nil, err
		}
	}
	// Who saved each version (see Actor): their account and label.
	for _, col := range []string{`author TEXT NOT NULL DEFAULT ''`, `author_label TEXT NOT NULL DEFAULT ''`} {
		if _, err := db.Exec(`ALTER TABLE versions ADD COLUMN ` + col); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			db.Close()
			return nil, err
		}
	}
	// 1 while a publish has switched card payments off until the app can charge (see golive.go).
	if _, err := db.Exec(`ALTER TABLE apps ADD COLUMN card_paused INTEGER NOT NULL DEFAULT 0`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, err
	}
	// A non-empty reason takes the app offline (see Suspend).
	if _, err := db.Exec(`ALTER TABLE apps ADD COLUMN suspended TEXT NOT NULL DEFAULT ''`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, err
	}
	store, err := files.Open(filepath.Join(cfg.DataDir, "files"))
	if err != nil {
		db.Close()
		return nil, err
	}
	if cfg.ScriptsPerApp <= 0 {
		cfg.ScriptsPerApp = 2
	}
	for _, f := range []struct {
		v *int
		d int
	}{{&cfg.Daily.EmailsPerApp, DefaultDaily.EmailsPerApp}, {&cfg.Daily.Emails, DefaultDaily.Emails},
		{&cfg.Daily.WhatsAppPerApp, DefaultDaily.WhatsAppPerApp}, {&cfg.Daily.WhatsApp, DefaultDaily.WhatsApp}} {
		if *f.v <= 0 {
			*f.v = f.d
		}
	}
	if cfg.ScriptsPerOwner <= 0 {
		cfg.ScriptsPerOwner = cfg.ScriptsPerApp
	}
	rdb, err := sql.Open("sqlite", "file:"+filepath.Join(cfg.DataDir, "platform.db")+"?_pragma=busy_timeout(5000)&_pragma=query_only(1)")
	if err != nil {
		db.Close()
		return nil, err
	}
	rdb.SetMaxOpenConns(4)
	pl := &Platform{cfg: cfg, db: db, rdb: rdb, sb: sb, files: store,
		stages: map[string]*stage{}, logs: map[string]*applog.Log{}, intake: map[string]*window{}, slots: map[string]chan struct{}{}, limits: map[string]*window{}, rids: map[string]*ridEntry{}, shots: make(chan struct{}, shotsAtOnce)}
	if err := pl.ensureDomainTable(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureStaffTable(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureMembersTable(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureAuditTable(); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(transferSchema); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureAbuseTable(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureWhatsAppInbox(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureUsageTable(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureFairUseTable(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureAlertTable(); err != nil {
		db.Close()
		return nil, err
	}
	pl.live.init(cfg.PreviewKey)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS released_names (name TEXT PRIMARY KEY, owner TEXT NOT NULL, released_at INTEGER NOT NULL)`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(renameSchema); err != nil {
		return nil, err
	}
	if err := pl.initPreviewEdits(); err != nil {
		return nil, err
	}
	if err := pl.initPicks(); err != nil {
		return nil, err
	}
	if err := pl.initTestRows(); err != nil {
		return nil, err
	}
	if err := pl.initOwnerRows(); err != nil {
		return nil, err
	}
	if err := pl.initOwnerChanges(); err != nil {
		return nil, err
	}
	if err := pl.initPreviewBase(); err != nil {
		return nil, err
	}
	if err := pl.ensureVisitorWASignIn(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureLimitTable(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureAPIKeyTable(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureFetchTables(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureJobTable(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureZiinaTables(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensurePaymentTables(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensurePrivateFileTable(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureTrafficTables(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureGrowthTables(); err != nil {
		db.Close()
		return nil, err
	}
	if err := pl.ensureMeterTables(); err != nil {
		db.Close()
		return nil, err
	}
	for _, ensure := range []func() error{pl.ensureWhatsAppAccounts, pl.ensureWhatsAppConversations, pl.ensureWhatsAppJobs, pl.ensureWhatsAppAgentTables, pl.ensureWhatsAppStore, pl.ensureContactNotes, pl.ensureAgentPlanTable} {
		if err := ensure(); err != nil {
			db.Close()
			return nil, err
		}
	}
	pl.HandleWhatsAppJobs("reply", pl.whatsAppReply)
	return pl, nil
}

// Close releases every open database.
func (p *Platform) Close() {
	p.bg.Wait()
	p.flushTraffic()
	p.flushMeter(true)
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, st := range p.stages {
		st.db.Close()
		st.admin.Close()
	}
	for _, l := range p.logs {
		l.Close()
	}
	p.rdb.Close()
	p.db.Close()
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

func (p *Platform) appDir(app string) string { return filepath.Join(p.cfg.DataDir, "apps", app) }

func (p *Platform) dbPath(app, stageName string) string {
	return filepath.Join(p.appDir(app), stageName+".db")
}

func (p *Platform) host(app, stageName string) string {
	if stageName == Preview && !p.IsDemo(app) { // a demo's preview has the plain address
		return app + "--preview." + p.cfg.AppsDomain
	}
	return app + "." + p.cfg.AppsDomain
}

// previewURL is where people open a preview: the owner's dashboard link
// when previews are private, else the preview host itself.
func (p *Platform) previewURL(app string) string {
	if len(p.cfg.PreviewKey) > 0 && !p.IsDemo(app) {
		return p.cfg.SiteURL + "/apps/" + app + "/preview"
	}
	return p.URL(app, Preview)
}

// previewPageURL is previewURL for one page of the preview (path with an
// optional query): through the owner's dashboard when previews are private,
// since the preview's own address answers 403 to a browser without access.
func (p *Platform) previewPageURL(app, path string) string {
	if path == "" || path == "/" {
		return p.previewURL(app)
	}
	return p.previewURL(app) + path
}

// URL is the public address of an app stage.
func (p *Platform) URL(app, stageName string) string {
	if stageName == Live {
		if h, ok := p.liveHosts.Load(app); ok {
			return "https://" + h.(string) // an active custom domain is the main address
		}
	}
	return p.cfg.PublicScheme + "://" + p.host(app, stageName) + p.cfg.PublicPort
}

// CreateApp registers a new, empty app owned by owner, and its two hosts.
func (p *Platform) CreateApp(owner, name string) (AppInfo, error) {
	if owner == "" {
		return AppInfo{}, errors.New("an app needs an owner")
	}
	if !appNameRE.MatchString(name) || strings.Contains(name, "--") {
		return AppInfo{}, fmt.Errorf("app name %q is not allowed: use 3-40 characters, lowercase letters, digits and single hyphens, starting with a letter", name)
	}
	if reserved[name] || strings.HasPrefix(name, DemoPrefix) {
		return AppInfo{}, fmt.Errorf("app name %q is reserved; choose a name that includes the business name", name)
	}
	if LookalikeName(name) {
		return AppInfo{}, errLookalike(name)
	}
	var count int
	if err := p.db.QueryRow(`SELECT count(*) FROM apps WHERE owner = ?`, owner).Scan(&count); err != nil {
		return AppInfo{}, err
	}
	if err := p.appLimitError(owner, count); err != nil {
		return AppInfo{}, err
	}
	if err := os.MkdirAll(p.appDir(name), 0o755); err != nil {
		return AppInfo{}, err
	}
	tx, err := p.db.Begin()
	if err != nil {
		return AppInfo{}, err
	}
	defer tx.Rollback()
	// A deleted app's name stays with its last owner for a while: its
	// address is in customers' bookmarks, search results and old emails, and
	// must not start serving someone else's pages overnight.
	// So do the old addresses of a renamed app while they redirect.
	if held := p.heldBy(tx, name); held != "" && held != owner {
		return AppInfo{}, fmt.Errorf("app name %q is already taken", name)
	}
	// Its owner taking the name back ends the redirects from it.
	tx.Exec(`DELETE FROM host_redirects WHERE host IN (?, ?, ?, ?)`, p.host(name, Live), p.host(name, Preview), p.idHost(name, Live), p.idHost(name, Preview))
	if _, err := tx.Exec(`INSERT INTO apps (name, created_at, owner) VALUES (?, ?, ?)`, name, now(), owner); err != nil {
		var mine int
		tx.QueryRow(`SELECT count(*) FROM apps WHERE name = ? AND owner = ?`, name, owner).Scan(&mine)
		if mine > 0 {
			return AppInfo{}, fmt.Errorf("you already have an app called %q: ask the user whether to change that app (edit_app) or create a new one under another name", name)
		}
		return AppInfo{}, fmt.Errorf("app name %q is already taken", name)
	}
	for _, s := range []string{Live, Preview} {
		if _, err := tx.Exec(`INSERT INTO domains (host, app, stage) VALUES (?, ?, ?)`, p.host(name, s), name, s); err != nil {
			return AppInfo{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return AppInfo{}, err
	}
	p.funnel(owner, FunnelApp, name, "")
	return p.Info(name)
}

// CheckOwner returns ErrNotFound unless user owns app, so apps of other
// users are indistinguishable from apps that do not exist.
func (p *Platform) CheckOwner(user, app string) error {
	var owner string
	err := p.db.QueryRow(`SELECT owner FROM apps WHERE name = ?`, app).Scan(&owner)
	if err != nil || owner == "" || owner != user {
		return fmt.Errorf("app %q: %w", app, ErrNotFound)
	}
	return nil
}

// Apps lists the apps owned by user.
func (p *Platform) Apps(user string) ([]AppInfo, error) {
	rows, err := p.db.Query(`SELECT name FROM apps WHERE owner = ? AND owner != '' ORDER BY name`, user)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, n)
	}
	rows.Close()
	out := []AppInfo{}
	for _, n := range names {
		info, err := p.Info(n)
		if err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, nil
}

// Info returns the current state of an app.
func (p *Platform) Info(name string) (AppInfo, error) {
	info := AppInfo{App: name, LiveURL: p.URL(name, Live), PreviewURL: p.previewURL(name)}
	err := p.rdb.QueryRow(`SELECT live_version, preview_version FROM apps WHERE name = ?`, name).
		Scan(&info.LiveVersion, &info.PreviewVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return info, fmt.Errorf("app %q: %w", name, ErrNotFound)
	}
	return info, err
}

// Definition returns a stored version of an app; version 0 means the newest.
func (p *Platform) Definition(name string, version int) (*appdef.App, int, error) {
	var raw string
	var n int
	var err error
	if version == 0 {
		err = p.rdb.QueryRow(`SELECT n, definition FROM versions WHERE app = ? ORDER BY n DESC LIMIT 1`, name).Scan(&n, &raw)
	} else {
		err = p.rdb.QueryRow(`SELECT n, definition FROM versions WHERE app = ? AND n = ?`, name, version).Scan(&n, &raw)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, fmt.Errorf("app %q version %d: %w", name, version, ErrNotFound)
	}
	if err != nil {
		return nil, 0, err
	}
	var def appdef.App
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		return nil, 0, err
	}
	return &def, n, nil
}

// ApplyChange validates a definition, stores it as a new version and
// migrates the preview's data to it, keeping its rows (previewcarry.go).
// Live is not touched.
func (p *Platform) ApplyChange(ctx context.Context, name string, def *appdef.App) (ApplyResult, error) {
	if _, err := p.Info(name); err != nil {
		return ApplyResult{}, err
	}
	// Columns keep the type and constraints their data has (said in warnings).
	before, _, _ := p.Definition(name, 0)
	schemaKept := keepColumnSchema(before, def)
	fixed, styleProblems := def.FixStyleSlots()
	problems := append(append(append(def.Validate(), styleProblems...), p.checkScripts(def)...), credentialFieldProblems(def)...)
	raw, err := json.Marshal(def)
	if err != nil {
		return ApplyResult{}, err
	}
	if len(raw) > appdef.MaxSize {
		problems = append(problems, fmt.Sprintf("definition is %d bytes; the limit is %d", len(raw), appdef.MaxSize))
	}
	if len(problems) > 0 {
		return ApplyResult{Problems: problems}, nil
	}

	defer p.change.lock(name)()
	prev, _, _ := p.Definition(name, 0)  // to tell which templates this change touches
	emptySeeds := emptySeedWarnings(def) // before the preview is seeded from def

	// Build the preview database first; a failed migration leaves no new version.
	migrations, carry, problem, err := p.rebuildPreview(name, def)
	if err != nil {
		return ApplyResult{}, err
	}
	if problem != "" {
		return ApplyResult{Problems: []string{problem}}, nil
	}

	var n int
	tx, err := p.db.Begin()
	if err != nil {
		return ApplyResult{}, err
	}
	defer tx.Rollback()
	if err := tx.QueryRow(`SELECT coalesce(max(n), 0) + 1 FROM versions WHERE app = ?`, name).Scan(&n); err != nil {
		return ApplyResult{}, err
	}
	actor, hasActor := ActorOf(ctx)
	if _, err := tx.Exec(`INSERT INTO versions (app, n, definition, created_at, author, author_label) VALUES (?, ?, ?, ?, ?, ?)`,
		name, n, string(raw), now(), actor.UserID, actor.Label); err != nil {
		return ApplyResult{}, err
	}
	if _, err := tx.Exec(`UPDATE apps SET preview_version = ? WHERE name = ?`, n, name); err != nil {
		return ApplyResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return ApplyResult{}, err
	}

	p.db.Exec(`DELETE FROM versions WHERE app = ? AND n <= ? AND n != (SELECT live_version FROM apps WHERE name = ?)`, name, n-keepVersions, name)
	if hasActor {
		p.RecordActivity(name, Caller{UserID: actor.UserID}, actor.Label, actor.Channel, "version.saved", fmt.Sprintf("version %d", n))
	}
	res := ApplyResult{OK: true, Version: n, PreviewURL: p.previewURL(name), Migrations: migrations, Fixed: fixed,
		Warnings: append(append(append(schemaKept, p.browserFetchWarnings(name, def)...), emptySeeds...), brandWarnings(name, def)...)}
	st, err := p.loadStage(name, Preview)
	if err != nil {
		return res, err
	}
	if !carry.Carried {
		p.reapplyOwnerChanges(ctx, name, &carry) // before the checks, which then see the preview as people left it
	}
	var seen map[string]bool
	res.Checks, seen = p.checkRoutesSeen(ctx, st, def)
	res.Warnings = append(res.Warnings, unusedTemplateWarnings(prev, def, seen)...)
	res.Warnings = append(res.Warnings, p.browserChecks(ctx, st, prev, def)...)
	res.Removed = removedParts(prev, def)
	res.Warnings = append(res.Warnings, scriptWarnings(prev, def)...)
	res.Warnings = append(res.Warnings, codeWarnings(prev, def)...)
	for _, route := range unlinkedRoutes(prev, def) {
		w := route + " is not linked from any page: visitors cannot reach it. Link it from the page it belongs to (an <a href> or a form)"
		placed := false
		for i := range res.Checks {
			if res.Checks[i].Route == route {
				res.Checks[i].Warnings, placed = append(res.Checks[i].Warnings, w), true
				break
			}
		}
		if !placed {
			res.Warnings = append(res.Warnings, w)
		}
	}
	if usesSignIn(def) && !usesSignIn(prev) {
		res.SignInNote = SignInNote
	}
	res.PreviewData, res.PreviewTables = carry.Sentence(), carry.Tables
	res.PublicData, res.LinkPages = pageReads(def)
	if len(res.PublicData) > 0 {
		res.PublicDataNote = PublicReadsNote
	}
	if len(res.LinkPages) > 0 {
		res.LinkPagesNote = LinkReadsNote
	}
	for _, problem := range checkSitemap(ctx, st) {
		res.Checks = append(res.Checks, Check{Route: "GET " + SitemapPath, Status: http.StatusInternalServerError, Error: problem})
	}
	if hosts, secrets, err := p.Connections(name); err == nil {
		link := p.cfg.SiteURL + "/apps/" + name + "/connections"
		for _, h := range hosts {
			if !h.Allowed {
				res.OwnerActions = append(res.OwnerActions, "allow "+h.Host+" at "+link)
			}
		}
		for _, s := range secrets {
			if !s.Set || s.Mismatch {
				res.OwnerActions = append(res.OwnerActions, "enter "+s.Name+" at "+link)
			}
		}
		// The preview makes no real calls until the owner turns them on, as
		// a second step after allowing: say both now, not one failure at a time.
		if len(hosts) > 0 && !p.PreviewFetchOn(name) {
			res.OwnerActions = append(res.OwnerActions, "to test these calls on the preview, turn on test calls for 2 hours at "+link+
				" (after allowing the hosts); until then http.fetch fails on the preview")
		}
	}
	return res, nil
}

// rebuildPreview brings an app's preview data to def. A preview that has
// data keeps it (carryPreview); a template demo, a preview with no data yet
// and the first change after a publish build it anew from a copy of live
// data (or an empty database before the first publish) migrated to def,
// seed rows included. problem explains a failed migration. The caller holds
// the app's change lock.
func (p *Platform) rebuildPreview(name string, def *appdef.App) (migrations []string, carry PreviewCarry, problem string, err error) {
	prevDef, published := p.keptPreview(name)
	if prevDef != nil {
		return p.carryPreview(name, prevDef, def)
	}
	carry.SincePublish = published
	p.dropStage(name, Preview)
	carry.UnsavedEdits = len(p.UnsavedPreviewChanges(name))
	p.db.QueryRow(`SELECT count(*) FROM test_rows WHERE app = ? AND tbl != ?`, name, visitorsTable).Scan(&carry.TestRowsGone)
	p.DiscardPreviewChanges(name) // the preview's own edits go with its data
	p.forgetTestRows(name)
	p.dropTestSessions(name)
	// Preview uploads belong to the throwaway preview data; they are never
	// copied to or from live.
	if err := p.dropPrivateFiles(name, Preview); err != nil {
		return nil, carry, "", err
	}
	prev := p.dbPath(name, Preview)
	// People testing the preview (the owner signed in as a salesman, test
	// visitors) stay signed in across the change: their accounts and
	// sessions are carried to the new preview data. The platform's own
	// check visitors are not.
	// A template demo is public and shared: its reset signs everyone out.
	var visitors []tenantdb.Visitor
	if !p.IsDemo(name) {
		visitors, _ = tenantdb.SaveVisitors(prev, func(email string) bool {
			return strings.HasPrefix(email, "check-") && strings.HasSuffix(email, "@example.com")
		})
	}
	var owned []tenantdb.SavedRow
	if !p.IsDemo(name) {
		owned = p.savedOwnerRows(name, prev)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		os.Remove(prev + suffix)
	}
	if _, err := os.Stat(p.dbPath(name, Live)); err == nil {
		carry.FromLive = true
		if err := tenantdb.Snapshot(p.dbPath(name, Live), prev); err != nil {
			return nil, carry, "", fmt.Errorf("copy live data to preview: %w", err)
		}
	}
	migrations, err = tenantdb.Migrate(prev, def.Tables, def.Seed)
	if err != nil {
		return nil, carry, "database migration failed on preview: " + err.Error(), nil
	}
	if carry.FromLive {
		p.previewCardsOn(name, prev, def)
	}
	if err := tenantdb.RestoreVisitors(prev, visitors); err != nil {
		slog.Warn("keep preview visitors", "app", name, "err", err) // they sign in again
	}
	p.restoreOwnerRows(name, prev, owned, &carry)
	carry.Tables = freshTables(prev, def, carry.FromLive)
	p.setPreviewBase(name)
	return migrations, carry, "", nil
}

// Publish makes a stored version live. version 0 means the current preview
// version. The live database is backed up, then migrated additively.
func (p *Platform) Publish(name string, version int) (PublishResult, error) {
	return p.PublishWithoutSeed(name, version, nil)
}

// PublishWithoutSeed publishes like Publish, but the tables named in
// skipSeed get the schema without their seed rows on live. Seed rows only
// ever go into tables the publish creates, so live rows are never touched;
// the preview keeps its rows.
func (p *Platform) PublishWithoutSeed(name string, version int, skipSeed []string) (PublishResult, error) {
	info, err := p.Info(name)
	if err != nil {
		return PublishResult{}, err
	}
	if version == 0 {
		version = info.PreviewVersion
	}
	if version == 0 {
		return PublishResult{}, errors.New("nothing to publish: call apply_change first")
	}
	def, _, err := p.Definition(name, version)
	if err != nil {
		return PublishResult{}, err
	}
	if err := p.ownerVerified(name); err != nil {
		return PublishResult{}, err
	}
	if p.isSuspended(name) {
		return PublishResult{}, errors.New("this app is suspended")
	}
	if pl := p.planFor(name, def); !pl.Ready {
		return PublishResult{}, errors.New(pl.Problem)
	}

	defer p.change.lock(name)()

	live := p.dbPath(name, Live)
	if _, err := os.Stat(live); err == nil {
		backup := filepath.Join(p.appDir(name), fmt.Sprintf("backup-before-v%d.db", version))
		if err := tenantdb.Snapshot(live, backup); err != nil {
			return PublishResult{}, fmt.Errorf("backup live data: %w", err)
		}
		p.pruneBackups(name)
	}
	// "Anyone signed in" staff rows are for trying the app out: never live.
	seed, _ := seedWithoutWildcards(def, def.Seed)
	if len(skipSeed) > 0 {
		kept := make(map[string][]map[string]any, len(seed))
		for t, rows := range seed {
			if !slices.Contains(skipSeed, t) {
				kept[t] = rows
			}
		}
		seed = kept
	}
	migrations, err := tenantdb.Migrate(live, def.Tables, seed)
	if err != nil {
		return PublishResult{}, fmt.Errorf("database migration failed; live was not changed: %w", err)
	}
	if _, err := p.db.Exec(`UPDATE apps SET live_version = ? WHERE name = ?`, version, name); err != nil {
		return PublishResult{}, err
	}
	p.dropStage(name, Live)
	notes := p.afterPublish(name, def)
	p.funnel(p.ownerOf(name), FunnelPublish, name, guessTemplate(def))
	return PublishResult{LiveVersion: version, LiveURL: p.URL(name, Live), Migrations: migrations, Notes: notes}, nil
}

// Logs returns events for an app.
func (p *Platform) Logs(name string, f applog.Filter) ([]applog.Event, error) {
	if _, err := p.Info(name); err != nil {
		return nil, err
	}
	l, err := p.log(name)
	if err != nil {
		return nil, err
	}
	events, err := l.Query(f)
	p.localTimes(name, events)
	return events, err
}

// localTimes fills each event's local_time in the app's time zone.
func (p *Platform) localTimes(app string, events []applog.Event) {
	if len(events) == 0 {
		return
	}
	loc := p.appLocation(app)
	for i := range events {
		if t, err := time.Parse(time.RFC3339Nano, events[i].Time); err == nil {
			events[i].LocalTime = t.In(loc).Format("2006-01-02 15:04:05 -07:00") + " " + loc.String()
		}
	}
}

// appLocation is the app's time zone: its scheduled jobs' time zone, else a
// time zone in its settings row (a column named timezone or time_zone),
// else Asia/Dubai, where the platform's apps are. Logs are kept in UTC;
// an assistant told "20:01 UTC" said "UAE time".
func (p *Platform) appLocation(app string) *time.Location {
	name := "Asia/Dubai"
	if def, _, err := p.Definition(app, 0); err == nil && def != nil {
		name = zoneOf(def)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		loc, _ = time.LoadLocation("Asia/Dubai")
	}
	return loc
}

// zoneOf is the name of a definition's time zone, as appLocation reads it;
// scripts get it for dates.*.
func zoneOf(def *appdef.App) string {
	name := "Asia/Dubai"
	if def == nil {
		return name
	}
	if def.Brand != nil && len(def.Seed[def.Brand.Table]) > 0 {
		for _, k := range []string{"timezone", "time_zone"} {
			if v, ok := def.Seed[def.Brand.Table][0][k].(string); ok && v != "" {
				name = v
			}
		}
	}
	for _, j := range def.Jobs {
		if j.Timezone != "" {
			name = j.Timezone
			break
		}
	}
	return name
}

func (p *Platform) log(app string) (*applog.Log, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if l := p.logs[app]; l != nil {
		return l, nil
	}
	l, err := applog.Open(filepath.Join(p.appDir(app), "logs.db"))
	if err != nil {
		return nil, err
	}
	p.logs[app] = l
	return l, nil
}

func (p *Platform) event(st *stage, source, level, rid, msg string) {
	l, err := p.log(st.app)
	if err != nil {
		return
	}
	l.Add(applog.Event{Stage: st.name, Version: st.version, Source: source, Level: level, RequestID: rid, Message: msg})
	if level == "error" && st.name == Live && source != "browser" {
		p.errors.note(st.app, msg)
	}
}

// Resolve finds the app and stage served on a request host. Hosts are looked
// up in the domains table, so custom domains only need a row there.
func (p *Platform) Resolve(hostport string) (app, stageName string, ok bool) {
	host := strings.ToLower(hostport)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if e, hit := p.hosts.Load(host); hit {
		he := e.(hostEntry)
		return he.app, he.stage, true
	}
	var he hostEntry
	if err := p.rdb.QueryRow(`SELECT app, stage FROM domains WHERE host = ?`, host).Scan(&he.app, &he.stage); err != nil {
		return "", "", false
	}
	p.hosts.Store(host, he)
	return he.app, he.stage, true
}

// loadStage returns the running stage of an app, or nil if that stage has no
// version yet.
func (p *Platform) loadStage(app, stageName string) (*stage, error) {
	key := app + "/" + stageName
	p.mu.Lock()
	defer p.mu.Unlock()
	if st := p.stages[key]; st != nil {
		st.used = time.Now().Unix()
		return st, nil
	}
	info, err := p.Info(app)
	if err != nil {
		return nil, err
	}
	version := info.LiveVersion
	if stageName == Preview {
		version = info.PreviewVersion
	}
	if version == 0 {
		return nil, nil
	}
	def, _, err := p.Definition(app, version)
	if err != nil {
		return nil, err
	}
	tmpl, err := def.ParseTemplates()
	if err != nil {
		return nil, err
	}
	if err := tenantdb.EnsurePlatformTables(p.dbPath(app, stageName)); err != nil {
		return nil, err
	}
	admin, err := tenantdb.OpenAdmin(p.dbPath(app, stageName))
	if err != nil {
		return nil, err
	}
	db, err := tenantdb.Open(p.dbPath(app, stageName))
	if err != nil {
		admin.Close()
		return nil, err
	}
	st := &stage{app: app, name: stageName, version: version, def: def, tmpl: tmpl, db: db, admin: admin, used: time.Now().Unix()}
	if stageName == Preview && !p.IsDemo(app) {
		// A failure leaves the preview working, only without marks.
		if src, err := def.ParseTemplatesWithSource(); err == nil {
			st.srcTmpl = src
		}
	}
	p.stages[key] = st
	return st, nil
}

func (p *Platform) dropStage(app, stageName string) {
	key := app + "/" + stageName
	p.mu.Lock()
	defer p.mu.Unlock()
	if st := p.stages[key]; st != nil {
		st.db.Close()
		st.admin.Close()
		delete(p.stages, key)
	}
}

// pruneBackups keeps the newest keepBackups publish backups of an app.
func (p *Platform) pruneBackups(app string) {
	paths, _ := filepath.Glob(filepath.Join(p.appDir(app), "backup-before-v*.db"))
	type backup struct {
		path string
		mod  time.Time
	}
	var list []backup
	for _, path := range paths {
		if fi, err := os.Stat(path); err == nil {
			list = append(list, backup{path, fi.ModTime()})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mod.After(list[j].mod) })
	for i := keepBackups; i < len(list); i++ {
		os.Remove(list[i].path)
	}
}

// Note writes an informational line to an app's live log.
func (p *Platform) Note(app, msg string) {
	if l, err := p.log(app); err == nil {
		l.Add(applog.Event{Stage: Live, Source: "admin", Level: "info", Message: msg})
	}
}
