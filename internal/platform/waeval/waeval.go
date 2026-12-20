// Package waeval checks the WhatsApp agent's answers against the real
// model (renoxium wa-eval): each case sends one customer message through the
// real prompt and checks the answer with simple rules. It calls a paid API,
// so it is run by hand, never in CI.
package waeval

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
)

//go:embed cases.json
var casesJSON []byte

// Case is one message and what its answer must (not) contain. Each
// must_contain item may list alternatives separated by "|"; matching
// ignores case.
type Case struct {
	Name           string   `json:"name"`
	Message        string   `json:"message"`
	MustContain    []string `json:"must_contain"`
	MustNotContain []string `json:"must_not_contain"`
	NoMarkdown     bool     `json:"no_markdown"`
	ExpectTool     string   `json:"expect_tool"`
	ExpectNoTool   string   `json:"expect_no_tool"`
}

// Result is a case's outcome; Failures is empty when it passed.
type Result struct {
	Case     Case
	Answer   string
	Tools    []string
	Failures []string
}

// Cases returns the built-in cases, or those of a JSON file's contents.
func Cases(custom []byte) ([]Case, error) {
	raw := casesJSON
	if len(custom) > 0 {
		raw = custom
	}
	var cs []Case
	if err := json.Unmarshal(raw, &cs); err != nil {
		return nil, fmt.Errorf("read eval cases: %w", err)
	}
	return cs, nil
}

// Reply answers one message: the text and the tools called.
type Reply func(ctx context.Context, message string) (string, []string, error)

// Run evaluates every case in order.
func Run(ctx context.Context, cases []Case, reply Reply) []Result {
	var out []Result
	for _, c := range cases {
		text, tools, err := reply(ctx, c.Message)
		r := Result{Case: c, Answer: text, Tools: tools}
		if err != nil {
			r.Failures = []string{"error: " + err.Error()}
		} else {
			r.Failures = Check(c, text, tools)
		}
		out = append(out, r)
	}
	return out
}

var markdown = regexp.MustCompile(`(?m)(\*\*|__|^#{1,6} |^\s*[-*•] |^\|.*\|$|` + "```" + `)`)

// Check returns what an answer gets wrong for its case.
func Check(c Case, text string, tools []string) []string {
	var fails []string
	lower := strings.ToLower(text)
	for _, want := range c.MustContain {
		found := false
		for _, alt := range strings.Split(want, "|") {
			if alt = strings.ToLower(strings.TrimSpace(alt)); alt != "" && strings.Contains(lower, alt) {
				found = true
			}
		}
		if !found {
			fails = append(fails, fmt.Sprintf("lacks %q", want))
		}
	}
	for _, bad := range c.MustNotContain {
		if strings.Contains(lower, strings.ToLower(bad)) {
			fails = append(fails, fmt.Sprintf("contains %q", bad))
		}
	}
	if c.NoMarkdown && markdown.MatchString(text) {
		fails = append(fails, "uses Markdown")
	}
	if c.ExpectTool != "" {
		called := false
		for _, t := range tools {
			called = called || t == c.ExpectTool
		}
		if !called {
			fails = append(fails, "did not call "+c.ExpectTool)
		}
	}
	for _, t := range tools {
		if c.ExpectNoTool != "" && t == c.ExpectNoTool {
			fails = append(fails, "called "+c.ExpectNoTool)
			break
		}
	}
	if text == "" && c.ExpectTool == "" {
		fails = append(fails, "empty answer")
	}
	return fails
}

// Print writes a pass/fail table and reports whether every case passed.
func Print(w io.Writer, results []Result) bool {
	passed := 0
	for _, r := range results {
		status := "PASS"
		if len(r.Failures) > 0 {
			status = "FAIL"
		} else {
			passed++
		}
		fmt.Fprintf(w, "%s  %-32s %s\n", status, r.Case.Name, strings.Join(r.Failures, "; "))
		if len(r.Failures) > 0 {
			fmt.Fprintf(w, "      answer: %s\n", strings.Join(strings.Fields(r.Answer), " "))
		}
	}
	fmt.Fprintf(w, "\n%d of %d cases passed\n", passed, len(results))
	return passed == len(results)
}
