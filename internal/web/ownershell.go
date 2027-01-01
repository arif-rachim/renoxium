package web

import (
	"html/template"
	"strconv"
	"unicode"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// ownerShell is what the account pages (your apps, plan and billing,
// account, operator) show around their content: the same side navigation
// as an app's admin panel, with the account instead of the app.
type ownerShell struct {
	Title, Email, Plan, PlanName, CSRF string
	Name, Initial                      string // the person's name, and the letter in the avatar
	Verified, Operator, SingleApp      bool
	Main, Account, Help, Ops           []shellLink
	Bottom                             []bottomLink // the bar at the foot of a phone's screen
}

func planName(plan string) string {
	if plan == accounts.PlanMember {
		return "Member"
	}
	return "Free"
}

// ownerShell builds the navigation of the account pages; current is the
// href of this page.
func (s *Site) ownerShell(u accounts.User, title, current, csrf string) ownerShell {
	plan := s.accounts.Plan(u.ID)
	link := func(label, href string) shellLink {
		return shellLink{Label: label, Href: href, Current: href == current}
	}
	sh := ownerShell{Title: title, Email: u.Label(), Name: u.Name(), Initial: avatarInitial(u), Plan: plan, PlanName: planName(plan), CSRF: csrf, Verified: u.Verified,
		Main:    []shellLink{link("Your apps", "/")},
		Account: []shellLink{link("Plan and billing", "/billing"), link("Account settings", "/account")},
		Help:    []shellLink{link("Connect and help", "/connect"), link("Academy", "/academy"), link("Support", "/support")}}
	if s.SingleApp == "" && (s.waSignupOn() || s.platform.TenantHasWhatsAppData(u.ID)) {
		sh.Main = append(sh.Main, link("WhatsApp", "/account/whatsapp"))
	}
	sh.Main = append(sh.Main, link("Templates", "/templates"))
	if s.SingleApp != "" { // a self-hosted server: one app, no Renoxium service pages
		sh.Main = []shellLink{link("Your app", "/apps/"+s.SingleApp)}
		sh.Account = []shellLink{link("Account settings", "/account")}
		sh.Help = nil
		sh.SingleApp = true
		sh.Bottom = []bottomLink{{Label: "Your app", Href: "/apps/" + s.SingleApp, Icon: "home"}, {Label: "Account", Href: "/account", Icon: "user", Current: current == "/account"}}
		return sh
	}
	if u.EmailConfirmed && s.isOperator(u.Email) {
		sh.Operator = true
		wa := link("WhatsApp", "/operator/whatsapp")
		wa.Badge = s.platform.WhatsAppUnhandled()
		sh.Ops = []shellLink{link("Overview", "/operator"), link("Accounts", "/operator/accounts"), link("Apps", "/operator/apps"), wa,
			link("Resources", "/operator/resources"), link("Growth", "/operator/growth")}
	}
	sh.Bottom = []bottomLink{{Label: "Apps", Href: "/", Icon: "home", Current: current == "/"}}
	for _, l := range sh.Main {
		if l.Href == "/account/whatsapp" {
			sh.Bottom = append(sh.Bottom, bottomLink{Label: "Inbox", Href: l.Href, Icon: "chat", Current: l.Current})
		}
	}
	sh.Bottom = append(sh.Bottom, bottomLink{Label: "Templates", Href: "/templates", Icon: "grid", Current: current == "/templates"},
		bottomLink{Label: "Billing", Href: "/billing", Icon: "card", Current: current == "/billing"})
	return sh
}

// meter is one usage line on the billing page.
type meter struct {
	Label, Used, Quota, Unit string
	Pct                      int
	Warn                     bool
}

func newMeter(label string, used, quota int64, unit string) meter {
	m := meter{Label: label, Used: thousands(int(used)), Quota: thousands(int(quota)), Unit: unit}
	if quota > 0 {
		m.Pct = int(used * 100 / quota)
		if used > 0 && m.Pct == 0 {
			m.Pct = 1
		}
		if m.Pct > 100 {
			m.Pct = 100
		}
	}
	m.Warn = m.Pct >= 80
	return m
}

// planCard is one column of the plan comparison on the billing page.
type planCard struct {
	ID, Name, Price, Tagline string
	Features                 []string
}

// planCards are how an app can be paid for, as the billing page explains it.
func planCards() []planCard {
	fee, price, users := strconv.Itoa(platform.ShopFeePercent), strconv.Itoa(platform.WorkAppPriceAED), strconv.Itoa(platform.WorkAppUsers)
	return []planCard{
		{ID: "static", Name: "Simple site", Price: "Free", Tagline: "Pages and photos.",
			Features: []string{"No database, server code or sign-in", "Stays at its Renoxium address"}},
		{ID: "shop", Name: "Shop", Price: "AED 0 + " + fee + "% of card payments", Tagline: "Takes money from its customers.",
			Features: []string{"Nothing to pay when nobody pays you", "Your own domain", strconv.Itoa(platform.ShopStaff) + " staff"}},
		{ID: "work", Name: "Work app", Price: "AED " + price + " a month", Tagline: "Does not charge its customers.",
			Features: []string{"CRM, queue, staff attendance, members' portal", "Or a shop paid only in cash or by transfer", "Your own domain", users + " staff included, AED " + strconv.Itoa(platform.WorkSeatPriceAED) + " a month each one more"}},
		{ID: "enterprise", Name: "Larger businesses", Price: "By agreement", Tagline: "Many staff or branches.",
			Features: []string{"A price agreed with Renoxium", "Higher limits"}},
	}
}

// appPlanRow is one app on the billing page.
type appPlanRow struct {
	App, Label, Status string
	Ready              bool
}

func appPlanRows(p *platform.Platform, apps []platform.AppInfo) []appPlanRow {
	var out []appPlanRow
	for _, a := range apps {
		pl, err := p.AppPlan(a.App)
		if err != nil {
			continue
		}
		row := appPlanRow{App: a.App, Ready: pl.Ready}
		switch {
		case pl.Included:
			row.Label, row.Status = "Included", "covered by your agreement"
		case pl.Static:
			row.Label, row.Status = "Simple site", "free"
		case pl.Kind == platform.KindShop:
			row.Label, row.Status = "Shop", map[bool]string{true: "taking card payments", false: "connect Stripe"}[pl.StripeReady]
		case pl.Kind == platform.KindWork && pl.WorkPaid:
			row.Label, row.Status = "Work app", pl.WorkStatus
			if d := formatDate(pl.WorkPeriodEnd); d != "" {
				row.Status += " · renews " + d
			}
		case pl.Kind == platform.KindWork:
			row.Label, row.Status = "Work app", "not subscribed"
		default:
			row.Label, row.Status = "Not chosen", "choose before it goes live"
		}
		out = append(out, row)
	}
	return out
}

// billingNotices are the messages /billing shows after a redirect.
var billingNotices = map[string]string{
	"granted":     "Your membership was given to you by Renoxium, so there is no card, invoice or subscription to manage.",
	"no-customer": "There is no card or subscription on this account yet, so there is nothing to manage. Save a card above, or make an app a work app on its Plan page.",
	"unavailable": "Cards and subscriptions are not available yet. Try again later.",
}

const ownerTemplates = `
{{define "owntop"}}{{template "head" .Shell.Title}}<body class="app own">{{if .Shell.SingleApp}}{{template "nav" "single"}}{{else}}{{template "nav"}}{{end}}{{template "bnav" .Shell.Bottom}}<div class="shell">{{template "ownnav" .Shell}}<main class="appmain">{{end}}
{{define "ownnav"}}<aside class="sidenav" id="sidemenu" aria-label="Account"><div class="who"><span class="avatar" aria-hidden="true">{{.Initial}}</span><div class="id"><strong>{{or .Name .Email}}</strong>{{if .Name}}<span class="sub">{{.Email}}</span>{{end}}{{if .SingleApp}}<span class="pill plan-{{.Plan}}">{{.PlanName}} plan</span>{{else}}<a class="pill plan-{{.Plan}}" href="/billing">{{.PlanName}} plan</a>{{end}}</div></div>
<nav><h3>Workspace</h3>{{template "navlist" .Main}}<h3>Account</h3>{{template "navlist" .Account}}{{with .Help}}<h3>Help</h3>{{template "navlist" .}}{{end}}{{with .Ops}}<div class="opsgroup"><h3>Operator</h3>{{template "navlist" .}}</div>{{end}}</nav>
<form class="signout" method="post" action="/logout"><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="secondary">Sign out</button></form></aside><style>
/* Account menu: an icon for each item (drawn by CSS, so the links' own HTML stays as it is), Operator set apart, Sign out always in view. */
body.own .sidenav li a{display:flex;align-items:center;gap:10px}
body.own .sidenav li a::before{content:"";flex:none;width:18px;height:18px;background:currentColor;-webkit-mask:var(--i) center/18px no-repeat;mask:var(--i) center/18px no-repeat;opacity:.8}
body.own .sidenav li a[aria-current]::before{opacity:1}body.own .sidenav li a .navbadge{margin-inline-start:auto}
body.own .sidenav li a:is([href='/'],[href^='/apps/']){--i:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M3 10.5 12 3l9 7.5V20a1 1 0 0 1-1 1h-5v-6H9v6H4a1 1 0 0 1-1-1z'/%3E%3C/svg%3E")}
body.own .sidenav li a:is([href='/account/whatsapp'],[href='/operator/whatsapp']){--i:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M21 11.5a8.4 8.4 0 0 1-12.2 7.5L3 21l2-5.6A8.5 8.5 0 1 1 21 11.5z'/%3E%3C/svg%3E")}
body.own .sidenav li a[href='/templates']{--i:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M4 4h6v6H4zM14 4h6v6h-6zM4 14h6v6H4zM14 14h6v6h-6z'/%3E%3C/svg%3E")}
body.own .sidenav li a[href='/billing']{--i:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M3 6h18v12H3zM3 10h18M7 15h3'/%3E%3C/svg%3E")}
body.own .sidenav li a[href='/account']{--i:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4 21a8 8 0 0 1 16 0'/%3E%3C/svg%3E")}
body.own .sidenav li a[href='/connect']{--i:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M9 3v5M15 3v5M6 8h12v3a6 6 0 0 1-12 0zM12 17v4'/%3E%3C/svg%3E")}
body.own .sidenav li a[href='/academy']{--i:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M4 19.5V5a2 2 0 0 1 2-2h14v15H6a2 2 0 0 0-2 2 2 2 0 0 0 2 2h14'/%3E%3C/svg%3E")}
body.own .sidenav li a[href='/support']{--i:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM9.5 9a2.5 2.5 0 1 1 3.5 2.3c-.6.3-1 .9-1 1.7M12 17h.01'/%3E%3C/svg%3E")}
body.own .sidenav li a[href='/operator']{--i:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M3 13h8V3H3zM13 21h8V11h-8zM13 3h8v6h-8zM3 21h8v-6H3z'/%3E%3C/svg%3E")}
body.own .sidenav li a[href='/operator/accounts']{--i:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM2 21a7 7 0 0 1 14 0M16 3.5a4 4 0 0 1 0 7.5M22 21a7 7 0 0 0-4-6.3'/%3E%3C/svg%3E")}
body.own .sidenav li a[href='/operator/apps']{--i:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M12 3 3 7.5l9 4.5 9-4.5zM3 12l9 4.5 9-4.5M3 16.5 12 21l9-4.5'/%3E%3C/svg%3E")}
body.own .sidenav li a[href='/operator/resources']{--i:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M4 4h16v6H4zM4 14h16v6H4zM8 7h.01M8 17h.01'/%3E%3C/svg%3E")}
body.own .sidenav li a[href='/operator/growth']{--i:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M3 17l6-6 4 4 8-8M15 7h6v6'/%3E%3C/svg%3E")}
body.own .sidenav .opsgroup{margin-top:16px;padding:4px 0 6px;border-radius:14px;background:rgb(0 0 0 / .16);box-shadow:inset 0 0 0 1px rgb(201 162 39 / .28)}
body.own .sidenav .opsgroup h3{color:var(--gold)!important;margin-top:8px}
@media(min-width:1000px) and (min-height:600px){html:root body.own .sidenav{display:flex;flex-direction:column;overflow:hidden}
body.own .sidenav>.who{flex:none}body.own .sidenav>nav{flex:1 1 auto;min-height:0;overflow-y:auto;scrollbar-width:thin;scrollbar-color:rgb(255 255 255 / .25) transparent;margin-inline:-4px;padding-inline:4px}
html:root body.own .sidenav li a{padding:6px 12px}html:root body.own .sidenav h3{margin:12px 0 4px}html:root body.own .sidenav .who{margin-bottom:6px}
body.own .sidenav>.signout{flex:none;padding-top:10px;border-top:1px solid rgb(255 255 255 / .12);margin-top:10px}body.own .sidenav>.signout button{margin-top:0}}
/* Phones and tablets: the profile lives in the Menu, so a page starts with its title. */
@media(max-width:999px){body.own:not(.menu-open) .sidenav{display:none}
body.own.menu-open .sidenav .who{padding-bottom:14px;border-bottom:1px solid rgb(255 255 255 / .12)}
body.own.menu-open .sidenav li a{display:flex;min-height:48px;padding:10px 14px}
body.own.menu-open .sidenav li a::before{width:20px;height:20px;-webkit-mask-size:20px;mask-size:20px}
body.own.menu-open .sidenav .opsgroup{padding:4px 6px 8px;margin-top:22px}body.own.menu-open .sidenav .opsgroup h3{margin:12px 8px 6px}}
</style>

{{if .Operator}}<script>(function(){var a=document.querySelector('.sidenav a[href="/operator/whatsapp"]');if(!a)return;
function show(n){var b=a.querySelector(".navbadge");if(!n){if(b)b.remove();return}if(!b){b=document.createElement("span");b.className="navbadge";a.append(b)}b.textContent=n;b.setAttribute("aria-label",n+" new")}
function check(){if(document.hidden)return;fetch("/operator/whatsapp/count",{credentials:"same-origin",cache:"no-store"}).then(function(r){return r.ok?r.json():null}).then(function(d){if(d)show(d.unhandled)}).catch(function(){})}
setInterval(check,60000);document.addEventListener("visibilitychange",check)})()</script>{{end}}{{end}}
{{define "owncss"}}<style>
body.own .sidenav .who{display:flex;gap:10px;align-items:center}body.own .sidenav .who .id{min-width:0}
body.own .sidenav .who strong{font-size:14px;font-weight:500;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}body.own .sidenav .who .sub{display:block;font-size:12px;color:var(--muted);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.avatar{flex:none;width:38px;height:38px;border-radius:50%;display:inline-flex;align-items:center;justify-content:center;background:var(--fg);color:var(--bg);font-weight:600;text-transform:uppercase}
.pill.plan-member{background:var(--sun-soft);border-color:transparent}.pill.plan-member::before{background:var(--sun)}a.pill{text-decoration:none}
.signout button{width:100%;margin-top:22px;font-size:14px;padding:8px 12px}
@media(max-width:999px){body.own .sidenav .who .id{display:flex;gap:8px;align-items:center;flex-wrap:wrap}.signout button{width:auto;margin:10px 0 0;padding:6px 12px}}
.panel h2{font-size:16px}.panel .ph h2{margin:0}.panel p:last-child{margin-bottom:0}
.flash{display:flex;gap:10px;align-items:flex-start;border:1px solid var(--line);border-inline-start:4px solid var(--sun);background:var(--card);border-radius:10px;padding:12px 16px;margin:0 0 16px}
.flash.ok{border-inline-start-color:var(--live)}.flash.bad{border-inline-start-color:var(--bad)}
.hero{display:grid;gap:18px 28px;align-items:center}@media(min-width:760px){.hero{grid-template-columns:minmax(0,1fr) auto}}
.hero .name{font-size:30px;font-weight:600;letter-spacing:-.02em;line-height:1.15;margin:2px 0 6px}.hero .name .per{font-size:15px;font-weight:400;color:var(--muted)}
.hero .acts{display:flex;gap:8px;flex-wrap:wrap}.hero .acts button,.hero .acts .button{margin:0}
.meters{display:grid;gap:14px 28px}@media(min-width:700px){.meters{grid-template-columns:1fr 1fr}}
.meter .top{display:flex;justify-content:space-between;gap:12px;font-size:14px;margin-bottom:6px}.meter .top span:last-child{font-variant-numeric:tabular-nums;color:var(--muted);white-space:nowrap}
.meter .top b{color:var(--fg);font-weight:600}.meter .tr{height:8px;border-radius:4px;background:var(--bg);overflow:hidden}.meter .tr i{display:block;height:100%;background:var(--series);border-radius:4px}.meter.warn .tr i{background:var(--sun)}
.tiers{display:grid;gap:14px}@media(min-width:900px){.tiers{grid-template-columns:repeat(3,1fr)}}
.tier{position:relative;display:flex;flex-direction:column;background:var(--card);border:1px solid var(--line);border-radius:var(--radius);padding:18px}
.tier.popular{border-color:var(--fg);box-shadow:0 10px 30px -18px rgb(19 32 58 / .45)}.tier.current{border-color:var(--gold)}
.tier .badge{position:absolute;top:-11px;inset-inline-start:18px;font-size:12px;font-weight:500;padding:2px 10px;border-radius:999px;background:var(--fg);color:var(--bg)}.tier.current .badge{background:var(--gold);color:#fff}
.tier h3{font-size:18px;margin:0}.tier .tag{border:0;background:none;padding:0;font-size:14px;color:var(--muted);white-space:normal}
.tier .price{font-size:26px;font-weight:600;letter-spacing:-.02em;margin:8px 0 2px}.tier .price small{font-size:14px;font-weight:400;color:var(--muted)}
.tier ul{list-style:none;padding:0;margin:8px 0 12px;font-size:13.5px;display:grid;gap:3px;flex:1;align-content:start}.tier li{display:flex;gap:8px;align-items:flex-start}
.tier li::before{content:"";flex:none;width:16px;height:16px;margin-top:2px;border-radius:50%;background:var(--accent-soft) url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16'%3E%3Cpath d='M4.5 8.2l2.2 2.2 4.8-4.8' fill='none' stroke='%231e8a50' stroke-width='1.8' stroke-linecap='round' stroke-linejoin='round'/%3E%3C/svg%3E") center/16px no-repeat}
.tier form{margin:0}.tier button,.tier .button{width:100%;margin:0;text-align:center}.tier .is{display:block;text-align:center;padding:11px;border-radius:8px;background:var(--bg);color:var(--muted);font-size:15px}
.fine{font-size:13px;color:var(--muted);margin-top:14px}
.kv{display:grid;grid-template-columns:auto 1fr;gap:10px 20px;margin:0;font-size:15px}.kv dt{color:var(--muted);font-size:14px}.kv dd{margin:0;min-width:0;overflow-wrap:anywhere}
.danger-zone{border-color:color-mix(in srgb,var(--bad) 45%,var(--line))}.danger-zone h2{color:var(--bad)}
.settings-grid{display:grid;gap:16px;align-items:start}@media(min-width:1100px){.settings-grid{grid-template-columns:1fr 1fr}}.settings-grid .panel+.panel{margin-top:0}
.settings-grid label:first-of-type{margin-top:4px}.settings-grid .idtabs label{margin-top:0}html body.app .idf .help{margin:6px 0 0;max-width:none}.settings-grid button{margin-top:16px}
/* Plan and billing: one column of cards in reading order (plan, usage, agent, apps, prices); on a wide screen plan and usage sit side by side. Text never shares a row with the buttons, so it cannot be squeezed. */
.billstack{display:grid;gap:16px;align-content:start;grid-template-columns:minmax(0,1fr)}.billstack>*{margin:0!important;min-width:0}
@media(min-width:1200px){.billstack{grid-template-columns:minmax(0,1.15fr) minmax(0,1fr)}.billstack>:not(.planstat):not(.usage){grid-column:1/-1}}
.planstat .hero{display:flex;flex-direction:column;align-items:stretch;gap:14px}.planstat .hero p{max-width:68ch}.planstat .hero-acts .fine{margin-top:8px}
.billstack .usage .meters{margin-top:4px;grid-template-columns:repeat(auto-fit,minmax(240px,1fr))}body.own .bento.fill{align-items:start}.billstack .ph{flex-wrap:wrap}
/* Account settings: at most two columns on a computer, each card as tall as its content; sign-in and security first, export and delete last. */
@media(min-width:1000px){.settings-grid.bento{display:block!important;columns:2;column-gap:16px}.settings-grid.bento>*{break-inside:avoid;display:block;width:100%;margin:0 0 16px!important;grid-area:auto!important}}
.appmain .card{border-radius:var(--radius)}.appmain .card+.card,.appmain .card+.panel,.appmain .panel+.card{margin-top:16px}
</style>{{end}}`

func init() {
	template.Must(pages.Parse(ownerTemplates))
}

// avatarInitial is the first letter of the person's name, else of their
// email; a WhatsApp-only account without a name shows a person outline.
func avatarInitial(u accounts.User) string {
	for _, s := range []string{u.FirstName, u.Email} {
		for _, r := range s {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return string(unicode.ToUpper(r))
			}
		}
	}
	return "👤"
}
