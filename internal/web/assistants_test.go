package web_test

import (
	"database/sql"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The consent screen says which Renoxium account an assistant is being
// connected to and what it can and cannot do; the account page lists
// connected assistants and disconnects one at once.
func TestConsentNamesTheAccountAndAssistantsCanBeDisconnected(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "lina@read.ae")
	clientID := e.registerClient()
	_, challenge := pkce()
	r, _ := c.Get(e.base + e.authorizeURL(clientID, challenge))
	page := read(t, r)
	for _, want := range []string{"Connect Test Agent to your Renoxium account", `<strong>lina@read.ae</strong>`, "Renoxium account · Free plan · 0 apps",
		"Not you? Switch account", "Test Agent cannot", "it only sends you a link, and you confirm", "you go back to <strong>localhost:9999</strong>",
		"Connect Test Agent to this account", "Don't connect", "disconnect Test Agent at any time"} {
		if !strings.Contains(page, want) {
			t.Errorf("consent page lacks %q", want)
		}
	}
	if strings.Contains(page, `href="/signup"`) || strings.Contains(page, `href="/login"`) {
		t.Error("the consent page's header offers to sign in, though the owner is signed in")
	}
	if strings.Contains(page, "<code>") {
		t.Error("the return address is in a code block again (it breaks the sentence on the sign-in layout)")
	}

	tok := e.connect(c, clientID)
	mcpStatus := func() int {
		req, _ := http.NewRequest("POST", e.base+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := mcpStatus(); code != 200 {
		t.Fatalf("connected agent: %d", code)
	}
	r, _ = c.Get(e.base + "/account")
	page = read(t, r)
	if !strings.Contains(page, "Connected AI assistants") || !strings.Contains(page, "<strong>Test Agent</strong>") || !strings.Contains(page, "localhost:9999") ||
		!strings.Contains(page, "Connected ") {
		t.Fatalf("account page: %s", page)
	}

	// Another account cannot disconnect it.
	other := e.browser()
	e.signup(other, "eve@x.ae")
	other.PostForm(e.base+"/account/assistants/disconnect", url.Values{"csrf": {e.csrf(other, "/account")}, "client": {clientID}})
	if code := mcpStatus(); code != 200 {
		t.Fatal("another account disconnected the agent")
	}
	// The owner disconnects it: its token stops working at once.
	r, _ = c.PostForm(e.base+"/account/assistants/disconnect", url.Values{"csrf": {e.csrf(c, "/account")}, "client": {clientID}})
	if page := read(t, r); r.StatusCode != 200 || !strings.Contains(page, "Test Agent was disconnected") || strings.Contains(page, "<strong>Test Agent</strong>") {
		t.Fatalf("disconnect: %d %s", r.StatusCode, page)
	}
	if code := mcpStatus(); code != http.StatusUnauthorized {
		t.Fatalf("disconnected agent: %d", code)
	}
	if r, _ := c.PostForm(e.base+"/account/assistants/disconnect", url.Values{"client": {clientID}}); r.StatusCode != http.StatusForbidden {
		t.Fatal("disconnect without the form token")
	}
}

// Claude and ChatGPT register again on each connection, so the account page
// groups connections by host, and "Disconnect unused" removes only those not
// used in the last 30 days (or never used).
func TestAssistantsAreGroupedAndUnusedOnesDisconnected(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "huda@group.ae")
	var ids []string
	for i := 0; i < 3; i++ {
		id := e.registerClient()
		e.connect(c, id)
		ids = append(ids, id)
	}
	r, _ := c.Get(e.base + "/account")
	page := read(t, r)
	if strings.Count(page, "<strong>Test Agent</strong>") != 3 || !strings.Contains(page, "2 older connections") {
		t.Fatalf("three connections of one host should be one group with 2 older ones: %s", page)
	}
	if strings.Contains(page, "Disconnect unused") {
		t.Fatal("nothing is unused yet, so the button is hidden")
	}

	// One connection was last used 40 days ago, another never.
	db, err := sql.Open("sqlite", "file:"+filepath.Join(e.dir, "accounts.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := time.Now().Add(-40 * 24 * time.Hour).Unix()
	if _, err := db.Exec(`UPDATE grants SET last_used_at = ? WHERE client_id = ?`, old, ids[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE grants SET last_used_at = 0 WHERE client_id = ?`, ids[1]); err != nil {
		t.Fatal(err)
	}
	r, _ = c.Get(e.base + "/account")
	if page := read(t, r); !strings.Contains(page, `action="/account/assistants/disconnect-unused"`) || !strings.Contains(page, `data-confirm="Disconnect unused assistants?"`) {
		t.Fatalf("the Disconnect unused button is missing: %s", page)
	}

	// Without the form token nothing is removed.
	if r, _ := c.PostForm(e.base+"/account/assistants/disconnect-unused", nil); r.StatusCode != http.StatusForbidden {
		t.Fatalf("disconnect-unused without the form token: %d", r.StatusCode)
	}
	if n := len(e.connections(t, c)); n != 3 {
		t.Fatalf("a refused request removed connections: %d left", n)
	}

	r, _ = c.PostForm(e.base+"/account/assistants/disconnect-unused", url.Values{"csrf": {e.csrf(c, "/account")}})
	if r.StatusCode != http.StatusSeeOther || r.Header.Get("Location") != "/account#assistants" {
		t.Fatalf("disconnect-unused: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
	left := e.connections(t, c)
	if len(left) != 1 || left[0] != ids[2] {
		t.Fatalf("only the connection used today survives: %v", left)
	}
}

// connections lists the client ids connected to the browser's account.
func (e *env) connections(t *testing.T, c *http.Client) []string {
	r, _ := c.Get(e.base + "/account")
	page := read(t, r)
	var ids []string
	for _, part := range strings.Split(page, `name="client" value="`)[1:] {
		ids = append(ids, part[:strings.Index(part, `"`)])
	}
	return ids
}
