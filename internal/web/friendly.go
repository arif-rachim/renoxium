package web

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/arif-rachim/renoxium/internal/applog"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// plainError is an error message for an owner: what went wrong in plain words,
// and where (the script and line) for the assistant that fixes it. Raw keeps
// the full message for "technical details".
type plainError struct {
	Text, Where, Raw string
}

var (
	// "GET /boom -> 500 in 58µs: " in front of a request's error
	reqPrefix = regexp.MustCompile(`^[A-Z]+ \S+ -> \d{3} in [^:]+: `)
	// "Job morning_stock_alert -> failed in 202µs: " in front of a job's error
	jobPrefix = regexp.MustCompile(`^[Jj]ob [\w.-]+ -> failed in [^:]+: `)
	// "script morning_stock_email: " names the script
	scriptPrefix = regexp.MustCompile(`^script ([\w.-]+): `)
	// the engine's own frames, which mean nothing to an owner
	goFrame = regexp.MustCompile(`\s*at github\.com/\S+ \(native\)`)
	// "at handle (script:39:12(478))": the line in the app's script
	scriptLine = regexp.MustCompile(`\s*at \S+ \(script:(\d+):\d+(?:\(\d+\))?\)`)
	// "GoError: ", "Error: ", "TypeError: " and an API name such as "email.send: "
	errKind = regexp.MustCompile(`^(?:GoError|Error|TypeError|ReferenceError|RangeError|SyntaxError): `)
	apiName = regexp.MustCompile(`^[a-z]+\.[a-zA-Z]+: `)
)

// friendlyError turns an app's raw error into plainError. A message it cannot
// read is returned as it is.
func friendlyError(raw string) plainError {
	p := plainError{Raw: raw}
	m := strings.TrimSpace(raw)
	m = reqPrefix.ReplaceAllString(m, "")
	m = jobPrefix.ReplaceAllString(m, "")
	script := ""
	if s := scriptPrefix.FindStringSubmatch(m); s != nil {
		script, m = s[1], m[len(s[0]):]
	}
	line := ""
	if l := scriptLine.FindStringSubmatch(m); l != nil {
		line = l[1]
	}
	m = goFrame.ReplaceAllString(m, "")
	m = scriptLine.ReplaceAllString(m, "")
	for {
		n := errKind.ReplaceAllString(m, "")
		n = apiName.ReplaceAllString(n, "")
		if n == m {
			break
		}
		m = n
	}
	m = strings.TrimSpace(m)
	if m == "" {
		p.Text = strings.TrimSpace(raw)
		return p
	}
	// Capitalise a word, not a name from the code such as handle(req).
	first, _, _ := strings.Cut(m, " ")
	if !strings.ContainsAny(first, "()._") {
		r, size := utf8.DecodeRuneInString(m)
		m = string(unicode.ToUpper(r)) + m[size:]
	}
	if !strings.HasSuffix(m, ".") && !strings.HasSuffix(m, "?") && !strings.HasSuffix(m, "!") {
		m += "."
	}
	p.Text = m
	switch {
	case script != "" && line != "":
		p.Where = "script " + script + ", line " + line
	case script != "":
		p.Where = "script " + script
	case line != "":
		p.Where = "line " + line
	}
	return p
}

// problemRow is a logged error with its plain wording.
type problemRow struct {
	applog.Event
	Plain   plainError
	Version int // the version that logged the error, shown after its time
}

func plainProblems(evs []applog.Event) []problemRow {
	rows := make([]problemRow, len(evs))
	for i, e := range evs {
		rows[i] = problemRow{Event: e, Plain: friendlyError(e.Message), Version: e.Version}
	}
	return rows
}

// jobRow is a scheduled job with its last error in plain words, or what
// its last good run returned.
type jobRow struct {
	platform.JobState
	Plain  plainError
	Result string
}

// friendlyResult turns what a job returned into words: a JSON object becomes
// "Emails sent: 0 · Failed: 0"; anything else is shown as it is.
func friendlyResult(raw string) string {
	var obj map[string]any
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &obj) != nil || len(obj) == 0 {
		return raw
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		label := strings.ReplaceAll(k, "_", " ")
		if r, size := utf8.DecodeRuneInString(label); size > 0 {
			label = string(unicode.ToUpper(r)) + label[size:]
		}
		parts = append(parts, label+": "+resultValue(obj[k]))
	}
	return strings.Join(parts, " · ")
}

func resultValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "none"
	case string:
		return x
	case bool:
		return map[bool]string{true: "yes", false: "no"}[x]
	case float64:
		return fmt.Sprint(x)
	case []any:
		if len(x) == 0 {
			return "none"
		}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func plainJobs(jobs []platform.JobState) []jobRow {
	rows := make([]jobRow, len(jobs))
	for i, j := range jobs {
		rows[i] = jobRow{JobState: j}
		switch j.Status {
		case "error":
			rows[i].Plain = friendlyError(j.Message)
		case "ok":
			rows[i].Result = friendlyResult(j.Message)
		}
	}
	return rows
}
