package platform

import (
	"context"
	"database/sql"
	"fmt"
	"html"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/template/parse"
	"time"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

// After a change is applied, every GET route of the app is rendered once on
// preview, so template and script errors show up for the agent rather than
// for the first visitor:
//
//   - routes with parameters (/s/:id, /bookings/:id) get values from the
//     first row of the table the path names (s -> services, bookings ->
//     bookings, :booking_id -> bookings), from seed rows or preview data;
//   - routes with "auth": "user" are rendered signed in, as the visitor who
//     owns that row (its user_id) or else as a throwaway check visitor;
//   - an HTML page that shows "<no value>" (a missing key in a template) is
//     reported as a warning with the text around it.
//
// Checks only read the preview: a GET script that writes changes preview
// data, which never goes live.

// maxCheckedRoutes caps the routes rendered per change.
const maxCheckedRoutes = 60

func (p *Platform) checkRoutes(ctx context.Context, st *stage, def *appdef.App) []Check {
	checks, _ := p.checkRoutesSeen(ctx, st, def)
	return checks
}

// checkRoutesSeen is checkRoutes that also says which templates the checked
// pages rendered; nil when that is not known.
func (p *Platform) checkRoutesSeen(ctx context.Context, st *stage, def *appdef.App) (checks []Check, seen map[string]bool) {
	// No visitor waits for these pages: when many owners build at once, their
	// checks share the background workers and leave the pool's reserve to
	// visitors of live apps.
	ctx = sandbox.Background(ctx)
	if strict := newStrictChecker(def); strict != nil {
		ctx = context.WithValue(ctx, strictKey{}, strict)
		seen = strict.seen
	}
	var checkUser int64 // a throwaway visitor for signed-in routes, made on first need
	variants := maxLanguageVariants
	defer func() {
		if checkUser != 0 {
			st.admin.Exec(`DELETE FROM rx_sessions WHERE user_id = ?`, checkUser)
			st.admin.Exec(`DELETE FROM rx_users WHERE id = ?`, checkUser)
		}
	}()
	for _, r := range def.Routes {
		if r.Method != http.MethodGet {
			continue
		}
		if len(checks) == maxCheckedRoutes {
			checks = append(checks, Check{Route: "…", Note: fmt.Sprintf("only the first %d GET routes are checked", maxCheckedRoutes)})
			break
		}
		c := Check{Route: "GET " + r.Path}
		candidates := []filled{{path: r.Path}}
		if r.HasParams() {
			candidates = p.fillParams(ctx, st, def, r.Path)
			if len(candidates) == 0 {
				c.Note = "no row to test with: no row has a value for " + strings.Join(routeParams(r.Path), ", ") + " yet, so the page was not rendered; " +
					"this is a note, not an error. Rows such pages show (orders, bookings) are usually made by visitors: to check the page, make one " +
					"with a test (submit_form or try_page) and open the page with view_page. Seed rows go live, so they are not needed for this check"
				checks = append(checks, c)
				continue
			}
		}
		for i, cand := range candidates {
			as := cand.user
			if r.Auth == "user" && as == 0 {
				if checkUser == 0 {
					checkUser = p.makeCheckVisitor(ctx, st)
				}
				as = checkUser
			}
			out := p.checkOnce(ctx, st, cand.path, as)
			c.Status, c.Error, c.Path, c.Warnings = out.status, out.errMsg, "", nil
			if cand.path != r.Path {
				c.Path = cand.path
			}
			c.As = ""
			if r.Auth == "user" || cand.user != 0 {
				if as == checkUser {
					c.As = "a signed-in check visitor"
				} else {
					c.As = fmt.Sprintf("visitor %d, who owns the row", as)
				}
			}
			c.Warnings = out.warnings
			if strings.HasPrefix(out.contentType, "text/html") {
				c.Warnings = append(c.Warnings, noValueWarnings(string(out.body))...)
				c.Warnings = append(c.Warnings, badFormatWarnings(string(out.body))...)
				c.Warnings = append(c.Warnings, formWarnings(string(out.body))...)
				c.Warnings = append(c.Warnings, escapedQueryWarnings(string(out.body))...)
				// Links built for another language (?lang=ar) appear only on
				// that language's page: check it too, a few times per change.
				if variants > 0 {
					if v := languageVariant(string(out.body), cand.path); v != "" {
						variants--
						vo := p.checkOnce(ctx, st, v, as)
						if strings.HasPrefix(vo.contentType, "text/html") {
							for _, w := range escapedQueryWarnings(string(vo.body)) {
								c.Warnings = append(c.Warnings, "on "+v+": "+w)
							}
						}
					}
				}
				c.Warnings = append(c.Warnings, quotedURLWarnings(string(out.body))...)
				c.Warnings = append(c.Warnings, shownValueChecks(cand.path, visibleText(string(out.body), len(out.body)))...)
			}
			// Another row may fit when this one is not found (a row of a
			// different table, or one this visitor may not see).
			if out.status != http.StatusNotFound || i == len(candidates)-1 {
				break
			}
		}
		if c.Status == http.StatusNotFound && r.HasParams() {
			c.Note = "the page answered 404 for the rows tried; check it with view_page if the parameter is not a row id"
		}
		checks = append(checks, c)
	}
	return checks, seen
}

// routeParams lists a path's parameters, e.g. [:token] for /x/:token.
func routeParams(path string) []string {
	var out []string
	for _, seg := range strings.Split(path, "/") {
		if strings.HasPrefix(seg, ":") {
			out = append(out, seg)
		}
	}
	return out
}

// filled is a route path with its parameters filled in, and the visitor
// who owns the row used, if any.
type filled struct {
	path string
	user int64
}

// fillParams returns up to three ways to fill a path's parameters, best
// first.
func (p *Platform) fillParams(ctx context.Context, st *stage, def *appdef.App, path string) []filled {
	segs := strings.Split(strings.Trim(path, "/"), "/")
	var out []filled
	for attempt := 0; attempt < 3; attempt++ {
		vals := make([]string, len(segs))
		copy(vals, segs)
		var user int64
		ok := true
		for i, seg := range segs {
			if !strings.HasPrefix(seg, ":") {
				continue
			}
			param := seg[1:]
			stem := strings.TrimSuffix(param, "_id")
			if param == "id" || stem == param {
				if i > 0 && !strings.HasPrefix(segs[i-1], ":") {
					stem = segs[i-1]
				}
			}
			tables := matchTables(def, stem)
			// /services/by/:slug: an earlier segment names the table.
			for k := i - 2; len(tables) == 0 && k >= 0; k-- {
				if !strings.HasPrefix(segs[k], ":") {
					tables = matchTables(def, segs[k])
				}
			}
			// :slug, :code: a table with a column of that name.
			if len(tables) == 0 && param != "id" && !strings.HasSuffix(param, "_id") {
				for _, t := range def.Tables {
					for _, c := range t.Columns {
						if c.Name == param {
							tables = append(tables, t.Name)
						}
					}
				}
			}
			if attempt >= len(tables) {
				ok = false
				break
			}
			v, owner := firstRowValue(ctx, st.admin, def, tables[attempt], param)
			if v == "" {
				ok = false
				break
			}
			vals[i] = url.PathEscape(v)
			if owner != 0 {
				user = owner
			}
		}
		if !ok {
			break
		}
		out = append(out, filled{path: "/" + strings.Join(vals, "/"), user: user})
	}
	return out
}

// matchTables orders the app's tables by how well their name fits a path
// segment: services for "services", "service" or "s"; crews for "crew".
func matchTables(def *appdef.App, stem string) []string {
	stem = strings.ToLower(stem)
	type scored struct {
		name  string
		score int
	}
	var all []scored
	for _, t := range def.Tables {
		n, score := t.Name, 0
		switch {
		case n == stem:
			score = 4
		case n == stem+"s" || n == stem+"es" || strings.TrimSuffix(stem, "y")+"ies" == n:
			score = 3
		case strings.HasPrefix(n, stem) && stem != "":
			score = 1
		}
		if score > 0 {
			all = append(all, scored{n, score})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].score > all[j].score })
	out := make([]string, len(all))
	for i, s := range all {
		out[i] = s.name
	}
	return out
}

