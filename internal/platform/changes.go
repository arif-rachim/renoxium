package platform

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

var (
	idAttrRE     = regexp.MustCompile(`\bid\s*=\s*["']([A-Za-z][\w-]*)["']`)
	formActionRE = regexp.MustCompile(`<form\b[^>]*\baction\s*=\s*["']([^"'{}]+)["']`)
	jsFuncRE     = regexp.MustCompile(`\bfunction\s+([A-Za-z_$][\w$]*)\s*\(`)
)

// removedParts lists what def no longer has that prev had: routes,
// templates, scripts, elements with an id, form targets and script
// functions. A change meant to add something can drop working features
// (barakah-distribution's v11 lost the map, the km and "Optimize route"):
// the list lets the assistant see it and tell the owner.
func removedParts(prev, def *appdef.App) []string {
	if prev == nil {
		return nil
	}
	out := removedFeatures(prev, def)
	routes := map[string]bool{}
	for _, r := range def.Routes {
		routes[r.Method+" "+r.Path] = true
	}
	for _, r := range prev.Routes {
		if !routes[r.Method+" "+r.Path] {
			out = append(out, "route "+r.Method+" "+r.Path)
		}
	}
	for _, kind := range []struct {
		name      string
		old, next map[string]string
	}{{"template", prev.Templates, def.Templates}, {"script", prev.Scripts, def.Scripts}, {"lib", prev.Lib, def.Lib}} {
		for _, name := range sortedKeys(kind.old) {
			if _, ok := kind.next[name]; !ok {
				out = append(out, kind.name+" "+name)
			}
		}
	}
	all := func(m map[string]string) string {
		var b strings.Builder
		for _, k := range sortedKeys(m) {
			b.WriteString(m[k])
			b.WriteString("\n")
		}
		return b.String()
	}
	oldT, newT := all(prev.Templates), all(def.Templates)
	oldCode, newCode := oldT+all(prev.Scripts)+all(prev.Lib), newT+all(def.Scripts)+all(def.Lib)
	for _, f := range []struct {
		what string
		re   *regexp.Regexp
		old  string
		new  string
	}{
		{"element id", idAttrRE, oldT, newT},
		{"form sent to", formActionRE, oldT, newT},
		{"script function", jsFuncRE, oldCode, newCode},
	} {
		have := map[string]bool{}
		for _, m := range f.re.FindAllStringSubmatch(f.new, -1) {
			have[m[1]] = true
		}
		seen := map[string]bool{}
		var gone []string
		for _, m := range f.re.FindAllStringSubmatch(f.old, -1) {
			if !have[m[1]] && !seen[m[1]] {
				seen[m[1]] = true
				gone = append(gone, m[1])
			}
		}
		sort.Strings(gone)
		if len(gone) > 12 {
			gone = append(gone[:12], fmt.Sprintf("and %d more", len(gone)-12))
		}
		if len(gone) > 0 {
			out = append(out, f.what+" "+strings.Join(gone, ", "))
		}
	}
	return out
}

