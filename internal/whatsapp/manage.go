package whatsapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// The calls below read and change the WhatsApp Business Account itself
// (its numbers, message templates and subscribed apps) rather than send
// messages. They need the whatsapp_business_management permission on the
// same system user token, and WABAID.

// ErrNoWABA is returned when WABAID is not set.
var ErrNoWABA = errors.New("WHATSAPP_WABA_ID is not set")

// PhoneNumber is one number of the WhatsApp Business Account.
type PhoneNumber struct {
	ID                 string `json:"id"`
	DisplayPhoneNumber string `json:"display_phone_number"`
	VerifiedName       string `json:"verified_name"`
	QualityRating      string `json:"quality_rating"`       // GREEN, YELLOW, RED, UNKNOWN
	MessagingLimitTier string `json:"messaging_limit_tier"` // e.g. TIER_250
	Status             string `json:"status"`               // e.g. CONNECTED
}

// Template is one message template of the account.
type Template struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Language       string `json:"language"`
	Category       string `json:"category"`
	Status         string `json:"status"` // APPROVED, PENDING, REJECTED, PAUSED, DISABLED
	RejectedReason string `json:"rejected_reason"`
}

// NewTemplate is a template to submit for Meta's review. Only a body
// component is sent; {{1}}, {{2}}... in Body need one example each.
type NewTemplate struct {
	Name     string
	Language string // e.g. en, ar
	Category string // UTILITY
	Body     string
	Examples []string
}

// CreatedTemplate is Meta's answer to a new template.
type CreatedTemplate struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Category string `json:"category"`
}

// SubscribedApp is an app that receives the account's webhooks.
type SubscribedApp struct {
	ID   string
	Name string
	Link string
}

var (
	templateName = regexp.MustCompile(`^[a-z0-9_]{1,512}$`)
	templateVar  = regexp.MustCompile(`\{\{\s*(\d+)\s*\}\}`)
)

// Check reports what is wrong with the template before it is sent.
func (t NewTemplate) Check() error {
	switch {
	case !templateName.MatchString(t.Name):
		return errors.New("the name may only hold lowercase letters, digits and underscores")
	case t.Language == "":
		return errors.New("choose a language")
	case t.Category == "":
		return errors.New("choose a category")
	case strings.TrimSpace(t.Body) == "":
		return errors.New("write the body text")
	case len([]rune(t.Body)) > 1024:
		return errors.New("the body text is longer than 1,024 characters")
	}
	if n := TemplateVariables(t.Body); len(t.Examples) != n {
		return fmt.Errorf("the body has %d variable(s) like {{1}}; give exactly %d example value(s), one per line", n, n)
	}
	return nil
}

// TemplateVariables counts the distinct {{n}} variables in a body.
func TemplateVariables(body string) int {
	seen := map[string]bool{}
	for _, m := range templateVar.FindAllStringSubmatch(body, -1) {
		seen[m[1]] = true
	}
	return len(seen)
}

// PhoneNumbers lists the account's phone numbers.
func (c *CloudAPI) PhoneNumbers(ctx context.Context) ([]PhoneNumber, error) {
	var out struct {
		Data []PhoneNumber `json:"data"`
	}
	err := c.graph(ctx, http.MethodGet, "phone_numbers",
		url.Values{"fields": {"display_phone_number,verified_name,quality_rating,messaging_limit_tier,status"}}, nil, &out)
	return out.Data, err
}

// Templates lists the account's message templates (the first 200).
func (c *CloudAPI) Templates(ctx context.Context) ([]Template, error) {
	var out struct {
		Data []Template `json:"data"`
	}
	err := c.graph(ctx, http.MethodGet, "message_templates",
		url.Values{"fields": {"name,language,category,status,rejected_reason"}, "limit": {"200"}}, nil, &out)
	return out.Data, err
}

// CreateTemplate submits a new template for review.
func (c *CloudAPI) CreateTemplate(ctx context.Context, t NewTemplate) (CreatedTemplate, error) {
	var out CreatedTemplate
	if err := t.Check(); err != nil {
		return out, err
	}
	body := map[string]any{"type": "BODY", "text": t.Body}
	if len(t.Examples) > 0 {
		body["example"] = map[string]any{"body_text": [][]string{t.Examples}}
	}
	err := c.graph(ctx, http.MethodPost, "message_templates", nil, map[string]any{
		"name": t.Name, "language": t.Language, "category": t.Category, "components": []any{body},
	}, &out)
	return out, err
}

// SubscribedApps lists the apps that receive the account's webhooks.
func (c *CloudAPI) SubscribedApps(ctx context.Context) ([]SubscribedApp, error) {
	var out struct {
		Data []struct {
			App struct {
				ID   string `json:"id"`
				Name string `json:"name"`
				Link string `json:"link"`
			} `json:"whatsapp_business_api_data"`
		} `json:"data"`
	}
	if err := c.graph(ctx, http.MethodGet, "subscribed_apps", nil, nil, &out); err != nil {
		return nil, err
	}
	apps := make([]SubscribedApp, 0, len(out.Data))
	for _, d := range out.Data {
		apps = append(apps, SubscribedApp{ID: d.App.ID, Name: d.App.Name, Link: d.App.Link})
	}
	return apps, nil
}

// graph calls /{WABAID}/{edge} and decodes the answer into out. Every
// call is logged, without the token.
func (c *CloudAPI) graph(ctx context.Context, method, edge string, query url.Values, body, out any) (err error) {
	if c.WABAID == "" {
		return ErrNoWABA
	}
	version, base := c.Version, c.BaseURL
	if version == "" {
		version = "v23.0"
	}
	if base == "" {
		base = "https://graph.facebook.com"
	}
	path := fmt.Sprintf("/%s/%s/%s", version, c.WABAID, edge)
	start, status := time.Now(), 0
	defer func() {
		attrs := []any{"method", method, "path", path, "status", status, "ms", time.Since(start).Milliseconds()}
		if err != nil {
			slog.Warn("whatsapp management call failed", append(attrs, "err", err)...)
		} else {
			slog.Info("whatsapp management call", attrs...)
		}
	}()
	u := base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("call whatsapp %s: %w", edge, err)
	}
	defer resp.Body.Close()
	status = resp.StatusCode
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("read whatsapp %s: %w", edge, err)
	}
	if status/100 != 2 {
		e := parseError(status, raw, "", "")
		if we, ok := e.(*Error); ok {
			switch we.Code {
			case 100:
				we.Hint = "a field is wrong; check WHATSAPP_WABA_ID (the WhatsApp Business Account ID, not the phone number ID)"
			case 10, 200:
				we.Hint = "the token lacks whatsapp_business_management; generate the system user token again with that permission"
			}
		}
		return e
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("whatsapp %s answered something unexpected: %w", edge, err)
	}
	return nil
}
