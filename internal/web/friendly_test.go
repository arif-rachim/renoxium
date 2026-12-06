package web

import "testing"

func TestFriendlyError(t *testing.T) {
	for _, c := range []struct{ raw, text, where string }{
		{"script morning_stock_email: GoError: email.send: the email could not be sent at github.com/arif-rachim/renoxium/internal/sandbox.(*Goja).run.func7 (native) at handle (script:39:12(478))",
			"The email could not be sent.", "script morning_stock_email, line 39"},
		{"GET /boom -> 500 in 58µs: script boom: Error: TypeError: Cannot read properties of undefined (reading \"price_aed\")\n\tat handle (script:1:30(3))",
			"Cannot read properties of undefined (reading \"price_aed\").", "script boom, line 1"},
		{"job morning_stock_alert -> failed in 202µs: script mail: GoError: to \"nobody\" is not a valid email address at handle (script:2:9(4))",
			"To \"nobody\" is not a valid email address.", "script mail, line 2"},
		{"page larger than 4 MB", "Page larger than 4 MB.", ""},
		{"", "", ""},
	} {
		p := friendlyError(c.raw)
		if p.Text != c.text || p.Where != c.where || p.Raw != c.raw {
			t.Errorf("%q:\n got %q / %q\nwant %q / %q", c.raw, p.Text, p.Where, c.text, c.where)
		}
	}
}
