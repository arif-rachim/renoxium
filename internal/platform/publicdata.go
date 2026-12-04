package platform

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// Public data: pages anyone can open without signing in that show rows of
// the app's tables. rayyan-distribution's home page showed the products,
// the warehouse stock, the shops and the deliveries to anyone, and nothing
// pointed it out before it was published. Which tables a business means to
// show (a shop's products) cannot be told reliably, so every one is listed
// and the owner decides.

var (
	sqlTableRE = regexp.MustCompile("(?i)\\b(?:from|join)\\s+[\"`]?([a-z_][a-z0-9_]*)")
	callRE     = regexp.MustCompile(`\b([A-Za-z_$][\w$]*)\s*\(`)
)

// PublicRead is one page a signed-out visitor can open and the tables it reads.
type PublicRead struct {
	Route  string   `json:"route"`
	Tables []string `json:"tables"`
	// By is, for a page reached by link only, the path parameter its
	// script looks rows up by.
	By string `json:"by,omitempty"`
	// Note says why a route marked access token is still listed as public.
	Note string `json:"note,omitempty"`
}

// publicReads lists the GET routes without auth whose script (or the lib
// functions it calls) reads app tables, except the pages reached by link
// only (see linkReads).
func publicReads(def *appdef.App) []PublicRead {
	open, _ := pageReads(def)
	return open
}

// linkReads lists the routes marked "access": "token" whose script looks
// rows up by the link's path parameter: reached by an unguessable link,
// they are not open to anyone browsing the app.
func linkReads(def *appdef.App) []PublicRead {
	_, link := pageReads(def)
	return link
}

// tokenNote is the note on a route marked access token whose script does
// not look rows up by its path parameter.
const tokenNote = "marked access token, but its script does not look rows up by the path parameter (WHERE col = ? with req.params.<name>)"

// pageReads splits the public pages that read tables into those open to
// anyone and those reached by link only.
func pageReads(def *appdef.App) (open, link []PublicRead) {
	tables := map[string]bool{}
	for _, t := range def.Tables {
		tables[t.Name] = true
	}
	libFuncs := map[string]string{} // lib function name -> its lib entry
	for name, src := range def.Lib {
		for _, m := range jsFuncRE.FindAllStringSubmatch(src, -1) {
			libFuncs[m[1]] = name
		}
	}
	for _, r := range def.Routes {
		if r.Method != http.MethodGet || r.Auth != "" || r.Script == "" {
			continue
		}
		code := def.Scripts[r.Script]
		for _, m := range callRE.FindAllStringSubmatch(code, -1) {
			if lib, ok := libFuncs[m[1]]; ok {
				code += "\n" + def.Lib[lib]
			}
		}
		seen := map[string]bool{}
		var read []string
		for _, m := range sqlTableRE.FindAllStringSubmatch(code, -1) {
			t := strings.ToLower(m[1])
			if tables[t] && !seen[t] {
				seen[t] = true
				read = append(read, t)
			}
		}
		if len(read) == 0 {
			continue
		}
		sort.Strings(read)
		pr := PublicRead{Route: "GET " + r.Path, Tables: read}
		if r.Access == "token" {
			if by := lookedUpBy(def.Scripts[r.Script], appdef.PathParams(r.Path)); by != "" {
				pr.By = by
				link = append(link, pr)
				continue
			}
			pr.Note = tokenNote
		}
		open = append(open, pr)
	}
	return open, link
}

var (
	dbCallRE  = regexp.MustCompile(`\bdb\.(?:query|exec)\s*\(`)
	whereEqRE = regexp.MustCompile(`(?is)\bwhere\b.*?[\w."]+\s*=\s*\?`)
)

