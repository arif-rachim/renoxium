package platform

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// Save-time checks of the scripts and lib entries a change adds or edits,
// for mistakes that otherwise show only when a visitor hits them:
//
//   - SQL naming a column its table does not have fails with "no such
//     column" and the visitor sees "Something went wrong";
//   - the script runtime has no Intl, and toLocale…String ignores a
//     locale, time zone and options (on a number it fails);
//   - new RegExp("\d+") loses its backslash in the JavaScript string, so
//     the pattern is "d+".
//
// Each check is conservative: a query it cannot read simply (a join, a
// subquery, an alias it does not know) is left alone.

// codeWarnings checks the scripts and lib entries def adds or changes.
func codeWarnings(prev, def *appdef.App) []string {
	cols := knownColumns(prev, def)
	var out []string
	check := func(kind, name, src string, old map[string]string) {
		if was, ok := old[name]; ok && was == src {
			return
		}
		label := kind + " " + name
		out = append(out, sqlColumnWarnings(label, src, cols)...)
		out = append(out, localeWarnings(label, src)...)
		out = append(out, regexpStringWarnings(label, src)...)
	}
	var oldScripts, oldLib map[string]string
	if prev != nil {
		oldScripts, oldLib = prev.Scripts, prev.Lib
	}
	for _, name := range sortedKeys(def.Scripts) {
		check("script", name, def.Scripts[name], oldScripts)
	}
	for _, name := range sortedKeys(def.Lib) {
		check("lib", name, def.Lib[name], oldLib)
	}
	return out
}

// knownColumns maps each app table to its columns, with the ones every
// table has and those an earlier version had (columns are never dropped).
func knownColumns(prev, def *appdef.App) map[string]map[string]bool {
	cols := map[string]map[string]bool{}
	add := func(ts []appdef.Table) {
		for _, t := range ts {
			name := strings.ToLower(t.Name)
			if cols[name] == nil {
				cols[name] = map[string]bool{"id": true, "created_at": true, "rowid": true}
			}
			for _, c := range t.Columns {
				cols[name][strings.ToLower(c.Name)] = true
			}
		}
	}
	if prev != nil {
		add(prev.Tables)
	}
	add(def.Tables)
	return cols
}

var (
	// jsStringRE finds JavaScript string literals.
	jsStringRE   = regexp.MustCompile("\"(?:[^\"\\\\\\n]|\\\\.)*\"|'(?:[^'\\\\\\n]|\\\\.)*'|`(?:[^`\\\\]|\\\\.)*`")
	interpRE     = regexp.MustCompile(`\$\{[^}]*\}`)
	sqlInsertRE  = regexp.MustCompile(`(?is)^\s*insert\s+(?:or\s+\w+\s+)?into\s+["\x60\[]?([a-z_][a-z0-9_]*)["\x60\]]?\s*\(([^()]*)\)`)
	sqlUpdateRE  = regexp.MustCompile(`(?is)^\s*update\s+(?:or\s+\w+\s+)?["\x60\[]?([a-z_][a-z0-9_]*)["\x60\]]?\s+set\s+(.*?)(?:\s+where\s+(.*))?$`)
	sqlSelectRE  = regexp.MustCompile(`(?is)^\s*select\s+(?:distinct\s+)?(.*?)\s+from\s+["\x60\[]?([a-z_][a-z0-9_]*)["\x60\]]?\s*(.*)$`)
	sqlDeleteRE  = regexp.MustCompile(`(?is)^\s*delete\s+from\s+["\x60\[]?([a-z_][a-z0-9_]*)["\x60\]]?\s*(.*)$`)
	sqlIdentRE   = regexp.MustCompile(`(?i)^["\x60\[]?([a-z_][a-z0-9_]*)["\x60\]]?$`)
	sqlAliasRE   = regexp.MustCompile(`(?i)^(.*?)\s+(?:as\s+)?["\x60\[]?([a-z_][a-z0-9_]*)["\x60\]]?$`)
	sqlCompareRE = regexp.MustCompile(`(?i)(^|[\s(,])([a-z_][a-z0-9_]*(?:\.[a-z_][a-z0-9_]*)?)\s*(?:=|==|!=|<>|<=|>=|<|>|\s(?:not\s+)?(?:like|in|between|is|glob)\b)`)
	sqlClauseEnd = regexp.MustCompile(`(?is)\b(?:group\s+by|order\s+by|limit|having|returning|union)\b`)
)

// sqlKeywords are words a WHERE clause compares that are not columns.
var sqlKeywords = map[string]bool{"and": true, "or": true, "not": true, "null": true, "true": true, "false": true, "where": true,
	"case": true, "when": true, "then": true, "else": true, "end": true, "exists": true, "is": true, "in": true, "like": true,
	"current_date": true, "current_time": true, "current_timestamp": true}

