package mcpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

// editorWorld is an app owned by usr_a with usr_b as its editor, and a way
// to connect as any user.
type editorWorld struct {
	p   *platform.Platform
	srv *httptest.Server
}

func newEditorWorld(t *testing.T) *editorWorld {
	t.Helper()
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https"}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if _, err := p.CreateApp("usr_a", "omar-shop"); err != nil {
		t.Fatal(err)
	}
	def := &appdef.App{Templates: map[string]string{"home": "<p>one</p>\n"}, Routes: []appdef.Route{{Method: "GET", Path: "/", Template: "home"}}}
	if res, err := p.ApplyChange(context.Background(), "omar-shop", def); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	token, err := p.InviteEditor("omar-shop", "ed@shop.ae", "usr_a", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.AcceptInvite(token, platform.Caller{UserID: "usr_b", Email: "ed@shop.ae", EmailConfirmed: true}); err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{"usr_a": "omar@shop.ae", "usr_b": "ed@shop.ae"}
	s := New(p, Options{ConfirmPublish: func(app string, v int) string { return "https://renoxium.test/apps/" + app + "/publish" },
		ConfirmRename: func(app, to string) string { return "https://renoxium.test/rename" }, ConfirmDelete: func(app string) string { return "https://renoxium.test/delete" },
		UserLabel: func(id string) string { return labels[id] }})
	verify := func(ctx context.Context, token string, r *http.Request) (*auth.TokenInfo, error) {
		return &auth.TokenInfo{UserID: token, Expiration: time.Now().Add(time.Hour), Extra: map[string]any{"label": labels[token], "client": "Claude"}}, nil
	}
	srv := httptest.NewServer(Handler(s, verify, "https://renoxium.test/meta"))
	t.Cleanup(srv.Close)
	return &editorWorld{p: p, srv: srv}
}

// as connects as user and returns a call function like pickWorld.call.
func (w *editorWorld) as(t *testing.T, user string) func(tool string, args map[string]any) (map[string]any, string) {
	t.Helper()
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		r.Header.Set("Authorization", "Bearer "+user)
		return http.DefaultTransport.RoundTrip(r)
	})}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t"}, nil).Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: w.srv.URL, HTTPClient: hc}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	pw := &pickWorld{session: cs}
	return func(tool string, args map[string]any) (map[string]any, string) { return pw.call(t, tool, args) }
}

func TestEditorUsesTools(t *testing.T) {
	w := newEditorWorld(t)
	ed := w.as(t, "usr_b")

	out, errText := ed("list_apps", nil)
	if errText != "" {
		t.Fatal(errText)
	}
	apps, _ := out["apps"].([]any)
	if len(apps) != 1 || apps[0].(map[string]any)["app"] != "omar-shop" || apps[0].(map[string]any)["role"] != "editor" || apps[0].(map[string]any)["owner_label"] != "omar@shop.ae" {
		t.Fatalf("list_apps: %v", out)
	}
	if _, errText := ed("edit_app", map[string]any{"app": "omar-shop", "base_version": 1, "edits": []map[string]any{{"target": "templates.home", "old_text": "one", "new_text": "two"}}}); errText != "" {
		t.Fatal(errText)
	}
	// The change names its author and assistant in the activity log.
	acts, _ := w.p.Activity("omar-shop", 10)
	if len(acts) == 0 || acts[0].Action != "version.saved" || acts[0].ActorLabel != "ed@shop.ae" || acts[0].Channel != "mcp:Claude" || acts[0].Detail != "version 2" {
		t.Fatalf("activity: %+v", acts)
	}
	// A stale base_version names who saved the newer one.
	if out, _ := w.as(t, "usr_a")("edit_app", map[string]any{"app": "omar-shop", "base_version": 1, "edits": []map[string]any{{"target": "templates.home", "old_text": "two", "new_text": "three"}}}); !strings.Contains(stringify(out), "saved by ed@shop.ae") {
		t.Fatalf("stale edit: %v", out)
	}

	if _, errText := ed("publish", map[string]any{"app": "omar-shop", "version": 2}); !strings.Contains(errText, "ask the app's owner") {
		t.Fatalf("publish without permission: %q", errText)
	}
	w.p.SetMayPublish("omar-shop", "ed@shop.ae", true)
	if out, errText := ed("publish", map[string]any{"app": "omar-shop", "version": 2}); errText != "" || out["confirm_url"] == nil {
		t.Fatalf("publish: %v %q", out, errText)
	}
	for tool, args := range map[string]map[string]any{"rename_app": {"app": "omar-shop", "new_name": "noor-shop"}, "delete_app": {"app": "omar-shop"}} {
		if _, errText := ed(tool, args); !strings.Contains(errText, "only the app's owner") {
			t.Errorf("%s: %q", tool, errText)
		}
	}

	// Strangers find nothing; a removed editor neither.
	if _, errText := w.as(t, "usr_c")("get_app_outline", map[string]any{"app": "omar-shop"}); !strings.Contains(errText, "not found") {
		t.Fatalf("stranger: %q", errText)
	}
	w.p.RemoveMember("omar-shop", "ed@shop.ae")
	if _, errText := ed("get_app_outline", map[string]any{"app": "omar-shop"}); !strings.Contains(errText, "not found") {
		t.Fatalf("removed editor: %q", errText)
	}
}

func stringify(v any) string {
	var b strings.Builder
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			b.WriteString(x + " ")
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	return b.String()
}

// Every tool that names an app says what it does to it.
func TestToolAction(t *testing.T) {
	w := newEditorWorld(t)
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		r.Header.Set("Authorization", "Bearer usr_a")
		return http.DefaultTransport.RoundTrip(r)
	})}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t"}, nil).Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: w.srv.URL, HTTPClient: hc}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	noApp := map[string]bool{"list_apps": true, "create_app": true, "get_example": true}
	for _, tool := range res.Tools {
		if _, ok := toolAction[tool.Name]; !ok && !noApp[tool.Name] {
			t.Errorf("%s has no entry in toolAction", tool.Name)
		}
	}
}
