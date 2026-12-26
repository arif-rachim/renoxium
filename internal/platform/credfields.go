package platform

import (
	"fmt"
	"regexp"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// An app's pages never ask visitors for a password or a card: visitors
// sign in with the platform's own accounts (route auth user,
// /_rx/auth/login) and pay on Stripe's page (payments.checkout). A page
// that asks for them anyway is most often a fake sign-in or card page, so
// a change with such a field is refused.
var credentialFieldRE = []struct {
	re   *regexp.Regexp
	what string
}{
	{regexp.MustCompile(`(?is)<input\b[^>]*\btype\s*=\s*["']?password\b`), "a password field"},
	{regexp.MustCompile(`(?is)\.type\s*=\s*["']password["']|setAttribute\(\s*["']type["']\s*,\s*["']password["']`), "a script that makes a password field"},
	{regexp.MustCompile(`(?is)\bautocomplete\s*=\s*["']?(?:cc-number|cc-csc|cc-exp|current-password|new-password|one-time-code)\b`), "a card, password or one-time-code field"},
	{regexp.MustCompile(`(?is)<(?:input|textarea|select)\b[^>]*\b(?:name|id)\s*=\s*["']?(?:cvv2?|cvc2?|csc|card[-_]?(?:number|no|num)|cc[-_]?(?:number|num)|pan|iban|otp|password|passwd|pwd|passcode)\b`), "a card, bank, password or one-time-code field"},
	{regexp.MustCompile(`(?is)-webkit-text-security\s*:\s*(?:disc|circle|square)`), "a field that hides what is typed"},
}

// credentialFieldProblems lists the templates of def that ask for a
// password, a card or a one-time code.
func credentialFieldProblems(def *appdef.App) []string {
	var out []string
	for _, name := range sortedKeys(def.Templates) {
		for _, c := range credentialFieldRE {
			if c.re.MatchString(def.Templates[name]) {
				out = append(out, fmt.Sprintf("templates %s: has %s. App pages must not ask visitors for passwords, card numbers, bank details "+
					"or one-time codes: visitors sign in with the built-in accounts (auth user, /_rx/auth/login) and pay on the payment page "+
					"of payments.checkout. Remove the field", name, c.what))
				break
			}
		}
	}
	return out
}
