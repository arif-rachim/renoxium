package web

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/applog"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// The owner's console for one app: a side navigation (a row of chips on a
// phone), a dashboard with charts, and tables that turn into cards on a
// small screen. Every list is paged in the database.

// shellLink is one entry of an app's side navigation.
type shellLink struct {
	Label, Href string
	Current     bool
	Badge       int // a count shown next to the label, e.g. new messages; 0 shows nothing
}

// appShell is what every page of an app shows around its content.
type appShell struct {
	App, Title, Status, StatusText, SiteURL string
	Demo, IsOwner                           bool
	// IsEditor: the user edits the app (not its owner). Builds: owner or
	// editor. CanPublish: the user may make a version live.
	IsEditor, Builds, CanPublish   bool
	PreviewData                    bool   // the data pages show the preview's test data
	CanPreviewData                 bool   // the app has a preview to switch its data pages to
	Here                           string // this page, to come back to after the data switch
	SingleApp                      bool   // on the owner's own server: no list of apps to go back to
	Throttle                       string // the operator's throttle notice, while it lasts
	Main, Data, Business, Settings []shellLink
	Bottom                         []bottomLink // the bar at the foot of a phone's screen
}

// bottomLink is one button of the bar at the foot of the screen on phones;
// Icon names a drawing in the "bnav" template.
type bottomLink struct {
	Label, Href, Icon string
	Current           bool
}

// setupWords mark the tables that hold the site's own texts and settings, not its
// products: they are left out of the phone's bottom bar.
var setupWords = []string{"text", "setting", "business", "faq", "testimonial", "review", "highlight", "page", "about", "hero", "banner", "contact"}

// appBottom picks the phone's bottom bar of an app: its overview, the first table
// customers fill (orders, bookings), the first table of what it sells, the
// owner's WhatsApp inbox when there is one, and Menu for the rest.
func appBottom(sh appShell, daily, offer *shellLink, inbox bool) []bottomLink {
	b := []bottomLink{{Label: "Home", Href: sh.Main[0].Href, Icon: "home", Current: sh.Main[0].Current}}
	if daily != nil {
		b = append(b, bottomLink{Label: shortLabel(daily.Label), Href: daily.Href, Icon: "bag", Current: daily.Current})
	}
	if inbox {
		b = append(b, bottomLink{Label: "Inbox", Href: "/account/whatsapp", Icon: "chat"})
	}
	if offer != nil {
		b = append(b, bottomLink{Label: shortLabel(offer.Label), Href: offer.Href, Icon: "box", Current: offer.Current})
	}
	if len(b) < 4 && len(sh.Business) > 0 {
		l := sh.Business[0]
		b = append(b, bottomLink{Label: shortLabel(l.Label), Href: l.Href, Icon: "card", Current: l.Current})
	}
	return b
}

// shortLabel fits a table's name under a bottom bar icon: "Bookings and enquiries" becomes "Bookings",
// "Services (appointments)" becomes "Services".
func shortLabel(s string) string {
	for _, cut := range []string{" (", " and ", " & ", ",", " / "} {
		if i := strings.Index(s, cut); i > 0 {
			s = s[:i]
		}
	}
	s = strings.TrimSpace(s)
	if len([]rune(s)) > 11 {
		if i := strings.IndexByte(s, ' '); i > 0 {
			s = s[:i]
		}
	}
	return s
}

