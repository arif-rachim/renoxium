// Package ziina is a small client for the parts of the Ziina API that
// Renoxium uses: the connected account, payment intents (one-off payments
// on Ziina's hosted page), refunds and the account's webhook.
//
// Each merchant brings their own API key, made at
// https://ziina.com/business/connect ("Other builder or custom"). Such a key
// carries every scope. Ziina has no subscriptions, no card holds and no
// platform fee taken from a payment, so those stay on Stripe.
//
// API reference: https://docs.ziina.com/api-reference/introduction
package ziina

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultBaseURL is Ziina's API.
const DefaultBaseURL = "https://api-v2.ziina.com/api"

// Client calls the Ziina API with one merchant's API key.
type Client struct {
	Key     string
	BaseURL string // default DefaultBaseURL
	HTTP    *http.Client
}

// Error is an error answer from Ziina.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("ziina error (HTTP %d): %s", e.Status, e.Message)
}

// Unauthorized reports whether Ziina refused the key itself.
func (e *Error) Unauthorized() bool {
	return e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("ziina: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("ziina: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Message any    `json:"message"`
			Error   string `json:"error"`
		}
		msg := strings.TrimSpace(string(raw))
		if json.Unmarshal(raw, &e) == nil {
			switch m := e.Message.(type) {
			case string:
				msg = m
			case []any: // validation errors come as a list
				var parts []string
				for _, v := range m {
					parts = append(parts, fmt.Sprint(v))
				}
				msg = strings.Join(parts, "; ")
			default:
				if e.Error != "" {
					msg = e.Error
				}
			}
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return &Error{Status: resp.StatusCode, Message: msg}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// Account is the Ziina account a key belongs to.
type Account struct {
	ID          string `json:"account_id"`
	Type        string `json:"account_type"` // personal or business
	Status      string `json:"status"`       // onboarding, active, locked, deleted, restrictedTransfer
	Ziiname     string `json:"ziiname"`
	DisplayName string `json:"display_name"`
}

// Active reports whether the account can take payments.
func (a Account) Active() bool { return a.Status == "active" }

// GetAccount returns the account of the key.
func (c *Client) GetAccount(ctx context.Context) (Account, error) {
	var a Account
	return a, c.do(ctx, http.MethodGet, "/account", nil, &a)
}

// PaymentParams describes a payment on Ziina's hosted page.
type PaymentParams struct {
	Amount     int64  // in the currency's smallest unit, e.g. 1050 = 10.50 AED
	Currency   string // ISO 4217, e.g. AED
	Message    string // shown on the payment page
	SuccessURL string
	CancelURL  string
	FailureURL string
	Test       bool // a test payment: no money moves
}

// PaymentIntent is the part of a Ziina payment intent Renoxium needs.
type PaymentIntent struct {
	ID          string `json:"id"`
	AccountID   string `json:"account_id"`
	Amount      int64  `json:"amount"`
	Currency    string `json:"currency_code"`
	Status      string `json:"status"` // requires_payment_instrument, requires_user_action, pending, completed, failed, canceled
	RedirectURL string `json:"redirect_url"`
	// Settled is what reached the merchant's wallet, in AED.
	Settled *struct {
		Amount   int64  `json:"amount"`
		Currency string `json:"currency_code"`
	} `json:"settled"`
}

// CreatePaymentIntent starts a payment. Send the payer to RedirectURL.
func (c *Client) CreatePaymentIntent(ctx context.Context, p PaymentParams) (PaymentIntent, error) {
	in := map[string]any{"amount": p.Amount, "currency_code": strings.ToUpper(p.Currency)}
	for k, v := range map[string]string{"message": p.Message, "success_url": p.SuccessURL, "cancel_url": p.CancelURL, "failure_url": p.FailureURL} {
		if v != "" {
			in[k] = v
		}
	}
	if p.Test {
		in["test"] = true
	}
	var pi PaymentIntent
	return pi, c.do(ctx, http.MethodPost, "/payment_intent", in, &pi)
}

// GetPaymentIntent reads a payment intent.
func (c *Client) GetPaymentIntent(ctx context.Context, id string) (PaymentIntent, error) {
	var pi PaymentIntent
	return pi, c.do(ctx, http.MethodGet, "/payment_intent/"+pathEscape(id), nil, &pi)
}

// Refund is the part of a Ziina refund Renoxium needs.
type Refund struct {
	ID              string `json:"id"`
	PaymentIntentID string `json:"payment_intent_id"`
	Amount          int64  `json:"amount"`
	Currency        string `json:"currency_code"`
	Status          string `json:"status"` // pending, completed, failed
	Error           *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// CreateRefund refunds amount (smallest unit) of a completed payment. id
// is a UUID chosen by the caller: a retry with the same id is not repeated.
func (c *Client) CreateRefund(ctx context.Context, id, paymentIntent string, amount int64, currency string) (Refund, error) {
	var r Refund
	err := c.do(ctx, http.MethodPost, "/refund", map[string]any{"id": id, "payment_intent_id": paymentIntent, "amount": amount,
		"currency_code": strings.ToUpper(currency)}, &r)
	return r, err
}

// SetWebhook points the account's webhook at url. An account has one
// webhook: this replaces any earlier one. Ziina signs each delivery with
// secret (X-Hmac-Signature).
func (c *Client) SetWebhook(ctx context.Context, url, secret string) error {
	return c.do(ctx, http.MethodPost, "/webhook", map[string]string{"url": url, "secret": secret}, nil)
}

// Event is a webhook delivery.
type Event struct {
	Event string          `json:"event"` // payment_intent.status.updated or refund.status.updated
	Data  json.RawMessage `json:"data"`
}

// SignatureHeader carries a delivery's signature.
const SignatureHeader = "X-Hmac-Signature"

// ValidSignature checks a delivery's X-Hmac-Signature: the hex SHA-256
// HMAC of the body with the webhook's secret.
func ValidSignature(body []byte, signature, secret string) bool {
	if secret == "" || signature == "" {
		return false
	}
	got, err := hex.DecodeString(strings.TrimSpace(signature))
	if err != nil {
		return false
	}
	return hmac.Equal(got, Sign(body, secret))
}

// Sign returns the HMAC Ziina sends for body; tests use it.
func Sign(body []byte, secret string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return mac.Sum(nil)
}

// NewUUID returns a random version 4 UUID, for refund ids.
func NewUUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func pathEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Transfer is the part of a Ziina transfer Renoxium needs.
type Transfer struct {
	ID          string `json:"id"`
	AccountID   string `json:"account_id"`
	Amount      int64  `json:"amount"`
	Currency    string `json:"currency_code"`
	Status      string `json:"status"` // pending, completed, failed, canceled, requires_user_action, ...
	OperationID string `json:"operation_id"`
}

// CreateTransfer moves amount (smallest unit) from the key's wallet to
// the account to: an account id (a UUID) or a ziiname (with or without @).
// operationID is a UUID chosen by the caller: Ziina does not repeat a
// transfer sent again with the same operationID.
func (c *Client) CreateTransfer(ctx context.Context, operationID, to string, amount int64, currency, message string) (Transfer, error) {
	in := map[string]any{"operation_id": operationID, "amount": amount, "currency_code": strings.ToUpper(currency)}
	if IsAccountID(to) {
		in["to_account_ids"] = []string{to}
	} else {
		in["to_ziinames"] = []string{strings.TrimPrefix(to, "@")}
	}
	if message != "" {
		in["message"] = message
	}
	var t Transfer
	return t, c.do(ctx, http.MethodPost, "/transfer", in, &t)
}

// GetTransfer reads a transfer.
func (c *Client) GetTransfer(ctx context.Context, id string) (Transfer, error) {
	var t Transfer
	return t, c.do(ctx, http.MethodGet, "/transfer/"+pathEscape(id), nil, &t)
}

// IsAccountID reports whether s is a Ziina account id (a UUID) rather than
// a ziiname.
func IsAccountID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
				return false
			}
		}
	}
	return true
}
