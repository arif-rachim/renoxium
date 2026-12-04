package mcpserver

import (
	"strings"
	"testing"
)

// The reference says, next to each topic, what owners expected the
// platform to do: publishing one visitor photo, reaching the owner without
// an address, servers without WhatsApp.
func TestReferenceCoversPlatformFeatures(t *testing.T) {
	section := func(start, end string) string {
		t.Helper()
		i := strings.Index(reference, start)
		if i < 0 {
			t.Fatalf("no %q in the reference", start)
		}
		rest := reference[i:]
		if j := strings.Index(rest, end); j > 0 {
			rest = rest[:j]
		}
		return rest
	}
	uploads := section("Visitor uploads (private files", "Security rules")
	for _, want := range []string{"files.publish(id)", "JPEG, PNG or WebP", "image\n  column", "PDF and HEIC, which stay private", "it is logged"} {
		if !strings.Contains(uploads, want) {
			t.Errorf("visitor uploads lack %q", want)
		}
	}
	emails := section("Emails (plain text", "WhatsApp messages (")
	for _, want := range []string{"owner's confirmed Renoxium email", "needs no address", "daily summary", "Scripts cannot read the owner's address"} {
		if !strings.Contains(emails, want) {
			t.Errorf("emails lack %q", want)
		}
	}
	wa := section("WhatsApp messages (", "Calling other services")
	for _, want := range []string{"send no WhatsApp at all", "Notifications page", "throws on live too"} {
		if !strings.Contains(wa, want) {
			t.Errorf("WhatsApp lacks %q", want)
		}
	}
}