// shell builds the navigation of an app; current is the href of this page.
func (s *Site) shell(r *http.Request, u accounts.User, app, title, current string, demo bool) appShell {
	sh := appShell{App: app, Title: title, Demo: demo, IsOwner: !demo && s.isOwnerOf(u, app), SingleApp: s.SingleApp != ""}
	if !demo {
		role, mayPublish := s.platform.RoleOf(callerOf(u), app)
		sh.IsEditor = role == platform.RoleEditor
		sh.Builds = sh.IsOwner || sh.IsEditor
		sh.CanPublish = sh.Builds && mayPublish
	}
	sh.PreviewData = !demo && platform.PreviewData(r.Context())
	sh.Here = r.URL.Path
	if info, err := s.platform.Info(app); err == nil {
		sh.CanPreviewData = !demo && info.PreviewVersion > 0
		sh.Status, sh.StatusText = appStatus(info)
		if info.LiveVersion > 0 || demo {
			sh.SiteURL = info.LiveURL
		}
		if demo {
			sh.Status, sh.StatusText = "plain", "Template demo, read-only"
		}
	}
	base := "/apps/" + app
	link := func(label, href string) shellLink {
		return shellLink{Label: label, Href: href, Current: href == current}
	}
	sh.Main = []shellLink{link("Overview", base)}
	var daily, offer *shellLink
	if tables, err := s.platform.TablesFor(r.Context(), app); err == nil {
		seeded := s.platform.SeededTablesFor(r.Context(), app)
		for _, t := range tables {
			l := link(tableLabel(t), base+"/t/"+t.Name)
			l.Current = strings.HasPrefix(current, l.Href+"/") || current == l.Href
			sh.Data = append(sh.Data, l)
			if dailyTable(t, seeded[t.Name]) {
				if daily == nil {
					daily = &l
				}
			} else if offer == nil && !containsAny(strings.ToLower(t.Name+" "+l.Label), setupWords) {
				offer = &l
			}
		}
	}
	if demo {
		sh.Bottom = appBottom(sh, daily, offer, false)
		return sh
	}
	if t, ok := s.platform.ThrottleOf(app); ok {
		sh.Throttle = t.Notice(s.base)
	}
	if sh.IsOwner {
		sh.Business = append(sh.Business, link("Payments", base+"/payments"))
		if s.SingleApp == "" {
			sh.Business = append(sh.Business, link("Plan", base+"/plan"))
		}
	}
	sh.Business = append(sh.Business, link("Customers", base+"/visitors"))
	if sh.IsOwner && s.SingleApp != "" { // the domain, name and deletion are the server's own on the owner's server
		sh.Settings = []shellLink{link("Notifications", base+"/notifications"), link("Members", base+"/members"), link("Activity", base+"/activity"), link("Connections", base+"/connections"), link("API", base+"/api")}
	} else if sh.IsOwner {
		sh.Settings = []shellLink{link("Notifications", base+"/notifications"), link("Members", base+"/members"), link("Activity", base+"/activity"),
			link("Domain", base+"/domain"), link("Connections", base+"/connections"), link("API", base+"/api"), link("Transfer app", base+"/transfer"), link("Rename app", base+"/rename"), link("Delete app", base+"/delete")}
	} else if sh.IsEditor {
		sh.Settings = []shellLink{link("Notifications", base+"/notifications"), link("Activity", base+"/activity")}
	}
	sh.Bottom = appBottom(sh, daily, offer, sh.IsOwner && s.SingleApp == "" && (s.waSignupOn() || s.platform.TenantHasWhatsAppData(u.ID)))
	return sh
}

func containsAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// --- pagination ---

type pageLink struct {
	Label, Href    string
	Current, Ellip bool
}

// pager describes one page of a list: "1–50 of 1,234" and the links to
// other pages, keeping every other query parameter.
type pager struct {
	Page, Pages, Total, From, To int
	Of                           string // the total, written 1,234
	Prev, Next                   string
	Links                        []pageLink
}

func newPager(r *http.Request, page, size, total int) pager {
	p := pager{Page: page, Total: total, Of: fmtInt(total), Pages: max(1, int(math.Ceil(float64(total)/float64(size))))}
	if total > 0 {
		p.From, p.To = (page-1)*size+1, min(page*size, total)
	}
	href := func(n int) string {
		q := r.URL.Query()
		q.Set("page", strconv.Itoa(n))
		return "?" + q.Encode()
	}
	if page > 1 {
		p.Prev = href(page - 1)
	}
	if page < p.Pages {
		p.Next = href(page + 1)
	}
	last := 0
	for n := 1; n <= p.Pages; n++ {
		if n == 1 || n == p.Pages || (n >= page-1 && n <= page+1) {
			if last != 0 && n > last+1 {
				p.Links = append(p.Links, pageLink{Ellip: true, Label: "…"})
			}
			p.Links = append(p.Links, pageLink{Label: strconv.Itoa(n), Href: href(n), Current: n == page})
			last = n
		}
	}
	return p
}