// sqlColumnWarnings names columns the script's simple SQL uses that its
// table does not have.
func sqlColumnWarnings(label, src string, cols map[string]map[string]bool) []string {
	type miss struct{ table, col string }
	var found []miss
	seen := map[miss]bool{}
	note := func(table, col string) {
		table, col = strings.ToLower(table), strings.ToLower(col)
		have, ok := cols[table]
		if !ok || have[col] || sqlKeywords[col] {
			return
		}
		m := miss{table, col}
		if !seen[m] {
			seen[m] = true
			found = append(found, m)
		}
	}
	for _, lit := range jsStringRE.FindAllString(src, -1) {
		q := interpRE.ReplaceAllString(lit[1:len(lit)-1], "?")
		lower := strings.ToLower(q)
		// Joins, subqueries, several tables and unions are left alone.
		if strings.Contains(lower, " join ") || strings.Count(lower, "select") > 1 || strings.Contains(lower, " union ") {
			continue
		}
		if m := sqlInsertRE.FindStringSubmatch(q); m != nil {
			for _, c := range strings.Split(m[2], ",") {
				if id := sqlIdentRE.FindStringSubmatch(strings.TrimSpace(c)); id != nil {
					note(m[1], id[1])
				}
			}
			continue
		}
		if m := sqlUpdateRE.FindStringSubmatch(q); m != nil {
			for _, part := range splitTop(m[2]) {
				name, _, ok := strings.Cut(part, "=")
				if id := sqlIdentRE.FindStringSubmatch(strings.TrimSpace(name)); ok && id != nil {
					note(m[1], id[1])
				}
			}
			for _, c := range whereColumns(m[3], m[1], nil) {
				note(m[1], c)
			}
			continue
		}
		if m := sqlDeleteRE.FindStringSubmatch(q); m != nil {
			if w := strings.TrimSpace(m[2]); len(w) > 6 && strings.EqualFold(w[:6], "where ") {
				for _, c := range whereColumns(w[6:], m[1], nil) {
					note(m[1], c)
				}
			}
			continue
		}
		if m := sqlSelectRE.FindStringSubmatch(q); m != nil {
			rest := strings.TrimSpace(m[3])
			// FROM a, b or FROM a AS x: several tables or an alias.
			if strings.HasPrefix(rest, ",") || !(rest == "" || hasPrefixFold(rest, "where ") || sqlClauseEnd.MatchString(firstWord(rest))) {
				continue
			}
			aliases := map[string]bool{}
			var plain []string
			for _, item := range splitTop(m[1]) {
				item = strings.TrimSpace(item)
				expr := item
				if a := sqlAliasRE.FindStringSubmatch(item); a != nil && !sqlIdentRE.MatchString(item) {
					aliases[strings.ToLower(a[2])] = true
					expr = strings.TrimSpace(a[1])
				}
				if id := sqlIdentRE.FindStringSubmatch(expr); id != nil {
					plain = append(plain, id[1])
				} else if t, c, ok := strings.Cut(expr, "."); ok && strings.EqualFold(t, m[2]) && sqlIdentRE.MatchString(c) {
					plain = append(plain, c)
				}
			}
			for _, c := range plain {
				note(m[2], c)
			}
			if hasPrefixFold(rest, "where ") {
				for _, c := range whereColumns(rest[6:], m[2], aliases) {
					note(m[2], c)
				}
			}
		}
	}
	var out []string
	for _, m := range found {
		var have []string
		for _, c := range sortedSet(cols[m.table]) {
			if c != "rowid" {
				have = append(have, c)
			}
		}
		out = append(out, fmt.Sprintf("%s: its SQL uses the column %s.%s, which the table does not have: the query fails with \"no such column: %s\" and the visitor sees \"Something went wrong\". "+
			"Fix the name or add the column to the table (%s has %s)", label, m.table, m.col, m.col, m.table, strings.Join(have, ", ")))
		if len(out) == 5 {
			break
		}
	}
	return out
}

// whereColumns lists the plain column names a WHERE clause compares.
func whereColumns(where, table string, aliases map[string]bool) []string {
	if loc := sqlClauseEnd.FindStringIndex(where); loc != nil {
		where = where[:loc[0]]
	}
	// Quoted SQL text ('a = b') is not a column.
	where = regexp.MustCompile(`'[^']*'`).ReplaceAllString(where, "''")
	var out []string
	for _, m := range sqlCompareRE.FindAllStringSubmatch(where, -1) {
		name := m[2]
		if t, c, ok := strings.Cut(name, "."); ok {
			if !strings.EqualFold(t, table) {
				continue
			}
			name = c
		}
		if aliases[strings.ToLower(name)] {
			continue
		}
		out = append(out, name)
	}
	return out
}

