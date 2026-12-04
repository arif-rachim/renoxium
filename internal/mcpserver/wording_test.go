package mcpserver

import (
	"context"
	"regexp"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ChatGPT's permission prompts flagged Renoxium's tool descriptions as a
// "suspicious instruction". Descriptions state facts about the tool and the
// platform; they hold no orders aimed at the model.
var imperative = regexp.MustCompile(`(?i)\b(never|always|you must|must not|do not|don't|tell the user|put back|make sure|be sure to|ignore)\b`)

func listTools(t *testing.T) []*mcp.Tool {
	t.Helper()
	s := New(nil, Options{ConfirmRename: func(a, n string) string { return "" }, ConfirmDelete: func(a string) string { return "" }})
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := s.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "x"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res.Tools
}

func TestDescriptionsAreFacts(t *testing.T) {
	for _, tool := range listTools(t) {
		for _, loc := range imperative.FindAllStringIndex(tool.Description, -1) {
			d := tool.Description
			t.Errorf("%s: %q in …%s…", tool.Name, d[loc[0]:loc[1]], d[max(0, loc[0]-60):min(len(d), loc[1]+60)])
		}
	}
	if m := imperative.FindAllString(instructions, -1); len(m) > 0 {
		t.Errorf("instructions say %q", m)
	}
}