func pageParam(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("page"))
	return max(n, 1)
}

// --- charts ---

// bar is one day of a bar chart. Height is a percentage of the tallest.
type bar struct {
	Height float64
	Tip    string
	Today  bool
}

// chart is a daily bar chart drawn with HTML, with its axis labels and a
// table for screen readers and anyone who prefers numbers.
type chart struct {
	Title, Total, Max, Empty string
	Bars                     []bar
	Ticks                    []string // dates under the first, middle and last bar
	Rows                     [][2]string
}

func dayLabel(day string) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return t.Format("Mon 2 Jan")
}

func shortDay(day string) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return t.Format("2 Jan")
}

func newChart(title string, days []platform.DayCount, value func(platform.DayCount) float64, tip func(platform.DayCount) string,
	format func(float64) string, empty string) chart {
	c := chart{Title: title, Empty: empty}
	var top, sum float64
	for _, d := range days {
		v := value(d)
		top = max(top, v)
		sum += v
	}
	c.Total = format(sum)
	if top == 0 {
		return c
	}
	c.Max = format(top)
	for i, d := range days {
		v := value(d)
		h := v / top * 100
		if v > 0 && h < 2 {
			h = 2 // a small day stays visible
		}
		c.Bars = append(c.Bars, bar{Height: math.Round(h*10) / 10, Tip: dayLabel(d.Day) + ": " + tip(d), Today: i == len(days)-1})
		if v > 0 { // the table lists the days with something, newest first
			c.Rows = append([][2]string{{dayLabel(d.Day), tip(d)}}, c.Rows...)
		}
	}
	if n := len(days); n > 0 {
		c.Ticks = []string{shortDay(days[0].Day), shortDay(days[n/2].Day), "Today"}
	}
	return c
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmtInt(n) + " " + many
}