// lookedUpBy is a cheap static check of a token page's script: it returns
// the first of params that a db.query call binds to a "WHERE col = ?"
// (req.params.<name>, or a variable set from it), or "".
func lookedUpBy(code string, params []string) string {
	for _, param := range params {
		names := []string{`req\.params\.` + regexp.QuoteMeta(param) + `\b`,
			`req\.params\[\s*['"]` + regexp.QuoteMeta(param) + `['"]\s*\]`}
		src := `(?:` + strings.Join(names, "|") + `)`
		// const t = req.params.token / const t = String(req.params.token)
		for _, m := range regexp.MustCompile(`\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=[^;\n]*`+src).FindAllStringSubmatch(code, -1) {
			names = append(names, `\b`+regexp.QuoteMeta(m[1])+`\b`)
		}
		// const {token} = req.params
		for _, m := range regexp.MustCompile(`\{([^}]*)\}\s*=\s*req\.params\b`).FindAllStringSubmatch(code, -1) {
			for _, f := range strings.Split(m[1], ",") {
				if k, v, ok := strings.Cut(f, ":"); ok && strings.TrimSpace(k) == param {
					names = append(names, `\b`+regexp.QuoteMeta(strings.TrimSpace(v))+`\b`)
				} else if strings.TrimSpace(f) == param {
					names = append(names, `\b`+regexp.QuoteMeta(param)+`\b`)
				}
			}
		}
		bound := regexp.MustCompile(strings.Join(names, "|"))
		for _, loc := range dbCallRE.FindAllStringIndex(code, -1) {
			sql, args := callArgs(code[loc[1]:])
			if whereEqRE.MatchString(sql) && bound.MatchString(args) {
				return param
			}
		}
	}
	return ""
}

// callArgs splits the text after "db.query(" into its first argument when
// it is a string literal (the SQL) and the rest of the call's arguments.
func callArgs(s string) (sql, args string) {
	s = strings.TrimLeft(s, " \t\r\n")
	if s == "" || !strings.ContainsRune("'\"`", rune(s[0])) {
		return "", ""
	}
	end := strings.IndexByte(s[1:], s[0])
	if end < 0 {
		return "", ""
	}
	sql, s = s[1:end+1], s[end+2:]
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				return sql, s[:i]
			}
			depth--
		case '\'', '"', '`':
			if j := strings.IndexByte(s[i+1:], s[i]); j >= 0 {
				i += j + 1
			}
		}
	}
	return sql, s
}

// PublicReadsNote says what public_data means.
const PublicReadsNote = "Anyone, without signing in, can open these pages, and they show rows of these tables. Tell the owner what a stranger sees; " +
	"if a table is not meant for the public (stock, customers, staff, orders), put the route behind \"auth\": \"user\" or show less. " +
	"A page meant to be reached only by its own unguessable link (e.g. /orders/:token) takes \"access\": \"token\" and looks its rows up by that parameter."

// PublicReadsOf lists the public pages of an app's version that read tables.
func (p *Platform) PublicReadsOf(app string, version int) []PublicRead {
	def, _, err := p.Definition(app, version)
	if err != nil || def == nil {
		return nil
	}
	return publicReads(def)
}

// LinkReadsNote says what link_pages means.
const LinkReadsNote = "These pages need no sign-in but are marked \"access\": \"token\" and look rows up by the link's path parameter: " +
	"only someone with the link (e.g. sent to a customer) sees that row. The parameter should be an unguessable value, not a counting id."

// LinkReadsOf lists the pages of an app's version reached by link only.
func (p *Platform) LinkReadsOf(app string, version int) []PublicRead {
	def, _, err := p.Definition(app, version)
	if err != nil || def == nil {
		return nil
	}
	return linkReads(def)
}

// PublicReadsText is the list in words, for a page.
func PublicReadsText(reads []PublicRead) []string {
	var out []string
	for _, r := range reads {
		s := fmt.Sprintf("%s (no sign-in) shows rows from %s", r.Route, strings.Join(r.Tables, ", "))
		if r.Note != "" {
			s += "; " + r.Note
		}
		out = append(out, s)
	}
	return out
}

// LinkReadsText is the list of pages reached by link only, for a page.
func LinkReadsText(reads []PublicRead) []string {
	var out []string
	for _, r := range reads {
		out = append(out, fmt.Sprintf("%s (reached by link only) reads %s by :%s", r.Route, strings.Join(r.Tables, ", "), r.By))
	}
	return out
}

// StartingRows is how many seed rows each table gets on the app's first
// publish (nil once it is live: publish then keeps live data). Made-up
// activity, such as 8 weeks of visits for a dashboard, would go live with
// the app; the owner sees it here first.
func (p *Platform) StartingRows(app string, version int) map[string]int {
	info, err := p.Info(app)
	if err != nil || info.LiveVersion > 0 {
		return nil
	}
	def, _, err := p.Definition(app, version)
	if err != nil || def == nil {
		return nil
	}
	out := map[string]int{}
	for t, rows := range def.Seed {
		if len(rows) > 0 {
			out[t] = len(rows)
		}
	}
	return out
}
