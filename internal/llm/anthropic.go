package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// Anthropic calls the Claude Messages API.
type Anthropic struct {
	client    anthropic.Client
	model     string
	maxTokens int64
	effort    anthropic.OutputConfigEffort
	timeout   time.Duration
}

// AnthropicConfig configures NewAnthropic. Zero fields take the defaults
// of NewAnthropicFromEnv.
type AnthropicConfig struct {
	APIKey    string
	Model     string
	MaxTokens int64
	Timeout   time.Duration
	Effort    string
	BaseURL   string // tests only
}

// NewAnthropicFromEnv reads ANTHROPIC_API_KEY (required), WA_AGENT_MODEL
// (default claude-haiku-5-5), WA_AGENT_MAX_TOKENS (1024), WA_AGENT_TIMEOUT
// (20s) and WA_AGENT_EFFORT (low).
func NewAnthropicFromEnv() (*Anthropic, error) {
	cfg := AnthropicConfig{APIKey: strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")), Model: strings.TrimSpace(os.Getenv("WA_AGENT_MODEL")),
		Effort: strings.TrimSpace(os.Getenv("WA_AGENT_EFFORT")), BaseURL: os.Getenv("ANTHROPIC_BASE_URL")}
	if v := strings.TrimSpace(os.Getenv("WA_AGENT_MAX_TOKENS")); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("WA_AGENT_MAX_TOKENS: %q is not a positive number", v)
		}
		cfg.MaxTokens = n
	}
	if v := strings.TrimSpace(os.Getenv("WA_AGENT_TIMEOUT")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("WA_AGENT_TIMEOUT: %q is not a duration such as 30s", v)
		}
		cfg.Timeout = d
	}
	return NewAnthropic(cfg)
}

// NewAnthropic builds the client; the API key is required.
func NewAnthropic(cfg AnthropicConfig) (*Anthropic, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("ANTHROPIC_API_KEY is not set")
	}
	if cfg.Model == "" {
		cfg.Model = "claude-haiku-5-5"
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = 1024
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 20 * time.Second
	}
	if cfg.Effort == "" {
		cfg.Effort = "low"
	}
	switch cfg.Effort {
	case "low", "medium", "high", "xhigh", "max":
	default:
		return nil, fmt.Errorf("WA_AGENT_EFFORT: %q is not low, medium, high, xhigh or max", cfg.Effort)
	}
	// No SDK retries: the caller retries with its own pauses and fallback.
	opts := []option.RequestOption{option.WithAPIKey(cfg.APIKey), option.WithRequestTimeout(cfg.Timeout), option.WithMaxRetries(0)}
	if cfg.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(cfg.BaseURL))
	}
	return &Anthropic{client: anthropic.NewClient(opts...), model: cfg.Model, maxTokens: cfg.MaxTokens,
		effort: anthropic.OutputConfigEffort(cfg.Effort), timeout: cfg.Timeout}, nil
}

// Name implements Model.
func (a *Anthropic) Name() string { return a.model }

// MaxTokens and Timeout report the configuration, for logs and tests.
func (a *Anthropic) MaxTokens() int64       { return a.maxTokens }
func (a *Anthropic) Timeout() time.Duration { return a.timeout }

// Complete implements Model with one Messages API call.
func (a *Anthropic) Complete(ctx context.Context, r Request) (Response, error) {
	params := anthropic.MessageNewParams{
		Model:        anthropic.Model(a.model),
		MaxTokens:    a.maxTokens,
		OutputConfig: anthropic.OutputConfigParam{Effort: a.effort},
	}
	if r.System != "" {
		// The rules, tools and knowledge repeat on every call of a tenant:
		// cached, later calls read them at a tenth of the input price. A
		// prompt below the model's minimum is simply not cached.
		params.System = []anthropic.TextBlockParam{{Text: r.System, CacheControl: anthropic.NewCacheControlEphemeralParam()}}
	}
	for _, t := range r.Tools {
		schema := anthropic.ToolInputSchemaParam{Properties: t.Schema["properties"]}
		if req, ok := t.Schema["required"].([]string); ok {
			schema.Required = req
		}
		tool := anthropic.ToolParam{Name: t.Name, Description: anthropic.String(t.Description), InputSchema: schema}
		params.Tools = append(params.Tools, anthropic.ToolUnionParam{OfTool: &tool})
	}
	if len(params.Tools) > 0 {
		params.ToolChoice = anthropic.ToolChoiceUnionParam{OfAuto: &anthropic.ToolChoiceAutoParam{}}
	}
	for _, m := range r.Messages {
		if p, ok := m.Opaque.(anthropic.MessageParam); ok {
			params.Messages = append(params.Messages, p)
			continue
		}
		var blocks []anthropic.ContentBlockParamUnion
		for _, tr := range m.ToolResults {
			blocks = append(blocks, anthropic.NewToolResultBlock(tr.CallID, tr.Content, tr.IsError))
		}
		if m.Text != "" {
			blocks = append(blocks, anthropic.NewTextBlock(m.Text))
		}
		for _, tc := range m.ToolCalls {
			input := tc.Input
			if input == nil {
				input = map[string]any{}
			}
			blocks = append(blocks, anthropic.NewToolUseBlock(tc.ID, input, tc.Name))
		}
		if m.Role == "assistant" {
			params.Messages = append(params.Messages, anthropic.NewAssistantMessage(blocks...))
		} else {
			params.Messages = append(params.Messages, anthropic.NewUserMessage(blocks...))
		}
	}
	msg, err := a.client.Messages.New(ctx, params)
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			e := &APIError{Status: apiErr.StatusCode, Err: fmt.Errorf("%s: %s", a.model, apiErr.Message)}
			if apiErr.Response != nil {
				if secs, perr := strconv.Atoi(apiErr.Response.Header.Get("Retry-After")); perr == nil && secs > 0 {
					e.RetryAfter = time.Duration(secs) * time.Second
				}
			}
			return Response{}, e
		}
		return Response{}, fmt.Errorf("%s: %w", a.model, err)
	}
	// InputTokens counts every input token, cached or not, so the audit in
	// wa_agent_runs keeps showing the prompt's size.
	in := msg.Usage.InputTokens + msg.Usage.CacheReadInputTokens + msg.Usage.CacheCreationInputTokens
	out := Response{StopReason: string(msg.StopReason), InputTokens: int(in), OutputTokens: int(msg.Usage.OutputTokens),
		Opaque: msg.ToParam()}
	if msg.StopReason == anthropic.StopReasonRefusal {
		return out, nil
	}
	var text []string
	for _, block := range msg.Content {
		switch b := block.AsAny().(type) {
		case anthropic.TextBlock:
			text = append(text, b.Text)
		case anthropic.ToolUseBlock:
			call := ToolCall{ID: b.ID, Name: b.Name}
			if len(b.Input) > 0 {
				if err := json.Unmarshal(b.Input, &call.Input); err != nil {
					call.Input = map[string]any{}
				}
			}
			out.ToolCalls = append(out.ToolCalls, call)
		}
	}
	out.Text = strings.TrimSpace(strings.Join(text, "\n"))
	return out, nil
}
