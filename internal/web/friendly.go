package web

import (
	"regexp"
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
	r, size := utf8.DecodeRuneInString(m)
	m = string(unicode.ToUpper(r)) + m[size:]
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
	Plain plainError
}

func plainProblems(evs []applog.Event) []problemRow {
	rows := make([]problemRow, len(evs))
	for i, e := range evs {
		rows[i] = problemRow{Event: e, Plain: friendlyError(e.Message)}
	}
	return rows
}

// jobRow is a scheduled job with its last error in plain words.
type jobRow struct {
	platform.JobState
	Plain plainError
}

func plainJobs(jobs []platform.JobState) []jobRow {
	rows := make([]jobRow, len(jobs))
	for i, j := range jobs {
		rows[i] = jobRow{JobState: j}
		if j.Status == "error" {
			rows[i].Plain = friendlyError(j.Message)
		}
	}
	return rows
}
