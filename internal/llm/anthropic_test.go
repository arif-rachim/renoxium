package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAnthropicComplete(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || (r.Header.Get("X-Api-Key") != "key-1" && r.Header.Get("Authorization") != "Bearer key-1") {
			t.Errorf("request %s, headers %v", r.URL.Path, r.Header)
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5","stop_reason":"tool_use",
"content":[{"type":"text","text":"Let me pass you to a person."},{"type":"tool_use","id":"toolu_1","name":"handover_to_human","input":{"reason":"asked"}}],
"usage":{"input_tokens":120,"output_tokens":30}}`))
	}))
	defer srv.Close()
	a, err := NewAnthropic(AnthropicConfig{APIKey: "key-1", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := a.Complete(context.Background(), Request{
		System:   "You answer for a shop.",
		Messages: []Message{{Role: "user", Text: "Can I talk to a person?"}},
		Tools: []Tool{{Name: "handover_to_human", Description: "Pass to a person.",
			Schema: map[string]any{"type": "object", "properties": map[string]any{"reason": map[string]any{"type": "string"}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got["model"] != "claude-haiku-5-5" || got["max_tokens"] != float64(1024) {
		t.Fatalf("model/max_tokens: %v %v", got["model"], got["max_tokens"])
	}
	if sys, _ := json.Marshal(got["system"]); string(sys) != `[{"cache_control":{"type":"ephemeral"},"text":"You answer for a shop.","type":"text"}]` {
		t.Fatalf("system: %s", sys)
	}
	if tc, _ := got["tool_choice"].(map[string]any); tc["type"] != "auto" {
		t.Fatalf("tool_choice: %v", got["tool_choice"])
	}
	if tools, _ := got["tools"].([]any); len(tools) != 1 || tools[0].(map[string]any)["name"] != "handover_to_human" {
		t.Fatalf("tools: %v", got["tools"])
	}
	if oc, _ := got["output_config"].(map[string]any); oc["effort"] != "low" {
		t.Fatalf("output_config: %v", got["output_config"])
	}
	if resp.Text != "Let me pass you to a person." || len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "handover_to_human" ||
		resp.ToolCalls[0].Input["reason"] != "asked" || resp.InputTokens != 120 || resp.OutputTokens != 30 || resp.StopReason != "tool_use" {
		t.Fatalf("response: %+v", resp)
	}

	// The assistant turn goes back unchanged with the tool result.
	_, err = a.Complete(context.Background(), Request{Messages: []Message{
		{Role: "user", Text: "Can I talk to a person?"},
		{Role: "assistant", Opaque: resp.Opaque},
		{Role: "user", ToolResults: []ToolResult{{CallID: "toolu_1", Content: "handed over"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	msgs, _ := got["messages"].([]any)
	raw, _ := json.Marshal(msgs)
	if len(msgs) != 3 || !json.Valid(raw) {
		t.Fatalf("messages: %s", raw)
	}
	last := msgs[2].(map[string]any)["content"].([]any)[0].(map[string]any)
	if last["type"] != "tool_result" || last["tool_use_id"] != "toolu_1" {
		t.Fatalf("tool result: %v", last)
	}
	if blocks := msgs[1].(map[string]any)["content"].([]any); len(blocks) != 2 {
		t.Fatalf("assistant turn not sent back whole: %s", raw)
	}
}

func TestAnthropicRefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"msg_2","type":"message","role":"assistant","model":"claude-haiku-5-5","stop_reason":"refusal",
"content":[{"type":"text","text":"partial"}],"usage":{"input_tokens":5,"output_tokens":1}}`))
	}))
	defer srv.Close()
	a, _ := NewAnthropic(AnthropicConfig{APIKey: "k", BaseURL: srv.URL})
	resp, err := a.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}})
	if err != nil || resp.StopReason != "refusal" || resp.Text != "" {
		t.Fatalf("refusal: %+v %v", resp, err)
	}
}

func TestNewAnthropicFromEnv(t *testing.T) {
	for _, k := range []string{"ANTHROPIC_API_KEY", "WA_AGENT_MODEL", "WA_AGENT_MAX_TOKENS", "WA_AGENT_TIMEOUT", "WA_AGENT_EFFORT", "ANTHROPIC_BASE_URL"} {
		t.Setenv(k, "")
	}
	if _, err := NewAnthropicFromEnv(); err == nil {
		t.Fatal("no key, no error")
	}
	t.Setenv("ANTHROPIC_API_KEY", "k")
	a, err := NewAnthropicFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if a.Name() != "claude-haiku-5-5" || a.MaxTokens() != 1024 || a.Timeout() != 20*time.Second || a.effort != "low" {
		t.Fatalf("defaults: %s %d %v %s", a.Name(), a.MaxTokens(), a.Timeout(), a.effort)
	}
	t.Setenv("WA_AGENT_MAX_TOKENS", "2048")
	t.Setenv("WA_AGENT_TIMEOUT", "1m")
	if a, err := NewAnthropicFromEnv(); err != nil || a.MaxTokens() != 2048 || a.Timeout() != time.Minute {
		t.Fatalf("overrides: %v", err)
	}
	t.Setenv("WA_AGENT_EFFORT", "turbo")
	if _, err := NewAnthropicFromEnv(); err == nil {
		t.Fatal("bad effort accepted")
	}
}

func TestAnthropicErrors(t *testing.T) {
	status := 404
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if status == 429 {
			w.Header().Set("Retry-After", "7")
		}
		w.WriteHeader(status)
		w.Write([]byte(`{"type":"error","error":{"type":"not_found_error","message":"model: claude-nope"}}`))
	}))
	defer srv.Close()
	a, _ := NewAnthropic(AnthropicConfig{APIKey: "k", BaseURL: srv.URL})
	_, err := a.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}})
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 404 || ae.Retryable() {
		t.Fatalf("404: %v", err)
	}
	status = 429
	_, err = a.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}})
	if !errors.As(err, &ae) || !ae.Retryable() || ae.RetryAfter != 7*time.Second {
		t.Fatalf("429: %v %+v", err, ae)
	}
}
