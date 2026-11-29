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
}

// publicReads lists the GET routes without auth whose script (or the lib
// functions it calls) reads app tables.
func publicReads(def *appdef.App) []PublicRead {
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
	var out []PublicRead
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
		if len(read) > 0 {
			sort.Strings(read)
			out = append(out, PublicRead{Route: "GET " + r.Path, Tables: read})
		}
	}
	return out
}

// PublicReadsNote says what public_data means.
const PublicReadsNote = "Anyone, without signing in, can open these pages, and they show rows of these tables. Tell the owner what a stranger sees; " +
	"if a table is not meant for the public (stock, customers, staff, orders), put the route behind \"auth\": \"user\" or show less."

// PublicReadsOf lists the public pages of an app's version that read tables.
func (p *Platform) PublicReadsOf(app string, version int) []PublicRead {
	def, _, err := p.Definition(app, version)
	if err != nil || def == nil {
		return nil
	}
	return publicReads(def)
}

// PublicReadsText is the list in words, for a page.
func PublicReadsText(reads []PublicRead) []string {
	var out []string
	for _, r := range reads {
		out = append(out, fmt.Sprintf("%s (no sign-in) shows rows from %s", r.Route, strings.Join(r.Tables, ", ")))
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
