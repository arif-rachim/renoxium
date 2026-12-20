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
	"time"
)

// Embedded Signup: a merchant connects their own number in Meta's popup,
// and the server finishes onboarding with the calls below, using the
// merchant's business token. Steps and payloads are in
// docs/whatsapp-embedded-signup.md.

// Onboarding makes the server-side Embedded Signup calls.
type Onboarding struct {
	AppID     string
	AppSecret string
	Version   string // Graph API version, default v27.0
	BaseURL   string // default https://graph.facebook.com
	Client    *http.Client
}

// NumberInfo is what Meta reports about a connected number.
type NumberInfo struct {
	DisplayPhoneNumber string `json:"display_phone_number"`
	VerifiedName       string `json:"verified_name"`
}

// ErrNoOnboarding is returned when the app ID or secret is missing.
var ErrNoOnboarding = errors.New("WHATSAPP_APP_ID and WHATSAPP_APP_SECRET are needed to connect numbers")

// ExchangeCode trades the code from the signup popup (valid 5 minutes)
// for the merchant's business token.
func (o *Onboarding) ExchangeCode(ctx context.Context, code string) (string, error) {
	if o.AppID == "" || o.AppSecret == "" {
		return "", ErrNoOnboarding
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	q := url.Values{"client_id": {o.AppID}, "client_secret": {o.AppSecret}, "code": {code}}
	if err := o.call(ctx, http.MethodGet, "oauth/access_token", "", q, nil, &out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", errors.New("whatsapp code exchange returned no token")
	}
	return out.AccessToken, nil
}

// SubscribeApp subscribes the app to the merchant's WhatsApp Business
// Account, so its webhooks reach Renoxium.
func (o *Onboarding) SubscribeApp(ctx context.Context, token, wabaID string) error {
	return o.call(ctx, http.MethodPost, url.PathEscape(wabaID)+"/subscribed_apps", token, nil, nil, &struct{}{})
}

// UnsubscribeApp stops the merchant's webhooks to the app.
func (o *Onboarding) UnsubscribeApp(ctx context.Context, token, wabaID string) error {
	return o.call(ctx, http.MethodDelete, url.PathEscape(wabaID)+"/subscribed_apps", token, nil, nil, &struct{}{})
}

// RegisterNumber registers a new number for Cloud API with a 6-digit
// two-step verification PIN. Numbers still in the WhatsApp Business app
// (coexistence) are already registered and skip this.
func (o *Onboarding) RegisterNumber(ctx context.Context, token, phoneNumberID, pin string) error {
	return o.call(ctx, http.MethodPost, url.PathEscape(phoneNumberID)+"/register", token, nil,
		map[string]string{"messaging_product": "whatsapp", "pin": pin}, &struct{}{})
}

// Number reads the display number and verified name of a number.
func (o *Onboarding) Number(ctx context.Context, token, phoneNumberID string) (NumberInfo, error) {
	var out NumberInfo
	err := o.call(ctx, http.MethodGet, url.PathEscape(phoneNumberID), token,
		url.Values{"fields": {"display_phone_number,verified_name"}}, nil, &out)
	return out, err
}

func (o *Onboarding) call(ctx context.Context, method, edge, token string, query url.Values, body, out any) (err error) {
	version, base := o.Version, o.BaseURL
	if version == "" {
		version = "v27.0"
	}
	if base == "" {
		base = "https://graph.facebook.com"
	}
	path := "/" + version + "/" + edge
	start, status := time.Now(), 0
	defer func() {
		// The path never holds a secret: the code and app secret are in the
		// query, which is not logged.
		attrs := []any{"method", method, "path", path, "status", status, "ms", time.Since(start).Milliseconds()}
		if err != nil {
			slog.Warn("whatsapp onboarding call failed", append(attrs, "err", err)...)
		} else {
			slog.Info("whatsapp onboarding call", attrs...)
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
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := o.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		// url.Error repeats the URL, which holds the code and app secret.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("call whatsapp %s: %w", path, err)
	}
	defer resp.Body.Close()
	status = resp.StatusCode
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read whatsapp %s: %w", path, err)
	}
	if status/100 != 2 {
		e := parseError(status, raw, "", "")
		if we, ok := e.(*Error); ok {
			we.Hint = "" // the hints are about Renoxium's own number's settings
		}
		return e
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("whatsapp %s answered something unexpected: %w", path, err)
	}
	return nil
}
