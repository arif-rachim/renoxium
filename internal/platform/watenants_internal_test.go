package platform

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// waTenantAllowed are the functions whose wa_ queries may run without a
// tenant_id filter, and why.
var waTenantAllowed = map[string]string{
	"WhatsAppAccountByNumber":     "the webhook finds the tenant from the number",
	"recordInbound":               "deduplicates Meta's message IDs, which are global",
	"ApplyWhatsAppEcho":           "deduplicates Meta's message IDs, which are global",
	"UpdateMessageStatus":         "delivery updates name only Meta's message ID",
	"RunWhatsAppJobs":             "the queue's daily cleanup covers every tenant",
	"cleanWhatsAppJobs":           "the queue's cleanup covers every tenant",
	"pruneWhatsAppMessages":       "retention covers every tenant",
	"SetWhatsAppAccountHealth":    "Meta's health webhooks name only the number",
	"agentRunsTodayAll":           "the global daily cap counts every tenant",
	"WhatsAppHealth":              "the operator's health totals cover every tenant",
	"OldestPendingWhatsAppJob":    "the monitor looks at the whole queue",
	"retryWhatsAppSyncs":          "the hourly sync sweep covers every tenant",
	"ensureWhatsAppAccounts":      "schema",
	"ensureWhatsAppConversations": "schema",
	"ensureWhatsAppJobs":          "schema",
	"ensureWhatsAppAgentTables":   "schema",
	"ensureAgentPlanTable":        "schema",
}

var waQuery = regexp.MustCompile(`(?is)^\s*(SELECT|UPDATE|DELETE)\b.*\bwa_(accounts|contacts|conversations|messages|jobs|knowledge|agent_profiles|agent_runs|agent_plans)\b`)

// Every SELECT, UPDATE and DELETE on a wa_ table filters by tenant_id,
// except in the allow-listed functions above.
func TestWhatsAppTenantQueries(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	used := map[string]bool{}
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				var q string
				switch x := n.(type) {
				case *ast.BinaryExpr:
					if x.Op != token.ADD {
						return true
					}
					q = joinLiterals(x)
				case *ast.BasicLit:
					q = unquote(x)
				default:
					return true
				}
				if !waQuery.MatchString(q) {
					return true
				}
				checked++
				if strings.Contains(q, "tenant_id") {
					return false
				}
				if _, ok := waTenantAllowed[fn.Name.Name]; ok {
					used[fn.Name.Name] = true
					return false
				}
				t.Errorf("%s: %s: query on a wa_ table without tenant_id: %s", fset.Position(n.Pos()), fn.Name.Name, strings.Join(strings.Fields(q), " "))
				return false
			})
		}
	}
	if checked < 30 {
		t.Fatalf("only %d queries found; the check is not reading the code", checked)
	}
	for name := range waTenantAllowed {
		if !used[name] && !strings.HasPrefix(name, "ensure") {
			t.Logf("allow-list entry %s is not needed any more", name)
		}
	}
}

// joinLiterals glues the string literals of a + chain; other operands
// (such as a column list constant) become a space.
func joinLiterals(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			return joinLiterals(x.X) + joinLiterals(x.Y)
		}
	case *ast.BasicLit:
		return unquote(x)
	case *ast.ParenExpr:
		return joinLiterals(x.X)
	}
	return " "
}

func unquote(l *ast.BasicLit) string {
	if l.Kind != token.STRING {
		return ""
	}
	s, err := strconv.Unquote(l.Value)
	if err != nil {
		return ""
	}
	return s
}
