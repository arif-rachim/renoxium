package whatsapp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

const sampleWebhook = `{"object":"whatsapp_business_account","entry":[{"id":"WABA","changes":[{"field":"messages","value":{
"messaging_product":"whatsapp","metadata":{"display_phone_number":"971507318075","phone_number_id":"123"},
"contacts":[{"profile":{"name":"Fatima"},"wa_id":"971501234567"}],
"messages":[{"from":"971501234567","id":"wamid.A","timestamp":"1796630400","type":"text","text":{"body":"Hi, I need help"}},
{"from":"971501234567","id":"wamid.B","timestamp":"1796630401","type":"image","image":{"caption":"my receipt","id":"m1"}}],
"statuses":[{"id":"wamid.S","recipient_id":"971509999999","status":"failed","timestamp":"1796630402","errors":[{"code":131026,"title":"Message undeliverable","error_data":{"details":"not on WhatsApp"}}]}]}}]}]}`

func sign(payload, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerifySignature(t *testing.T) {
	if !VerifySignature([]byte(sampleWebhook), sign(sampleWebhook, "s3cret"), "s3cret") {
		t.Fatal("good signature refused")
	}
	for _, h := range []string{"", "sha256=zz", sign(sampleWebhook, "other"), sign(sampleWebhook+" ", "s3cret")} {
		if VerifySignature([]byte(sampleWebhook), h, "s3cret") {
			t.Fatalf("bad signature %q accepted", h)
		}
	}
	if VerifySignature([]byte(sampleWebhook), sign(sampleWebhook, ""), "") {
		t.Fatal("empty secret accepted")
	}
}

func TestParseWebhook(t *testing.T) {
	ev, err := ParseWebhook([]byte(sampleWebhook))
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.Messages) != 2 || len(ev.Statuses) != 1 {
		t.Fatalf("event: %+v", ev)
	}
	m := ev.Messages[0]
	if m.ID != "wamid.A" || m.From != "+971501234567" || m.Name != "Fatima" || m.Text != "Hi, I need help" || m.PhoneNumberID != "123" || m.Time.Unix() != 1796630400 {
		t.Fatalf("message: %+v", m)
	}
	if ev.Messages[1].Text != "[photo] my receipt" {
		t.Fatalf("image: %q", ev.Messages[1].Text)
	}
	st := ev.Statuses[0]
	if st.Status != "failed" || st.To != "+971509999999" || len(st.Errors) != 1 || st.Errors[0].Code != 131026 || st.Errors[0].Details != "not on WhatsApp" {
		t.Fatalf("status: %+v", st)
	}
	if _, err := ParseWebhook([]byte(`{"object":"page"}`)); err == nil {
		t.Fatal("other object accepted")
	}
}

func TestSendText(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := &CloudAPI{Token: "tok", PhoneNumberID: "123", BaseURL: srv.URL}
	if err := c.SendText(context.Background(), "+971501234567", "Hello"); err != nil {
		t.Fatal(err)
	}
	if got["type"] != "text" || got["to"] != "971501234567" || got["text"].(map[string]any)["body"] != "Hello" {
		t.Fatalf("request: %v", got)
	}
}
