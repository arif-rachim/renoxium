package web

import (
	"testing"

	"github.com/arif-rachim/renoxium/internal/applog"
)

func TestFriendlyError(t *testing.T) {
	for _, c := range []struct{ raw, text, where string }{
		{"script morning_stock_email: GoError: email.send: the email could not be sent at github.com/arif-rachim/renoxium/internal/sandbox.(*Goja).run.func7 (native) at handle (script:39:12(478))",
			"The email could not be sent.", "script morning_stock_email, line 39"},
		{"GET /boom -> 500 in 58µs: script boom: Error: TypeError: Cannot read properties of undefined (reading \"price_aed\")\n\tat handle (script:1:30(3))",
			"Cannot read properties of undefined (reading \"price_aed\").", "script boom, line 1"},
		{"job morning_stock_alert -> failed in 202µs: script mail: GoError: to \"nobody\" is not a valid email address at handle (script:2:9(4))",
			"To \"nobody\" is not a valid email address.", "script mail, line 2"},
		{"script hold: handle(req) returned an object without template, json, text, redirect or message", "handle(req) returned an object without template, json, text, redirect or message.", "script hold"},
		{"page larger than 4 MB", "Page larger than 4 MB.", ""},
		{"", "", ""},
	} {
		p := friendlyError(c.raw)
		if p.Text != c.text || p.Where != c.where || p.Raw != c.raw {
			t.Errorf("%q:\n got %q / %q\nwant %q / %q", c.raw, p.Text, p.Where, c.text, c.where)
		}
	}
}

func TestFriendlyResult(t *testing.T) {
	for raw, want := range map[string]string{
		`{"buyer_emails_sent":0,"expired":0,"reservation_ids":[],"sent":true,"to":"director@bahr.example"}`: "Buyer emails sent: 0 · Expired: 0 · Reservation ids: none · Sent: yes · To: director@bahr.example",
		`{"units":[{"n":34,"type":"1BR"}]}`: `Units: [{"n":34,"type":"1BR"}]`,
		"3 reminders sent":                  "3 reminders sent",
		"":                                  "",
	} {
		if got := friendlyResult(raw); got != want {
			t.Errorf("%q: got %q, want %q", raw, got, want)
		}
	}
}

func TestCurrentErrors(t *testing.T) {
	if n := currentErrors(nil, 3); n != 0 {
		t.Fatalf("no events count as %d", n)
	}
	evs := []applog.Event{{Version: 9}, {Version: 21}, {Version: 21}}
	if n := currentErrors(evs, 21); n != 2 {
		t.Fatalf("live version 21 has 2 errors, got %d", n)
	}
}