// firstRowValue reads the parameter's value from the table's first row:
// its id for :id and :<x>_id, else the column named like the parameter.
// owner is the row's user_id when the table has one.
func firstRowValue(ctx context.Context, db *sql.DB, def *appdef.App, table, param string) (value string, owner int64) {
	col := param
	if param == "id" || strings.HasSuffix(param, "_id") {
		col = "id"
	}
	hasUser := false
	known := col == "id"
	for _, t := range def.Tables {
		if t.Name != table {
			continue
		}
		for _, c := range t.Columns {
			known = known || c.Name == col
			hasUser = hasUser || c.Name == "user_id"
		}
	}
	if !known {
		return "", 0
	}
	sel := `CAST("` + col + `" AS TEXT), 0`
	if hasUser {
		sel = `CAST("` + col + `" AS TEXT), coalesce(user_id, 0)`
	}
	var v sql.NullString
	db.QueryRowContext(ctx, `SELECT `+sel+` FROM "`+table+`" WHERE "`+col+`" IS NOT NULL ORDER BY id LIMIT 1`).Scan(&v, &owner)
	if owner != 0 {
		var exists int
		if db.QueryRowContext(ctx, `SELECT 1 FROM rx_users WHERE id = ?`, owner).Scan(&exists) != nil {
			owner = 0
		}
	}
	return v.String, owner
}

