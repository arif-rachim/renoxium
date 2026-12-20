// Package llm is the one way Renoxium calls a language model. Callers build a
// provider-neutral Request; Anthropic is the first implementation and Stub
// scripts answers for tests.
package llm

import (
	"context"
	"fmt"
	"time"
)

// Message is one turn of a conversation.
type Message struct {
	Role        string // "user" or "assistant"
	Text        string
	ToolCalls   []ToolCall   // assistant turns: tools the model asked for
	ToolResults []ToolResult // user turns: answers to those calls
	// Opaque is the provider's own copy of an assistant turn taken from
	// Response.Opaque (for example with thinking blocks). When set it is
	// sent back unchanged instead of Text and ToolCalls.
	Opaque any
}

// Tool is a function the model may call.
type Tool struct {
	Name, Description string
	Schema            map[string]any // JSON Schema of the input object
}

// ToolCall is one call the model asked for.
type ToolCall struct {
	ID, Name string
	Input    map[string]any
}

// ToolResult answers a ToolCall.
type ToolResult struct {
	CallID, Content string
	IsError         bool
}

// Request is one model call.
type Request struct {
	System   string
	Messages []Message
	Tools    []Tool
}

// Response is the model's answer.
type Response struct {
	Text                      string
	ToolCalls                 []ToolCall
	InputTokens, OutputTokens int
	StopReason                string // end_turn, tool_use, max_tokens, refusal, ...
	// Opaque is the assistant turn in the provider's own form; put it in
	// Message.Opaque to continue a tool loop.
	Opaque any
}

// Model answers requests.
type Model interface {
	Complete(ctx context.Context, r Request) (Response, error)
	Name() string
}

// APIError is an error answer from the provider, so callers can tell a
// request that will never work (most 4xx) from one worth retrying.
type APIError struct {
	Status     int           // HTTP status
	RetryAfter time.Duration // from a 429's retry-after header, when given
	Err        error
}

func (e *APIError) Error() string { return fmt.Sprintf("model API HTTP %d: %v", e.Status, e.Err) }
func (e *APIError) Unwrap() error { return e.Err }

// Retryable reports whether trying again later may succeed: rate limits,
// overload and server errors may; other 4xx (a wrong model name, a bad
// request, a bad key) will not.
func (e *APIError) Retryable() bool {
	return e.Status == 429 || e.Status >= 500 || e.Status == 408 || e.Status == 409
}

// Timeouter is a Model that says how long one call may take.
type Timeouter interface {
	Timeout() time.Duration
}
