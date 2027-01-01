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

// DefaultVersion is the Graph API version of the signup calls and the
// browser's FB.init when WHATSAPP_SIGNUP_API_VERSION is not set.
const DefaultVersion = "v27.0"

// VersionOrDefault is the Graph API version these calls use.
func (o *Onboarding) VersionOrDefault() string {
	if o.Version == "" {
		return DefaultVersion
	}
	return o.Version
}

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

// TokenInfo is what Meta says about a business token (debug_token).
type TokenInfo struct {
	AppID     string
	Valid     bool
	ExpiresAt int64    // Unix seconds; 0 means it does not expire
	WABAIDs   []string // WhatsApp Business Accounts the token may manage or message for
}

// HasWABA reports whether the token was granted the WhatsApp Business
// Account.
func (t TokenInfo) HasWABA(id string) bool {
	for _, w := range t.WABAIDs {
		if w == id {
			return true
		}
	}
	return false
}

// DebugToken asks Meta about a business token with the app's own token
// (app ID and secret), so a token from another app or without access to
// a WhatsApp Business Account is caught before it is used.
func (o *Onboarding) DebugToken(ctx context.Context, token string) (TokenInfo, error) {
	if o.AppID == "" || o.AppSecret == "" {
		return TokenInfo{}, ErrNoOnboarding
	}
	var out struct {
		Data struct {
			AppID          string `json:"app_id"`
			IsValid        bool   `json:"is_valid"`
			ExpiresAt      int64  `json:"expires_at"`
			GranularScopes []struct {
				Scope     string   `json:"scope"`
				TargetIDs []string `json:"target_ids"`
			} `json:"granular_scopes"`
		} `json:"data"`
	}
	q := url.Values{"input_token": {token}, "access_token": {o.AppID + "|" + o.AppSecret}}
	if err := o.call(ctx, http.MethodGet, "debug_token", "", q, nil, &out); err != nil {
		return TokenInfo{}, err
	}
	info := TokenInfo{AppID: out.Data.AppID, Valid: out.Data.IsValid, ExpiresAt: out.Data.ExpiresAt}
	seen := map[string]bool{}
	for _, g := range out.Data.GranularScopes {
		if g.Scope != "whatsapp_business_management" && g.Scope != "whatsapp_business_messaging" {
			continue
		}
		for _, id := range g.TargetIDs {
			if !seen[id] {
				seen[id] = true
				info.WABAIDs = append(info.WABAIDs, id)
			}
		}
	}
	return info, nil
}

// SignupNumber is one number of a merchant's WhatsApp Business Account.
type SignupNumber struct {
	ID                 string `json:"id"`
	DisplayPhoneNumber string `json:"display_phone_number"`
	VerifiedName       string `json:"verified_name"`
	// IsOnBizApp is true for a number that stays in the WhatsApp Business
	// app (coexistence); nil when Meta did not say.
	IsOnBizApp   *bool  `json:"is_on_biz_app,omitempty"`
	PlatformType string `json:"platform_type,omitempty"`
}

// PhoneNumbers lists the numbers of a WhatsApp Business Account.
func (o *Onboarding) PhoneNumbers(ctx context.Context, token, wabaID string) ([]SignupNumber, error) {
	var out struct {
		Data []SignupNumber `json:"data"`
	}
	err := o.call(ctx, http.MethodGet, url.PathEscape(wabaID)+"/phone_numbers", token,
		url.Values{"fields": {"id,display_phone_number,verified_name,is_on_biz_app,platform_type"}, "limit": {"100"}}, nil, &out)
	return out.Data, err
}

// OwnerBusiness reads the ID of the business portfolio that owns a
// WhatsApp Business Account.
func (o *Onboarding) OwnerBusiness(ctx context.Context, token, wabaID string) (string, error) {
	var out struct {
		Owner struct {
			ID string `json:"id"`
		} `json:"owner_business_info"`
	}
	err := o.call(ctx, http.MethodGet, url.PathEscape(wabaID), token, url.Values{"fields": {"owner_business_info"}}, nil, &out)
	return out.Owner.ID, err
}

// Sync types of SyncAppData, for a number that stays in the WhatsApp
// Business app. Each can be asked once, within 24 hours of onboarding.
const (
	SyncContacts = "smb_app_state_sync"
	SyncHistory  = "history"
)

// SyncAppData asks Meta to send the WhatsApp Business app's contacts or
// chat history as webhooks, and returns Meta's request ID.
func (o *Onboarding) SyncAppData(ctx context.Context, token, phoneNumberID, syncType string) (string, error) {
	var out struct {
		RequestID string `json:"request_id"`
	}
	err := o.call(ctx, http.MethodPost, url.PathEscape(phoneNumberID)+"/smb_app_data", token, nil,
		map[string]string{"messaging_product": "whatsapp", "sync_type": syncType}, &out)
	return out.RequestID, err
}

// ErrorCode is Meta's error code in err, or 0.
func ErrorCode(err error) int {
	var we *Error
	if errors.As(err, &we) {
		return we.Code
	}
	return 0
}

// CodePINMismatch is Meta's error when a number already has a two-step
// verification PIN and register was sent another one.
const CodePINMismatch = 133005

func (o *Onboarding) call(ctx context.Context, method, edge, token string, query url.Values, body, out any) (err error) {
	version, base := o.VersionOrDefault(), o.BaseURL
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
