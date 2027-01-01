package web

import "testing"

func TestJoinDateTime(t *testing.T) {
	for _, c := range []struct {
		date, clock, want string
		bad               bool
	}{
		{"05-Jan-2027", "14:30", "2027-01-05T14:30", false},
		{"5-jan-2027", "9:05", "2027-01-05T09:05", false},
		{"2027-01-05", "", "2027-01-05T00:00", false},
		{"05/01/2027", "23:59", "2027-01-05T23:59", false},
		{"", "", "", false},
		{"", "10:00", "", true},
		{"31-Feb-2027", "10:00", "", true},
		{"05-Jan-2027", "25:00", "", true},
	} {
		got, msg := joinDateTime(c.date, c.clock)
		if (msg != "") != c.bad || (!c.bad && got != c.want) {
			t.Errorf("joinDateTime(%q, %q) = %q, %q", c.date, c.clock, got, msg)
		}
	}
	if d, c := splitDateTime("2026-12-01 09:30:00"); d != "01-Dec-2026" || c != "09:30" {
		t.Errorf("splitDateTime: %q %q", d, c)
	}
	if d, c := splitDateTime("31-Feb-2027T10:00"); d != "31-Feb-2027" || c != "10:00" {
		t.Errorf("splitDateTime keeps what was typed: %q %q", d, c)
	}
}

func TestSplitPhone(t *testing.T) {
	for _, c := range []struct {
		in, prefer, iso, rest string
		ok                    bool
	}{
		{"+971501234567", "AE", "AE", "501234567", true},
		{"00628123456789", "AE", "ID", "8123456789", true},
		{"+1 415 555 0100", "AE", "US", "4155550100", true},
		{"+1 416 555 0100", "CA", "CA", "4165550100", true},
		{"0501234567", "AE", "", "0501234567", false},
	} {
		iso, rest, ok := splitPhone(c.in, c.prefer)
		if iso != c.iso || rest != c.rest || ok != c.ok {
			t.Errorf("splitPhone(%q) = %q %q %v", c.in, iso, rest, ok)
		}
	}
	if !phoneColumn("customer_phone") || !phoneColumn("WhatsApp") || phoneColumn("telegram_handle") || phoneColumn("name") {
		t.Error("phoneColumn")
	}
}
