package web_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// Every builder tool says what it does to the user's apps: ChatGPT's and
// Claude's directories refuse tools without annotations, and assistants use
// them to ask before changing anything.
func TestBuilderToolsAreAnnotated(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "owner@shop.ae")
	sess := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	res, err := sess.ListTools(context.Background(), nil)
	if err != nil || len(res.Tools) < 10 {
		t.Fatalf("tools: %v %d", err, len(res.Tools))
	}
	readOnly := map[string]bool{"list_apps": true, "get_app": true, "get_app_outline": true, "get_app_parts": true, "get_example": true, "get_logs": true, "get_sign_in_code": true, "get_pick": true, "get_recent_picks": true, "view_live_page": true,
		"view_page": true, "screenshot_preview": true}
	for _, tool := range res.Tools {
		a := tool.Annotations
		if a == nil || a.Title == "" || a.DestructiveHint == nil || a.OpenWorldHint == nil {
			t.Errorf("%s: incomplete annotations %+v", tool.Name, a)
			continue
		}
		if a.ReadOnlyHint != readOnly[tool.Name] {
			t.Errorf("%s: readOnlyHint = %v", tool.Name, a.ReadOnlyHint)
		}
		if a.ReadOnlyHint && *a.DestructiveHint {
			t.Errorf("%s: read-only and destructive", tool.Name)
		}
	}
}

// Muse is not offered get_sign_in_code (its guidelines ask that tool
// responses carry no credentials); every other client keeps it.
func TestMuseIsNotOfferedSignInCodes(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "owner@shop.ae")
	has := func(client string) bool {
		sess := e.mcpSession(e.connect(c, client).AccessToken)
		res, err := sess.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range res.Tools {
			if tool.Name == "get_sign_in_code" {
				return true
			}
		}
		return false
	}
	if !has(e.registerClient()) {
		t.Error("another assistant lost get_sign_in_code")
	}
	if has(e.registerNamedClient("Muse")) {
		t.Error("Muse is offered get_sign_in_code")
	}
}

// /connect/tools documents every tool the server offers, from the tools
// themselves, and /connect links to it.
func TestToolReferencePage(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "owner@shop.ae")
	sess := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	res, err := sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := http.Get(e.base + "/connect/tools")
	page := read(t, r)
	if r.StatusCode != 200 {
		t.Fatalf("/connect/tools: %d", r.StatusCode)
	}
	for _, tool := range res.Tools {
		if !strings.Contains(page, `id="`+tool.Name+`"`) {
			t.Errorf("no section for %s", tool.Name)
		}
	}
	for _, want := range []string{e.base + "/mcp", "Streamable HTTP", "PKCE", "<code>apps</code>", "Access token 12 hours", "refresh token 60 days",
		"Sensitive write", "confirm_url", "Not offered to Muse", "Renoxium takes 2% of each card payment", "A free account may have 3 apps", "up to 50",
		`href="/privacy"`, `href="/terms"`, "mailto:developer@renoxium.com", "Renoxium FZC", "10 screenshots per app per minute", "at most 300 per account every 10 minutes", "25 MB"} {
		if !strings.Contains(page, want) {
			t.Errorf("/connect/tools lacks %q", want)
		}
	}
	r, _ = http.Get(e.base + "/connect")
	if p := read(t, r); !strings.Contains(p, e.base+"/connect/tools") {
		t.Error("/connect does not point to the tool reference")
	}
}
