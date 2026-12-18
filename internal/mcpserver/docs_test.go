package mcpserver

import (
	"os"
	"strings"
	"testing"
)

// The public tool reference (/connect/tools) is built from Docs. A tool
// added without a class or a side-effects line breaks it, so this test
// fails first; and a tool's class must agree with its annotations.
func TestEveryToolIsDocumented(t *testing.T) {
	docs, err := Docs()
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != len(toolClass) || len(docs) != len(sideEffects) {
		t.Fatalf("%d tools, %d classes, %d side-effect lines: remove entries for tools that are gone", len(docs), len(toolClass), len(sideEffects))
	}
	for _, d := range docs {
		if (d.Class == ClassRead) != d.ReadOnly {
			t.Errorf("%s: class %s but readOnly %v", d.Name, d.Class, d.ReadOnly)
		}
		if d.Description == "" || d.Title == "" {
			t.Errorf("%s: no title or description", d.Name)
		}
		for _, p := range d.Inputs {
			if p.Type == "" || p.Type == "any" {
				t.Errorf("%s.%s: no type", d.Name, p.Name)
			}
		}
	}
}

func TestIsMuseClient(t *testing.T) {
	for _, c := range []struct {
		name string
		uris []string
		want bool
	}{
		{"Muse", nil, true}, {"Meta Muse connector", nil, true}, {"x", []string{"https://platform.muse.ai/oauth/callback"}, true},
		{"Museum app", nil, false}, {"Claude", []string{"https://claude.ai/api/mcp/auth_callback"}, false}, {"x", []string{"https://notmuse.ai/cb"}, false},
	} {
		if got := IsMuseClient(c.name, c.uris); got != c.want {
			t.Errorf("%q %v: %v", c.name, c.uris, got)
		}
	}
}

// docs/muse-connector-submission.md lists every tool offered to Muse with
// its class; a tool added, removed or reclassified must be reflected there.
func TestMuseSubmissionListsEveryTool(t *testing.T) {
	b, err := os.ReadFile("../../docs/muse-connector-submission.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	docs, err := Docs()
	if err != nil {
		t.Fatal(err)
	}
	hidden := map[string]bool{}
	for _, n := range HiddenFromMuse {
		hidden[n] = true
	}
	for _, d := range docs {
		row := "| `" + d.Name + "` | " + string(d.Class) + " |"
		if hidden[d.Name] {
			if strings.Contains(doc, "| `"+d.Name+"` |") {
				t.Errorf("%s is not offered to Muse but is in the submission's tool table", d.Name)
			}
			continue
		}
		if !strings.Contains(doc, row) {
			t.Errorf("submission lacks the row %q", row)
		}
	}
}
