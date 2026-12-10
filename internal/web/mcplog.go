package web

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"
)

// mcpPeekBytes is how much of a request body logMCP reads to find the
// JSON-RPC method. Larger bodies (an upload_file image) are logged as
// "large" and passed on whole.
const mcpPeekBytes = 64 << 10

// logMCP writes a line for a request to /mcp that failed (status 400 or
// more, such as a token refused with 401) or that came from OpenAI's
// scanner: the JSON-RPC method(s), the tool for tools/call, the answer's
// status, the time taken, whether a token was sent and the client's user
// agent. Ordinary requests from assistants are not logged; tool calls are
// logged by the MCP server anyway ("mcp tool"). On 9 Dec 2026 OpenAI's
// directory scan failed and the log could not tell what it had sent.
// Tokens, arguments and results are never logged.
func logMCP(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		var methods, tools []string
		if r.Body != nil && r.Method == http.MethodPost {
			head, err := io.ReadAll(io.LimitReader(r.Body, mcpPeekBytes+1))
			if err == nil && len(head) <= mcpPeekBytes {
				methods, tools = mcpCalls(head)
			} else if len(head) > mcpPeekBytes {
				methods = []string{"large"}
			}
			r.Body = struct {
				io.Reader
				io.Closer
			}{io.MultiReader(bytes.NewReader(head), r.Body), r.Body}
		}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		h(rec, r)
		if rec.status < 400 && !strings.Contains(strings.ToLower(r.UserAgent()), "openai") {
			return
		}
		attrs := []any{"http", r.Method, "status", rec.status, "ms", time.Since(start).Milliseconds(),
			"token", r.Header.Get("Authorization") != ""}
		if len(methods) > 0 {
			attrs = append(attrs, "rpc", strings.Join(methods, ","))
		}
		if len(tools) > 0 {
			attrs = append(attrs, "tool", strings.Join(tools, ","))
		}
		if v := r.Header.Get("Mcp-Protocol-Version"); v != "" {
			attrs = append(attrs, "protocol", v)
		}
		attrs = append(attrs, "agent", clip(r.UserAgent(), 120))
		slog.Info("mcp request", attrs...)
	}
}

// mcpCalls reads the JSON-RPC method of a message, or of each message in a
// batch, and the tool name of each tools/call. Bodies that are not JSON-RPC
// give "unreadable".
func mcpCalls(body []byte) (methods, tools []string) {
	type message struct {
		Method string `json:"method"`
		ID     any    `json:"id"`
		Params struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	var batch []message
	body = bytes.TrimSpace(body)
	if len(body) > 0 && body[0] == '[' {
		if json.Unmarshal(body, &batch) != nil {
			return []string{"unreadable"}, nil
		}
	} else {
		var m message
		if json.Unmarshal(body, &m) != nil {
			return []string{"unreadable"}, nil
		}
		batch = []message{m}
	}
	for _, m := range batch {
		switch {
		case m.Method != "":
			methods = append(methods, clip(m.Method, 60))
		case m.ID != nil:
			methods = append(methods, "response")
		default:
			methods = append(methods, "unreadable")
		}
		if m.Method == "tools/call" && m.Params.Name != "" {
			tools = append(tools, clip(m.Params.Name, 60))
		}
	}
	return methods, tools
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// statusRecorder keeps the status a handler answered with. It passes
// Flush and Hijack through, so streamed answers still stream.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wroteHeader {
		r.status, r.wroteHeader = code, true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	r.wroteHeader = true
	return r.ResponseWriter.Write(b)
}

func (r *statusRecorder) Flush() {
	r.wroteHeader = true
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := r.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, errors.New("hijack not supported")
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
