package mcpserver

import (
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/applog"
)

// get_logs {kind: "codes"} finds the preview's sign-in codes among the
// requests, newest first, so the assistant gives the tester their code in
// one call.
func TestPreviewCodes(t *testing.T) {
	events := []applog.Event{
		{Message: "GET /my-route 200"},
		{Message: "not sent from preview: sign-in code 482913 for +971501234567"},
		{Message: "POST /_rx/auth/phone 200"},
		{Message: "not sent from preview: to sara@example.com, \"Your sign-in link\""},
		{Message: "not sent from preview: sign-in code 111111 for +971501234567"},
	}
	got := previewCodes(events, 0)
	if len(got) != 3 || got[0].Message != events[1].Message {
		t.Fatalf("codes: %+v", got)
	}
	if got := previewCodes(events, 1); len(got) != 1 {
		t.Fatalf("limit: %+v", got)
	}
}

// get_sign_in_code finds one person's newest preview sign-in code: a
// WhatsApp code by number however it was typed, a sign-in email's link by
// address in any case; other messages and other people's codes are not it.
func TestFindSignInCode(t *testing.T) {
	events := []applog.Event{ // newest first, as the log returns them
		{Message: "not sent from preview: to sara@example.com, \"Your order\"\nhttps://x.example/orders/1", Time: "t5"},
		{Message: "not sent from preview: sign-in code 222222 for +971509999999", Time: "t4"},
		{Message: "not sent from preview: sign-in code 482913 for +971501234567", Time: "t3", LocalTime: "l3"},
		{Message: "not sent from preview: to sara@example.com, \"Confirm your email\"\nConfirm your email address by opening this link:\n\nhttps://t-app--preview-id.renoxium.test/_rx/auth/verify?token=abc\n\nThe link works for 7 days.", Time: "t2"},
		{Message: "not sent from preview: sign-in code 111111 for +971501234567", Time: "t1"},
	}
	for _, typed := range []string{"+971501234567", "050 123 4567", "00971501234567"} {
		who, source, err := signInAddress(typed)
		if err != nil || source != "whatsapp" {
			t.Fatalf("%q: %v %s", typed, err, source)
		}
		got := findSignInCode(events, "t-app", who)
		if !got.Found || got.Code != "482913" || got.Time != "t3" || got.LocalTime != "l3" || got.Link != "" {
			t.Fatalf("%q: %+v", typed, got)
		}
	}
	who, source, _ := signInAddress(" Sara@Example.com ")
	got := findSignInCode(events, "t-app", who)
	if source != "email" || !got.Found || got.Link != "https://t-app--preview-id.renoxium.test/_rx/auth/verify?token=abc" || got.Subject != "Confirm your email" || got.Code != "" {
		t.Fatalf("email: %+v", got)
	}
	// A sign-in code by email, the way the preview logs it.
	coded := append([]applog.Event{{Message: "not sent from preview: to fatima@e2e.test, \"Your Bait Al Mandi code: 090663\"\nYour code to sign in to Bait Al Mandi is 090663.\n", Time: "t6"}}, events...)
	if got := findSignInCode(coded, "t-app", "fatima@e2e.test"); !got.Found || got.Code != "090663" || got.Time != "t6" || got.Link != "" {
		t.Fatalf("email code: %+v", got)
	}
	if got := findSignInCode(coded, "t-app", "sara@example.com"); got.Code != "" || got.Subject != "Confirm your email" {
		t.Fatalf("another person's email code was given: %+v", got)
	}
	none := findSignInCode(events, "t-app", "+971500000000")
	if none.Found || !strings.Contains(none.Note, "No sign-in code was asked for yet with +971500000000 on the preview of t-app") ||
		!strings.Contains(none.Note, "asks for a code on the preview's sign-in page") {
		t.Fatalf("none: %+v", none)
	}
	if _, _, err := signInAddress("not a number"); err == nil {
		t.Fatal("nonsense accepted")
	}
}

// "No code found" on the first ask: the code is written only once the
// person asks for it. An empty list says so.
func TestNoCodesYet(t *testing.T) {
	if noCodesNote(0) == "" || noCodesNote(1) != "" {
		t.Fatal(noCodesNote(0))
	}
}