// changedParts lists what def added or changed since prev.
func changedParts(prev, def *appdef.App) []string {
	var out []string
	for _, kind := range []struct {
		name      string
		old, next map[string]string
	}{{"template", nil, def.Templates}, {"script", nil, def.Scripts}, {"lib", nil, def.Lib}} {
		var old map[string]string
		if prev != nil {
			switch kind.name {
			case "template":
				old = prev.Templates
			case "script":
				old = prev.Scripts
			case "lib":
				old = prev.Lib
			}
		}
		for _, name := range sortedKeys(kind.next) {
			if src, ok := old[name]; !ok {
				out = append(out, "added "+kind.name+" "+name)
			} else if src != kind.next[name] {
				out = append(out, "changed "+kind.name+" "+name)
			}
		}
	}
	routes := map[string]bool{}
	if prev != nil {
		for _, r := range prev.Routes {
			routes[r.Method+" "+r.Path] = true
		}
	}
	for _, r := range def.Routes {
		if !routes[r.Method+" "+r.Path] {
			out = append(out, "added route "+r.Method+" "+r.Path)
		}
	}
	if prev == nil || fmt.Sprint(prev.Tables) != fmt.Sprint(def.Tables) {
		out = append(out, "tables")
	}
	if prev == nil || fmt.Sprint(prev.Seed) != fmt.Sprint(def.Seed) {
		out = append(out, "seed rows")
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ChangeSummary is what the newest version saved, compared with the one
// before: after a broken turn ("Error in message stream" in the chat), the
// next turn sees what was stored.
type ChangeSummary struct {
	Version int      `json:"version"`
	SavedAt string   `json:"saved_at" jsonschema:"UTC"`
	Changed []string `json:"changed,omitempty" jsonschema:"what this version added or changed"`
	Removed []string `json:"removed,omitempty" jsonschema:"what the version before had and this one does not"`
}

// LastChange summarises the app's newest version; nil before the first.
func (p *Platform) LastChange(app string) *ChangeSummary {
	def, n, err := p.Definition(app, 0)
	if err != nil || def == nil || n == 0 {
		return nil
	}
	var prev *appdef.App
	if n > 1 {
		prev, _, _ = p.Definition(app, n-1)
	}
	out := &ChangeSummary{Version: n, Changed: changedParts(prev, def), Removed: removedParts(prev, def)}
	p.db.QueryRow(`SELECT created_at FROM versions WHERE app = ? AND n = ?`, app, n).Scan(&out.SavedAt)
	return out
}

// keepColumnSchema puts back the type, required and unique of existing
// columns that def changed: the preview and live databases only ever add
// columns, so such a change would be stored in the definition while the
// data keeps the old one. Each is said in a warning; nothing is dropped
// silently (v38 and v39 of rayyan-distribution changed labels that a patch
// never applied, and nobody was told).
func keepColumnSchema(prev, def *appdef.App) []string {
	if prev == nil {
		return nil
	}
	old := map[string]map[string]appdef.Column{}
	for _, t := range prev.Tables {
		m := map[string]appdef.Column{}
		for _, c := range t.Columns {
			m[c.Name] = c
		}
		old[t.Name] = m
	}
	var out []string
	for i := range def.Tables {
		t := &def.Tables[i]
		for j := range t.Columns {
			c := &t.Columns[j]
			was, ok := old[t.Name][c.Name]
			if !ok {
				continue
			}
			var what []string
			if c.Type != was.Type {
				what = append(what, fmt.Sprintf("type %s -> %s", was.Type, c.Type))
				c.Type = was.Type
			}
			if c.Required != was.Required {
				what = append(what, fmt.Sprintf("required %v -> %v", was.Required, c.Required))
				c.Required = was.Required
			}
			if c.Unique != was.Unique {
				what = append(what, fmt.Sprintf("unique %v -> %v", was.Unique, c.Unique))
				c.Unique = was.Unique
			}
			if len(what) > 0 {
				out = append(out, fmt.Sprintf("column %s.%s: %s not applied: the data cannot change an existing column (changes only add columns); "+
					"it stays %s. To change it, add a new column (and stop using this one, e.g. with a label saying so)", t.Name, c.Name,
					strings.Join(what, ", "), was.Type))
			}
		}
	}
	return out
}

// brandWarnings says when brand points at a table of many rows (a list of
// shops, products): the sign-in pages read its first row, so they showed a
// customer's shop, "Al Reef Grocery", as the business's name.
func brandWarnings(app string, def *appdef.App) []string {
	if def.Brand == nil {
		if !usesSignIn(def) {
			return nil
		}
		// noor-distribution, written without an example, had no brand: its
		// sign-in page said "This site" until the owner complained.
		return []string{fmt.Sprintf("visitors sign in, but the app has no brand: the sign-in pages show %q, made from the app's name. "+
			"Add a settings table with one row for the business and set brand to it (patch_app {brand} on an existing app), e.g. "+
			`{"table": "settings", "name": "business_name", "color": "brand_color", "logo": "logo"}; `+
			"it can also set the background (dots, plain, gradient), mode (auto, light, dark) and welcome_title / welcome_text, each a column the owner edits", nameInWords(app))}
	}
	rows := def.Seed[def.Brand.Table]
	if len(rows) <= 1 {
		return nil
	}
	name := fmt.Sprint(rows[0][def.Brand.Name])
	return []string{fmt.Sprintf("brand reads the first row of %s (%d rows): the sign-in pages show %q as the business's name. "+
		"Point brand at a settings table with one row for the business (its name, colour, logo)", def.Brand.Table, len(rows), name)}
}

var (
	buttonRE   = regexp.MustCompile(`(?is)<button\b[^>]*>(.*?)</button\s*>`)
	submitRE   = regexp.MustCompile(`(?is)<input\b[^>]*\btype\s*=\s*["']?submit[^>]*\bvalue\s*=\s*["']([^"']+)["']`)
	anchorRE   = regexp.MustCompile(`(?is)<a\b[^>]*>(.*?)</a\s*>`)
	iframeRE   = regexp.MustCompile(`(?is)<iframe\b[^>]*\bsrc\s*=\s*["']([^"']*)["']`)
	browserAPI = []string{"navigator.geolocation", "navigator.mediaDevices", "navigator.clipboard", "navigator.share", "Notification",
		"localStorage", "sessionStorage", "EventSource", "WebSocket", "L.map(", "new google.maps", "BarcodeDetector", "navigator.vibrate"}
)

// pageFeatures lists what a template offers a visitor: forms by where they
// post, buttons and links by text, embedded frames by host and the browser
// APIs its script uses.
func pageFeatures(src string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	text := func(s string) string {
		s = strings.Join(strings.Fields(tagTextRE.ReplaceAllString(s, " ")), " ")
		if len(s) > 40 || strings.Contains(s, "{{") {
			return ""
		}
		return s
	}
	for _, m := range formActionRE.FindAllStringSubmatch(src, -1) {
		add("the form posting to " + m[1])
	}
	for _, m := range buttonRE.FindAllStringSubmatch(src, -1) {
		if t := text(m[1]); t != "" {
			add(fmt.Sprintf("the button %q", t))
		}
	}
	for _, m := range submitRE.FindAllStringSubmatch(src, -1) {
		add(fmt.Sprintf("the button %q", m[1]))
	}
	for _, m := range anchorRE.FindAllStringSubmatch(src, -1) {
		if t := text(m[1]); t != "" {
			add(fmt.Sprintf("the link %q", t))
		}
	}
	for _, m := range iframeRE.FindAllStringSubmatch(src, -1) {
		host := m[1]
		if u, err := url.Parse(m[1]); err == nil && u.Host != "" {
			host = u.Host
		}
		if strings.Contains(host, "map") || strings.Contains(m[1], "map") {
			add("the map (" + host + ")")
		} else {
			add("the embedded frame (" + host + ")")
		}
	}
	for _, api := range browserAPI {
		if strings.Contains(src, api) {
			add("the use of " + strings.TrimSuffix(strings.TrimPrefix(api, "new "), "("))
		}
	}
	return out
}

// removedFeatures says, per template that both versions have, what a
// visitor could do on it before that it no longer offers. v18 of
// waha-distribution rewrote My route to add stock counting and dropped the
// map, Check out and the phone's GPS; nothing said so.
func removedFeatures(prev, def *appdef.App) []string {
	if prev == nil {
		return nil
	}
	var out, logicOut []string
	for _, name := range sortedKeys(def.Templates) {
		old, ok := prev.Templates[name]
		if !ok || old == def.Templates[name] {
			continue
		}
		have := map[string]bool{}
		for _, f := range pageFeatures(def.Templates[name]) {
			have[f] = true
		}
		var gone []string
		for _, f := range pageFeatures(old) {
			if !have[f] {
				gone = append(gone, f)
			}
		}
		if len(gone) > 0 {
			out = append(out, fmt.Sprintf("template %s: removed %s", name, strings.Join(gone, ", ")))
		}
	}
	for _, name := range sortedKeys(def.Scripts) {
		old, ok := prev.Scripts[name]
		if !ok || old == def.Scripts[name] {
			continue
		}
		var gone []string
		for _, api := range []string{"email.send", "notify.owner", "whatsapp.send", "payments.checkout", "http.fetch", "files.get", "realtime.publish"} {
			if strings.Contains(old, api) && !strings.Contains(def.Scripts[name], api) {
				gone = append(gone, api)
			}
		}
		if len(gone) > 0 {
			logicOut = append(logicOut, fmt.Sprintf(behaviourChanged+"script %s: no longer calls %s", name, strings.Join(gone, ", ")))
		}
	}
	// The logic of a feature: helper functions a script or lib entry
	// defined before and no longer does (a function moved to lib still
	// counts as there), and tables it read or wrote before and no longer
	// touches. noor-distribution's Optimize lost its distance ordering
	// (dist, nearest) while its button and form stayed.
	newLib, oldLib := map[string]bool{}, map[string]bool{}
	for _, src := range def.Lib {
		for _, f := range scriptFuncs(src) {
			newLib[f] = true
		}
	}
	for _, src := range prev.Lib {
		for _, f := range scriptFuncs(src) {
			oldLib[f] = true
		}
	}
	tables := map[string]bool{}
	for _, t := range prev.Tables {
		tables[t.Name] = true
	}
	for _, t := range def.Tables {
		tables[t.Name] = true
	}
	logic := func(kind, name, old, cur string, also map[string]bool) {
		if old == cur {
			return
		}
		has := map[string]bool{}
		for _, f := range scriptFuncs(cur) {
			has[f] = true
		}
		var funcs []string
		dropped := map[string]bool{}
		for _, f := range scriptFuncs(old) {
			if !has[f] && !also[f] {
				funcs = append(funcs, f+"()")
				dropped[f] = true
			}
		}
		if len(funcs) > 0 {
			logicOut = append(logicOut, fmt.Sprintf(behaviourChanged+"%s %s: no longer defines %s", kind, name, strings.Join(funcs, ", ")))
		}
		// Helpers still defined (here or in lib) that this code called
		// before and no longer does: the loop that used them was replaced.
		var unused []string
		seen := map[string]bool{}
		for _, f := range append(append(scriptFuncs(old), sortedSet(oldLib)...), sortedSet(newLib)...) {
			if seen[f] || dropped[f] || !(has[f] || newLib[f]) {
				continue
			}
			seen[f] = true
			if funcUses(old, f) > 0 && funcUses(cur, f) == 0 {
				unused = append(unused, f+"()")
			}
		}
		if len(unused) > 0 {
			logicOut = append(logicOut, fmt.Sprintf(behaviourChanged+"%s %s: no longer calls %s", kind, name, strings.Join(unused, ", ")))
		}
		touched := map[string]bool{}
		for _, t := range scriptTables(cur, tables) {
			touched[t] = true
		}
		var gone []string
		for _, t := range scriptTables(old, tables) {
			if !touched[t] {
				gone = append(gone, t)
			}
		}
		if len(gone) > 0 {
			logicOut = append(logicOut, fmt.Sprintf(behaviourChanged+"%s %s: no longer reads or writes the table %s", kind, name, strings.Join(gone, ", ")))
		}
	}
	for _, name := range sortedKeys(def.Scripts) {
		if old, ok := prev.Scripts[name]; ok {
			logic("script", name, old, def.Scripts[name], newLib)
		}
	}
	for _, name := range sortedKeys(prev.Lib) {
		if cur, ok := def.Lib[name]; ok {
			logic("lib", name, prev.Lib[name], cur, newLib)
		}
	}
	// What the code does comes first: a page can look the same while its
	// logic changed.
	return append(logicOut, out...)
}

// behaviourChanged starts the removed lines about a script's logic.
const behaviourChanged = "behaviour changed: "

func sortedSet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// funcUses counts the places src uses the function name (calls it or
// passes it), leaving out where it is defined and properties (.name).
func funcUses(src, name string) int {
	n := 0
	for i := 0; ; {
		j := strings.Index(src[i:], name)
		if j < 0 {
			return n
		}
		at := i + j
		end := at + len(name)
		i = end
		if at > 0 && (isIdentChar(src[at-1]) || src[at-1] == '.') || end < len(src) && isIdentChar(src[end]) {
			continue
		}
		before := strings.TrimRight(src[:at], " \t\r\n")
		if strings.HasSuffix(before, "function") || funcDefAfterRE.MatchString(src[end:]) ||
			strings.HasSuffix(before, "const") || strings.HasSuffix(before, "let") || strings.HasSuffix(before, "var") {
			continue
		}
		n++
	}
}

func isIdentChar(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

var (
	funcDeclRE = regexp.MustCompile(`\bfunction\s+([A-Za-z_$][\w$]*)\s*\(`)
	funcVarRE  = regexp.MustCompile(`\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s+)?(?:function\b|\([^()]*\)\s*=>|[A-Za-z_$][\w$]*\s*=>)`)
	// objMethodRE and propFuncRE find functions defined in an object literal:
	// {length(a, b) { ... }} and {length: (a, b) => ...}.
	objMethodRE = regexp.MustCompile(`[{,]\s*([A-Za-z_$][\w$]*)\s*\([^()]*\)\s*\{`)
	propFuncRE  = regexp.MustCompile(`[{,]\s*([A-Za-z_$][\w$]*)\s*:\s*(?:async\s+)?(?:function\b|\([^()]*\)\s*=>|[A-Za-z_$][\w$]*\s*=>)`)
	// funcDefAfterRE follows a name where it is defined, not used: a key
	// (name:), an assignment (name =) or a method (name(a) {).
	funcDefAfterRE = regexp.MustCompile(`^\s*(?::|=[^=>]|\([^()]*\)\s*\{)`)
	sqlTouchRE     = regexp.MustCompile(`(?i)\b(?:from|into|update|join)\s+["'\x60\[]?([a-z_][a-z0-9_]*)`)
)

// scriptFuncs lists the named functions a script defines, other than
// handle, in source order.
func scriptFuncs(src string) []string {
	var out []string
	seen := map[string]bool{"handle": true, "if": true, "for": true, "while": true, "switch": true, "catch": true, "function": true, "return": true}
	for _, re := range []*regexp.Regexp{funcDeclRE, funcVarRE, objMethodRE, propFuncRE} {
		for _, m := range re.FindAllStringSubmatch(src, -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				out = append(out, m[1])
			}
		}
	}
	return out
}

// scriptTables lists the app's tables a script's SQL reads or writes.
func scriptTables(src string, tables map[string]bool) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range sqlTouchRE.FindAllStringSubmatch(src, -1) {
		t := strings.ToLower(m[1])
		if tables[t] && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// usesSignIn reports whether an app has visitors sign in: a route needs a
// signed-in visitor, or a page links to the sign-in pages.
func usesSignIn(def *appdef.App) bool {
	if def == nil {
		return false
	}
	for _, r := range def.Routes {
		if r.Auth == "user" {
			return true
		}
	}
	for _, src := range def.Templates {
		if strings.Contains(src, AuthPrefix) {
			return true
		}
	}
	return false
}

// SignInNote is said by the change that turns on visitor sign-in: the
// assistant told the owner WhatsApp sign-in "must be enabled" and that it
// could not see the code, while the preview had it in the logs.
const SignInNote = "Visitors now sign in (by WhatsApp code or email). It works on the preview already; nothing needs enabling. " +
	"On the preview no code or email is sent: when the owner tests sign-in and asks for the code, get_sign_in_code {app, phone_or_email} returns it for the owner (get_logs {kind: \"codes\"} lists every one)."

// unlinkedRoutes lists the GET pages this change added that no other page
// links to (href, form action, a script's redirect or link): noor-
// distribution's order form went on a new /orders page that My route and
// the plan never linked, so the salesman could not find it. The home page
// and pages reached only by typing their address (none, in practice) are
// left out; a parameter route counts as linked when a link starts with its
// fixed part (/orders/ for /orders/:id).
func unlinkedRoutes(prev, def *appdef.App) []string {
	if prev == nil {
		return nil
	}
	had := map[string]bool{}
	for _, r := range prev.Routes {
		had[r.Method+" "+r.Path] = true
	}
	var out []string
	for _, r := range def.Routes {
		if r.Method != "GET" || r.Path == "/" || had["GET "+r.Path] || strings.HasPrefix(r.Path, "/_") {
			continue
		}
		if r.Template == "" && !strings.Contains(def.Scripts[r.Script], "template") {
			continue // json, text or a redirect: not a page
		}
		if !linkedFrom(def, r) {
			out = append(out, "GET "+r.Path)
		}
	}
	return out
}

func linkedFrom(def *appdef.App, r appdef.Route) bool {
	fixed, param := r.Path, false
	if i := strings.Index(r.Path, "/:"); i >= 0 {
		fixed, param = r.Path[:i+1], true
	}
	links := func(src string) bool {
		for at := 0; ; {
			i := strings.Index(src[at:], fixed)
			if i < 0 {
				return false
			}
			end := at + i + len(fixed)
			if i > 0 && isPathChar(src[at+i-1]) {
				at = end // a longer path that ends with this one
				continue
			}
			if param || end == len(src) || strings.ContainsRune("\"'`?#<> \t\n{", rune(src[end])) {
				return true
			}
			at = end
		}
	}
	for name, src := range def.Templates {
		if name != r.Template && links(withoutPostActions(src)) {
			return true
		}
	}
	for name, src := range def.Scripts {
		if name != r.Script && links(src) {
			return true
		}
	}
	for _, src := range def.Lib {
		if links(src) {
			return true
		}
	}
	return false
}

func isPathChar(c byte) bool {
	return c == '-' || c == '_' || c == '.' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

var (
	formOpenRE  = regexp.MustCompile(`(?i)<form\b[^>]*>`)
	postMethRE  = regexp.MustCompile(`(?i)\bmethod\s*=\s*["']?post`)
	actionAttRE = regexp.MustCompile(`(?i)\baction\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
)

// withoutPostActions drops the action of every POST form: it sends to the
// POST route, which does not make the GET page of the same path reachable.
func withoutPostActions(src string) string {
	return formOpenRE.ReplaceAllStringFunc(src, func(tag string) string {
		if postMethRE.MatchString(tag) {
			return actionAttRE.ReplaceAllString(tag, "")
		}
		return tag
	})
}

// nameInWords turns an app's name into words for a page title:
// noor-distribution becomes "Noor Distribution".
func nameInWords(app string) string {
	words := strings.Fields(strings.ReplaceAll(app, "-", " "))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

var (
	textErrorRE = regexp.MustCompile(`\{[^{}]*\bstatus\s*:\s*[45]\d\d[^{}]*\}`)
	textKeyRE   = regexp.MustCompile(`\btext\s*:`)
	handleRE    = regexp.MustCompile(`\bfunction\s+handle\s*\([^)]*\)\s*\{`)
	writeExecRE = regexp.MustCompile(`(?is)^db\.exec\s*\(\s*["'\x60]\s*(update|delete)\b`)
)

// scriptWarnings looks at the scripts this change added or edited behind
// a page (a GET route, or a POST route a page's form posts to):
//   - {status: 4xx, text: ...} shows the visitor bare text; {status,
//     message} shows a page with a Back link (noor-distribution's new
//     order scripts still answered 403 with text).
//   - a GET script that runs UPDATE or DELETE outside any condition writes
//     on every page view (noor-distribution's My route set the salesmen's
//     phone numbers on each visit).
//
// The first version of an app is not looked at: its scripts come from an
// example or are all new, and the examples' API answers use text on purpose.
func scriptWarnings(prev, def *appdef.App) []string {
	if prev == nil {
		return nil
	}
	var forms strings.Builder
	for _, src := range def.Templates {
		for _, m := range formActionRE.FindAllStringSubmatch(src, -1) {
			forms.WriteString(" " + m[1] + " ")
		}
	}
	routesOf := map[string][]appdef.Route{}
	for _, r := range def.Routes {
		if r.Script != "" {
			routesOf[r.Script] = append(routesOf[r.Script], r)
		}
	}
	var out []string
	for _, name := range sortedKeys(def.Scripts) {
		src := def.Scripts[name]
		if old, ok := prev.Scripts[name]; ok && old == src {
			continue
		}
		page, get := false, false
		for _, r := range routesOf[name] {
			if r.Method == "GET" {
				page, get = true, true
			} else if strings.Contains(forms.String(), " "+r.Path+" ") {
				page = true
			}
		}
		if !page {
			continue
		}
		for _, m := range textErrorRE.FindAllString(src, -1) {
			if textKeyRE.MatchString(m) {
				out = append(out, fmt.Sprintf("script %s answers an error with text (%s): the visitor sees bare text with no way back. "+
					`Return {status: 403, message: "..."} instead: a simple page with the message and a Back link`, name, shorten(m, 80)))
				break
			}
		}
		if get {
			for _, stmt := range topLevelWrites(src) {
				out = append(out, fmt.Sprintf("script %s (a GET page) runs %s on every visit: a page view should not change data. "+
					"Put data the owner sets in seed rows, or make the change in a POST route a form sends", name, stmt))
				break
			}
		}
	}
	return out
}

// topLevelWrites lists the UPDATE and DELETE statements handle runs outside
// any block of its own (if, loop, callback): those run on every request.
func topLevelWrites(src string) []string {
	loc := handleRE.FindStringIndex(src)
	if loc == nil {
		return nil
	}
	var out []string
	depth := 1
	var quote byte
	for i := loc[1]; i < len(src) && depth > 0; i++ {
		c := src[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'' || c == '`':
			quote = c
		case c == '{':
			depth++
		case c == '}':
			depth--
		case depth == 1 && c == 'd' && (i == 0 || !isPathChar(src[i-1])):
			if m := writeExecRE.FindStringSubmatch(src[i:]); m != nil && !inBranch(src[loc[1]:i]) {
				out = append(out, strings.ToUpper(m[1]))
			}
		}
	}
	return out
}

// inBranch reports whether the statement starting after body runs only on
// a condition without braces: the last statement before it is an if, a
// loop or an else, or it is part of a ternary or && chain.
func inBranch(body string) bool {
	s := strings.TrimSpace(body)
	if i := strings.LastIndexAny(s, ";{}"); i >= 0 {
		s = strings.TrimSpace(s[i+1:])
	}
	for _, kw := range []string{"if", "for", "while", "else"} {
		if strings.HasPrefix(s, kw) {
			return true
		}
	}
	return strings.HasSuffix(s, "&&") || strings.HasSuffix(s, "||") || strings.HasSuffix(s, "?") || strings.HasSuffix(s, ":")
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-3]) + "..."
	}
	return s
}
