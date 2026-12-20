package whatsapp

import (
	"os"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string, repl ...string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return []byte(strings.NewReplacer(append([]string{"{{now}}", "1766000000", "{{wamid}}", "wamid.test"}, repl...)...).Replace(string(b)))
}

func TestParseWebhookQualityAndAccount(t *testing.T) {
	ev, err := ParseWebhook(fixture(t, "quality_flagged.json", "{{waba}}", "waba1", "{{display}}", "971507318075"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.Quality) != 1 || ev.Quality[0] != (QualityUpdate{WABAID: "waba1", DisplayPhone: "971507318075", Event: "FLAGGED", Limit: "TIER_250"}) || len(ev.Messages) != 0 {
		t.Fatalf("quality: %+v", ev)
	}
	ev, err = ParseWebhook(fixture(t, "account_restriction.json", "{{waba}}", "waba1"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.AccountUpdates) != 1 || ev.AccountUpdates[0] != (AccountUpdate{WABAID: "waba1", Event: "ACCOUNT_RESTRICTION", Reason: "RESTRICTED_BIZ_INITIATED_MESSAGING"}) {
		t.Fatalf("account: %+v", ev)
	}
	// Other fields are still ignored.
	ev, err = ParseWebhook([]byte(`{"object":"whatsapp_business_account","entry":[{"id":"w","changes":[{"field":"message_template_status_update","value":{"event":"APPROVED"}}]}]}`))
	if err != nil || len(ev.Quality)+len(ev.AccountUpdates)+len(ev.Messages) != 0 {
		t.Fatalf("other field: %+v %v", ev, err)
	}
}