// makeCheckVisitor adds a visitor to the preview for the length of the
// checks.
func (p *Platform) makeCheckVisitor(ctx context.Context, st *stage) int64 {
	res, err := st.admin.ExecContext(ctx, `INSERT INTO rx_users (email, name, verified_at) VALUES (?, 'Check Visitor', ?)`,
		"check-"+strings.ToLower(secretToken()[:10])+"@example.com", now())
	if err != nil {
		return 0
	}
	id, _ := res.LastInsertId()
	return id
}

// checkOnce renders one path on preview, signed in as user when not 0.
func (p *Platform) checkOnce(ctx context.Context, st *stage, path string, user int64) result {
	req, _ := http.NewRequestWithContext(withTestAPIKey(ctx), http.MethodGet, path, nil)
	if user != 0 {
		token := secretToken()
		if _, err := st.admin.ExecContext(ctx, `INSERT INTO rx_sessions (hash, user_id, expires_at) VALUES (?, ?, ?)`, sha(token), user, time.Now().Add(time.Minute).Unix()); err == nil {
			defer st.admin.Exec(`DELETE FROM rx_sessions WHERE hash = ?`, sha(token))
			req.AddCookie(&http.Cookie{Name: p.cookieName(visitorSessionCookie), Value: token})
		}
	}
	return p.handle(st, req, newRequestID())
}

// strictKey carries, while a change is checked, a strictChecker: the app's
// templates set to fail on a missing map key, so a page that silently
// renders an empty value for a key its data lacks is reported.
type strictKey struct{}

// templateWarnKey carries a *[]string that collects the strict checker's
// warnings of a test request (view_page), for its page_checks.
type templateWarnKey struct{}

// missingKeyRE picks the parts of a missing-key error:
// `template: service:4:20: executing "service" at <.s.price>: map has no entry for key "price"`.
var missingKeyRE = regexp.MustCompile(`template: ([^:]+):(\d+):(\d+): executing "[^"]*" at <([^>]*)>: map has no entry for key "([^"]*)"`)

// strictChecker finds keys a template prints that its data does not have.
// Missing keys in if, with and range are how templates handle optional
// values, so those are rewritten to read the key leniently and the page is
// rendered again, until it renders or a printed key is missing. Rewrites
// are kept for the next pages of the same check.
type strictChecker struct {
	src  map[string]string
	tmpl *template.Template
	seen map[string]bool // templates that ran to their end on a checked page
}

