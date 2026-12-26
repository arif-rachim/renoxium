package platform

import (
	"fmt"
	"strings"
)

// Names that make <name>.renoxium.app look like a bank, a government
// service, a well-known company or a sign-in page, so a fake page there
// looks official. reserved refuses only the exact words; these are refused
// as any hyphen-separated part of a name (paypal-login, secure-bank-uae),
// and lookalikeInside anywhere in it (mypaypal).
var lookalikeWords = map[string]bool{}

var lookalikeInside = []string{"paypal", "renoxium", "whatsapp", "instagram", "facebook", "microsoft", "netflix", "emiratesnbd",
	"mashreq", "etisalat", "uaepass", "binance", "coinbase", "dubaipolice", "gdrfa", "icloud", "gmail"}

func init() {
	for _, w := range strings.Fields(`paypal google gmail apple icloud microsoft outlook office365 stripe facebook meta instagram
		whatsapp telegram amazon netflix chatgpt openai claude anthropic cloudflare github renoxium visa mastercard amex
		bank banking login logon signin verify verification password passcode otp auth oauth sso official
		enbd emiratesnbd adcb adib mashreq rakbank etisalat aramex dewa salik rta police dubaipolice adpolice moi icp gdrfa uaepass tamm
		binance coinbase`) {
		lookalikeWords[w] = true
	}
}

// LookalikeName reports whether an app name imitates someone else (see
// lookalikeWords). It applies to new names only: apps keep the names they
// have.
func LookalikeName(name string) bool {
	for _, part := range strings.Split(name, "-") {
		if lookalikeWords[part] {
			return true
		}
	}
	for _, w := range lookalikeInside {
		if strings.Contains(name, w) {
			return true
		}
	}
	return false
}

func errLookalike(name string) error {
	return fmt.Errorf("app name %q looks like a bank, a government service, another company or a sign-in page; "+
		"choose a name made from the business's own name", name)
}
