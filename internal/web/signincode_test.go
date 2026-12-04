package web_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/applog"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// A tester asks for a WhatsApp code on the preview's sign-in page, then
// asks the assistant for it: get_sign_in_code returns that code (the one
// the sign-in page accepts), and a sign-in email's link by address. Before
// any code was asked for, it says so. Another user cannot read it.
func TestGetSignInCode(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "hana@example.com")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	if _, errText := call(t, s, "create_app", map[string]any{"app": "t-codes", "from_example": "booking-uae"}); errText != "" {
		t.Fatal(errText)
	}
	out, errText := call(t, s, "get_sign_in_code", map[string]any{"app": "t-codes", "phone_or_email": "050 123 4567"})
	if errText != "" || out["found"] != false || !strings.Contains(fmt.Sprint(out["note"]), "No sign-in code was asked for yet with +971501234567") {
		t.Fatalf("before a code: %v %s", out, errText)
	}

	ctx := context.Background()
	if res, err := e.p.TestRequest(ctx, "t-codes", platform.TestRequestInput{Method: "POST", Path: "/_rx/auth/phone", Form: map[string]string{"phone": "+971501234567"}}); err != nil || res.Status != 200 {
		t.Fatalf("asking for a code: %v %+v", err, res)
	}
	logs, _ := e.p.Logs("t-codes", applog.Filter{Source: "whatsapp"})
	sent := regexp.MustCompile(`sign-in code (\d{6}) for \+971501234567`).FindStringSubmatch(logs[0].Message)
	if sent == nil {
		t.Fatalf("logs: %+v", logs)
	}
	out, errText = call(t, s, "get_sign_in_code", map[string]any{"app": "t-codes", "phone_or_email": "+971 50 123 4567"})
	if errText != "" || out["found"] != true || out["code"] != sent[1] {
		t.Fatalf("code: %v %s (sent %s)", out, errText, sent[1])
	}
	// It is the code the sign-in page takes.
	res, err := e.p.TestRequest(ctx, "t-codes", platform.TestRequestInput{Method: "POST", Path: "/_rx/auth/phone/verify",
		Form: map[string]string{"phone": "+971501234567", "code": out["code"].(string), "name": "Tester"}})
	if err != nil || res.Status != 303 {
		t.Fatalf("signing in with it: %v %d", err, res.Status)
	}

	// An email sign-up's confirmation link.
	if _, err := e.p.TestRequest(ctx, "t-codes", platform.TestRequestInput{Method: "POST", Path: "/_rx/auth/signup",
		Form: map[string]string{"name": "Mona", "email": "mona@example.com", "password": "a long test password"}}); err != nil {
		t.Fatal(err)
	}
	out, errText = call(t, s, "get_sign_in_code", map[string]any{"app": "t-codes", "phone_or_email": "Mona@Example.com"})
	if errText != "" || out["found"] != true || !strings.Contains(fmt.Sprint(out["link"]), "/_rx/auth/verify?token=") {
		t.Fatalf("email: %v %s", out, errText)
	}

	// get_logs {kind: "codes"} still lists them.
	if out, errText := call(t, s, "get_logs", map[string]any{"app": "t-codes", "kind": "codes"}); errText != "" || !strings.Contains(fmt.Sprint(out["events"]), sent[1]) {
		t.Fatalf("get_logs codes: %v %s", out, errText)
	}

	// Another user's agent cannot read it.
	other := e.browser()
	e.signup(other, "omar@example.com")
	others := e.mcpSession(e.connect(other, e.registerClient()).AccessToken)
	if out, errText := call(t, others, "get_sign_in_code", map[string]any{"app": "t-codes", "phone_or_email": "+971501234567"}); errText == "" {
		t.Fatalf("another user read it: %v", out)
	}
}