const maxStrictPasses = 40

func newStrictChecker(def *appdef.App) *strictChecker {
	c := &strictChecker{src: map[string]string{}, seen: map[string]bool{}}
	for k, v := range def.Templates {
		c.src[k] = v
	}
	if c.parse() != nil {
		return nil
	}
	return c
}

func (c *strictChecker) parse() error {
	root := template.New("").Funcs(appdef.Funcs).Funcs(template.FuncMap{"rxget": lenientGet,
		"rxseen": func(n string) string { c.seen[n] = true; return "" }}).Option("missingkey=error")
	for n, src := range c.src {
		// A mark at the end, so line and column numbers in errors stay the
		// template's own: it tells which templates the checked pages render.
		t, err := root.New(n).Parse(src + `{{rxseen "` + strings.ReplaceAll(n, `"`, ``) + `"}}`)
		if err != nil {
			return err
		}
		t.Option("missingkey=error")
	}
	c.tmpl = root
	return nil
}

// lenientGet reads keys from nested maps, nil when one is missing.
func lenientGet(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		if v, ok = m[k]; !ok {
			return nil
		}
	}
	return v
}

func (c *strictChecker) missing(name string, data any) []string {
	var warns []string
	for pass := 0; pass < maxStrictPasses; pass++ {
		t := c.tmpl.Lookup(name)
		if t == nil {
			return warns
		}
		err := t.Execute(io.Discard, data)
		if err == nil {
			return warns
		}
		m := missingKeyRE.FindStringSubmatch(err.Error())
		if m == nil {
			return warns
		}
		tname, node, key := m[1], m[4], m[5]
		line, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		src, ok := c.src[tname]
		if !ok {
			return warns
		}
		off := nodeAt(src, line, col, node)
		if off < 0 {
			return warns
		}
		if hint := c.outerHint(tname, name, off, node, key, data); hint != "" {
			warns = append(warns, fmt.Sprintf("%s:%d:%d: %s", tname, line, col, hint))
			if len(warns) == 3 {
				return warns
			}
		} else if !inCondition(src, off) {
			warns = append(warns, fmt.Sprintf("%s:%d:%d: {{%s}} prints nothing because the data has no key %q (check the spelling or the data the script returns)", tname, line, col, node, key))
			if len(warns) == 3 {
				return warns
			}
		}
		repl, ok := lenientCall(node)
		if !ok {
			return warns
		}
		c.src[tname] = src[:off] + repl + src[off+len(node):]
		if c.parse() != nil {
			return warns
		}
	}
	return warns
}

// outerHint explains a key missing inside {{range}} that the data has one
// level out or at the top level: inside a range the dot is the element, so
// {{.key}} of the outer value prints nothing ("Available:"), even in if.
// It is "" when that is not the case.
func (c *strictChecker) outerHint(tname, page string, off int, node, key string, data any) string {
	if node != "."+key {
		return ""
	}
	t := c.tmpl.Lookup(tname)
	if t == nil || t.Tree == nil {
		return ""
	}
	var ranges []*parse.RangeNode
	rangesAround(t.Tree.Root, off, &ranges)
	if len(ranges) == 0 {
		return ""
	}
	in := ranges[len(ranges)-1].Pipe.String()
	if top, ok := data.(map[string]any); ok && tname == page {
		if _, has := top[key]; has {
			return fmt.Sprintf("{{.%s}} inside {{range %s}} prints nothing: the dot there is each element, which has no key %q; the page's top-level data has it, so write {{$.%s}}", key, in, key, key)
		}
	}
	if outerHas(data, key, 0) {
		return fmt.Sprintf("{{.%s}} inside {{range %s}} prints nothing: the dot there is each element, which has no key %q; the element one level out has it, so name it before the inner range ({{$x := .}}) and write {{$x.%s}}", key, in, key, key)
	}
	return ""
}