// fmtInt writes 12345 as 12,345.
func fmtInt(n int) string {
	s := strconv.Itoa(n)
	if n < 0 {
		return "-" + fmtInt(-n)
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func fmtMoney(cur string, v float64) string {
	whole := int(v)
	cents := int(math.Round((v - float64(whole)) * 100))
	if cents == 100 {
		whole, cents = whole+1, 0
	}
	return fmt.Sprintf("%s %s.%02d", cur, fmtInt(whole), cents)
}

// kpi is a headline figure with its change against the period before.
type kpi struct {
	Label, Value, Note, Change string
	Href                       string // the page with the detail behind the figure
	Up, Down                   bool
}

func change(now, before int) (text string, up, down bool) {
	switch {
	case before == 0 && now == 0:
		return "", false, false
	case before == 0:
		return "new", true, false
	}
	pct := int(math.Round(float64(now-before) / float64(before) * 100))
	switch {
	case pct > 0:
		return fmt.Sprintf("+%d%%", pct), true, false
	case pct < 0:
		return fmt.Sprintf("%d%%", pct), false, true
	}
	return "0%", false, false
}

// share is a row of a top list with its width relative to the first.
type share struct {
	Name  string
	Count string
	Width float64
}

func shares(list []platform.Named) []share {
	var out []share
	for i, x := range list {
		w := 100.0
		if i > 0 && list[0].Count > 0 {
			w = math.Max(3, float64(x.Count)/float64(list[0].Count)*100)
		}
		out = append(out, share{Name: x.Name, Count: fmtInt(x.Count), Width: w})
	}
	return out
}

// --- the dashboard ---

var periods = []int{7, 30, 90}

func (s *Site) adminApp(w http.ResponseWriter, r *http.Request) {
	u, app, demo, ok := s.viewer(w, r)
	if !ok {
		return
	}
	info, err := s.platform.Info(app)
	if err != nil {
		serverError(w, err)
		return
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if !slices.Contains(periods, days) {
		days = 30
	}
	ctx := r.Context()
	sh := s.shell(r, u, app, app, "/apps/"+app, demo)

	traffic := s.platform.Traffic(app, days)
	currency, sales, _ := s.platform.SalesDaily(ctx, app, days)
	signups, _ := s.platform.SignupsDaily(ctx, app, days)
	var salesSum float64
	var salesCount, signupSum int
	for _, d := range sales {
		salesSum += d.Value
		salesCount += d.Count
	}
	for _, d := range signups {
		signupSum += d.Count
	}
	_, customers, _ := s.platform.Visitors(ctx, app, "", 1)
	vc, vu, vd := change(traffic.Visitors, traffic.PrevVis)
	pc, pu, pd := change(traffic.Views, traffic.PrevViews)
	// Each figure and chart opens the page with its detail: traffic on the
	// "Traffic and payments" tab, sales on Payments, sign-ups on Customers.
	trafficHref := fmt.Sprintf("/apps/%s/sales?days=%d", sh.App, days)
	salesHref, customersHref := trafficHref, ""
	if !sh.Demo {
		customersHref = "/apps/" + sh.App + "/visitors"
		if sh.IsOwner {
			salesHref = "/apps/" + sh.App + "/payments"
		}
	}
	kpis := []kpi{
		{Label: "Visitors", Value: fmtInt(traffic.Visitors), Note: "People who opened your site", Change: vc, Up: vu, Down: vd, Href: trafficHref},
		{Label: "Page views", Value: fmtInt(traffic.Views), Note: "Pages they opened in all", Change: pc, Up: pu, Down: pd, Href: trafficHref},
		{Label: "Card sales", Value: fmtMoney(currency, salesSum), Note: plural(salesCount, "payment", "payments") + " by card", Href: salesHref},
		{Label: "New customer accounts", Value: fmtInt(signupSum), Note: fmtInt(customers) + " signed up in all", Href: customersHref},
	}
	visitorsChart := newChart("Visitors per day", traffic.Days,
		func(d platform.DayCount) float64 { return float64(d.Count) },
		func(d platform.DayCount) string {
			return plural(d.Count, "visitor", "visitors") + ", " + plural(d.Views, "page view", "page views")
		},
		func(v float64) string { return fmtInt(int(v)) },
		"No visits yet. Share your site's address on Instagram, WhatsApp or Google Business to bring people in.")
	salesChart := newChart("Card sales per day", sales,
		func(d platform.DayCount) float64 { return d.Value },
		func(d platform.DayCount) string {
			return fmtMoney(currency, d.Value) + " from " + plural(d.Count, "payment", "payments")
		},
		func(v float64) string { return fmtMoney(currency, v) },
		"No card payments in this period. Cash-on-delivery orders are in your orders table.")

	stats, _ := s.platform.TableStats(ctx, app)
	tables, _ := s.platform.Tables(app)
	seeded := s.platform.SeededTablesFor(ctx, app)
	type tile struct {
		Label, Href, Rows, Week string
	}
	// The tables are split in two: what customers send in (orders,
	// bookings), checked every day, and what the owner set up (products,
	// prices, texts), changed now and then.
	var work, content []tile
	for i, t := range tables {
		ti := tile{Label: tableLabel(t), Href: "/apps/" + app + "/t/" + t.Name}
		daily := dailyTable(t, seeded[t.Name])
		if i < len(stats) {
			ti.Rows = plural(stats[i].Rows, "row", "rows")
			if daily && stats[i].Week > 0 {
				ti.Week = "+" + fmtInt(stats[i].Week) + " new this week"
			}
		}
		if daily {
			work = append(work, ti)
		} else {
			content = append(content, ti)
		}
	}
	agent := s.agentCard(u, app, demo, sh.IsOwner)
	var recent []platform.Payment
	if sh.IsOwner {
		recent, _, _ = s.platform.PaymentsPage(ctx, app, "", 1)
		if len(recent) > 5 {
			recent = recent[:5]
		}
	}
	var problems []applog.Event
	if !demo {
		problems, _ = s.platform.Logs(app, applog.Filter{Stage: platform.Live, Level: "error", Limit: recentErrors})
	}
	periodLinks := []shellLink{}
	for _, p := range periods {
		periodLinks = append(periodLinks, shellLink{Label: fmt.Sprintf("%d days", p), Href: fmt.Sprintf("?days=%d", p), Current: p == days})
	}
	// The overview is three pages: visitors, sales, and data and status.
	tab, base := "visitors", "/apps/"+sh.App
	switch {
	case strings.HasSuffix(r.URL.Path, "/sales"):
		tab = "sales"
	case strings.HasSuffix(r.URL.Path, "/status"):
		tab = "status"
	}
	dq := fmt.Sprintf("?days=%d", days)
	tabs := []shellLink{{Label: "Overview", Href: base + dq, Current: tab == "visitors"}, {Label: "Traffic and payments", Href: base + "/sales" + dq, Current: tab == "sales"},
		{Label: "Status", Href: base + "/status", Current: tab == "status"}}
	// Right after "Use this template" the page says what to do next.
	welcome := ""
	if ex := r.URL.Query().Get("new"); ex != "" && sh.IsOwner && tab == "visitors" {
		if title, ok := galleryInfo(ex); ok {
			welcome = title
		}
	}
	render(w, http.StatusOK, "admin_app", map[string]any{
		"Tab": tab, "Tabs": tabs, "Welcome": welcome,
		"Shell": sh, "Info": info, "Days": days, "Periods": periodLinks, "KPIs": kpis,
		"VisitorsChart": visitorsChart, "SalesChart": salesChart, "TrafficHref": trafficHref, "SalesHref": salesHref,
		"Pages": shares(traffic.Pages), "Sources": shares(traffic.Sources),
		"Work": work, "Content": content, "Agent": agent, "Recent": recent, "Problems": plainProblems(problems),
		"MCPURL": s.platform.LiveMCPURL(app), "Jobs": plainJobs(s.platform.JobStates(app)),
		"Example": strings.TrimPrefix(app, platform.DemoPrefix),
	})
}

// dailyTable tells the tables customers fill (orders, bookings, enquiries)
// from the ones the owner sets up (products, prices, texts): by name first,
// then by whether the app gives the table starting rows.
func dailyTable(t appdef.Table, seeded bool) bool {
	if t.Calendar != nil {
		return true
	}
	name := strings.ToLower(t.Name)
	// Set-up words first: "delivery_areas" is a price list, not deliveries.
	for _, c := range []string{"text", "testimonial", "review", "highlight", "faq", "staff", "team", "setting", "business", "product", "service", "price", "zone", "area", "slot", "tier", "class", "course", "program", "coach"} {
		if strings.Contains(name, c) {
			return false
		}
	}
	for _, w := range []string{"order", "booking", "appointment", "reservation", "lead", "enquir", "inquir", "request", "ticket", "deliver", "job", "enrol", "subscri", "checkin", "message", "payment", "quote", "trial", "attendance", "signup", "registration", "application", "rsvp"} {
		if strings.Contains(name, w) {
			return true
		}
	}
	return !seeded
}

// agentView is the WhatsApp agent's box on the overview.
type agentView struct {
	State   string // "demo", "on", "off", "none" or "soon"
	Number  string
	Replies int
	Href    string
}

// agentCard says whether a WhatsApp agent answers for this app, so the
// owner sees it beside the orders it brings in.
func (s *Site) agentCard(u accounts.User, app string, demo, owner bool) *agentView {
	if demo {
		return &agentView{State: "demo", Href: "/pricing#agent"}
	}
	if !owner {
		return nil
	}
	accs, _ := s.platform.WhatsAppAccounts(u.ID)
	for _, a := range accs {
		if s.platform.WhatsAppStoreApp(u.ID, a.ID) != app {
			continue
		}
		v := &agentView{State: "off", Number: a.DisplayNumber, Href: "/account/whatsapp"}
		if a.AgentEnabled {
			v.State = "on"
			v.Replies, _ = s.platform.AgentRunsToday(u.ID)
		}
		return v
	}
	if len(accs) > 0 || s.platform.WhatsAppSignupOn() {
		return &agentView{State: "none", Href: "/account/whatsapp/agent"}
	}
	return &agentView{State: "soon", Href: "/pricing#agent"}
}

// --- tables ---

type column struct {
	Name, Label, Type string
	SortHref, SortDir string // the link that sorts by this column, and "asc"/"desc" when it is the sort
	Shown             bool
}

// cell is one value of a row as the list shows it.
type cell struct {
	Label, Text, Image, Pill string
	Full                     string // the whole value when Text is cut short, for a tooltip
	Title                    bool   // the row's name in the card view
}

type listRow struct {
	ID    int64
	Cells []cell
	Name  string // what the row is called in a question such as "Delete Oud Gift Set?": its title cell, or #id
	Test  bool   // the assistant's test row, in preview data
}

// defaultColumns picks what a table shows before the owner chooses: up to
// five columns, skipping long text, JSON and links to other rows (*_id),
// which read badly in a row, with a name-like column first: on a phone it
// becomes the title of the row's card.
func defaultColumns(cols []string, types map[string]string, refs map[string]bool) []string {
	var out []string
	for _, c := range cols {
		if t := types[c]; t == "json" || longText(c) || (strings.HasSuffix(c, "_id") && !refs[c]) { // a ref shows a name
			continue
		}
		if out = append(out, c); len(out) == 5 {
			break
		}
	}
	for i, c := range out {
		if nameLike(c) {
			copy(out[1:i+1], out[:i])
			out[0] = c
			break
		}
	}
	return out
}

func nameLike(col string) bool {
	for _, w := range []string{"name", "title", "reference", "subject", "code"} {
		if strings.Contains(col, w) {
			return true
		}
	}
	return false
}

func (s *Site) adminList(w http.ResponseWriter, r *http.Request) {
	u, app, demo, ok := s.viewer(w, r)
	if !ok {
		return
	}
	table := r.PathValue("table")
	t, err := s.table(r.Context(), app, table)
	if err != nil {
		notFound(w, err)
		return
	}
	qv := r.URL.Query()
	if picked := qv["c"]; len(picked) > 0 {
		// The column picker sends one c per column; keep them as one cols= so every link carries the choice.
		qv.Del("c")
		qv.Del("page")
		qv.Set("cols", strings.Join(picked, ","))
		// An absolute path: Go resolves "?..." against the parent directory.
		http.Redirect(w, r, r.URL.Path+"?"+qv.Encode(), http.StatusSeeOther)
		return
	}
	q := platform.ListQuery{Search: qv.Get("q"), Page: pageParam(r), Sort: qv.Get("sort"), Asc: qv.Get("dir") == "asc"}
	q.PageSize, _ = strconv.Atoi(qv.Get("size"))
	if !slices.Contains(platform.PageSizes, q.PageSize) {
		q.PageSize = platform.AdminPageSize
	}
	rows, total, err := s.platform.AdminQuery(r.Context(), app, table, q)
	if err != nil {
		serverError(w, err)
		return
	}
	types := map[string]string{"id": "integer", "created_at": "datetime"}
	labels := map[string]string{"id": "#", "created_at": "Created"}
	options := map[string]bool{}
	var names []string
	for _, c := range t.Columns {
		types[c.Name], labels[c.Name] = c.Type, columnLabel(c)
		options[c.Name] = len(c.Options) > 0
		names = append(names, c.Name)
	}
	// The columns to show: the owner's choice (cols=a,b) or the default.
	var shown []string
	if raw := qv.Get("cols"); raw != "" {
		for _, c := range strings.Split(raw, ",") {
			if _, ok := types[c]; ok && c != "id" && !slices.Contains(shown, c) {
				shown = append(shown, c)
			}
		}
	}
	if len(shown) == 0 {
		refs := map[string]bool{}
		for _, c := range t.Columns {
			refs[c.Name] = c.Ref != ""
		}
		shown = append(defaultColumns(names, types, refs), "created_at")
	}
	sortHref := func(col string) (string, string) {
		v := r.URL.Query()
		v.Del("page")
		v.Set("sort", col)
		dir := ""
		if q.Sort == col || (q.Sort == "" && col == "id") {
			dir = "desc"
			if q.Asc {
				dir = "asc"
			}
		}
		if dir == "desc" {
			v.Set("dir", "asc")
		} else {
			v.Del("dir")
		}
		return "?" + v.Encode(), dir
	}
	var cols []column
	idHref, idDir := sortHref("id")
	cols = append(cols, column{Name: "id", Label: "#", SortHref: idHref, SortDir: idDir, Shown: true})
	for _, c := range shown {
		h, d := sortHref(c)
		cols = append(cols, column{Name: c, Label: labels[c], Type: types[c], SortHref: h, SortDir: d, Shown: true})
	}
	var choices []column
	for _, c := range append(slices.Clone(names), "created_at") {
		choices = append(choices, column{Name: c, Label: labels[c], Shown: slices.Contains(shown, c)})
	}
	isOwner := !demo && s.isOwnerOf(u, app)
	liveURL := ""
	if info, err := s.platform.Info(app); err == nil {
		liveURL = info.LiveURL
	}
	var tests map[int64]bool
	if platform.PreviewData(r.Context()) {
		tests = s.platform.TestRowIDs(app, table)
	}
	// A ref column shows the other table's row by name, not its id.
	refNames := map[string]map[int64]string{}
	for _, c := range t.Columns {
		if c.Ref == "" {
			continue
		}
		if choices, err := s.platform.RefChoices(r.Context(), app, c); err == nil {
			names := map[int64]string{}
			for _, ch := range choices {
				names[ch.ID] = ch.Label
			}
			refNames[c.Name] = names
		}
	}
	var list []listRow
	for _, row := range rows {
		lr := listRow{ID: row["id"].(int64)}
		lr.Test = tests[lr.ID]
		for i, c := range cols[1:] {
			ce := cell{Label: c.Label, Title: i == 0}
			switch types[c.Name] {
			case "file":
				name := s.privateFileName(r.Context(), app, row[c.Name])
				if !isOwner && name != "" && name != "(file deleted)" {
					name = "Document" // staff do not see visitors' documents, not even their names
				}
				ce.Text = short(name)
			case "image":
				if v, _ := row[c.Name].(string); v != "" {
					ce.Image = liveURL + v + "?w=96"
				}
			default:
				full := display(row[c.Name], types[c.Name])
				if names := refNames[c.Name]; names != nil && row[c.Name] != nil {
					if n, ok := names[toID(row[c.Name])]; ok {
						full = n
					}
				}
				text := short(full)
				if text != full {
					ce.Full = strings.Join(strings.Fields(full), " ")
				}
				if (options[c.Name] || types[c.Name] == "boolean") && text != "" {
					ce.Pill = text
				} else {
					ce.Text = text
				}
			}
			lr.Cells = append(lr.Cells, ce)
		}
		lr.Name = "#" + strconv.FormatInt(lr.ID, 10)
		if len(lr.Cells) > 0 && lr.Cells[0].Text != "" {
			lr.Name = lr.Cells[0].Text
		}
		list = append(list, lr)
	}
	keep := url.Values{}
	for _, k := range []string{"q", "sort", "dir", "size"} {
		if v := qv.Get(k); v != "" {
			keep.Set(k, v)
		}
	}
	sh := s.shell(r, u, app, tableLabel(t), "/apps/"+app+"/t/"+table, demo)
	render(w, http.StatusOK, "admin_list", map[string]any{
		"Shell": sh, "App": app, "Table": table, "Label": tableLabel(t), "Columns": cols, "Rows": list, "Choices": choices,
		"Query": q.Search, "Total": total, "Pager": newPager(r, q.Page, q.PageSize, total), "Size": q.PageSize, "Sizes": platform.PageSizes,
		"Keep": keep, "ColsParam": qv.Get("cols"),
		"HasCalendar": t.Calendar != nil, "Notice": s.hookNotice(r, app), "Demo": demo, "CSRF": s.csrfToken(w, r),
	})
}

func (s *Site) adminVisitors(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.member(w, r)
	if !ok {
		return
	}
	page := pageParam(r)
	q := r.URL.Query().Get("q")
	list, total, err := s.platform.Visitors(r.Context(), app, q, page)
	if err != nil {
		serverError(w, err)
		return
	}
	render(w, http.StatusOK, "admin_visitors", map[string]any{
		"Shell": s.shell(r, u, app, "Customers", "/apps/"+app+"/visitors", false),
		"App":   app, "Visitors": list, "Total": total, "Query": q, "Pager": newPager(r, page, platform.AdminPageSize, total), "CSRF": s.csrfToken(w, r),
	})
}

func toID(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	}
	return 0
}
