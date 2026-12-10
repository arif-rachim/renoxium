package mcpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

func TestMain(m *testing.M) {
	sandbox.ServeWorkerIfRequested()
	os.Exit(m.Run())
}

// pickWorld is a platform with two owners, an app each, and an MCP client
// signed in as the first owner.
type pickWorld struct {
	p       *platform.Platform
	dir     string
	session *mcp.ClientSession
}

func newPickWorld(t *testing.T) *pickWorld {
	t.Helper()
	dir := t.TempDir()
	p, err := platform.New(platform.Config{DataDir: dir, AppsDomain: "renoxium.test", PublicScheme: "https"}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	for owner, app := range map[string]string{"usr_a": "mine", "usr_b": "theirs"} {
		if _, err := p.CreateApp(owner, app); err != nil {
			t.Fatal(err)
		}
		def := &appdef.App{
			Templates: map[string]string{"home": "<p>one</p>\n<button>Buy</button>\n"},
			Routes:    []appdef.Route{{Method: "GET", Path: "/", Template: "home"}},
		}
		if res, err := p.ApplyChange(context.Background(), app, def); err != nil || !res.OK {
			t.Fatalf("apply: %v %+v", err, res)
		}
	}
	s := New(p, Options{})
	verify := func(ctx context.Context, token string, r *http.Request) (*auth.TokenInfo, error) {
		return &auth.TokenInfo{UserID: "usr_a", Expiration: time.Now().Add(time.Hour)}, nil
	}
	srv := httptest.NewServer(Handler(s, verify, "https://renoxium.test/meta"))
	t.Cleanup(srv.Close)
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		r.Header.Set("Authorization", "Bearer x")
		return http.DefaultTransport.RoundTrip(r)
	})}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "pick"}, nil).Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: srv.URL, HTTPClient: hc}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return &pickWorld{p: p, dir: dir, session: cs}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// savePick saves a pick the way the picker on the preview does.
func (w *pickWorld) savePick(t *testing.T, app string) string {
	t.Helper()
	body := `{"url":"/","element":{"src":"home:2","tag":"button","text":"Buy"}}`
	r := httptest.NewRequest("POST", "https://"+app+"--preview.renoxium.test/_rx/pick", strings.NewReader(body))
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	w.p.ServeApp(rec, r)
	var out struct{ Code string }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Code == "" {
		t.Fatalf("save pick: %d %s", rec.Code, rec.Body)
	}
	return out.Code
}

// call returns a tool's structured result, or the error text it answered.
func (w *pickWorld) call(t *testing.T, tool string, args map[string]any) (map[string]any, string) {
	t.Helper()
	res, err := w.session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return nil, err.Error()
	}
	if res.IsError {
		var b strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		return nil, b.String()
	}
	out, _ := res.StructuredContent.(map[string]any)
	return out, ""
}

const noPickText = "No pick with this code in your Renoxium account. Check that the assistant is connected to the same Renoxium account as the browser you picked in."

func TestGetPickOwnerOnly(t *testing.T) {
	w := newPickWorld(t)
	mine, theirs := w.savePick(t, "mine"), w.savePick(t, "theirs")
	got, errText := w.call(t, "get_pick", map[string]any{"code": mine})
	if errText != "" || got["template"] != "home" || got["start_tag"] != "<button>" || got["line"] != float64(2) {
		t.Fatalf("own pick: %q %v", errText, got)
	}
	_, foreign := w.call(t, "get_pick", map[string]any{"code": theirs})
	_, unknown := w.call(t, "get_pick", map[string]any{"code": "ZZZZZZZZ"})
	if foreign != noPickText || unknown != noPickText {
		t.Fatalf("foreign %q, unknown %q", foreign, unknown)
	}
}

func TestGetPickAcceptsLink(t *testing.T) {
	w := newPickWorld(t)
	code := w.savePick(t, "mine")
	var first []byte
	for _, in := range []string{code, strings.ToLower(code), " https://renoxium.com/pick/" + code + "/?x=1 ", "https://renoxium.com/pick/" + code + "/"} {
		got, errText := w.call(t, "get_pick", map[string]any{"code": in})
		if errText != "" {
			t.Fatalf("%q: %s", in, errText)
		}
		b, _ := json.Marshal(got)
		if first == nil {
			first = b
		} else if string(first) != string(b) {
			t.Fatalf("%q answered differently:\n%s\n%s", in, first, b)
		}
	}
}

func TestGetPickExpired(t *testing.T) {
	w := newPickWorld(t)
	code := w.savePick(t, "mine")
	db, err := sql.Open("sqlite", "file:"+filepath.Join(w.dir, "platform.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := time.Now().UTC().Add(-31 * 24 * time.Hour).Format("2006-01-02T15:04:05.000000Z")
	if _, err := db.Exec(`UPDATE picks SET created_at = ? WHERE code = ?`, old, code); err != nil {
		t.Fatal(err)
	}
	_, errText := w.call(t, "get_pick", map[string]any{"code": code})
	if errText != "This pick is older than 30 days and was deleted. Pick the element again." {
		t.Fatalf("expired: %q", errText)
	}
}

func TestGetRecentPicksEmptyHint(t *testing.T) {
	w := newPickWorld(t)
	got, errText := w.call(t, "get_recent_picks", map[string]any{"app": "mine"})
	picks, ok := got["picks"].([]any)
	if errText != "" || !ok || len(picks) != 0 || !strings.HasPrefix(got["hint"].(string), "No element picked on this app in the last 24 hours.") {
		t.Fatalf("empty: %q %v", errText, got)
	}
	w.savePick(t, "mine")
	got, _ = w.call(t, "get_recent_picks", map[string]any{"app": "mine"})
	if picks, _ := got["picks"].([]any); len(picks) != 1 || got["hint"] != nil {
		t.Fatalf("one pick: %v", got)
	}
	if _, errText := w.call(t, "get_recent_picks", map[string]any{"app": "theirs"}); errText == "" {
		t.Fatal("another owner's app was read")
	}
}