// rangesAround collects the {{range}} actions whose body holds off,
// outermost first.
func rangesAround(n parse.Node, off int, out *[]*parse.RangeNode) {
	switch n := n.(type) {
	case *parse.ListNode:
		if n == nil {
			return
		}
		for _, c := range n.Nodes {
			rangesAround(c, off, out)
		}
	case *parse.RangeNode:
		if n.List != nil && int(n.List.Pos) <= off && off <= lastPos(n.List) {
			*out = append(*out, n)
		}
		rangesAround(n.List, off, out)
		rangesAround(n.ElseList, off, out)
	case *parse.IfNode:
		rangesAround(n.List, off, out)
		rangesAround(n.ElseList, off, out)
	case *parse.WithNode:
		rangesAround(n.List, off, out)
		rangesAround(n.ElseList, off, out)
	}
}

// lastPos is the offset of the last node under n.
func lastPos(n parse.Node) int {
	end := int(n.Position())
	switch n := n.(type) {
	case *parse.ListNode:
		if n != nil && len(n.Nodes) > 0 {
			end = max(end, lastPos(n.Nodes[len(n.Nodes)-1]))
		}
	case *parse.RangeNode:
		end = max(end, lastPos(n.List))
		if n.ElseList != nil {
			end = max(end, lastPos(n.ElseList))
		}
	case *parse.IfNode:
		end = max(end, lastPos(n.List))
		if n.ElseList != nil {
			end = max(end, lastPos(n.ElseList))
		}
	case *parse.WithNode:
		end = max(end, lastPos(n.List))
		if n.ElseList != nil {
			end = max(end, lastPos(n.ElseList))
		}
	case *parse.ActionNode:
		for _, c := range n.Pipe.Cmds {
			for _, a := range c.Args {
				end = max(end, int(a.Position()))
			}
		}
	}
	return end
}

// outerHas reports whether some value in v has key and also holds a list
// of elements without it: key belongs to an element one level out.
func outerHas(v any, key string, depth int) bool {
	if depth > 6 {
		return false
	}
	switch v := v.(type) {
	case map[string]any:
		if _, has := v[key]; has {
			for _, x := range v {
				if list, ok := x.([]any); ok && len(list) > 0 {
					if m, ok := list[0].(map[string]any); ok {
						if _, inner := m[key]; !inner {
							return true
						}
					}
				}
			}
		}
		for _, x := range v {
			if outerHas(x, key, depth+1) {
				return true
			}
		}
	case []any:
		for i, x := range v {
			if i == 3 {
				break
			}
			if outerHas(x, key, depth+1) {
				return true
			}
		}
	}
	return false
}

