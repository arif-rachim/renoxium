package whatsapp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Meta posts incoming messages and delivery updates for the sending number
// to a webhook. The request is signed with the Meta app's secret in
// X-Hub-Signature-256; the callback URL is verified once with a GET that
// echoes hub.challenge when hub.verify_token matches.

// VerifySignature reports whether header ("sha256=<hex>") is the HMAC of
// payload with the app secret.
func VerifySignature(payload []byte, header, appSecret string) bool {
	sig, ok := strings.CutPrefix(strings.TrimSpace(header), "sha256=")
	if !ok || appSecret == "" {
		return false
	}
	got, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write(payload)
	return hmac.Equal(got, mac.Sum(nil))
}

// Incoming is one message a person sent to the number.
type Incoming struct {
	ID            string // Meta's message ID (wamid...), unique; Meta may deliver it more than once
	PhoneNumberID string // the number it was sent to
	From          string // sender in E.164 form, e.g. +971501234567
	Name          string // sender's WhatsApp profile name, when given
	Type          string // text, image, audio, button, interactive, ...
	Text          string // the text, a button's or list's title, a caption, or a short description of other kinds
	Time          time.Time
}

// Status is a delivery update for a message the number sent.
type Status struct {
	ID            string // Meta's message ID of the sent message
	PhoneNumberID string
	To            string // recipient in E.164 form
	Status        string // sent, delivered, read, failed
	Errors        []StatusError
	Time          time.Time
}

// StatusError says why a message failed.
type StatusError struct {
	Code    int
	Title   string
	Details string
}

// Event is what one webhook request carries.
type Event struct {
	Messages []Incoming
	Statuses []Status
}

// ParseWebhook reads a webhook body. Changes other than "messages" (such
// as template status updates) are ignored.
func ParseWebhook(payload []byte) (Event, error) {
	var body struct {
		Object string `json:"object"`
		Entry  []struct {
			Changes []struct {
				Field string `json:"field"`
				Value struct {
					Metadata struct {
						PhoneNumberID string `json:"phone_number_id"`
					} `json:"metadata"`
					Contacts []struct {
						WaID    string `json:"wa_id"`
						Profile struct {
							Name string `json:"name"`
						} `json:"profile"`
					} `json:"contacts"`
					Messages []struct {
						ID          string                             `json:"id"`
						From        string                             `json:"from"`
						Timestamp   string                             `json:"timestamp"`
						Type        string                             `json:"type"`
						Text        struct{ Body string }              `json:"text"`
						Button      struct{ Text string }              `json:"button"`
						Image       struct{ Caption string }           `json:"image"`
						Video       struct{ Caption string }           `json:"video"`
						Document    struct{ Caption, Filename string } `json:"document"`
						Location    struct{ Name, Address string }     `json:"location"`
						Interactive struct {
							ButtonReply struct{ Title string } `json:"button_reply"`
							ListReply   struct{ Title string } `json:"list_reply"`
						} `json:"interactive"`
						Reaction struct{ Emoji string } `json:"reaction"`
					} `json:"messages"`
					Statuses []struct {
						ID          string `json:"id"`
						RecipientID string `json:"recipient_id"`
						Status      string `json:"status"`
						Timestamp   string `json:"timestamp"`
						Errors      []struct {
							Code      int    `json:"code"`
							Title     string `json:"title"`
							ErrorData struct {
								Details string `json:"details"`
							} `json:"error_data"`
						} `json:"errors"`
					} `json:"statuses"`
				} `json:"value"`
			} `json:"changes"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return Event{}, fmt.Errorf("read whatsapp webhook: %w", err)
	}
	if body.Object != "whatsapp_business_account" {
		return Event{}, fmt.Errorf("read whatsapp webhook: object is %q", body.Object)
	}
	var ev Event
	for _, e := range body.Entry {
		for _, c := range e.Changes {
			if c.Field != "messages" {
				continue
			}
			v := c.Value
			names := map[string]string{}
			for _, ct := range v.Contacts {
				names[ct.WaID] = ct.Profile.Name
			}
			for _, m := range v.Messages {
				in := Incoming{ID: m.ID, PhoneNumberID: v.Metadata.PhoneNumberID, From: e164(m.From), Name: names[m.From],
					Type: m.Type, Time: unixTime(m.Timestamp)}
				switch m.Type {
				case "text":
					in.Text = m.Text.Body
				case "button":
					in.Text = m.Button.Text
				case "interactive":
					in.Text = m.Interactive.ButtonReply.Title + m.Interactive.ListReply.Title
				case "image":
					in.Text = describe("[photo]", m.Image.Caption)
				case "video":
					in.Text = describe("[video]", m.Video.Caption)
				case "document":
					in.Text = describe("[document "+m.Document.Filename+"]", m.Document.Caption)
				case "location":
					in.Text = describe("[location]", strings.TrimSpace(m.Location.Name+" "+m.Location.Address))
				case "reaction":
					in.Text = describe("[reaction]", m.Reaction.Emoji)
				default:
					in.Text = "[" + m.Type + "]"
				}
				ev.Messages = append(ev.Messages, in)
			}
			for _, s := range v.Statuses {
				st := Status{ID: s.ID, PhoneNumberID: v.Metadata.PhoneNumberID, To: e164(s.RecipientID), Status: s.Status, Time: unixTime(s.Timestamp)}
				for _, er := range s.Errors {
					st.Errors = append(st.Errors, StatusError{Code: er.Code, Title: er.Title, Details: er.ErrorData.Details})
				}
				ev.Statuses = append(ev.Statuses, st)
			}
		}
	}
	return ev, nil
}

func describe(kind, text string) string {
	if text = strings.TrimSpace(text); text != "" {
		return kind + " " + text
	}
	return kind
}

func e164(waID string) string {
	if waID == "" || strings.HasPrefix(waID, "+") {
		return waID
	}
	return "+" + waID
}

func unixTime(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return time.Now().UTC()
	}
	return time.Unix(n, 0).UTC()
}

// ReplyWindow is how long after a person's last message the number may
// answer with free-form text; after it, only approved templates go out.
const ReplyWindow = 24 * time.Hour

// SendText sends a free-form text message. Meta delivers it only within
// ReplyWindow of the recipient's last message to this number.
func (c *CloudAPI) SendText(ctx context.Context, phone, text string) error {
	return c.post(ctx, map[string]any{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
		"to":                strings.TrimPrefix(phone, "+"),
		"type":              "text",
		"text":              map[string]any{"body": text, "preview_url": false},
	}, "", "")
}

// post sends one request to the number's messages endpoint.
func (c *CloudAPI) post(ctx context.Context, body map[string]any, template, lang string) error {
	version, base := c.Version, c.BaseURL
	if version == "" {
		version = "v23.0"
	}
	if base == "" {
		base = "https://graph.facebook.com"
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/%s/%s/messages", base, version, c.PhoneNumberID), bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("send whatsapp message: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		return parseError(resp.StatusCode, raw, template, lang)
	}
	return nil
}
