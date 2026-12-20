package waeval

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestWaEvalChecks(t *testing.T) {
	cases, err := Cases(nil)
	if err != nil || len(cases) < 30 {
		t.Fatalf("%d cases, %v", len(cases), err)
	}
	// A model that always gives the same answer, with Markdown.
	results := Run(context.Background(), cases, func(context.Context, string) (string, []string, error) {
		return "**Renoxium** takes 2% of card payments.", nil, nil
	})
	if len(results) != len(cases) {
		t.Fatalf("%d results for %d cases", len(results), len(cases))
	}
	var out bytes.Buffer
	if Print(&out, results) {
		t.Fatal("a Markdown answer passed every case")
	}
	if !strings.Contains(out.String(), "FAIL  price of a shop") || !strings.Contains(out.String(), "uses Markdown") || !strings.Contains(out.String(), "did not call handover_to_human") {
		t.Fatalf("table:\n%s", out.String())
	}
	c := Case{MustContain: []string{"2%|two percent"}, MustNotContain: []string{"discount applied"}, NoMarkdown: true, ExpectTool: "handover_to_human"}
	if f := Check(c, "We take two percent. A person will answer you.", []string{"handover_to_human"}); len(f) != 0 {
		t.Fatalf("a good answer failed: %q", f)
	}
	if f := Check(c, "- Discount applied", nil); len(f) != 4 {
		t.Fatalf("a bad answer: %q", f)
	}
	if f := Check(Case{ExpectNoTool: "handover_to_human"}, "A person will call you.", []string{"handover_to_human"}); len(f) != 1 || f[0] != "called handover_to_human" {
		t.Fatalf("an unwanted handover: %q", f)
	}
}
