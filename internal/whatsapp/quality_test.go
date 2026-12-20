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

// Every fixture parses into what its name says.
func TestFixtures(t *testing.T) {
	vals := []string{"{{waba}}", "waba1", "{{display}}", "971500000123", "{{phone_number_id}}", "123", "{{from}}", "971500000001"}
	for name, want := range map[string]struct{ messages, statuses, quality int }{
		"text.json": {1, 0, 0}, "burst.json": {3, 0, 0}, "reaction.json": {1, 0, 0}, "audio.json": {1, 0, 0},
		"image_caption.json": {1, 0, 0}, "button.json": {1, 0, 0}, "status_failed.json": {0, 1, 0}, "quality_flagged.json": {0, 0, 1},
	} {
		ev, err := ParseWebhook(fixture(t, name, vals...))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(ev.Messages) != want.messages || len(ev.Statuses) != want.statuses || len(ev.Quality) != want.quality {
			t.Errorf("%s: %d messages, %d statuses, %d quality updates", name, len(ev.Messages), len(ev.Statuses), len(ev.Quality))
		}
		for _, m := range ev.Messages {
			if m.PhoneNumberID != "123" || m.From != "+971500000001" {
				t.Errorf("%s: %+v", name, m)
			}
		}
	}
	ev, _ := ParseWebhook(fixture(t, "image_caption.json", vals...))
	if ev.Messages[0].Text != "[photo] Do you have this cake?" {
		t.Errorf("caption: %q", ev.Messages[0].Text)
	}
}