// splitTop splits s at commas outside parentheses.
func splitTop(s string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func firstWord(s string) string {
	f := strings.Fields(s)
	if len(f) > 1 {
		return f[0] + " " + f[1]
	}
	if len(f) == 1 {
		return f[0]
	}
	return ""
}

var (
	intlRE        = regexp.MustCompile(`\bIntl\s*\.`)
	toLocaleArgRE = regexp.MustCompile(`\.(toLocale(?:Date|Time)?String)\(\s*[^)\s]`)
)

// localeWarnings finds Intl and toLocale…String with arguments.
func localeWarnings(label, src string) []string {
	var out []string
	if intlRE.MatchString(src) {
		out = append(out, label+" uses Intl, which the server's script runtime does not have: it fails with \"ReferenceError: Intl is not defined\". "+
			"See the reference's Dates section for showing dates and times in local time")
	}
	if m := toLocaleArgRE.FindStringSubmatch(src); m != nil {
		out = append(out, fmt.Sprintf("%s calls %s with a locale or options: the server's script runtime ignores the locale, time zone and options "+
			"(on a number it fails with a RangeError). See the reference's Dates section for showing dates and times in local time", label, m[1]))
	}
	return out
}

var regexpStringRE = regexp.MustCompile("\\bRegExp\\(\\s*(\"(?:[^\"\\\\\\n]|\\\\.)*\"|'(?:[^'\\\\\\n]|\\\\.)*')")

// regexpStringWarnings finds new RegExp("\d+"): in a JavaScript string the
// single backslash is dropped, so the pattern is "d+".
func regexpStringWarnings(label, src string) []string {
	for _, m := range regexpStringRE.FindAllStringSubmatch(src, -1) {
		s := m[1][1 : len(m[1])-1]
		for i := 0; i+1 < len(s); i++ {
			if s[i] != '\\' {
				continue
			}
			if strings.IndexByte(`dDwWsSbB.`, s[i+1]) >= 0 {
				return []string{fmt.Sprintf("%s builds a regular expression from a string, RegExp(%s): in a JavaScript string the single backslash of \\%c is dropped, so the pattern does not match what it says. "+
					"Use a regex literal such as /\\%c+/ or double the backslash (\"\\\\%c+\")", label, shorten(m[1], 40), s[i+1], s[i+1], s[i+1])}
			}
			i++ // an escape such as \\ or \n
		}
	}
	return nil
}

// Rendered pages: a value encoded as JSON (with its quotes) inside an
// address made requests such as /_rx/live/%22name%22?token=%22...%22.
var (
	urlAttrRE      = regexp.MustCompile(`(?is)\b(href|src|action)\s*=\s*("[^"]*"|'[^']*')`)
	inlineScriptRE = regexp.MustCompile(`(?is)<script\b[^>]*>(.*?)</script\s*>`)
	// A whole value "\"name\"", or "name" right after / or = in
	// an address string.
	quotedJSRE     = regexp.MustCompile(`"\\"[^"'\\\s]{1,80}\\""|[/=]\\u0022[^"'\\\s]{1,80}\\u0022`)
	stringifyURLRE = regexp.MustCompile(`(?:['"\x60]/[^'"\x60\s]*['"\x60]\s*\+\s*|\?[a-z_]+=['"\x60]?\s*\+\s*|encodeURIComponent\(\s*)JSON\.stringify\(`)
)

// quotedURLWarnings finds JSON-quoted values in a page's addresses: in a
// link, image or form address, and in an inline script that embeds a
// value with its quotes or puts JSON.stringify into an address.
func quotedURLWarnings(page string) []string {
	const fix = "put the plain value in a data attribute (data-channel=\"{{.channel}}\") and read it with element.dataset, or write {{.channel}} into the script without JSON encoding it first"
	for _, m := range urlAttrRE.FindAllStringSubmatch(page, -1) {
		v := m[2]
		if strings.Contains(v, "%22") || strings.Contains(v, "&#34;") || strings.Contains(v, "&quot;") {
			return []string{fmt.Sprintf("the %s address %s holds a value in quotes (encoded as JSON): the request goes to the wrong address; %s", m[1], shorten(v, 80), fix)}
		}
	}
	for _, m := range inlineScriptRE.FindAllStringSubmatch(page, -1) {
		if q := quotedJSRE.FindString(m[1]); q != "" {
			return []string{fmt.Sprintf("an inline script gets a value that already has quotes (%s): the data holds a JSON-encoded string, so an address built from it has %%22 in it; %s", shorten(q, 60), fix)}
		}
		if stringifyURLRE.MatchString(m[1]) {
			return []string{"an inline script puts JSON.stringify(...) into an address: a string comes out with its quotes (%22 in the request); " + fix}
		}
	}
	return nil
}

var (
	isoTimeRE  = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?`)
	sentinelRE = regexp.MustCompile(`(?i)\b(?:999|9999|99999)\s*days?\b`)
)

// shownValueChecks finds machine values in a page's visible text: a raw
// ISO timestamp (2026-12-04T23:47:51.511Z) and 999 days, a "no data"
// stand-in shown as if it were real.
func shownValueChecks(page, text string) []string {
	var out []string
	if m := isoTimeRE.FindString(text); m != "" {
		out = append(out, fmt.Sprintf("the page %s shows a raw timestamp (%s): visitors read machine time, often in UTC. "+
			"Show it as a local date and time (see the reference's Dates section)", page, m))
	}
	if m := sentinelRE.FindString(text); m != "" {
		out = append(out, fmt.Sprintf("the page %s shows %q: a stand-in number for \"no data\" reads as a real value. Show a word such as \"never\" or leave it out when there is no value", page, m))
	}
	return out
}
