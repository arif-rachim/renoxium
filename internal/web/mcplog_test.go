package web

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPCallsNamesMethodsAndTools(t *testing.T) {
	for _, c := range []struct{ body, methods, tools string }{
		{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`, "initialize", ""},
		{`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_sign_in_code","arguments":{"app":"x"}}}`, "tools/call", "get_sign_in_code"},
		{`[{"jsonrpc":"2.0","method":"notifications/initialized"},{"jsonrpc":"2.0","id":3,"method":"tools/list"}]`, "notifications/initialized,tools/list", ""},
		{`{"jsonrpc":"2.0","id":4,"result":{}}`, "response", ""},
		{`not json`, "unreadable", ""},
	} {
		m, tl := mcpCalls([]byte(c.body))
		if strings.Join(m, ",") != c.methods || strings.Join(tl, ",") != c.tools {
			t.Errorf("%s: methods %v tools %v", c.body, m, tl)
		}
	}
}

// One line per /mcp request, also for a refused token; the handler still
// gets the whole body; the token and the arguments are not logged.
func TestLogMCPLogsEveryRequest(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)

	body := `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"try_page","arguments":{"app":"secret-app"}}}`
	var got string
	h := logMCP(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		w.WriteHeader(http.StatusUnauthorized)
	})
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok-SECRET")
	req.Header.Set("User-Agent", "openai-mcp/1.0")
	h(httptest.NewRecorder(), req)
	if got != body {
		t.Fatalf("the handler got %q", got)
	}
	line := buf.String()
	for _, want := range []string{"mcp request", "status=401", "token=true", "rpc=tools/call", "tool=try_page", "agent=openai-mcp/1.0"} {
		if !strings.Contains(line, want) {
			t.Errorf("log lacks %q: %s", want, line)
		}
	}
	if strings.Contains(line, "SECRET") || strings.Contains(line, "secret-app") {
		t.Errorf("log has the token or the arguments: %s", line)
	}

	// A body larger than the peek still reaches the handler whole.
	buf.Reset()
	big := `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"upload_file","arguments":{"data":"` + strings.Repeat("A", mcpPeekBytes) + `"}}}`
	h(httptest.NewRecorder(), httptest.NewRequest("POST", "/mcp", strings.NewReader(big)))
	if got != big {
		t.Fatalf("large body cut: %d of %d bytes", len(got), len(big))
	}
	if !strings.Contains(buf.String(), "rpc=large") || !strings.Contains(buf.String(), "token=false") {
		t.Errorf("large body log: %s", buf.String())
	}

	// A request that succeeds is logged only when it comes from OpenAI.
	ok := logMCP(func(w http.ResponseWriter, r *http.Request) { io.ReadAll(r.Body) })
	list := `{"jsonrpc":"2.0","id":9,"method":"tools/list"}`
	for agent, logged := range map[string]bool{"Claude-User": false, "openai-mcp/1.0.0": true} {
		buf.Reset()
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(list))
		req.Header.Set("User-Agent", agent)
		ok(httptest.NewRecorder(), req)
		if strings.Contains(buf.String(), "mcp request") != logged {
			t.Errorf("%s: logged %v, want %v: %s", agent, !logged, logged, buf.String())
		}
	}
}