// nodeAt finds node in src at the line and column of an execution error;
// the column text/template reports can be off by one, so the nearest
// occurrence on that line is taken.
func nodeAt(src string, line, col int, node string) int {
	start := lineOffset(src, line)
	if start < 0 {
		return -1
	}
	end := strings.IndexByte(src[start:], '\n')
	if end < 0 {
		end = len(src) - start
	}
	text, best := src[start:start+end], -1
	for i := 0; ; {
		j := strings.Index(text[i:], node)
		if j < 0 {
			break
		}
		j += i
		if best < 0 || abs(j-(col-1)) < abs(best-(col-1)) {
			best = j
		}
		i = j + 1
	}
	if best < 0 {
		return -1
	}
	return start + best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func lineOffset(src string, line int) int {
	off := 0
	for l := 1; l < line; l++ {
		i := strings.IndexByte(src[off:], '\n')
		if i < 0 {
			return -1
		}
		off += i + 1
	}
	return off
}

// inCondition reports whether the action around off starts with if, with,
// range or else, or assigns a variable: places where a missing key is an
// optional value, not a mistake.
func inCondition(src string, off int) bool {
	start := strings.LastIndex(src[:off], "{{")
	if start < 0 {
		return false
	}
	head := strings.TrimLeft(src[start+2:off], "- \t\n")
	for _, w := range []string{"if ", "with ", "range ", "else "} {
		if strings.HasPrefix(head, w) {
			return true
		}
	}
	return strings.Contains(head, ":=") || strings.Contains(head, "=")
}

// lenientCall turns a field chain such as .s.price or $x.name into a call
// of rxget that gives nil instead of failing.
func lenientCall(node string) (string, bool) {
	base, rest := ".", node
	switch {
	case strings.HasPrefix(node, "$."):
		base, rest = "$", node[1:]
	case strings.HasPrefix(node, "$"):
		i := strings.IndexByte(node, '.')
		if i < 0 {
			return "", false
		}
		base, rest = node[:i], node[i:]
	case !strings.HasPrefix(node, "."):
		return "", false
	}
	var keys []string
	for _, k := range strings.Split(strings.TrimPrefix(rest, "."), ".") {
		if k == "" {
			return "", false
		}
		keys = append(keys, strconv.Quote(k))
	}
	return "(rxget " + base + " " + strings.Join(keys, " ") + ")", true
}

// checkMissingKeys renders a page that rendered once more with the strict
// templates of a check, and notes printed keys its data lacks. Outside
// checks it returns out as it is.
func checkMissingKeys(ctx context.Context, out result, name string, data any) result {
	c, _ := ctx.Value(strictKey{}).(*strictChecker)
	if c == nil || out.errMsg != "" {
		return out
	}
	out.warnings = append(out.warnings, c.missing(name, data)...)
	return out
}

var (
	formTagRE   = regexp.MustCompile(`(?is)<form\b[^>]*>`)
	fileInputRE = regexp.MustCompile(`(?is)<input\b[^>]*\btype\s*=\s*["']?file\b[^>]*>`)
	attrRE      = func(name string) *regexp.Regexp {
		return regexp.MustCompile(`(?is)\b` + name + `\s*=\s*["']?([^"'\s>]*)`)
	}
	enctypeRE = attrRE("enctype")
	actionRE  = attrRE("action")
	methodRE  = attrRE("method")
)

// formWarnings finds forms whose fields a script would not get the way the
// page sends them: a post form with enctype multipart/form-data to the
// app's own route (rayyan-distribution's order form), and a file input
// without data-rx-upload, whose file never reaches a script.
func formWarnings(page string) []string {
	var out []string
	for _, tag := range formTagRE.FindAllString(page, -1) {
		enc := enctypeRE.FindStringSubmatch(tag)
		method := methodRE.FindStringSubmatch(tag)
		action := actionRE.FindStringSubmatch(tag)
		target := ""
		if action != nil {
			target = action[1]
		}
		if enc != nil && strings.EqualFold(enc[1], "multipart/form-data") && method != nil && strings.EqualFold(method[1], "post") &&
			!strings.HasPrefix(target, "/_rx/") {
			out = append(out, fmt.Sprintf("a form posting to %q has enctype=\"multipart/form-data\": its text fields reach the script, its files never do. "+
				"Remove the enctype and upload files with <input type=\"file\" data-rx-upload> and /_rx/upload.js", or(target, "this page")))
		}
	}
	for _, in := range fileInputRE.FindAllString(page, -1) {
		if !strings.Contains(strings.ToLower(in), "data-rx-upload") {
			name := attrRE("name").FindStringSubmatch(in)
			n := "a file input"
			if name != nil {
				n = fmt.Sprintf("the file input %q", name[1])
			}
			out = append(out, n+" has no data-rx-upload, so its file never reaches a script; add data-rx-upload and <script src=\"/_rx/upload.js\"></script>")
		}
	}
	return out
}

// maxLanguageVariants caps the other-language pages (?lang=) a change's
// checks render besides the routes themselves.
const maxLanguageVariants = 8

var (
	linkAttrRE = regexp.MustCompile(`(?is)\b(?:href|action|src|formaction)\s*=\s*"([^"]*)"`)
	langLinkRE = regexp.MustCompile(`^\?lang=([a-z]{2})$`)
)

// languageVariant is the page's own address in another language when the
// page links to it (its language switch: path?lang=ar), else "".
func languageVariant(page, path string) string {
	if strings.Contains(path, "?") {
		return ""
	}
	for _, m := range linkAttrRE.FindAllStringSubmatch(page, -1) {
		href := html.UnescapeString(m[1])
		if rest, ok := strings.CutPrefix(href, path); ok && langLinkRE.MatchString(rest) {
			return href
		}
	}
	return ""
}

// escapedQueryWarnings finds links whose query value holds an escaped & and
// = (/?c=Amber%26lang%3dar): a template wrote href="/?c={{.c}}{{.amp}}"
// with amp "&lang=ar", html/template escaped it as part of the value, and
// the parameter never arrives (an English page, "nothing in this
// category"). A value that is itself an address (next=/shop%3Fc%3D...) is
// left alone.
func escapedQueryWarnings(page string) []string {
	type found struct {
		href, key, extra string
		more             int
	}
	var list []*found
	byPattern := map[string]*found{}
	seen := map[string]bool{}
	for _, m := range linkAttrRE.FindAllStringSubmatch(page, -1) {
		href := html.UnescapeString(m[1])
		_, query, ok := strings.Cut(href, "?")
		if !ok || seen[href] {
			continue
		}
		query, _, _ = strings.Cut(query, "#")
		for _, part := range strings.Split(query, "&") {
			key, val, _ := strings.Cut(part, "=")
			low := strings.ToLower(val)
			amp := strings.Index(low, "%26")
			if amp < 0 || !strings.Contains(low[amp:], "%3d") {
				continue
			}
			dec, err := url.QueryUnescape(val)
			if err != nil || strings.HasPrefix(dec, "/") || strings.Contains(dec, "?") || strings.Contains(dec, "://") {
				continue
			}
			seen[href] = true
			extra := dec[strings.Index(dec, "&"):]
			if f := byPattern[key+"\x00"+extra]; f != nil {
				f.more++
				break
			}
			f := &found{href: href, key: key, extra: extra}
			byPattern[key+"\x00"+extra] = f
			list = append(list, f)
			break
		}
	}
	var out []string
	for i, f := range list {
		if i == 3 {
			out = append(out, fmt.Sprintf("and %d more links like that", len(list)-i))
			break
		}
		more := ""
		if f.more > 0 {
			more = fmt.Sprintf(" (and %d more like it)", f.more)
		}
		out = append(out, fmt.Sprintf("the link %q%s puts %q inside the value of %s: the template escaped & and = as part of that value, "+
			"so the parameter never arrives. Build the whole href in the script (e.g. href: '/?%s=' + encodeURIComponent(value) + '%s') "+
			"and write href=\"{{.href}}\", or write the extra parameter in the template itself (...{{.value}}%s)",
			f.href, more, f.extra, f.key, f.key, f.extra, f.extra))
	}
	return out
}

func or(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// badFormatWarnings finds Go's mark for a value printed with the wrong verb
// (%!f(int64=34)) in a rendered page.
func badFormatWarnings(page string) []string {
	m := appdef.BadFormatRE.FindString(page)
	if m == "" {
		return nil
	}
	return []string{fmt.Sprintf("a number did not format: the page shows %q; check the printf verb for that value", m)}
}

// noValueWarnings finds "<no value>" in a rendered page: a template read a
// key its data does not have.
func noValueWarnings(page string) []string {
	const marker = "&lt;no value&gt;"
	var out []string
	for at, n := 0, 0; ; n++ {
		i := strings.Index(page[at:], marker)
		if i < 0 {
			break
		}
		i += at
		if n < 3 {
			from := max(0, i-80)
			before := strings.Join(strings.Fields(page[from:i]), " ")
			out = append(out, fmt.Sprintf("<no value> on the page (a template reads a key its data does not have), after: …%s", before))
		}
		at = i + len(marker)
		if n == 2 {
			if rest := strings.Count(page[at:], marker); rest > 0 {
				out = append(out, fmt.Sprintf("and %d more <no value>", rest))
			}
			break
		}
	}
	// Outside text, html/template writes it unescaped (attributes, scripts).
	if len(out) == 0 && strings.Contains(page, "<no value>") {
		out = append(out, "<no value> on the page (a template reads a key its data does not have)")
	}
	return out
}
